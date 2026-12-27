import { describe, expect, it, beforeEach, afterEach } from "@jest/globals";
import { renderToStaticMarkup } from "react-dom/server";

import TokenContractView, { tabsContractData } from "./token-contract-view";
import ReadContract from "../../components/ReadContract";
import WriteContract from "../../components/WriteContract";
import { classifyStoredVerification } from "../../lib/storedVerification";
import { makeContractDataV2 } from "../../lib/storedVerificationV2.fixture";
import type { ContractData } from "../../types/address";

const BROWSER_BASE = "http://browser.example/api";
const SERVER_BASE = "http://backend.internal";

jest.mock("../../../config", () => ({
  __esModule: true,
  default: { handlerUrl: "http://browser.example/api" },
}));
// No DOM environment is installed, so the page is rendered on the server
// renderer. Effects do not run there, so they run inline during the render.
// Effects of unrelated children that need browser globals are skipped.
jest.mock("react", () => {
  const actual = jest.requireActual<typeof import("react")>("react");
  return {
    ...actual,
    useEffect: (effect: () => void) => {
      try {
        effect();
      } catch {
        // browser-only effect of a child component
      }
    },
  };
});
jest.mock("../../components/PreferencesProvider", () => ({
  usePreferences: () => ({ preferences: {}, updatePreferences: jest.fn() }),
}));
jest.mock("../../lib/use-url-param", () => ({
  setUrlParams: jest.fn(),
  useUrlParam: (_key: string, fallback: string) => [fallback, jest.fn()],
  useUrlIntParam: (_key: string, fallback: number) => [fallback, jest.fn()],
}));
jest.mock("../../components/ConnectButton", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../../components/ContractTabs", () => ({
  __esModule: true,
  default: (props: { contractData: ContractData }) => {
    captured.push(props.contractData);
    return null;
  },
}));

const captured: ContractData[] = [];
const CHECKSUM_SPELLING = `Q${"aB".repeat(64)}`;

function viewProps(record: ContractData) {
  return {
    address: CHECKSUM_SPELLING,
    contractData: record,
    // The prop is gone from the component. Passing it anyway proves a stale
    // server base cannot reach the browser requests.
    ...({ handlerUrl: SERVER_BASE } as object),
  };
}

describe("TokenContractView", () => {
  let fetcher: jest.SpyInstance;

  beforeEach(() => {
    captured.length = 0;
    fetcher = jest
      .spyOn(globalThis, "fetch")
      .mockImplementation(() =>
        Promise.resolve(new Response("{}", { status: 200 })),
      );
  });

  afterEach(() => {
    jest.restoreAllMocks();
  });

  it("hands the stored record to the tabs unchanged, so it stays digest-backed", () => {
    const record = makeContractDataV2({ isToken: true });
    expect(classifyStoredVerification(record)).toBe("digest-backed");

    renderToStaticMarkup(<TokenContractView {...viewProps(record)} />);

    const handed = captured[captured.length - 1];
    expect(handed.address).toBe(record.address);
    expect(classifyStoredVerification(handed)).toBe("digest-backed");

    const read = renderToStaticMarkup(<ReadContract contractData={handed} />);
    const write = renderToStaticMarkup(<WriteContract contractData={handed} />);
    expect(read).not.toContain("Read interactions blocked");
    expect(write).not.toContain("Write interactions blocked");
  });

  it("still refuses a record whose address really differs from the digested one", () => {
    const record = makeContractDataV2({ isToken: true });
    const tampered = { ...record, address: `Q${"e".repeat(128)}` };

    renderToStaticMarkup(<TokenContractView {...viewProps(tampered)} />);

    const handed = captured[captured.length - 1];
    expect(classifyStoredVerification(handed)).toBe("invalid-recorded");
    expect(
      renderToStaticMarkup(<ReadContract contractData={handed} />),
    ).toContain("Read interactions blocked");
  });

  it("requests token data from the browser-side base only", () => {
    renderToStaticMarkup(
      <TokenContractView
        {...viewProps(makeContractDataV2({ isToken: true }))}
      />,
    );

    const urls = (fetcher.mock.calls as unknown[][]).map((call) =>
      String(call[0]),
    );
    expect(urls.length).toBeGreaterThan(0);
    for (const url of urls) {
      expect(url.startsWith(`${BROWSER_BASE}/`)).toBe(true);
      expect(url).not.toContain(SERVER_BASE);
    }
  });

  it.each([
    ["ERC-721", "Total Items"],
    ["ERC-1155", "Total Supply"],
  ])("shows a dash for an %s collection without a supply", (tokenStandard, label) => {
    const tile = (totalSupply: string) => {
      const record = makeContractDataV2({ isToken: true, symbol: "ORG" });
      const html = renderToStaticMarkup(
        <TokenContractView
          {...viewProps({ ...record, tokenStandard, totalSupply })}
        />,
      );
      return new RegExp(`${label}</div><div[^>]*>([^<]*)</div>`).exec(html)?.[1];
    };

    expect(tile("")).toBe("-");
    expect(tile("0")).toBe("-");
    expect(tile("12")).toBe("12 ORG");
  });

  it("falls back to the page address for a record with an empty address and keeps it refused", () => {
    const record = makeContractDataV2({ isToken: true, address: "" });

    const handed = tabsContractData(
      CHECKSUM_SPELLING,
      record,
      record.creatorAddress,
    );

    expect(handed.address).toBe(CHECKSUM_SPELLING);
    expect(classifyStoredVerification(handed)).toBe("invalid-recorded");
  });
});
