import { createServer } from 'node:http';
import { encodeFunctionSignature } from '@theqrl/web3-qrl-abi';

// Synthetic data for local interface tests. No node, wallet, or network connection.
const hex = (value) => `0x${BigInt(value).toString(16)}`;
// Block and transaction hashes are 64 bytes since the QRL 2.0 relaunch.
const hash = (value) => `0x${value.toString(16).padStart(128, '0')}`;
// Keccak-512 selector of transfer(address,uint256), from the library.
const transferSelector = encodeFunctionSignature('transfer(address,uint256)');
const sender = `Q${'a'.repeat(128)}`;
const recipient = `Q${'b'.repeat(128)}`;
const qnsPrimaryAddress = `Q${'4'.repeat(128)}`;
const timestamp = 1789043400;
const amounts = [
  '0.01',
  '0.000000000000000016',
  '0.05',
  '0',
  '0.000001',
  '1.999999999999999999',
  '1000.123456789123456789',
  '0.25',
  '3.3',
  '200',
];
const txs = amounts.map((amount, index) => ({
  TxHash: hash(index + 1),
  From: sender,
  To: recipient,
  Amount: amount,
  TimeStamp: timestamp - index * 3600,
  BlockNumber: String(233635 - index),
  InOut: 0,
  TxType: 2,
  PaidFees: '0.000021',
}));
const blocks = txs.map((tx, index) => ({
  number: hex(233635 - index),
  timestamp: hex(tx.TimeStamp),
  hash: hash(100 + index),
  parentHash: hash(101 + index),
  miner: sender,
  gasUsed: '0x5208',
  gasLimit: '0x1312d00',
  baseFeePerGas: '0x1',
  size: '0x400',
  transactions: [{ hash: tx.TxHash, from: sender, to: recipient, value: '0x0' }],
  prevRandao: hash(200),
  stateRoot: hash(201),
  receiptsRoot: hash(202),
  transactionsRoot: hash(203),
  extraData: '0x74657374',
  withdrawals: [],
}));
const transfers = [
  { amount: '0', tokenStandard: 'ERC-20', tokenSymbol: 'ZERO', tokenName: 'Zero demo' },
  {
    amount: '1250000000000000000',
    tokenStandard: 'ERC-20',
    tokenSymbol: 'DEMO',
    tokenName: 'Demo token',
  },
  {
    amount: '0',
    tokenStandard: 'ERC-721',
    tokenSymbol: 'NFT',
    tokenName: 'Demo NFT',
    tokenID: '0',
  },
].map((transfer, index) => ({
  contractAddress: `Q${String(index + 1).repeat(128)}`,
  from: sender,
  to: recipient,
  tokenDecimals: 18,
  timestamp: hex(timestamp),
  blockNumber: hex(233635),
  txHash: hash(1),
  logIndex: hex(index),
  transferType: 'transfer',
  ...transfer,
}));
const overview = {
  currentPrice: 0.712583,
  priceChange24h: 4.43975,
  circulating: '80388299',
  marketcap: 55862008,
  validatorCount: 512,
  countwallets: 459,
  contractCount: 161,
  status: { dataInitialized: true, syncing: false },
  tradingVolume: 37664,
};
const gas = {
  avgGasPriceHex: '0x430e234e',
  avgGasUsedHex: '0x5208',
  avgGasLimitHex: '0x1312d00',
  avgBlockTimeSec: 60,
  pendingCount: 0,
  lastBlockNumberHex: hex(233635),
  lastGasUsedHex: '0x5208',
  lastGasLimitHex: '0x1312d00',
  gasPriceHistogram: [],
  qrlUsdPrice: overview.currentPrice,
};

// Pending lifecycle state is isolated to synthetic hashes and this loopback server.
const pendingHashes = new Map(
  [21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31].map((id) => [hash(id), id])
);
const pendingStates = new Map();
// Browser reads of the fresh contract calls below, by path. The page server sends no Origin header.
const freshReads = new Map();
// Malformed wire text exercises HTML and inline hydration payload escaping.
const scriptLikeInput =
  '0x</script><script>window.__pendingInjected=true</script><!--"\'\\\n\u2028\u2029';
