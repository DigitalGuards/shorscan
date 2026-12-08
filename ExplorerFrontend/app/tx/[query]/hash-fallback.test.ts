import { afterEach, beforeEach, describe, expect, it, jest } from '@jest/globals';

jest.mock('server-only', () => ({}));

import { lookupQnsNode, resolveUnknownHash, type FallbackFetch } from './hash-fallback';

// A 64-byte block or transaction hash and a 32-byte QNS name hash.
const HASH =
  '0x63a27e10b6a9e9632cc642347af28bed042a0b25f83e7399aba66cd6e8f51f0c' +
  '2ee157162140fedb1d9c40419d9e603fe4592c269520c29b1fef56dca4a695c1';
const NODE = '0x2874b520ad0679a7c812be276fb0a234ca05373d48a02119afa825be09845e99';
const OWNER =
  'QaaaAAaaaAAaAaaAaAAAAaAAAaAaAaAAaAaaAaaaaAAAAAAAAaAAAAaAaAAaaAAaaaaAaAAAAaaAaAAaaaaaaAaAAaaaaAaAaaaaAaaaAAAAaAAAAaAaAaaAAAaAaaaAA';
const RESOLVER = `Q${'2'.repeat(128)}`;
const HANDLER = 'http://handler.test/';

function respond(status: number, payload?: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(payload),
  };
}

function fetcherFor(routes: Record<string, ReturnType<typeof respond> | Error>) {
  const calls: Array<{ url: string; init?: RequestInit }> = [];
  const fetcher: FallbackFetch = (url, init) => {
    calls.push({ url, init });
    if (!Object.hasOwn(routes, url)) return Promise.resolve(respond(404, { error: 'not found' }));
    const route = routes[url];
    return route instanceof Error ? Promise.reject(route) : Promise.resolve(route);
  };
  return { fetcher, calls };
}

describe('resolveUnknownHash', () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('returns the block number for a stored block hash', async () => {
    const { fetcher, calls } = fetcherFor({
      [`http://handler.test/block/${HASH}`]: respond(200, {
        block: { result: { hash: HASH, number: '0xb6a4' } },
      }),
    });
    await expect(resolveUnknownHash(HASH.toUpperCase().replace('0X', '0x'), HANDLER, fetcher)).resolves.toEqual({
      kind: 'block',
      number: 46756,
    });
    expect(calls).toHaveLength(1);
  });

  it('ignores a block payload whose hash differs', async () => {
    const { fetcher } = fetcherFor({
      [`http://handler.test/block/${HASH}`]: respond(200, {
        block: { result: { hash: `0x${'1'.repeat(128)}`, number: '0x1' } },
      }),
    });
    await expect(resolveUnknownHash(HASH, HANDLER, fetcher)).resolves.toEqual({ kind: 'none' });
  });

  it.each([
    ['a network error', new Error('offline')],
    ['a 503', respond(503, { error: 'unavailable' })],
  ])('reports a block check that could not run after %s', async (_label, answer) => {
    const { fetcher } = fetcherFor({ [`http://handler.test/block/${HASH}`]: answer });
    await expect(resolveUnknownHash(HASH, HANDLER, fetcher)).resolves.toEqual({ kind: 'unavailable' });
  });

  it('treats a 404 as no match and asks no QNS question', async () => {
    const { fetcher, calls } = fetcherFor({
      [`http://handler.test/block/${HASH}`]: respond(404, { error: 'not found' }),
    });
    await expect(resolveUnknownHash(HASH, HANDLER, fetcher)).resolves.toEqual({ kind: 'none' });
    expect(calls.map((call) => call.url)).toEqual([`http://handler.test/block/${HASH}`]);
  });

  it('does nothing without a handler URL', async () => {
    const { fetcher, calls } = fetcherFor({});
    await expect(resolveUnknownHash(HASH, '  ', fetcher)).resolves.toEqual({ kind: 'none' });
    expect(calls).toHaveLength(0);
  });
});

describe('lookupQnsNode', () => {
  beforeEach(() => {
    jest.replaceProperty(process, 'env', { ...process.env, QNS_INTERNAL_TOKEN: '' });
  });
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('returns a QNS node with its published name, asking nothing else', async () => {
    const { fetcher, calls } = fetcherFor({
      [`http://handler.test/qns/node/${NODE}`]: respond(200, {
        node: NODE,
        owner: OWNER,
        resolver: RESOLVER,
        name: 'alice.qrl',
      }),
    });
    await expect(lookupQnsNode(NODE, HANDLER, fetcher)).resolves.toEqual({
      kind: 'qns',
      record: { node: NODE, owner: OWNER, resolver: RESOLVER, name: 'alice.qrl' },
    });
    expect(calls.map((call) => call.url)).toEqual([`http://handler.test/qns/node/${NODE}`]);
  });

  it('accepts a QNS node without a name or resolver', async () => {
    const { fetcher } = fetcherFor({
      [`http://handler.test/qns/node/${NODE}`]: respond(200, {
        node: NODE,
        owner: OWNER,
        resolver: null,
        name: null,
      }),
    });
    await expect(lookupQnsNode(NODE, HANDLER, fetcher)).resolves.toEqual({
      kind: 'qns',
      record: { node: NODE, owner: OWNER, resolver: null, name: null },
    });
  });

  it.each([
    ['a different node', { node: `0x${'1'.repeat(64)}`, owner: OWNER, resolver: null, name: null }],
    ['a missing owner', { node: NODE, owner: null, resolver: null, name: null }],
    ['a non-canonical owner', { node: NODE, owner: OWNER.toLowerCase(), resolver: null, name: null }],
    ['an unnormalized name', { node: NODE, owner: OWNER, resolver: RESOLVER, name: 'Alice.qrl' }],
    ['a malformed resolver', { node: NODE, owner: OWNER, resolver: 'Q12', name: null }],
  ])('rejects a QNS payload with %s', async (_label, payload) => {
    const { fetcher } = fetcherFor({ [`http://handler.test/qns/node/${NODE}`]: respond(200, payload) });
    await expect(lookupQnsNode(NODE, HANDLER, fetcher)).resolves.toEqual({ kind: 'none' });
  });

  it.each([
    ['a network error', new Error('offline')],
    ['a 503', respond(503, { error: 'QNS resolution is not configured' })],
  ])('reports a node check that could not run after %s', async (_label, answer) => {
    const { fetcher } = fetcherFor({ [`http://handler.test/qns/node/${NODE}`]: answer });
    await expect(lookupQnsNode(NODE, HANDLER, fetcher)).resolves.toEqual({ kind: 'unavailable' });
  });

  it('treats a 404 as no match', async () => {
    const { fetcher } = fetcherFor({
      [`http://handler.test/qns/node/${NODE}`]: respond(404, { error: 'QNS node has no owner' }),
    });
    await expect(lookupQnsNode(NODE, HANDLER, fetcher)).resolves.toEqual({ kind: 'none' });
  });

  it('sends no internal QNS header, so the per-IP limit applies', async () => {
    const token = 'test-internal-value';
    jest.replaceProperty(process, 'env', { ...process.env, QNS_INTERNAL_TOKEN: token });
    const { fetcher, calls } = fetcherFor({});
    await lookupQnsNode(NODE, HANDLER, fetcher);
    expect(calls).toHaveLength(1);
    expect(calls[0].init?.headers).toBeUndefined();
  });

  it('does nothing without a handler URL', async () => {
    const { fetcher, calls } = fetcherFor({});
    await expect(lookupQnsNode(NODE, '  ', fetcher)).resolves.toEqual({ kind: 'none' });
    expect(calls).toHaveLength(0);
  });
});
