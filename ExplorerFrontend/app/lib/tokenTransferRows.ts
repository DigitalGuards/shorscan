import type { TokenTransferInfo } from '@/app/types';
import { isArray, isRecord } from './guards';

function stringField(record: Record<string, unknown>, key: string): string {
  const val = record[key];
  return typeof val === 'string' ? val : '';
}

/**
 * The token rows of the API's transaction answer (`tokenTransfers` of /tx/<hash>). Undefined when the field is
 * missing or not a list; entries that are not objects are skipped.
 */
export function parseTokenTransfers(value: unknown): TokenTransferInfo[] | undefined {
  if (!isArray(value)) return undefined;
  const rows: TokenTransferInfo[] = [];
  for (const item of value) {
    if (!isRecord(item)) continue;
    rows.push({
      contractAddress: stringField(item, 'contractAddress'),
      from: stringField(item, 'from'),
      to: stringField(item, 'to'),
      amount: stringField(item, 'amount'),
      tokenName: stringField(item, 'tokenName'),
      tokenSymbol: stringField(item, 'tokenSymbol'),
      tokenDecimals: typeof item.tokenDecimals === 'number' ? item.tokenDecimals : 0,
      tokenStandard: typeof item.tokenStandard === 'string' ? item.tokenStandard : undefined,
      tokenID: typeof item.tokenID === 'string' ? item.tokenID : undefined,
      logIndex: typeof item.logIndex === 'string' ? item.logIndex : undefined,
    });
  }
  return rows;
}
