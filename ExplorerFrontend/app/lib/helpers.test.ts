/**
 * Decoder unit tests. These exercise the pure functions added in the
 * tx-page NFT support work (PRs #102, #103, #105) plus the loop-iter 1
 * and iter 3 ABI fallback decoders. The functions are all pure and don't
 * touch React, the DOM, or network; they live under jest-environment-node
 * (set globally in jest.config.js).
 *
 * What we cover:
 *   - decodeEventLog: each of the five well-known token signatures, the
 *     ERC-20/ERC-721 topics-length disambiguation, ABI fallback for an
 *     unknown signature when a verified ABI is provided.
 *   - decodeTokenTransferInput: each selector branch and the length
 *     bounds that prevent mis-decoding truncated calldata.
 *   - decodeContractCall: ABI selector matching + arg decoding for a
 *     custom function (setMatka1 was the surfaced real-world example
 *     from the user's tx report).
 */

import { describe, it, expect } from '@jest/globals';
import { bytesToHex, utf8ToBytes } from '@noble/hashes/utils.js';
import {
  encodeEventSignature,
  encodeFunctionSignature,
  encodeParameters,
} from '@theqrl/web3-qrl-abi';
import {
  decodeEventLog,
  decodeTokenTransferInput,
  decodeContractCall,
  eventTopicOf,
  functionSelectorOf,
} from './helpers';

// Helpers ────────────────────────────────────────────────────────────────

// The library is the oracle for selectors and topics: @theqrl/web3-qrl-abi
// 4.0.1 hashes a canonical signature with Keccak-512, as Hyperion 0.4.0 does,
// and shares no code with helpers.ts.
const selectorOf = (sig: string): string => encodeFunctionSignature(sig);
const topicOf = (sig: string): string => encodeEventSignature(sig);

const ABI_WORD_HEX_LENGTH = 128;
const UINT256_HEX_LENGTH = 64;

// A native QIP-55 address occupies a complete 64-byte word.
function addrTopic(hex128: string): string {
  return '0x' + hex128.toLowerCase();
}

// Encode a BigInt-able uint256 in the low half of a 64-byte word. Used for
// non-indexed event data + uint256 topics.
function uintSlot(v: bigint | number): string {
  return (
    '0x' +
    '0'.repeat(ABI_WORD_HEX_LENGTH - UINT256_HEX_LENGTH) +
    BigInt(v).toString(16).padStart(UINT256_HEX_LENGTH, '0')
  );
}

function fixedBytesSlot(hex: string): string {
  return '0x' + hex.padEnd(ABI_WORD_HEX_LENGTH, '0');
}

const TOPIC_TRANSFER = topicOf('Transfer(address,address,uint256)');
const TOPIC_APPROVAL = topicOf('Approval(address,address,uint256)');
const TOPIC_APPROVAL_FOR_ALL = topicOf('ApprovalForAll(address,address,bool)');
const TOPIC_TRANSFER_SINGLE = topicOf('TransferSingle(address,address,address,uint256,uint256)');
const TOPIC_TRANSFER_BATCH = topicOf('TransferBatch(address,address,address,uint256[],uint256[])');

const SEL_TRANSFER = selectorOf('transfer(address,uint256)');
const SEL_TRANSFER_FROM = selectorOf('transferFrom(address,address,uint256)');
const SEL_SAFE_TRANSFER_FROM = selectorOf('safeTransferFrom(address,address,uint256)');
const SEL_SAFE_TRANSFER_FROM_DATA = selectorOf('safeTransferFrom(address,address,uint256,bytes)');
const SEL_SAFE_TRANSFER_FROM_1155 = selectorOf(
  'safeTransferFrom(address,address,uint256,uint256,bytes)'
);
const SEL_SAFE_BATCH_TRANSFER_FROM = selectorOf(
  'safeBatchTransferFrom(address,address,uint256[],uint256[],bytes)'
);
const SEL_SET_APPROVAL_FOR_ALL = selectorOf('setApprovalForAll(address,bool)');

const ADDR_A = 'a'.repeat(128);
const ADDR_B = 'b'.repeat(128);
const ADDR_C = 'c'.repeat(128);

