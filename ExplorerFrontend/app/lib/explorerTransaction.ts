import { TX_HASH_RE } from "./helpers";
import { CURRENT_EXPLORER_CHAIN_ID_HEX } from "./navigation";
import { canonicalizeQrlAddress } from "./qrlAddress";

// The QRL v2.0 RC1 Testnet (64-byte hashes): chain id 32382 and its block 0.
// Contract writes are offered on this network only. The hash is the one
// `gqrl init` derives from the Foundation's RC1 genesis.json, and the one
// qrl_getBlockByNumber('0x0') returned on a synced RC1 node and on the public
// RC1 RPC (both checked 12 Dec 2026).
const WRITE_CHAIN_ID_HEX = "0x7e7e";
const TESTNET_GENESIS_HASH =
  "0x880e3f8219e3973925460db9301c8a7c5a749ba112bf53d2cf147753d9a95aab" +
  "5b9daea6da1e87e9d55ec622db2e98bf71b6728e1b8a65585d7a59b93785b1e7";

interface TransactionProvider {
  request(args: { method: string; params?: unknown[] }): Promise<unknown>;
}

/** Bind each write to this explorer's qualified network immediately before
 * requesting wallet approval. The wallet also enforces the explicit chainId. */
export async function sendExplorerTransaction(
  provider: TransactionProvider,
  tx: Record<string, string | undefined>,
): Promise<string> {
  const expectedChainId = CURRENT_EXPLORER_CHAIN_ID_HEX;
  if (expectedChainId !== WRITE_CHAIN_ID_HEX) {
    throw new Error(
      "Contract writes are unavailable for this explorer network",
    );
  }
  const from =
    typeof tx.from === "string" ? canonicalizeQrlAddress(tx.from) : null;
  const to = typeof tx.to === "string" ? canonicalizeQrlAddress(tx.to) : null;
  if (!from || !to)
    throw new Error("Contract writes require current QIP-55 addresses");
  if (tx.chainId !== undefined && tx.chainId !== expectedChainId) {
    throw new Error("Transaction chain does not match this explorer");
  }
  const [chainId, genesis] = await Promise.all([
    provider.request({ method: "qrl_chainId", params: [] }),
    provider.request({
      method: "qrl_getBlockByNumber",
      params: ["0x0", false],
    }),
  ]);
  if (
    typeof chainId !== "string" ||
    !/^0x[0-9a-fA-F]+$/.test(chainId) ||
    BigInt(chainId) !== BigInt(expectedChainId)
  ) {
    throw new Error("Wallet network mismatch: select QRL v2.0 RC1 Testnet");
  }
  if (
    typeof genesis !== "object" ||
    genesis === null ||
    !("number" in genesis) ||
    genesis.number !== "0x0" ||
    !("hash" in genesis) ||
    typeof genesis.hash !== "string" ||
    genesis.hash.toLowerCase() !== TESTNET_GENESIS_HASH
  ) {
    throw new Error("Wallet genesis does not match this explorer network");
  }
  const result = await provider.request({
    method: "qrl_sendTransaction",
    params: [{ ...tx, from, to, chainId: expectedChainId }],
  });
  if (typeof result !== "string" || !TX_HASH_RE.test(result)) {
    throw new Error("Wallet returned an invalid transaction hash");
  }
  return result;
}