const pendingFixture = (id) => ({
  hash: hash(id),
  from: sender,
  to: id === 22 ? '' : recipient,
  input:
    id === 22
      ? '0x6000'
      : id === 23 || id === 28
        ? transferSelector + 'c'.repeat(128) + 'a'.padStart(128, '0')
        : id === 25
          ? '0x12345678'
          : id === 29
            ? scriptLikeInput
            : '0x',
  value: '0x2386f26fc10000',
  gas: '0x5208',
  gasPrice: '0x3b9aca00',
  nonce: '0x1',
  status: 'pending',
  createdAt: Math.floor(Date.now() / 1000) - 30,
  lastSeen: Math.floor(Date.now() / 1000),
  accessList: [],
  blockHash: null,
  chainId: '0x301826',
  publicKey: '',
  transactionIndex: null,
  type: '0x2',
});

// Live block stream (GET /live) as the API serves it. Off by default, so the
// other specs keep polling: 'off' answers 404 as before, 'refuse' answers 503.
const frontendOrigin = 'http://127.0.0.1:18090';
const firstLiveBlock = {
  number: 233700,
  hash: hash(500),
  timestamp,
  txCount: 0,
  txHashes: [],
  txHashesTruncated: false,
};
const live = { mode: 'off', head: 233700, blocks: [firstLiveBlock], clients: new Set(), log: [] };
const liveFrame = (block) => `id: ${block.number}\nevent: block\ndata: ${JSON.stringify(block)}\n\n`;

function liveFixture(request, response, url) {
  const path = url.pathname;
  if (path === '/live') {
    const lastEventId = request.headers['last-event-id'] ?? null;
    live.log.push({ mode: live.mode, lastEventId });
    if (live.mode !== 'open') {
      response.writeHead(live.mode === 'refuse' ? 503 : 404, {
        'Content-Type': 'application/json',
        'Retry-After': '60',
        'Access-Control-Allow-Origin': frontendOrigin,
      });
      response.end(JSON.stringify({ error: 'Live stream unavailable' }));
      return true;
    }
    response.writeHead(200, {
      'Content-Type': 'text/event-stream; charset=utf-8',
      'Cache-Control': 'no-cache, no-transform',
      'Access-Control-Allow-Origin': frontendOrigin,
    });
    // A short retry keeps the reconnect test quick; the API sends 5000.
    response.write(': live blocks\nretry: 1000\n\n');
    const last = Number(lastEventId);
    const replay =
      Number.isSafeInteger(last) && last > 0
        ? live.blocks.filter((block) => block.number > last)
        : live.blocks.slice(-1);
    for (const block of replay) response.write(liveFrame(block));
    live.clients.add(response);
    request.on('close', () => live.clients.delete(response));
    return true;
  }
  if (request.method === 'GET' && path === '/__fixture/live') {
    response.writeHead(200, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ mode: live.mode, open: live.clients.size, log: live.log }));
    return true;
  }
  if (request.method !== 'POST' || !path.startsWith('/__fixture/live')) return false;
  if (path === '/__fixture/live') {
    const mode = url.searchParams.get('mode');
    if (!['off', 'open', 'refuse'].includes(mode)) {
      response.writeHead(400);
      response.end();
      return true;
    }
    if (url.searchParams.get('reset') === '1') {
      for (const client of live.clients) client.end();
      live.clients.clear();
      const head = Number(url.searchParams.get('head') ?? firstLiveBlock.number);
      live.blocks = [{ ...firstLiveBlock, number: head }];
      live.head = head;
      live.log = [];
    }
    live.mode = mode;
  } else if (path === '/__fixture/live/block') {
    const number = Number(url.searchParams.get('number'));
    const txHashes = url.searchParams.getAll('tx');
    const block = {
      number,
      hash: hash(600 + number - firstLiveBlock.number),
      timestamp: timestamp + (number - firstLiveBlock.number) * 60,
      txCount: txHashes.length,
      txHashes,
      txHashesTruncated: false,
    };
    live.blocks.push(block);
    live.head = Math.max(live.head, number);
    for (const client of live.clients) client.write(liveFrame(block));
  } else if (path === '/__fixture/live/drop') {
    // As a server restart: every stream ends, the browser reconnects by itself.
    for (const client of live.clients) client.end();
    live.clients.clear();
  } else {
    response.writeHead(404);
    response.end();
    return true;
  }
  response.writeHead(204);
  response.end();
  return true;
}