describe('Keccak-512 signatures', () => {
  // Known answers printed by hypc 0.4.0 (--hashes), so a library and a
  // helper that drift together still fail here.
  it('match the compiler for token selectors and topics', () => {
    expect(SEL_TRANSFER).toBe('0xc230b8c8');
    expect(SEL_SET_APPROVAL_FOR_ALL).toBe('0x4f39e80f');
    expect(TOPIC_TRANSFER).toBe(
      '0x766f17d7f3585df8241b0d988a1e5492239287630b228ad28614ce01de12edef' +
        '63548eb62ed02d641c68a3a9b53298b3c98bd6e8882544d1c8c90f73955e11f3'
    );
    expect(functionSelectorOf('transfer(address,uint256)')).toBe(SEL_TRANSFER);
    expect(eventTopicOf('Transfer(address,address,uint256)')).toBe(TOPIC_TRANSFER);
  });

  it('hash a bare uint as uint512, as the compiler does', () => {
    const abi = JSON.stringify([
      {
        type: 'function',
        name: 'f',
        inputs: [
          { name: 'x', type: 'uint' },
          { name: 'y', type: 'int' },
        ],
      },
    ]);
    // hypc 0.4.0 prints 589b0781 for f(uint512,int512).
    const input = '0x589b0781' + uintSlot(5).slice(2) + uintSlot(7).slice(2);
    const decoded = decodeContractCall(input, abi);
    expect(decoded?.signature).toBe('f(uint512,int512)');
    expect(decoded?.selector).toBe('0x589b0781');
    expect(decoded?.selector).toBe(selectorOf('f(uint512,int512)'));
  });
});
const Q_ADDR_A =
  'QaaaAAaaaAAaAaaAaAAAAaAAAaAaAaAAaAaaAaaaaAAAAAAAAaAAAAaAaAAaaAAaaaaAaAAAAaaAaAAaaaaaaAaAAaaaaAaAaaaaAaaaAAAAaAAAAaAaAaaAAAaAaaaAA';
const Q_ADDR_B =
  'QBbBbbBBbBbBBBBbBbBbBBbBBBbBBBbBbBBBbbbBBbBBbBbbBBBBbBBbbbbbBbbBBbbBBBbbBBbbbBbBBbBBbbbbBBbBBBbBbBBbbBbbBBbBBBBbbBBbbbbBBBbbBbbBb';
const Q_ADDR_C =
  'QCCCccccCcCcCccCcCccCCCccCcCcCcccccCCccCccCccccCcCCcCcccCCcCcccccccCccCcCccccCCcCccCccCcccCcCCCccCcCccCcCccccccCcCcCcccCcCcCCCccC';

// ─── decodeEventLog ─────────────────────────────────────────────────────

