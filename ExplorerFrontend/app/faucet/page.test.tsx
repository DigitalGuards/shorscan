import { renderToStaticMarkup } from 'react-dom/server';
import FaucetPage, { metadata } from './page';

jest.mock('./faucet-client', () => () => null);

it('labels page and social metadata with the active v3 testnet', () => {
  expect(metadata.title).toBe('QRL v2.0 RC1 Testnet Faucet | ShorScan');
  expect(metadata.openGraph?.title).toBe(metadata.title);
  expect(metadata.twitter?.title).toBe(metadata.title);
  expect(renderToStaticMarkup(<FaucetPage />)).toContain('QRL v2.0 RC1 Testnet Faucet');
  expect(JSON.stringify(metadata)).not.toContain('QRL 2.0 testnet');
});
