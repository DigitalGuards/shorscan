import { createHash } from 'crypto';
import { DONATION_ADDRESS } from './donation';

describe('DONATION_ADDRESS', () => {
  it('is the exact owner-confirmed address', () => {
    expect(DONATION_ADDRESS).toBe(
      'Q010600f1aa482a9f0ef3f5bc1f31c11a2e4a5632820e0ef74c0aa139d1b0efeabbda19fff05d22',
    );
  });

  it('has the QRL 1.0 shape and a valid checksum', () => {
    expect(DONATION_ADDRESS).toMatch(/^Q[0-9a-f]{78}$/);
    const bytes = Buffer.from(DONATION_ADDRESS.slice(1), 'hex');
    expect(bytes).toHaveLength(39);
    expect(bytes.subarray(0, 3).toString('hex')).toBe('010600');
    const digest = createHash('sha256').update(bytes.subarray(0, 35)).digest();
    expect(digest.subarray(28).toString('hex')).toBe(bytes.subarray(35).toString('hex'));
  });
});