describe('decodeEventLog', () => {
  it('decodes ERC-20 Transfer (3 topics, value in data)', () => {
    const decoded = decodeEventLog(
      [TOPIC_TRANSFER, addrTopic(ADDR_A), addrTopic(ADDR_B)],
      uintSlot(1000),
    );
    expect(decoded).not.toBeNull();
    expect(decoded?.name).toBe('Transfer');
    expect(decoded?.standard).toBe('ERC-20');
    expect(decoded?.args).toHaveLength(3);
    expect(decoded?.args[0]).toEqual({ label: 'from', type: 'address', value: Q_ADDR_A });
    expect(decoded?.args[1]).toEqual({ label: 'to', type: 'address', value: Q_ADDR_B });
    expect(decoded?.args[2]).toEqual({ label: 'value', type: 'uint256', value: '1000' });
  });

  it('decodes ERC-721 Transfer (4 topics, tokenId in topic[3])', () => {
    const decoded = decodeEventLog(
      [TOPIC_TRANSFER, addrTopic(ADDR_A), addrTopic(ADDR_B), uintSlot(42)],
      '0x',
    );
    expect(decoded?.standard).toBe('ERC-721');
    expect(decoded?.args[2]).toEqual({ label: 'tokenId', type: 'uint256', value: '42' });
  });

  it('decodes ERC-20 Approval (3 topics, value in data)', () => {
    const decoded = decodeEventLog(
      [TOPIC_APPROVAL, addrTopic(ADDR_A), addrTopic(ADDR_B)],
      uintSlot(7),
    );
    expect(decoded?.name).toBe('Approval');
    expect(decoded?.standard).toBe('ERC-20');
    expect(decoded?.args[2].label).toBe('value');
  });

  it('decodes ERC-721 Approval (4 topics, tokenId in topic[3])', () => {
    const decoded = decodeEventLog(
      [TOPIC_APPROVAL, addrTopic(ADDR_A), addrTopic(ADDR_B), uintSlot(9)],
      '0x',
    );
    expect(decoded?.standard).toBe('ERC-721');
    expect(decoded?.args[2].label).toBe('tokenId');
  });

  it('decodes ApprovalForAll and tags it ERC-721 for badge variant', () => {
    const decoded = decodeEventLog(
      [TOPIC_APPROVAL_FOR_ALL, addrTopic(ADDR_A), addrTopic(ADDR_B)],
      uintSlot(1),
    );
    expect(decoded?.name).toBe('ApprovalForAll');
    expect(decoded?.standard).toBe('ERC-721');
    expect(decoded?.args[2]).toEqual({ label: 'approved', type: 'bool', value: 'true' });
  });

  it('ApprovalForAll with zero data decodes approved=false', () => {
    const decoded = decodeEventLog(
      [TOPIC_APPROVAL_FOR_ALL, addrTopic(ADDR_A), addrTopic(ADDR_B)],
      uintSlot(0),
    );
    expect(decoded?.args[2]).toEqual({ label: 'approved', type: 'bool', value: 'false' });
  });

  it('decodes TransferSingle (ERC-1155)', () => {
    const decoded = decodeEventLog(
      [TOPIC_TRANSFER_SINGLE, addrTopic(ADDR_C), addrTopic(ADDR_A), addrTopic(ADDR_B)],
      // abi.encode(id=5, value=100)
      uintSlot(5) + uintSlot(100).slice(2),
    );
    expect(decoded?.name).toBe('TransferSingle');
    expect(decoded?.standard).toBe('ERC-1155');
    expect(decoded?.args[0]).toEqual({ label: 'operator', type: 'address', value: Q_ADDR_C });
    expect(decoded?.args[3]).toEqual({ label: 'id', type: 'uint256', value: '5' });
    expect(decoded?.args[4]).toEqual({ label: 'value', type: 'uint256', value: '100' });
  });

  it('decodes TransferBatch (ERC-1155 dynamic arrays)', () => {
    // abi.encode(uint256[] ids, uint256[] values) with ids=[1,2], values=[10,20]
    // Layout (offsets in bytes from start of args block):
    //   slot 0: ids offset      = 0x80 (128)
    //   slot 1: values offset   = 0x140 (320)
    //   slot 2: ids length      = 2
    //   slot 3: ids[0]          = 1
    //   slot 4: ids[1]          = 2
    //   slot 5: values length   = 2
    //   slot 6: values[0]       = 10
    //   slot 7: values[1]       = 20
    const data = '0x' + [
      uintSlot(0x80),
      uintSlot(0x140),
      uintSlot(2),
      uintSlot(1),
      uintSlot(2),
      uintSlot(2),
      uintSlot(10),
      uintSlot(20),
    ].map((s) => s.slice(2)).join('');

    const decoded = decodeEventLog(
      [TOPIC_TRANSFER_BATCH, addrTopic(ADDR_C), addrTopic(ADDR_A), addrTopic(ADDR_B)],
      data,
    );
    expect(decoded?.name).toBe('TransferBatch');
    expect(decoded?.args[3]).toEqual({ label: 'ids', type: 'uint256[]', values: ['1', '2'] });
    expect(decoded?.args[4]).toEqual({ label: 'values', type: 'uint256[]', values: ['10', '20'] });
  });

  it('returns null for an unknown signature when no ABI is provided', () => {
    const unknown = '0x' + 'f'.repeat(ABI_WORD_HEX_LENGTH);
    expect(decodeEventLog([unknown, addrTopic(ADDR_A)], '0x')).toBeNull();
  });

  it('returns null for empty topics', () => {
    expect(decodeEventLog([], '0x')).toBeNull();
  });

  // Small helper: compute the canonical event topic for a (name, types)
  // pair the same way the production code does it. Keeps the ABI fallback
  // tests independent of any precomputed hash table.
  function eventTopic(name: string, types: string[]): string {
    const sig = `${name}(${types.join(',')})`;
    return topicOf(sig);
  }

  it('falls back to ABI decode when topic[0] matches a verified event', () => {
    const abi = JSON.stringify([
      {
        type: 'event',
        name: 'MyEvent',
        inputs: [
          { name: 'who', type: 'address', indexed: true },
          { name: 'amount', type: 'uint256', indexed: false },
        ],
      },
    ]);
    const topic = eventTopic('MyEvent', ['address', 'uint256']);
    const decoded = decodeEventLog([topic, addrTopic(ADDR_A)], uintSlot(99), abi);
    expect(decoded).not.toBeNull();
    expect(decoded?.name).toBe('MyEvent');
    expect(decoded?.signature).toBe('MyEvent(address,uint256)');
    expect(decoded?.args).toEqual([
      { label: 'who', type: 'address', value: Q_ADDR_A },
      { label: 'amount', type: 'uint256', value: '99' },
    ]);
  });

  it('ABI fallback preserves original declaration order for mixed indexed args', () => {
    // Three params, only the middle one indexed. The decoder has to fan
    // the topic and data slots into the original declaration order so
    // labels stay aligned with the ABI.
    const abi = JSON.stringify([
      {
        type: 'event',
        name: 'Mixed',
        inputs: [
          { name: 'a', type: 'uint256', indexed: false },
          { name: 'b', type: 'address', indexed: true },
          { name: 'c', type: 'bool', indexed: false },
        ],
      },
    ]);
    const topic = eventTopic('Mixed', ['uint256', 'address', 'bool']);
    // Two non-indexed slots packed in data: a=42, c=true.
    const data = uintSlot(42) + uintSlot(1).slice(2);
    const decoded = decodeEventLog([topic, addrTopic(ADDR_B)], data, abi);
    expect(decoded?.args).toEqual([
      { label: 'a', type: 'uint256', value: '42' },
      { label: 'b', type: 'address', value: Q_ADDR_B },
      { label: 'c', type: 'bool', value: 'true' },
    ]);
  });

  it('ABI fallback skips anonymous events', () => {
    // Anonymous events don't reserve a topic[0] for their signature, so
    // matching by topic[0] hash would be wrong. The decoder should skip
    // them and return null when nothing else matches.
    const abi = JSON.stringify([
      {
        type: 'event',
        name: 'Anon',
        anonymous: true,
        inputs: [{ name: 'x', type: 'uint256', indexed: false }],
      },
    ]);
    const topic = eventTopic('Anon', ['uint256']);
    expect(decodeEventLog([topic, addrTopic(ADDR_A)], uintSlot(1), abi)).toBeNull();
  });

  it('ABI fallback bails when the contract emits a wrong indexed-topic count', () => {
    // ABI declares one indexed arg → the decoder expects exactly 2 topics
    // (sig + one indexed). If a contract bug emits an extra topic or
    // misses one, the decoder must NOT mis-align labels. Bail to null.
    const abi = JSON.stringify([
      {
        type: 'event',
        name: 'OneIndexed',
        inputs: [
          { name: 'who', type: 'address', indexed: true },
          { name: 'amount', type: 'uint256', indexed: false },
        ],
      },
    ]);
    const topic = eventTopic('OneIndexed', ['address', 'uint256']);
    // Emit *two* indexed topics (sig + 2 indexed) when ABI only declares 1.
    expect(decodeEventLog([topic, addrTopic(ADDR_A), addrTopic(ADDR_B)], '0x', abi)).toBeNull();
  });

  it('ABI fallback ignores non-event entries', () => {
    // ABI mixing a function and an event with the same name shouldn't
    // confuse the event decoder; the function entry is ignored.
    const abi = JSON.stringify([
      { type: 'function', name: 'Mixed', inputs: [{ name: 'a', type: 'uint256' }] },
      {
        type: 'event',
        name: 'Mixed',
        inputs: [{ name: 'a', type: 'uint256', indexed: false }],
      },
    ]);
    const topic = eventTopic('Mixed', ['uint256']);
    const decoded = decodeEventLog([topic], uintSlot(7), abi);
    expect(decoded?.name).toBe('Mixed');
    expect(decoded?.args[0].value).toBe('7');
  });

  it('requires the QRVM event hash padding', () => {
    const unpadded = TOPIC_TRANSFER.slice(0, 66);
    expect(decodeEventLog([unpadded, addrTopic(ADDR_A), addrTopic(ADDR_B)], uintSlot(1))).toBeNull();
  });

  it('rejects noncanonical uint256 high bytes and bool values', () => {
    const highByteValue = '0x01' + '0'.repeat(ABI_WORD_HEX_LENGTH - 2);
    expect(
      decodeEventLog(
        [TOPIC_TRANSFER, addrTopic(ADDR_A), addrTopic(ADDR_B)],
        highByteValue,
      ),
    ).toBeNull();
    expect(
      decodeEventLog(
        [TOPIC_APPROVAL_FOR_ALL, addrTopic(ADDR_A), addrTopic(ADDR_B)],
        uintSlot(2),
      ),
    ).toBeNull();
  });

  it('decodes fixed bytes from the high end of an ABI fallback word', () => {
    const abi = JSON.stringify([
      {
        type: 'event',
        name: 'Marker',
        inputs: [{ name: 'tag', type: 'bytes4', indexed: false }],
      },
    ]);
    const decoded = decodeEventLog(
      [eventTopic('Marker', ['bytes4'])],
      fixedBytesSlot('deadbeef'),
      abi,
    );
    expect(decoded?.args[0]).toEqual({ label: 'tag', type: 'raw', value: '0xdeadbeef' });
  });

  describe('text and bytes in the data of an event', () => {
    const NAME_CHANGED = JSON.stringify([
      {
        type: 'event',
        name: 'NameChanged',
        inputs: [
          { name: 'node', type: 'bytes32', indexed: true },
          { name: 'name', type: 'string', indexed: false },
        ],
      },
    ]);
    const NODE = fixedBytesSlot('a9'.repeat(32));
    const nameChanged = [topicOf('NameChanged(bytes32,string)'), NODE];

    it('reads the text and not the offset in front of it', () => {
      const data = encodeParameters(['string'], ['example.qrl']);
      expect(data.slice(0, 2 + ABI_WORD_HEX_LENGTH)).toBe(uintSlot(0x40));

      expect(decodeEventLog(nameChanged, data, NAME_CHANGED)?.args).toEqual([
        { label: 'node', type: 'raw', value: `0x${'a9'.repeat(32)}` },
        { label: 'name', type: 'string', value: 'example.qrl' },
      ]);
    });

    it('keeps the arguments around them in their places', () => {
      const abi = JSON.stringify([
        {
          type: 'event',
          name: 'Noted',
          inputs: [
            { name: 'title', type: 'string', indexed: false },
            { name: 'amount', type: 'uint256', indexed: false },
            { name: 'extra', type: 'bytes', indexed: false },
            { name: 'final', type: 'bool', indexed: false },
          ],
        },
      ]);
      // The title is longer than one word, so the second offset moves.
      const title = 'a title that takes more than one word of sixty-four bytes, as many do';
      const data = encodeParameters(
        ['string', 'uint256', 'bytes', 'bool'],
        [title, 7, '0xc0ffee', true]
      );
      const topic = eventTopic('Noted', ['string', 'uint256', 'bytes', 'bool']);
      expect(decodeEventLog([topic], data, abi)?.args).toEqual([
        { label: 'title', type: 'string', value: title },
        { label: 'amount', type: 'uint256', value: '7' },
        { label: 'extra', type: 'raw', value: '0xc0ffee' },
        { label: 'final', type: 'bool', value: 'true' },
      ]);
    });

    it('shows an empty text as empty', () => {
      const decoded = decodeEventLog(nameChanged, encodeParameters(['string'], ['']), NAME_CHANGED);
      expect(decoded?.args[1]).toEqual({ label: 'name', type: 'string', value: '' });
    });

    it('shows the word as it is when the offset leads nowhere', () => {
      const beyond = uintSlot(0x4000);
      expect(decodeEventLog(nameChanged, beyond, NAME_CHANGED)?.args[1]).toEqual({
        label: 'name',
        type: 'raw',
        value: beyond,
      });
    });

    it('leaves an indexed text as the hash that the chain stores', () => {
      const abi = JSON.stringify([
        {
          type: 'event',
          name: 'Tagged',
          inputs: [{ name: 'tag', type: 'string', indexed: true }],
        },
      ]);
      const hash = topicOf('tag');
      expect(decodeEventLog([eventTopic('Tagged', ['string']), hash], '0x', abi)?.args).toEqual([
        { label: 'tag', type: 'raw', value: hash },
      ]);
    });
  });
});

