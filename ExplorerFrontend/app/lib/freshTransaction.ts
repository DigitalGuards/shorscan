/** How long the page of a transaction in the newest block waits before its one refresh. */
export const FRESH_TRANSACTION_REFRESH_MS = 3_000;

const CALLDATA = /^0x[0-9a-fA-F]+$/;

/**
 * The indexer announces a block as soon as the block itself is stored and writes the block's token transfers
 * just after, so a page rendered in that moment (the pending page opens the transaction page as soon as the
 * block lands) can lack them. A contract call or deployment in the newest block gets one refresh. Plain
 * transfers carry no calldata and nothing that arrives later.
 */
export function refreshesOnceWhenFresh(confirmations: number | null, input: string | undefined): boolean {
  if (confirmations === null || confirmations > 1) return false;
  return input !== undefined && input.length > 2 && CALLDATA.test(input);
}