createServer((request, response) => {
  const url = new URL(request.url, 'http://127.0.0.1');
  const path = url.pathname;
  if (liveFixture(request, response, url)) return;
  if (request.method === 'GET' && path === '/__fixture/fresh-reads') {
    response.writeHead(200, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify(Object.fromEntries(freshReads)));
    return;
  }
  if (request.method === 'POST' && path.startsWith('/__fixture/pending/')) {
    const fixtureHash = path.slice('/__fixture/pending/'.length);
    const state = url.searchParams.get('status');
    if (
      pendingHashes.has(fixtureHash) &&
      ['pending', 'mined', 'dropped', 'unavailable'].includes(state)
    ) {
      pendingStates.set(fixtureHash, state);
      response.writeHead(204);
    } else response.writeHead(400);
    response.end();
    return;
  }
  let statusCode;
  let data = {
    '/health': { ok: true },
    '/qns/resolve/alice.qrl': { address: qnsPrimaryAddress, name: 'alice.qrl' },
    '/overview': overview,
    '/gas/summary': gas,
    '/txs': { txs, total: txs.length },
    '/transactions': { response: txs },
    '/latestblock': { blockNumber: live.head, qrlUsdPrice: overview.currentPrice },
    '/blocks': { blocks, total: 233700 },
    '/epoch': {
      headEpoch: '5000',
      headSlot: '40007',
      finalizedEpoch: '4998',
      justifiedEpoch: '4999',
      genesisTime: timestamp - 40007 * 60,
      slotsPerEpoch: 8,
      secondsPerSlot: 60,
      slotInEpoch: 7,
      timeToNextEpoch: 60,
      updatedAt: timestamp,
    },
    '/epochs': {
      epochs: [
        {
          epoch: '4998',
          timestamp: timestamp - 23 * 60,
          status: 'finalized',
          validatorsCount: 64,
          activeCount: 64,
          totalStaked: '2560000000000000',
        },
      ],
      total: 1,
      finalizedEpoch: '4998',
      justifiedEpoch: '4999',
    },
    '/gas/history': {
      range: '24h',
      data: blocks.map((block) => ({
        blockNumber: block.number,
        timestamp: Number(block.timestamp),
        gasUsed: block.gasUsed,
        gasLimit: block.gasLimit,
        baseFeePerGas: '0x1',
        txCount: 1,
      })),
    },
  }[path];
  if (path.startsWith('/tx/'))
    data = {
      response: {
        TxHash: hash(1),
        From: sender,
        To: recipient,
        Value: '0x0',
        BlockNumber: hex(233635),
        BlockTimestamp: hex(timestamp),
        GasUsed: '0x5208',
        GasPrice: '0x3b9aca00',
        EffectiveGasPrice: '0x3b9aca00',
        PaidFees: '0.000021',
        Nonce: '0x1',
      },
      latestBlock: 233640,
      tokenTransfers: transfers,
      input: '0x12345678',
      logs: [],
      internalTransactions: [],
      receiptStatus: '0x1',
    };
  // Dedicated transaction-flow cases leave the shared token fixture unchanged.
  if ([11, 12, 13, 14, 15, 16].some((value) => path === `/tx/${hash(value)}`)) {
    const creation = path === `/tx/${hash(12)}` || path === `/tx/${hash(16)}`;
    const factoryCall = path === `/tx/${hash(15)}`;
    const reverted = path === `/tx/${hash(14)}` || path === `/tx/${hash(16)}`;
    const unknownInput = path === `/tx/${hash(13)}`;
    data = {
      ...data,
      response: {
        ...data.response,
        TxHash: path.slice('/tx/'.length),
        To: creation ? '' : recipient,
        Value: '0x2386f26fc10000',
      },
      tokenTransfers: [],
      input: unknownInput ? undefined : creation || factoryCall ? '0x6000' : '0x',
      contractCreated:
        (creation || factoryCall) && !reverted
          ? {
              address: `Q${'c'.repeat(128)}`,
              isToken: false,
              name: '',
              symbol: '',
              decimals: 0,
            }
          : undefined,
      receiptStatus: reverted ? '0x0' : '0x1',
    };
  }
  // Contract calls in the newest block (233635), as the page server reads them right at the block's announcement.
  // 32: the server read has no rows, the browser's read has the row. 33: browser reads fail. 34: the indexer is
  // slow, so only the browser's second read has the row. 35: the server read has the row, browser reads have none.
  const freshCase = [32, 33, 34, 35].find((id) => path === `/tx/${hash(id)}`);
  if (freshCase) {
    const fromBrowser = typeof request.headers.origin === 'string';
    const reads = fromBrowser ? (freshReads.get(path) ?? 0) + 1 : 0;
    if (fromBrowser) freshReads.set(path, reads);
    const row = [transfers[1]];
    const rows = fromBrowser
      ? freshCase === 32 || (freshCase === 34 && reads >= 2)
        ? row
        : []
      : freshCase === 35
        ? row
        : [];
    data = {
      ...data,
      response: { ...data.response, TxHash: path.slice('/tx/'.length) },
      latestBlock: 233635,
      input: transferSelector + 'c'.repeat(128) + 'a'.padStart(128, '0'),
      tokenTransfers: rows,
    };
    if (fromBrowser && freshCase === 33) statusCode = 500;
  }
  if (path.startsWith('/block/')) data = { block: { result: blocks[0] } };
  if (path.startsWith('/qns/reverse/')) {
    const address = path.slice('/qns/reverse/'.length);
    // Leave this synthetic lookup pending until the frontend aborts it.
    if (address === `Q${'7'.repeat(128)}`) return;
    if (address === qnsPrimaryAddress) {
      data = { address, name: 'alice.qrl' };
    } else if (address === `Q${'8'.repeat(128)}`) {
      data = { address, name: 'bob.qrl' };
    } else {
      statusCode = address === `Q${'6'.repeat(128)}` ? 503 : 404;
      data = { address, error: 'QNS primary name unavailable' };
    }
  }
  if (path.startsWith('/address/aggregate/'))
    data = {
      address: { balance: 123.45 },
      rank: 7,
      first_seen: timestamp - 86400,
      last_seen: timestamp,
      transactions_by_address: txs,
      transactions_count: txs.length,
      internal_transactions_by_address: [],
      contract_code: null,
    };
  if (path === `/address/aggregate/Q${'8'.repeat(128)}`) {
    statusCode = 502;
    data = { error: 'Synthetic address aggregate unavailable' };
  }
  if (/^\/address\/[^/]+\/token-transfers$/.test(path))
    data = { transfers, total: transfers.length };
  if (/^\/address\/[^/]+\/transactions$/.test(path))
    data = { transactions: txs, total: txs.length };
  if (/^\/address\/[^/]+\/internal-transactions$/.test(path)) data = { transactions: [], total: 0 };
  const pendingHash = path.split('/').at(-1);
  const pendingId = pendingHashes.get(pendingHash);
  if (pendingId) {
    const state = pendingStates.get(pendingHash) ?? 'pending';
    if (path.startsWith('/pending-transaction/')) {
      statusCode = state === 'pending' ? 200 : state === 'unavailable' ? 503 : 404;
      data =
        state === 'pending'
          ? {
              transaction: pendingFixture(pendingId),
              targetContract: pendingId === 23 || pendingId === 24 ? {} : undefined,
            }
          : { status: state };
    } else if (path.startsWith('/pending-tx-eta/')) {
      data = { etaSec: 20, avgBlockTimeSec: 60, pendingCount: 3, medianGasPriceHex: '0x3b9aca00' };
    } else if (path.startsWith('/tx/')) {
      statusCode = state === 'mined' ? 200 : 404;
      data =
        state === 'mined'
          ? {
              ...data,
              response: { ...data.response, TxHash: pendingHash, Value: '0x2386f26fc10000' },
              tokenTransfers: [],
              input: '0x',
            }
          : { error: 'Synthetic pending transaction has no mined record' };
    }
  }
  response.writeHead(statusCode ?? (data ? 200 : 404), {
    'Content-Type': 'application/json',
    'Access-Control-Allow-Origin': frontendOrigin,
  });
  response.end(JSON.stringify(data ?? { error: 'No local fixture for this endpoint' }));
}).listen(18091, '127.0.0.1', () => console.log('Local fixture API: http://127.0.0.1:18091'));