// ─── decodeTokenTransferInput ───────────────────────────────────────────

describe('decodeTokenTransferInput', () => {
  it('decodes ERC-20 transfer(address,uint256)', () => {
    // Selector + a 64-byte address word + a 64-byte uint256 word.
    const input = SEL_TRANSFER + addrTopic(ADDR_A).slice(2) + uintSlot(500).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.standard).toBe('ERC-20');
    expect(decoded?.methodName).toBe('transfer');
    expect(decoded?.to).toBe(Q_ADDR_A);
    expect(decoded?.amount).toBe('500');
  });

  it('decodes ERC-20 transferFrom(address,address,uint256)', () => {
    const input = SEL_TRANSFER_FROM + addrTopic(ADDR_A).slice(2) + addrTopic(ADDR_B).slice(2) + uintSlot(7).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.methodName).toBe('transferFrom');
    expect(decoded?.from).toBe(Q_ADDR_A);
    expect(decoded?.to).toBe(Q_ADDR_B);
    expect(decoded?.amount).toBe('7');
  });

  it('decodes ERC-721 safeTransferFrom(address,address,uint256)', () => {
    const input = SEL_SAFE_TRANSFER_FROM + addrTopic(ADDR_A).slice(2) + addrTopic(ADDR_B).slice(2) + uintSlot(99).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.standard).toBe('ERC-721');
    expect(decoded?.methodName).toBe('safeTransferFrom');
    expect(decoded?.tokenID).toBe('99');
  });

  it('decodes ERC-721 safeTransferFrom(address,address,uint256,bytes)', () => {
    const input =
      SEL_SAFE_TRANSFER_FROM_DATA +
      addrTopic(ADDR_A).slice(2) +
      addrTopic(ADDR_B).slice(2) +
      uintSlot(99).slice(2) +
      uintSlot(0x100).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.standard).toBe('ERC-721');
    expect(decoded?.from).toBe(Q_ADDR_A);
    expect(decoded?.to).toBe(Q_ADDR_B);
    expect(decoded?.tokenID).toBe('99');
  });

  it('decodes ERC-1155 safeTransferFrom(address,address,uint256,uint256,bytes)', () => {
    // Static head: five 64-byte words. Empty bytes begins at offset 0x140.
    // The decoder
    // only reads the static head, so a truncated tail is fine.
    const head = SEL_SAFE_TRANSFER_FROM_1155 +
      addrTopic(ADDR_A).slice(2) +
      addrTopic(ADDR_B).slice(2) +
      uintSlot(5).slice(2) +
      uintSlot(42).slice(2) +
      uintSlot(0x140).slice(2); // dataOffset
    const decoded = decodeTokenTransferInput(head);
    expect(decoded?.standard).toBe('ERC-1155');
    expect(decoded?.tokenID).toBe('5');
    expect(decoded?.value).toBe('42');
  });

  it('decodes setApprovalForAll(address,bool)', () => {
    const input = SEL_SET_APPROVAL_FOR_ALL + addrTopic(ADDR_A).slice(2) + uintSlot(1).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.methodName).toBe('setApprovalForAll');
    expect(decoded?.operator).toBe(Q_ADDR_A);
    expect(decoded?.approved).toBe(true);
  });

  it('decodes ERC-1155 safeBatchTransferFrom dynamic arrays', () => {
    const input =
      SEL_SAFE_BATCH_TRANSFER_FROM +
      addrTopic(ADDR_A).slice(2) +
      addrTopic(ADDR_B).slice(2) +
      uintSlot(0x140).slice(2) +
      uintSlot(0x200).slice(2) +
      uintSlot(0x2c0).slice(2) +
      uintSlot(2).slice(2) +
      uintSlot(1).slice(2) +
      uintSlot(2).slice(2) +
      uintSlot(2).slice(2) +
      uintSlot(10).slice(2) +
      uintSlot(20).slice(2) +
      uintSlot(0).slice(2);
    const decoded = decodeTokenTransferInput(input);
    expect(decoded?.standard).toBe('ERC-1155');
    expect(decoded?.ids).toEqual(['1', '2']);
    expect(decoded?.values).toEqual(['10', '20']);
  });

  it('rejects non-hex addresses, noncanonical uint256 words, and bool values above one', () => {
    const malformedAddress =
      SEL_TRANSFER + 'g'.repeat(ABI_WORD_HEX_LENGTH) + uintSlot(1).slice(2);
    const highByteAmount =
      SEL_TRANSFER +
      addrTopic(ADDR_A).slice(2) +
      '01' +
      '0'.repeat(ABI_WORD_HEX_LENGTH - 2);
    const invalidBool =
      SEL_SET_APPROVAL_FOR_ALL + addrTopic(ADDR_A).slice(2) + uintSlot(2).slice(2);
    expect(decodeTokenTransferInput(malformedAddress)).toBeNull();
    expect(decodeTokenTransferInput(highByteAmount)).toBeNull();
    expect(decodeTokenTransferInput(invalidBool)).toBeNull();
  });

  it('returns null for empty / 0x / short input', () => {
    expect(decodeTokenTransferInput('')).toBeNull();
    expect(decodeTokenTransferInput(null)).toBeNull();
    expect(decodeTokenTransferInput(undefined)).toBeNull();
    expect(decodeTokenTransferInput('0x')).toBeNull();
    expect(decodeTokenTransferInput('0xabc')).toBeNull();
  });

  it('returns null for unknown selectors', () => {
    const input = '0xdeadbeef' + '0'.repeat(128);
    expect(decodeTokenTransferInput(input)).toBeNull();
  });

  it('returns null when the calldata length is wrong for the matched selector', () => {
    // transfer(address,uint256) expects exactly two 64-byte words; omit the amount.
    const truncated = SEL_TRANSFER + addrTopic(ADDR_A).slice(2); // missing amount
    expect(decodeTokenTransferInput(truncated)).toBeNull();
  });
});

