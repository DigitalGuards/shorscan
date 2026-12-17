# Dependency security

Reviewed against npm registry releases and audit data on 2026-10-09.

| Package                                 | Locked version | Update                                                                    |
| --------------------------------------- | -------------- | ------------------------------------------------------------------------- |
| `next`, `eslint-config-next`, `@next/*` | 16.4.6         | Security fixes; Next and its ESLint config are pinned together.           |
| `sharp`                                 | 0.35.5         | Native packages and `@img/sharp-libvips-*` 1.3.4 include the librsvg fix. |
| `axios`                                 | 1.20.0         | Request handling security fixes.                                          |
| `postcss`                               | 8.5.29         | Parent release requires patched `source-map-js` 1.2.2.                    |
| `source-map-js`                         | 1.2.2          | Shared patched version for PostCSS and Tailwind.                          |
| `brace-expansion`                       | 1.1.21         | Compatible lockfile update through the existing minimatch range.          |

Application source has no `next/og`, `@vercel/og`, or `ImageResponse` imports.
`next/image` is used for NFT images through the remote patterns in `next.config.js`.
The image optimizer remains enabled with the existing allowlist.

`eslint-config-next` is used by `eslint.config.mjs` and belongs in
`devDependencies`. Moving it there places its linting dependency tree in the
development scope. The build still requires development dependencies for linting
and type checking. No new dependency overrides were needed.

Next 16.3.8 regenerates `next-env.d.ts` to import its generated root-parameter
types. This is the only declaration change required by the upgrade.

`npm audit --omit=dev` reports zero vulnerabilities. The full `npm audit` reports
27 affected development packages (8 high, 19 moderate), propagated from these
two unresolved advisories:

- `braces` 3.0.3: [GHSA-vfj7-8cjw-p6xm](https://github.com/advisories/GHSA-vfj7-8cjw-p6xm),
  stack exhaustion from deeply nested patterns. npm has no patched release.
  Paths include the Next ESLint plugin through `fast-glob` and `micromatch`, and
  Jest types through `expect`, `jest-message-util`, and `micromatch`.
- `sprintf-js` 1.0.3: [GHSA-hp3w-g68c-fv3c](https://github.com/advisories/GHSA-hp3w-g68c-fv3c),
  denial of service from unbounded precision specifiers. npm has no patched
  release; the latest 1.1.3 is also affected. It is used by the Jest coverage
  tooling through `@istanbuljs/load-nyc-config`, `js-yaml`, and `argparse`.

Both packages are marked development-only in the lockfile. Their upstream fixes
remain pending. npm's suggested major downgrades of Next lint tooling and Jest
fall outside this security update's supported versions.

## @theqrl/web3 2.0.0 (2026-11-03)

`@theqrl/web3` and `@theqrl/web3-qrl-abi` moved to 2.0.0 together, and the
tree now holds one copy of every `@theqrl/web3*` package (1.0.3 nested
thirteen validator copies). Four overrides went away with the upgrade:

- `@theqrl/mldsa87`, `@theqrl/qrl-cryptography` and `@theqrl/wallet.js`:
  2.0.0 pins mldsa87 2.2.0, qrl-cryptography 0.3.3 and wallet.js 6.3.0
  itself. Web3 still pins them exactly, so a crypto patch published before
  the next web3 release needs a temporary override again.
- `@theqrl/web3-validator` > `zod`: the validator now pins zod 4.6.7 itself.
  The other zod dependents, `eslint-plugin-react-hooks` and
  `zod-validation-error`, accept that version, so `npm ls zod` shows one copy.
  An override equal to the validator's pin would hold zod back once a later
  validator release raises it.

`@theqrl/web3-providers-ws` 2.0.0 pinned ws 8.22.0 while `engine.io-client`
(through `@qrlwallet/connect`) took `~8.21.0`, so the tree carried both until
the ws override of 2026-12-17 (see "ws 8.23.3" below). The explorer uses the
HTTP provider only.

`npm audit --omit=dev` still reports zero vulnerabilities. The full report
lists the same 34 development packages (3 low, 31 moderate) as before the
upgrade.

## Next.js 16.4.6 (2026-11-18)

`next` and `eslint-config-next` move from 16.4.3 to 16.4.6, pinned exactly.
The lockfile changes only the twelve Next packages. `next` 16.4.6 has the same
dependencies as 16.4.3: `sharp` stays at 0.35.5 and the `postcss` override
still holds the tree on 8.5.29.

16.4.6 closes GHSA-mfr8-8qww-v76h (moderate, 16.3.0 to 16.4.4): information
disclosure across root params when a `'use cache'` function is called through
`unstable_cache`. Application source uses neither, so the explorer was not
affected and the update went out with a regular release.

`npm audit --omit=dev` reports zero vulnerabilities.

## ws 8.23.3 (2026-12-17)

A top-level `"ws": "^8.23.3"` override replaces the exact ws pin of
`@theqrl/web3-providers-ws` (8.23.0 in 3.0.3, 8.23.1 in 3.1.0). The tree now
holds one copy, 8.23.3, shared with `engine.io-client` 6.6.9 (`^8.23.0`), and
`npm ls ws` shows a single version. The lockfile change only removes the
nested copy.

8.23.0 fixed GHSA-37g9-w4hg-h9qr. 8.23.2 fixes GHSA-rx28-c24h-x234 (memory
exhaustion through retained fragment buffers) and GHSA-w7p6-25gg-jppr (a crash
through an uncaught TypeError while parsing frames). Both are high and were
published on the ws repository on 2026-12-09. GitHub's advisory database does
not list them yet, so `npm audit` cannot report them. Remove the override once
`@theqrl/web3-providers-ws` pins 8.23.2 or later.

With the shipped configuration no server-side code path opens a WebSocket.
`@qrlwallet/connect` (and with it `engine.io-client`) runs in the browser only:
`getQrlConnect()` refuses to run without `window`, and the browser build of
`engine.io-client` uses the browser's own `WebSocket`. On the server,
`@theqrl/web3` serves the faucet route alone through `new Web3(rpcUrl)`, where
`rpcUrl` is `FAUCET_RPC_URL` or an `https` default. An `http(s)` URL selects
the HTTP provider. Importing `@theqrl/web3` already loads the `ws` module. A
WebSocket provider and a connection come only from a `ws://` or `wss://` value.
