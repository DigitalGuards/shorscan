import 'server-only';
import { isRecord } from '@/app/lib/guards';
import { canonicalizeQrlAddress } from '@/app/lib/qrlAddress';
import { normalizeQnsName } from '@/app/lib/qns';

/**
 * Lookups behind the tx page for a value that is no known transaction.
 * Since the QRL 2.0 relaunch, block and transaction hashes are 64 bytes
 * (0x + 128 hex), so such a value can be a block hash. A QNS name hash
 * (namehash node) keeps 32 bytes (0x + 64 hex) and gets the node lookup.
 * The backend answers 400 for the other width on each route.
 */

export interface QnsNodeRecord {
  node: string;
  owner: string;
  resolver: string | null;
  name: string | null;
}

export type HashFallback =
  | { kind: 'block'; number: number }
  | { kind: 'unavailable' }
  | { kind: 'none' };

export type QnsNodeLookup =
  | { kind: 'qns'; record: QnsNodeRecord }
  | { kind: 'unavailable' }
  | { kind: 'none' };

interface FallbackResponse {
  ok: boolean;
  status: number;
  json(): Promise<unknown>;
}

export type FallbackFetch = (input: string, init?: RequestInit) => Promise<FallbackResponse>;

function defaultFetch(input: string, init?: RequestInit): Promise<FallbackResponse> {
  return fetch(input, init);
}

// A 404 is a definitive "no match"; any other failure means the check
// could not run, so the page must not claim the hash matched nothing.
type JsonResult = { payload: unknown } | { payload: null; failed: boolean };

async function getJson(
  fetcher: FallbackFetch,
  url: string,
  init: RequestInit
): Promise<JsonResult> {
  try {
    const response = await fetcher(url, init);
    if (response.status === 404) return { payload: null, failed: false };
    if (!response.ok || response.status !== 200) return { payload: null, failed: true };
    return { payload: await response.json() };
  } catch {
    return { payload: null, failed: true };
  }
}

function checkFailed(result: JsonResult): boolean {
  return 'failed' in result && result.failed;
}

function blockNumberFor(payload: unknown, hash: string): number | null {
  if (!isRecord(payload) || !isRecord(payload.block)) return null;
  const result = payload.block.result;
  if (!isRecord(result)) return null;
  if (typeof result.hash !== 'string' || result.hash.toLowerCase() !== hash) return null;
  if (typeof result.number !== 'string' || !/^0x[0-9a-fA-F]{1,16}$/.test(result.number)) {
    return null;
  }
  const number = Number.parseInt(result.number, 16);
  return Number.isSafeInteger(number) ? number : null;
}

function optionalAddress(value: unknown): string | null | undefined {
  if (value === null) return null;
  if (typeof value !== 'string') return undefined;
  return canonicalizeQrlAddress(value) === value ? value : undefined;
}

function qnsRecordFor(payload: unknown, hash: string): QnsNodeRecord | null {
  if (!isRecord(payload) || payload.node !== hash) return null;
  const owner = optionalAddress(payload.owner);
  const resolver = optionalAddress(payload.resolver);
  if (!owner || resolver === undefined) return null;
  let name: string | null = null;
  if (payload.name !== null) {
    if (typeof payload.name !== 'string' || normalizeQnsName(payload.name) !== payload.name) {
      return null;
    }
    name = payload.name;
  }
  return { node: hash, owner, resolver, name };
}

function handlerBase(handlerUrl: string | undefined): string | undefined {
  return handlerUrl?.trim().replace(/\/+$/, '') || undefined;
}

/** For a 0x + 128 hex value that matched no transaction: is it a block hash? */
export async function resolveUnknownHash(
  hash: string,
  handlerUrl: string | undefined,
  fetcher: FallbackFetch = defaultFetch
): Promise<HashFallback> {
  const base = handlerBase(handlerUrl);
  if (!base) return { kind: 'none' };
  const normalized = hash.toLowerCase();

  const block = await getJson(fetcher, `${base}/block/${normalized}`, {
    cache: 'no-store',
  });
  const blockNumber = blockNumberFor(block.payload, normalized);
  if (blockNumber !== null) return { kind: 'block', number: blockNumber };

  if (checkFailed(block)) return { kind: 'unavailable' };
  return { kind: 'none' };
}

/** For a 0x + 64 hex value: the QNS name hash lookup. */
export async function lookupQnsNode(
  node: string,
  handlerUrl: string | undefined,
  fetcher: FallbackFetch = defaultFetch
): Promise<QnsNodeLookup> {
  const base = handlerBase(handlerUrl);
  if (!base) return { kind: 'none' };
  const normalized = node.toLowerCase();

  // No internal token here: every unknown hash costs a node call, so these
  // lookups stay inside the route's per-IP limit.
  const qns = await getJson(fetcher, `${base}/qns/node/${normalized}`, {
    cache: 'no-store',
  });
  const record = qnsRecordFor(qns.payload, normalized);
  if (record) return { kind: 'qns', record };

  if (checkFailed(qns)) return { kind: 'unavailable' };
  return { kind: 'none' };
}
