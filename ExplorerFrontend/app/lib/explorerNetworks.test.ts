type NavigationConfig = typeof import('./navigation');

const originalNetwork = process.env.NEXT_PUBLIC_EXPLORER_NETWORK;

afterEach(() => {
  if (originalNetwork === undefined) delete process.env.NEXT_PUBLIC_EXPLORER_NETWORK;
  else process.env.NEXT_PUBLIC_EXPLORER_NETWORK = originalNetwork;
});

function loadNetwork(value: string | undefined): NavigationConfig {
  if (value === undefined) delete process.env.NEXT_PUBLIC_EXPLORER_NETWORK;
  else process.env.NEXT_PUBLIC_EXPLORER_NETWORK = value;
  let config: NavigationConfig | undefined;
  jest.isolateModules(() => {
    config = jest.requireActual<NavigationConfig>('./navigation');
  });
  if (!config) throw new Error('Network configuration did not load');
  return config;
}

it.each([
  [undefined, 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
  ['', 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
  ['testnet-v2', 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
  ['testnet-v3', 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
  ['testnet-rc1', 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
  ['mainnet', 'mainnet', 'QRL Mainnet'],
  ['unknown-network', 'testnet-rc1', 'QRL v2.0 RC1 Testnet'],
])('resolves build network %s to %s and its matching display label', (value, id, name) => {
  const config = loadNetwork(value);
  expect(config.CURRENT_EXPLORER_NETWORK).toBe(id);
  expect(config.CURRENT_EXPLORER_NETWORK_NAME).toBe(name);
  expect(config.EXPLORER_NETWORKS).toEqual([
    {
      id: 'testnet-rc1',
      name: 'QRL v2.0 RC1 Testnet',
      href: 'https://shorscan.com',
      status: id === 'testnet-rc1' ? 'active' : 'live',
    },
    {
      id: 'mainnet',
      name: 'QRL Mainnet',
      href: null,
      status: id === 'mainnet' ? 'active' : 'planned',
    },
  ]);
  expect(config.EXPLORER_NETWORKS.filter((network) => network.status === 'active')).toHaveLength(1);
});
