import axios from 'axios';
import type { ContractMeta, PendingTransaction } from '@/app/types';
import config from '../../config';
import { isArray, isRecord } from './guards';

export type PendingStatus = 'pending' | 'mined' | 'dropped' | 'unavailable';

export interface PendingStatusResult {
  status: PendingStatus;
  transaction?: PendingTransaction;
  targetContract?: ContractMeta;
}

function isOptionalString(value: unknown): value is string | undefined {
  return value === undefined || typeof value === 'string';
}

function isOptionalNumber(value: unknown): value is number | undefined {
  return value === undefined || typeof value === 'number';
}

function isContractMeta(value: unknown): value is ContractMeta {
  return (
    isRecord(value) &&
    isOptionalString(value.name) &&
    isOptionalString(value.symbol) &&
    isOptionalString(value.tokenStandard) &&
    (value.verified === undefined || typeof value.verified === 'boolean') &&
    isOptionalString(value.contractName) &&
    isOptionalString(value.abi) &&
    isOptionalString(value.provenanceStatus)
  );
}

/**
 * The backend sends accessList and blockNumber as JSON null for a waiting
 * transaction (nil slice, nil interface), so both may be null on the wire.
 */
type PendingTransactionWire = Omit<PendingTransaction, 'accessList' | 'blockNumber'> & {
  accessList?: unknown[] | null;
  blockNumber?: string | null;
};

function isPendingTransactionRecord(value: unknown): value is PendingTransactionWire {
  return (
    isRecord(value) &&
    typeof value.hash === 'string' &&
    (value.status === 'pending' || value.status === 'mined' || value.status === 'dropped') &&
    (value.accessList === undefined || value.accessList === null || isArray(value.accessList)) &&
    (value.blockHash === undefined || value.blockHash === null) &&
    (value.blockNumber === undefined ||
      value.blockNumber === null ||
      typeof value.blockNumber === 'string') &&
    isOptionalString(value.chainId) &&
    isOptionalString(value.from) &&
    isOptionalString(value.gas) &&
    isOptionalString(value.gasPrice) &&
    isOptionalString(value.input) &&
    isOptionalString(value.maxFeePerGas) &&
    isOptionalString(value.maxPriorityFeePerGas) &&
    isOptionalString(value.nonce) &&
    isOptionalString(value.publicKey) &&
    (value.to === undefined || value.to === null || typeof value.to === 'string') &&
    (value.transactionIndex === undefined || value.transactionIndex === null) &&
    isOptionalString(value.type) &&
    isOptionalString(value.value) &&
    isOptionalNumber(value.lastSeen) &&
    isOptionalNumber(value.createdAt)
  );
}

/** Only explicit endpoint absence establishes dropped; upstream failures retry. */
export async function fetchPendingTransactionStatus(hash: string): Promise<PendingStatusResult> {
  try {
    const response = await axios.get<unknown>(`${config.handlerUrl}/pending-transaction/${hash}`);
    const payload = isRecord(response.data) ? response.data : null;
    const rawTx = payload && isRecord(payload.transaction) ? payload.transaction : null;
    if (rawTx?.status === 'mined') return { status: 'mined' };
    if (isPendingTransactionRecord(rawTx) && rawTx.status === 'pending') {
      const targetContract = isContractMeta(payload?.targetContract)
        ? payload.targetContract
        : undefined;
      const transaction: PendingTransaction = {
        ...rawTx,
        accessList: rawTx.accessList ?? [],
        blockNumber: rawTx.blockNumber ?? undefined,
      };
      return { status: 'pending', transaction, targetContract };
    }
    return { status: 'unavailable' };
  } catch (error) {
    if (!axios.isAxiosError<unknown>(error) || error.response?.status !== 404) {
      return { status: 'unavailable' };
    }
    if (isRecord(error.response.data) && error.response.data.status === 'mined') {
      return { status: 'mined' };
    }
  }

  try {
    const response = await axios.get<unknown>(`${config.handlerUrl}/tx/${hash}`);
    const payload = isRecord(response.data) ? response.data : null;
    const tx = payload && isRecord(payload.response) ? payload.response : null;
    return typeof tx?.TxHash === 'string' && tx.TxHash.toLowerCase() === hash.toLowerCase()
      ? { status: 'mined' }
      : { status: 'unavailable' };
  } catch (error) {
    return axios.isAxiosError(error) && error.response?.status === 404
      ? { status: 'dropped' }
      : { status: 'unavailable' };
  }
}

/**
 * How often the pending page asks for its transaction's status. The syncer
 * notices a new block within 2 s, so a 2 s poll turns the page confirmed
 * within about 4 s of the block. With the live block stream connected the page
 * checks on every block instead, and a 15 s poll remains as the fallback.
 * Stops once the transaction is mined or dropped, and slows to 5 s while the
 * status lookup is failing.
 */
export function pendingStatusPollInterval(status?: PendingStatus, live = false): number | false {
  if (status === 'mined' || status === 'dropped') return false;
  // 'unavailable' covers 429, 5xx and network errors: keep the old pace
  // there, so open tabs do not add load while the handler struggles.
  if (status === 'unavailable') return 5000;
  return live ? 15000 : 2000;
}
