import { bytecodeSize } from './bytecodeSize';
import { decodeToHex } from './helpers';

// OrderRegistry on RC1 starts with these bytes; its runtime is 2,410 bytes.
const CODE = '0x6101006080b0a0a2526004';

it('passes 0x hex contract code through unchanged', () => {
  expect(decodeToHex(CODE)).toBe('6101006080b0a0a2526004');
  expect(decodeToHex('0xABcd')).toBe('abcd');
  expect(decodeToHex('0x')).toBe('');
});

it('still decodes base64 from older records', () => {
  expect(decodeToHex('AAEC')).toBe('000102');
  expect(decodeToHex('YQ==')).toBe('61');
});

it('counts the bytes of hex and base64 code', () => {
  expect(bytecodeSize('0x' + 'ab'.repeat(2410))).toBe(2410);
  expect(bytecodeSize(CODE)).toBe(11);
  expect(bytecodeSize('0x')).toBe(0);
  expect(bytecodeSize('AAEC')).toBe(3);
  expect(bytecodeSize('AA==')).toBe(1);
});
