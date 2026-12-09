import { blockIncludes, liveBlockFrom, parseLiveBlock } from './liveBlock';

const hash = `0x${'ab'.repeat(64)}`;
const tx = `0x${'Cd'.repeat(64)}`;
const valid = {
  number: 1642,
  hash,
  timestamp: 1796820960,
  txCount: 1,
  txHashes: [tx],
  txHashesTruncated: false,
};

it('reads the payload the API sends', () => {
  // The exact shape of a live event read from shorscan.com on 9 Dec 2026.
  expect(parseLiveBlock(JSON.stringify(valid))).toEqual(valid);
  expect(liveBlockFrom({ ...valid, txCount: 0, txHashes: null })).toEqual({
    ...valid,
    txCount: 0,
    txHashes: [],
  });
});

it.each([
  ['not JSON', '{'],
  ['not an object', '[]'],
  ['a negative number', JSON.stringify({ ...valid, number: -1 })],
  ['a fractional number', JSON.stringify({ ...valid, number: 1.5 })],
  ['a number as text', JSON.stringify({ ...valid, number: '1642' })],
  ['a hash without 0x', JSON.stringify({ ...valid, hash: 'ab'.repeat(64) })],
  ['a hash list with a number', JSON.stringify({ ...valid, txHashes: [tx, 7] })],
  ['a missing truncation flag', JSON.stringify({ ...valid, txHashesTruncated: undefined })],
])('drops %s', (_name, data) => {
  expect(parseLiveBlock(data)).toBeNull();
});

it('drops data that is not text', () => {
  expect(parseLiveBlock(valid)).toBeNull();
});

it('finds a transaction whatever the letter case', () => {
  expect(blockIncludes(valid, tx.toLowerCase())).toBe(true);
  expect(blockIncludes(valid, tx.toUpperCase().replace('0X', '0x'))).toBe(true);
  expect(blockIncludes(valid, hash)).toBe(false);
});
