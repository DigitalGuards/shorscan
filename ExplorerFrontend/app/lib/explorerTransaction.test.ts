import { sendExplorerTransaction } from './explorerTransaction';

// Block 0 of the QRL v2.0 RC1 Testnet (chain id 32382, 64-byte hashes).
const GENESIS =
  '0x880e3f8219e3973925460db9301c8a7c5a749ba112bf53d2cf147753d9a95aab' +
  '5b9daea6da1e87e9d55ec622db2e98bf71b6728e1b8a65585d7a59b93785b1e7';
// Block 0 of our earlier 64-byte test network (chain id 3151910).
const PREVIOUS_GENESIS =
  '0xf0866f8b77f56b0cc5e179300fd361a97e066df706f131a57dbb062f6f8a05ad' +
  '3ccb7c4b3373565e75a8e5efff0d7d3fe06c6f3484058945d885e18b71089d10';
const HASH = `0x${'12'.repeat(64)}`;
// Block 0 of the earlier network, 32 bytes wide.
const OLD_GENESIS = '0xd15407991193e6c23b733dc6bf9c628deaff8f9b6e252aa0d60030952b3e3ea4';
const TX = { from: `Q${'1'.repeat(128)}`, to: `Q${'2'.repeat(128)}`, data: '0x01020304' };

function providerFixture(chain = '0x7e7e', genesis: unknown = { number: '0x0', hash: GENESIS }) {
  const request = jest.fn(({ method }: { method: string }): Promise<unknown> => {
    if (method === 'qrl_chainId') return Promise.resolve(chain);
    if (method === 'qrl_getBlockByNumber') return Promise.resolve(genesis);
    if (method === 'qrl_sendTransaction') return Promise.resolve(HASH);
    return Promise.reject(new Error('Unexpected wallet request'));
  });
  return { request };
}

describe('explorer contract write network binding', () => {
  it('checks chain and genesis before sending a chain-pinned transaction', async () => {
    const provider = providerFixture();
    await expect(sendExplorerTransaction(provider, TX)).resolves.toBe(HASH);
    expect(provider.request.mock.calls.map(([args]) => args.method)).toEqual([
      'qrl_chainId',
      'qrl_getBlockByNumber',
      'qrl_sendTransaction',
    ]);
    expect(provider.request).toHaveBeenLastCalledWith({
      method: 'qrl_sendTransaction',
      params: [{ ...TX, chainId: '0x7e7e' }],
    });
  });

  it.each(['0x539', '0x301825', '0x301826', '32382', 'invalid'])(
    'rejects mismatched or malformed chain %s before signing',
    async (chain) => {
      const provider = providerFixture(chain);
      await expect(sendExplorerTransaction(provider, TX)).rejects.toThrow(/network mismatch/);
      expect(provider.request).toHaveBeenCalledTimes(2);
    }
  );

  it.each([
    null,
    { number: '0x0', hash: HASH },
    { number: '0x1', hash: GENESIS },
    { number: '0x0', hash: OLD_GENESIS },
    { number: '0x0', hash: PREVIOUS_GENESIS },
  ])(
    'rejects an unqualified genesis',
    async (genesis) => {
      const provider = providerFixture('0x7e7e', genesis);
      await expect(sendExplorerTransaction(provider, TX)).rejects.toThrow(/genesis/);
      expect(provider.request).toHaveBeenCalledTimes(2);
    }
  );

  it('refuses a 32-byte transaction hash from the wallet', async () => {
    const provider = providerFixture();
    provider.request.mockImplementation(({ method }: { method: string }) =>
      Promise.resolve(
        method === 'qrl_chainId'
          ? '0x7e7e'
          : method === 'qrl_getBlockByNumber'
            ? { number: '0x0', hash: GENESIS }
            : `0x${'12'.repeat(32)}`
      )
    );
    await expect(sendExplorerTransaction(provider, TX)).rejects.toThrow(/invalid transaction hash/);
  });

  it('does not reuse an earlier network qualification', async () => {
    const provider = providerFixture();
    await sendExplorerTransaction(provider, TX);
    provider.request.mockImplementation(() => Promise.resolve('0x539'));
    await expect(sendExplorerTransaction(provider, TX)).rejects.toThrow(/network mismatch/);
    expect(
      provider.request.mock.calls.filter(([args]) => args.method === 'qrl_sendTransaction')
    ).toHaveLength(1);
  });

  it('rejects legacy recipients and a conflicting explicit chain before wallet traffic', async () => {
    const provider = providerFixture();
    await expect(
      sendExplorerTransaction(provider, { ...TX, to: `Q${'2'.repeat(40)}` })
    ).rejects.toThrow(/QIP-55/);
    await expect(sendExplorerTransaction(provider, { ...TX, chainId: '0x539' })).rejects.toThrow(
      /chain/
    );
    expect(provider.request).not.toHaveBeenCalled();
  });
});
