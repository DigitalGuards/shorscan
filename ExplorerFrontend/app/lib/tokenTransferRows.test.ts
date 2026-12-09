import { parseTokenTransfers } from './tokenTransferRows';

describe('parseTokenTransfers', () => {
  it('reads the rows of the API answer', () => {
    expect(
      parseTokenTransfers([
        {
          contractAddress: 'Q1',
          from: 'Qa',
          to: 'Qb',
          amount: '1250000000000000000',
          tokenName: 'Demo token',
          tokenSymbol: 'DEMO',
          tokenDecimals: 18,
          tokenStandard: 'ERC-20',
          logIndex: '0x1',
        },
      ])
    ).toEqual([
      {
        contractAddress: 'Q1',
        from: 'Qa',
        to: 'Qb',
        amount: '1250000000000000000',
        tokenName: 'Demo token',
        tokenSymbol: 'DEMO',
        tokenDecimals: 18,
        tokenStandard: 'ERC-20',
        tokenID: undefined,
        logIndex: '0x1',
      },
    ]);
  });

  it('fills missing fields and skips entries that are not objects', () => {
    expect(parseTokenTransfers([null, 'row', { amount: 5, tokenDecimals: '18' }])).toEqual([
      {
        contractAddress: '',
        from: '',
        to: '',
        amount: '',
        tokenName: '',
        tokenSymbol: '',
        tokenDecimals: 0,
        tokenStandard: undefined,
        tokenID: undefined,
        logIndex: undefined,
      },
    ]);
  });

  it('answers undefined when the field is missing or not a list', () => {
    expect(parseTokenTransfers(undefined)).toBeUndefined();
    expect(parseTokenTransfers(null)).toBeUndefined();
    expect(parseTokenTransfers({ rows: [] })).toBeUndefined();
    expect(parseTokenTransfers([])).toEqual([]);
  });
});
