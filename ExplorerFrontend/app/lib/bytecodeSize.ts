import { decodeToHex } from './helpers';

/**
 * Size in bytes of contract code as the API sends it: 0x hex, or base64 in
 * older records. Measured on the same decoding the bytecode viewer shows.
 */
export function bytecodeSize(code: string): number {
  return decodeToHex(code).length / 2;
}
