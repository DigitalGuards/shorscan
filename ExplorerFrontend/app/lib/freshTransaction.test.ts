import { refreshesOnceWhenFresh } from './freshTransaction';

describe('refreshesOnceWhenFresh', () => {
  it('refreshes a contract call or deployment in the newest block', () => {
    expect(refreshesOnceWhenFresh(1, '0xa9059cbb00')).toBe(true);
    expect(refreshesOnceWhenFresh(1, '0x6000')).toBe(true);
    // A latest block read a moment before the transaction's own block counts as the newest too.
    expect(refreshesOnceWhenFresh(0, '0xa9059cbb00')).toBe(true);
  });

  it('leaves older transactions alone', () => {
    expect(refreshesOnceWhenFresh(2, '0xa9059cbb00')).toBe(false);
    expect(refreshesOnceWhenFresh(24, '0xa9059cbb00')).toBe(false);
    expect(refreshesOnceWhenFresh(null, '0xa9059cbb00')).toBe(false);
  });

  it('leaves plain transfers and unreadable calldata alone', () => {
    expect(refreshesOnceWhenFresh(1, '0x')).toBe(false);
    expect(refreshesOnceWhenFresh(1, '')).toBe(false);
    expect(refreshesOnceWhenFresh(1, undefined)).toBe(false);
    expect(refreshesOnceWhenFresh(1, 'a9059cbb')).toBe(false);
    expect(refreshesOnceWhenFresh(1, '0xzz')).toBe(false);
  });
});
