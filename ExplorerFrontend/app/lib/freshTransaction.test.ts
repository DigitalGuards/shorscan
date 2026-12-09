import { keepLongerRows, refreshesOnceWhenFresh } from './freshTransaction';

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

describe('keepLongerRows', () => {
  it('takes an answer with more rows than the page load', () => {
    expect(keepLongerRows('0xa', 0, ['row'])(null)).toEqual({ hash: '0xa', rows: ['row'] });
    expect(keepLongerRows('0xa', 1, ['row', 'row2'])(null)).toEqual({ hash: '0xa', rows: ['row', 'row2'] });
  });

  it('keeps the rows shown when the answer has no more of them', () => {
    expect(keepLongerRows<string>('0xa', 1, [])(null)).toBeNull();
    expect(keepLongerRows('0xa', 1, ['other'])(null)).toBeNull();
    const shown = { hash: '0xa', rows: ['row', 'row2'] };
    expect(keepLongerRows('0xa', 0, ['row'])(shown)).toBe(shown);
    expect(keepLongerRows<string>('0xa', 0, [])(shown)).toBe(shown);
  });

  it('compares with the page load when the earlier answer belongs to another transaction', () => {
    const other = { hash: '0xb', rows: ['row', 'row2', 'row3'] };
    expect(keepLongerRows('0xa', 0, ['row'])(other)).toEqual({ hash: '0xa', rows: ['row'] });
  });
});
