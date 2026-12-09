/** How long the page of a transaction in the newest block waits before it reads its token rows again. */
export const FRESH_TRANSACTION_REFRESH_MS = 3_000;

const CALLDATA = /^0x[0-9a-fA-F]+$/;

/**
 * The indexer announces a block as soon as the block itself is stored and writes the block's token transfers
 * just after, so a page rendered in that moment (the pending page opens the transaction page as soon as the
 * block lands) can lack them. A contract call or deployment in the newest block reads them again. Plain
 * transfers carry no calldata and nothing that arrives later.
 */
export function refreshesOnceWhenFresh(confirmations: number | null, input: string | undefined): boolean {
  if (confirmations === null || confirmations > 1) return false;
  return input !== undefined && input.length > 2 && CALLDATA.test(input);
}

export interface LateRows<T> {
  hash: string;
  rows: T[];
}

/**
 * State update for one read of the token rows: the answer replaces what the page shows only when it has more
 * rows. A shorter answer is a failed or partial read and changes nothing.
 */
export function keepLongerRows<T>(
  hash: string,
  loadedRows: number,
  rows: T[]
): (previous: LateRows<T> | null) => LateRows<T> | null {
  return (previous) => {
    const shown = previous?.hash === hash ? previous.rows.length : loadedRows;
    return rows.length > shown ? { hash, rows } : previous;
  };
}
