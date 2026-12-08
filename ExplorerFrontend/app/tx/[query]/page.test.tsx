import { renderToStaticMarkup } from 'react-dom/server';
import { notFound, redirect } from 'next/navigation';
import TransactionPage from './page';

jest.mock('server-only', () => ({}));

jest.mock('next/navigation', () => ({
  notFound: jest.fn(() => {
    throw new Error('NEXT_NOT_FOUND');
  }),
  redirect: jest.fn((path: string) => {
    throw new Error(`NEXT_REDIRECT ${path}`);
  }),
}));

// A 64-byte transaction or block hash and a 32-byte QNS name hash.
const hash = `0x${'a'.repeat(128)}`;
const node = `0x${'b'.repeat(64)}`;
const originalFetch = global.fetch;

afterEach(() => {
  global.fetch = originalFetch;
  jest.restoreAllMocks();
});

it('keeps upstream failure distinct from transaction absence', async () => {
  jest.spyOn(console, 'error').mockImplementation(() => {});
  global.fetch = jest
    .fn()
    .mockResolvedValueOnce({ ok: false, status: 404 })
    .mockResolvedValueOnce({ ok: false, status: 503 });
  const html = renderToStaticMarkup(
    await TransactionPage({ params: Promise.resolve({ query: hash }) })
  );
  expect(html).toContain('Transaction Details Unavailable');
  expect(html).not.toContain('Transaction Not Found');
});

it('lets a confirmed 404 reach the framework not-found boundary', async () => {
  global.fetch = jest.fn().mockResolvedValue({ ok: false, status: 404 });
  await expect(TransactionPage({ params: Promise.resolve({ query: hash }) })).rejects.toThrow(
    'NEXT_NOT_FOUND'
  );
  expect(notFound).toHaveBeenCalled();
});

const OWNER =
  'QaaaAAaaaAAaAaaAaAAAAaAAAaAaAaAAaAaaAaaaaAAAAAAAAaAAAAaAaAAaaAAaaaaAaAAAAaaAaAAaaaaaaAaAAaaaaAaAaaaaAaaaAAAAaAAAAaAaAaaAAAaAaaaAA';

function json(status: number, payload: unknown) {
  return { ok: status >= 200 && status < 300, status, json: () => Promise.resolve(payload) };
}

// Answers by route; every other request gets a 404. Returns the mock so
// tests can read the request list.
function fetchByPath(block: unknown, qns: unknown) {
  return jest.fn((url: string) => {
    if (url.includes('/block/')) return Promise.resolve(block);
    if (url.includes('/qns/node/')) return Promise.resolve(qns);
    return Promise.resolve({ ok: false, status: 404 });
  });
}

function requestedPaths(mock: jest.Mock): string[] {
  return mock.mock.calls.map(([url]) => String(url).replace(/^[a-z]+:\/\/[^/]+/i, ''));
}

it('redirects a block hash to the block page without a QNS lookup', async () => {
  const mock = fetchByPath(
    json(200, { block: { result: { hash, number: '0x2a' } } }),
    json(404, { error: 'QNS node has no owner' })
  );
  global.fetch = mock as unknown as typeof fetch;
  await expect(TransactionPage({ params: Promise.resolve({ query: hash }) })).rejects.toThrow(
    'NEXT_REDIRECT /block/42'
  );
  expect(redirect).toHaveBeenCalledWith('/block/42');
  expect(requestedPaths(mock).map((path) => path.split('/').slice(-2, -1)[0])).toEqual([
    'pending-transaction',
    'tx',
    'block',
  ]);
});

it('reaches not-found when the hash matches no transaction or block', async () => {
  const mock = fetchByPath(json(404, { error: 'block not found' }), json(200, {}));
  global.fetch = mock as unknown as typeof fetch;
  await expect(TransactionPage({ params: Promise.resolve({ query: hash }) })).rejects.toThrow(
    'NEXT_NOT_FOUND'
  );
  expect(requestedPaths(mock).some((path) => path.includes('/qns/'))).toBe(false);
});

it('explains a QNS name hash with its owner and name, asking only the node lookup', async () => {
  const mock = fetchByPath(
    json(404, { error: 'block not found' }),
    json(200, { node, owner: OWNER, resolver: null, name: 'alice.qrl' })
  );
  global.fetch = mock as unknown as typeof fetch;
  const html = renderToStaticMarkup(
    await TransactionPage({ params: Promise.resolve({ query: node }) })
  );
  expect(html).toContain('This is a QNS name hash');
  expect(html).toContain('alice.qrl');
  expect(html).toContain(`href="/address/${OWNER}"`);
  expect(html).toContain('No resolver set');
  expect(requestedPaths(mock)).toHaveLength(1);
  expect(requestedPaths(mock)[0]).toMatch(/\/qns\/node\/0x[b]{64}$/);
});

it('says when a QNS name hash has no published name', async () => {
  global.fetch = fetchByPath(
    json(404, { error: 'block not found' }),
    json(200, { node, owner: OWNER, resolver: `Q${'2'.repeat(128)}`, name: null })
  ) as unknown as typeof fetch;
  const html = renderToStaticMarkup(
    await TransactionPage({ params: Promise.resolve({ query: node }) })
  );
  expect(html).toContain('Name not published');
});

it('reaches not-found when a name hash has no owner', async () => {
  global.fetch = fetchByPath(
    json(404, { error: 'block not found' }),
    json(404, { error: 'QNS node has no owner' })
  ) as unknown as typeof fetch;
  await expect(TransactionPage({ params: Promise.resolve({ query: node }) })).rejects.toThrow(
    'NEXT_NOT_FOUND'
  );
});

it('says so when the name hash lookup could not run', async () => {
  global.fetch = fetchByPath(
    json(404, { error: 'block not found' }),
    json(503, { error: 'QNS resolution is not configured' })
  ) as unknown as typeof fetch;
  const html = renderToStaticMarkup(
    await TransactionPage({ params: Promise.resolve({ query: node }) })
  );
  expect(html).toContain('Name Hash Lookup Unavailable');
});

it('rejects other shapes as an invalid transaction hash', async () => {
  global.fetch = jest.fn();
  const html = renderToStaticMarkup(
    await TransactionPage({ params: Promise.resolve({ query: `0x${'a'.repeat(96)}` }) })
  );
  expect(html).toContain('Invalid Transaction Hash');
  expect(html).toContain('128 hexadecimal characters');
  expect(global.fetch).not.toHaveBeenCalled();
});
