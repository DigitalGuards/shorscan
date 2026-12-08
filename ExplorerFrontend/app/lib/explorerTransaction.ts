import { TX_HASH_RE } from './helpers';
import { CURRENT_EXPLORER_CHAIN_ID_HEX } from './navigation';
import { canonicalizeQrlAddress } from './qrlAddress';

// The QRL 2.0 test network relaunched with 64-byte hashes: chain id 3151910
// and its block 0. Contract writes are offered on this network only.
const WRITE_CHAIN_ID_HEX = '0x301826';
const TESTNET_GENESIS_HASH =
  '0xf0866f8b77f56b0cc5e179300fd361a97e066df706f131a57dbb062f6f8a05ad' +
  '3ccb7c4b3373565e75a8e5efff0d7d3fe06c6f3484058945d885e18b71089d10';

interface TransactionProvider {
  request(args: { method: string; params?: unknown[] }): Promise<unknown>;
}

/** Bind each write to this explorer's qualified network immediately before
 * requesting wallet approval. The wallet also enforces the explicit chainId. */
export async function sendExplorerTransaction(
  provider: TransactionProvider,
  tx: Record<string, string | undefined>
): Promise<string> {
  const expectedChainId = CURRENT_EXPLORER_CHAIN_ID_HEX;
  if (expectedChainId !== WRITE_CHAIN_ID_HEX) {
    throw new Error('Contract writes are unavailable for this explorer network');
  }
  const from = typeof tx.from === 'string' ? canonicalizeQrlAddress(tx.from) : null;
  const to = typeof tx.to === 'string' ? canonicalizeQrlAddress(tx.to) : null;
  if (!from || !to) throw new Error('Contract writes require current QIP-55 addresses');
  if (tx.chainId !== undefined && tx.chainId !== expectedChainId) {
    throw new Error('Transaction chain does not match this explorer');
  }
  const [chainId, genesis] = await Promise.all([
    provider.request({ method: 'qrl_chainId', params: [] }),
    provider.request({ method: 'qrl_getBlockByNumber', params: ['0x0', false] }),
  ]);
  if (
    typeof chainId !== 'string' ||
    !/^0x[0-9a-fA-F]+$/.test(chainId) ||
    BigInt(chainId) !== BigInt(expectedChainId)
  ) {
    throw new Error('Wallet network mismatch: select QRL Testnet v3 (Private)');
  }
  if (
    typeof genesis !== 'object' ||
    genesis === null ||
    !('number' in genesis) ||
    genesis.number !== '0x0' ||
    !('hash' in genesis) ||
    typeof genesis.hash !== 'string' ||
    genesis.hash.toLowerCase() !== TESTNET_GENESIS_HASH
  ) {
    throw new Error('Wallet genesis does not match this explorer network');
  }
  const result = await provider.request({
    method: 'qrl_sendTransaction',
    params: [{ ...tx, from, to, chainId: expectedChainId }],
  });
  if (typeof result !== 'string' || !TX_HASH_RE.test(result)) {
    throw new Error('Wallet returned an invalid transaction hash');
  }
  return result;
}
