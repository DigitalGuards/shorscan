import { isArray, isRecord, isString } from '../guards';

/** One block announced by the API's live stream (GET /live, event `block`). */
export interface LiveBlock {
  number: number;
  hash: string;
  /** Unix seconds. */
  timestamp: number;
  txCount: number;
  /** Hashes of the block's transactions, cut off at the API's limit. */
  txHashes: string[];
  /** True when txHashes holds fewer hashes than txCount. */
  txHashesTruncated: boolean;
}

const HEX = /^0x[0-9a-fA-F]+$/;

function isCount(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
}

/** Validates an already parsed event payload. Anything malformed gives null. */
export function liveBlockFrom(value: unknown): LiveBlock | null {
  if (!isRecord(value)) return null;
  const { number, hash, timestamp, txCount, txHashes, txHashesTruncated } = value;
  if (!isCount(number) || !isCount(timestamp) || !isCount(txCount)) return null;
  if (!isString(hash) || !HEX.test(hash) || typeof txHashesTruncated !== 'boolean') return null;
  // The API sends an empty list for a block without transactions; null is accepted as the same.
  const hashes = txHashes === null ? [] : isArray(txHashes) ? txHashes : null;
  if (!hashes?.every(isString)) return null;
  return { number, hash, timestamp, txCount, txHashes: hashes, txHashesTruncated };
}

/** Parses the data of one `block` event. Anything malformed gives null. */
export function parseLiveBlock(data: unknown): LiveBlock | null {
  if (!isString(data)) return null;
  try {
    return liveBlockFrom(JSON.parse(data));
  } catch {
    return null;
  }
}

/** True when the block lists the transaction. */
export function blockIncludes(block: LiveBlock, txHash: string): boolean {
  const wanted = txHash.toLowerCase();
  return block.txHashes.some((hash) => hash.toLowerCase() === wanted);
}