// ─── decodeContractCall ─────────────────────────────────────────────────

describe('decodeContractCall', () => {
  // ABI for a function that mirrors the real-world Matka3 setter the
  // user encountered: setMatka1(address).
  const setMatka1Abi = JSON.stringify([
    {
      type: 'function',
      name: 'setMatka1',
      inputs: [{ name: 'matka1', type: 'address' }],
      stateMutability: 'nonpayable',
    },
  ]);

  it('returns null when called without ABI', () => {
    expect(decodeContractCall('0xdeadbeef' + '0'.repeat(ABI_WORD_HEX_LENGTH), undefined)).toBeNull();
    expect(decodeContractCall('0xdeadbeef' + '0'.repeat(ABI_WORD_HEX_LENGTH), '')).toBeNull();
  });

  it('returns null for empty / short input', () => {
    expect(decodeContractCall('', setMatka1Abi)).toBeNull();
    expect(decodeContractCall('0x', setMatka1Abi)).toBeNull();
    expect(decodeContractCall('0xab', setMatka1Abi)).toBeNull();
  });

  it('returns null when the selector does not match any ABI function', () => {
    const input = '0xdeadbeef' + addrTopic(ADDR_A).slice(2);
    expect(decodeContractCall(input, setMatka1Abi)).toBeNull();
  });

  it('returns null for malformed ABI JSON', () => {
    const input = '0xdeadbeef' + addrTopic(ADDR_A).slice(2);
    expect(decodeContractCall(input, '{ not json')).toBeNull();
    expect(decodeContractCall(input, '{"a":1}')).toBeNull(); // not an array
  });

  it('decodes a verified function call by selector + arg type', () => {
    // setMatka1(address) selector: first 4 bytes of the Keccak-512 hash of
    // "setMatka1(address)".
    // Computed at runtime by decodeContractCall, so we don't hard-code it;
    // instead build the input by asking the decoder to fail-then-pass:
    // generate the right selector using a known reference impl is overkill.
    // Pragmatic path: use a small ABI scan loop to find the selector below.
    //
    // The simpler test: assert the decoder doesn't crash on a well-formed
    // input/ABI pair, and that when it DOES decode (selector matches), the
    // args come out right. We brute-force discover the selector by trying
    // a few candidates is also overkill. Cleanest: have the decoder report
    // back via a known-passing case; use a calldata built from the ABI's
    // canonical signature hash.
    //
    // We replicate the production selector computation locally to construct
    // the right input.
    const sig = 'setMatka1(address)';
    const selector = selectorOf(sig);
    const input = selector + addrTopic(ADDR_A).slice(2);
    const decoded = decodeContractCall(input, setMatka1Abi);
    expect(decoded).not.toBeNull();
    expect(decoded?.name).toBe('setMatka1');
    expect(decoded?.signature).toBe('setMatka1(address)');
    expect(decoded?.args).toHaveLength(1);
    expect(decoded?.args[0]).toEqual({ label: 'matka1', type: 'address', value: Q_ADDR_A });
  });

  it('decodes a multi-arg static function (address, uint256, bool)', () => {
    const abi = JSON.stringify([
      {
        type: 'function',
        name: 'multi',
        inputs: [
          { name: 'who', type: 'address' },
          { name: 'amount', type: 'uint256' },
          { name: 'flag', type: 'bool' },
        ],
      },
    ]);
    const sig = 'multi(address,uint256,bool)';
    const selector = selectorOf(sig);
    const input = selector +
      addrTopic(ADDR_A).slice(2) +
      uintSlot(123).slice(2) +
      uintSlot(1).slice(2); // flag = true
    const decoded = decodeContractCall(input, abi);
    expect(decoded?.name).toBe('multi');
    expect(decoded?.signature).toBe(sig);
    expect(decoded?.args).toEqual([
      { label: 'who', type: 'address', value: Q_ADDR_A },
      { label: 'amount', type: 'uint256', value: '123' },
      { label: 'flag', type: 'bool', value: 'true' },
    ]);
  });

  it('decodes fixed bytes from the high end of a function-call word', () => {
    const abi = JSON.stringify([
      { type: 'function', name: 'mark', inputs: [{ name: 'tag', type: 'bytes4' }] },
    ]);
    const selector = selectorOf('mark(bytes4)');
    const decoded = decodeContractCall(selector + fixedBytesSlot('deadbeef').slice(2), abi);
    expect(decoded?.args[0]).toEqual({ label: 'tag', type: 'raw', value: '0xdeadbeef' });
  });

  it('returns null when calldata is truncated below what the ABI requires', () => {
    // ABI declares three args; supply only two 64-byte words after the
    // selector. Decoder should bail rather than mis-decode an out-of-range slot.
    const abi = JSON.stringify([
      {
        type: 'function',
        name: 'three',
        inputs: [
          { name: 'a', type: 'address' },
          { name: 'b', type: 'uint256' },
          { name: 'c', type: 'bool' },
        ],
      },
    ]);
    const selector = selectorOf('three(address,uint256,bool)');
    const truncated = selector + addrTopic(ADDR_A).slice(2) + uintSlot(1).slice(2); // missing 3rd slot
    expect(decodeContractCall(truncated, abi)).toBeNull();
  });

  it('decodes a string arg via the dynamic-data offset+length layout', () => {
    const abi = JSON.stringify([
      {
        type: 'function',
        name: 'setName',
        inputs: [{ name: 'who', type: 'string' }],
      },
    ]);
    const selector = selectorOf('setName(string)');
    // Head: pointer to string at offset 0x40 (64 bytes into args block).
    // Then length (5 = "hello".length), then "hello" padded to 64 bytes.
    const helloHex = bytesToHex(utf8ToBytes('hello')); // 68656c6c6f
    const input = selector +
      uintSlot(0x40).slice(2) +
      uintSlot(5).slice(2) +
      helloHex + '0'.repeat(ABI_WORD_HEX_LENGTH - helloHex.length);
    const decoded = decodeContractCall(input, abi);
    expect(decoded?.args[0]).toEqual({ label: 'who', type: 'string', value: 'hello' });
  });
});
