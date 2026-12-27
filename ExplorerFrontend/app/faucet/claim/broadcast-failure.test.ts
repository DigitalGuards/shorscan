jest.mock('server-only', () => ({}));
jest.mock('../../lib/faucet', () => ({
  ...jest.requireActual<typeof import('../../lib/faucet')>('../../lib/faucet'),
  verifyTurnstile: jest.fn(() => Promise.resolve(true)),
  claimSlot: jest.fn(() => Promise.resolve({ ok: true, claimId: 'claim' })),
  deletePendingClaim: jest.fn(() => Promise.resolve()),
  sendFaucetDrip: jest.fn(),
}));

import { NextRequest } from 'next/server';
import { POST } from './route';
import { FaucetError, deletePendingClaim, sendFaucetDrip } from '../../lib/faucet';

describe('a claim that could not be sent', () => {
  const original = { ...process.env };
  beforeEach(() => {
    process.env.FAUCET_SEED = 'private-seed-sentinel';
    process.env.DATABASE_URL = 'mongodb://private-database.invalid';
    process.env.FAUCET_RPC_URL = 'https://private-rpc.invalid';
    process.env.TURNSTILE_SECRET = 'private-secret-sentinel';
    process.env.NEXT_PUBLIC_TURNSTILE_SITE_KEY = 'runtime-key';
  });
  afterEach(() => {
    process.env = { ...original };
  });

  // Cloudflare puts its own page in the place of a 502 or 504, and the visitor
  // would read "Network error" and never the message.
  it('answers with a status whose message reaches the visitor, and frees the claim', async () => {
    jest
      .mocked(sendFaucetDrip)
      .mockRejectedValue(new FaucetError('BROADCAST_FAILED', 'Unable to reach the QRL node'));

    const response = await POST(
      new NextRequest('https://explorer.invalid/faucet/claim', {
        method: 'POST',
        body: JSON.stringify({ address: `Q${'0'.repeat(128)}`, turnstileToken: 'token' }),
        headers: { 'Content-Type': 'application/json' },
      })
    );

    expect(response.status).toBe(503);
    expect(await response.json()).toEqual({ error: 'Unable to reach the QRL node' });
    expect(deletePendingClaim).toHaveBeenCalledWith('claim');
  });
});
