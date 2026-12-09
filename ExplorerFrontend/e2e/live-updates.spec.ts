import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

// Pages follow the API's live block stream (GET /live). The fixture server
// plays the API; each test switches its stream on and resets it afterwards.
const API = 'http://127.0.0.1:18091';
// Transaction hashes are 64 bytes since the QRL 2.0 relaunch, as in the fixture.
const hash = (id: number) => `0x${id.toString(16).padStart(128, '0')}`;

interface LiveLog {
  mode: string;
  open: number;
  log: { mode: string; lastEventId: string | null }[];
}

async function live(request: APIRequestContext, query: string) {
  const response = await request.post(`${API}/__fixture/live?${query}`);
  expect(response.status()).toBe(204);
}

async function liveLog(request: APIRequestContext): Promise<LiveLog> {
  const response = await request.get(`${API}/__fixture/live`);
  return (await response.json()) as LiveLog;
}

async function pushBlock(request: APIRequestContext, number: number, txs: string[] = []) {
  const query = new URLSearchParams({ number: String(number) });
  for (const tx of txs) query.append('tx', tx);
  const response = await request.post(`${API}/__fixture/live/block?${query}`);
  expect(response.status()).toBe(204);
}

async function pendingState(request: APIRequestContext, id: number, status: string) {
  const response = await request.post(`${API}/__fixture/pending/${hash(id)}?status=${status}`);
  expect(response.status()).toBe(204);
}

async function streamsOpen(request: APIRequestContext, count: number) {
  await expect.poll(async () => (await liveLog(request)).open, { timeout: 15_000 }).toBe(count);
}

const pageErrors = new WeakMap<Page, string[]>();

test.beforeEach(({ page }) => {
  const errors: string[] = [];
  pageErrors.set(page, errors);
  page.on('pageerror', (error) => errors.push(error.message));
});

test.afterEach(async ({ page, request }) => {
  await live(request, 'mode=off&reset=1');
  expect(pageErrors.get(page)).toEqual([]);
});

test('home updates on a new block without waiting for its timer', async ({ page, request }) => {
  await live(request, 'mode=open&reset=1');
  await page.goto('/');
  await expect(page.getByText('233,700', { exact: true }).first()).toBeVisible();
  await streamsOpen(request, 1);

  // The timed refresh is 2 minutes while the stream is connected.
  await pushBlock(request, 233701);
  await expect(page.getByText('233,701', { exact: true }).first()).toBeVisible({ timeout: 3_000 });
});

test('a transaction page counts confirmations up from live blocks', async ({ page, request }) => {
  await live(request, 'mode=open&reset=1&head=233640');
  await page.goto(`/tx/${hash(1)}`);
  await expect(page.getByText('6 Confirmations')).toBeVisible();
  await streamsOpen(request, 1);

  // The fallback poll is 30 s while the stream is connected.
  await pushBlock(request, 233650);
  await expect(page.getByText('16 Confirmations')).toBeVisible({ timeout: 3_000 });
});

test('a pending page opens the confirmed transaction as its block arrives', async ({
  page,
  request,
}) => {
  await pendingState(request, 30, 'pending');
  await live(request, 'mode=open&reset=1');
  await page.goto(`/pending/tx/${hash(30)}`);
  await expect(page.getByText('Awaiting block inclusion')).toBeVisible();
  await streamsOpen(request, 1);

  // The status poll is 15 s while the stream is connected.
  await pendingState(request, 30, 'mined');
  await pushBlock(request, 233701, [hash(30)]);
  await expect(page).toHaveURL((url) => url.pathname === `/tx/${hash(30)}`, { timeout: 3_000 });
  // The next page keeps the stream: one stream, no second connect.
  await page.waitForTimeout(1_000);
  const log = await liveLog(request);
  expect(log.open).toBe(1);
  expect(log.log).toHaveLength(1);
});

test('the waiting view checks at once when a block arrives', async ({ page, request }) => {
  await pendingState(request, 31, 'dropped');
  await live(request, 'mode=open&reset=1');
  await page.goto(`/tx/${hash(31)}`);
  await expect(page.getByText('Waiting for the network to pick this transaction up.')).toBeVisible();
  await streamsOpen(request, 1);

  // Right after one of its 4 s checks, a block that lists the transaction
  // must open the confirmed page well before the next check.
  await page.waitForResponse((response) =>
    response.url().endsWith(`/pending-transaction/${hash(31)}`)
  );
  await pendingState(request, 31, 'mined');
  await pushBlock(request, 233701, [hash(31)]);
  await expect(page.getByText('Waiting for the network to pick this transaction up.')).toBeHidden({
    timeout: 2_500,
  });
  await expect(page).toHaveURL((url) => url.pathname === `/tx/${hash(31)}`);
});

test('two tabs share one stream, and the other takes it over when one closes', async ({
  context,
  page,
  request,
}) => {
  await live(request, 'mode=open&reset=1');
  const second = await context.newPage();
  second.on('pageerror', (error) => pageErrors.get(page)?.push(error.message));
  await page.goto('/');
  await second.goto('/');
  await expect(page.getByText('233,700', { exact: true }).first()).toBeVisible();
  await expect(second.getByText('233,700', { exact: true }).first()).toBeVisible();
  await streamsOpen(request, 1);
  await page.waitForTimeout(2_000);
  expect((await liveLog(request)).log).toHaveLength(1);

  await pushBlock(request, 233701);
  await expect(page.getByText('233,701', { exact: true }).first()).toBeVisible({ timeout: 3_000 });
  await expect(second.getByText('233,701', { exact: true }).first()).toBeVisible({
    timeout: 3_000,
  });

  await page.close();
  await streamsOpen(request, 1);
  await pushBlock(request, 233702);
  await expect(second.getByText('233,702', { exact: true }).first()).toBeVisible({
    timeout: 3_000,
  });
});

test('a dropped stream reconnects by itself and replays what it missed', async ({
  page,
  request,
}) => {
  await live(request, 'mode=open&reset=1');
  await page.goto('/');
  await streamsOpen(request, 1);
  await pushBlock(request, 233701);
  await expect(page.getByText('233,701', { exact: true }).first()).toBeVisible({ timeout: 3_000 });

  await request.post(`${API}/__fixture/live/drop`);
  await pushBlock(request, 233702); // lands while the stream is down
  await streamsOpen(request, 1);
  const log = await liveLog(request);
  expect(log.log.map((entry) => entry.lastEventId)).toEqual([null, '233701']);
  await expect(page.getByText('233,702', { exact: true }).first()).toBeVisible({ timeout: 3_000 });
});

test('a refused stream is not hammered and connects once allowed', async ({ page, request }) => {
  await live(request, 'mode=refuse&reset=1');
  await page.goto('/');
  await expect(page.getByText('233,700', { exact: true }).first()).toBeVisible();
  await expect.poll(async () => (await liveLog(request)).log.length).toBe(1);
  // The browser gives up on a refused stream; the page waits 2.5 to 7.5 s before it asks again.
  await page.waitForTimeout(2_000);
  expect((await liveLog(request)).log).toHaveLength(1);

  await live(request, 'mode=open');
  await streamsOpen(request, 1);
  await pushBlock(request, 233701);
  await expect(page.getByText('233,701', { exact: true }).first()).toBeVisible({ timeout: 3_000 });
});
