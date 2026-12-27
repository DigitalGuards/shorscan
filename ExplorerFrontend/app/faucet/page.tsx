import { pageTitle, canonicalUrl } from '../lib/site';
import FaucetClient from './faucet-client';
import type { Metadata } from 'next';
import { sharedMetadata } from '../lib/seo/metaData';

export const metadata: Metadata = {
  ...sharedMetadata,
  title: pageTitle('QRL v2.0 RC1 Testnet Faucet'),
  description:
    'Claim free QRL v2.0 RC1 Testnet funds to experiment with the Quantum Resistant Ledger network: send transactions, deploy contracts, and explore the post-quantum chain.',
  alternates: {
    ...sharedMetadata.alternates,
    canonical: canonicalUrl('/faucet'),
  },
  openGraph: {
    ...sharedMetadata.openGraph,
    title: pageTitle('QRL v2.0 RC1 Testnet Faucet'),
    description:
      'Claim free QRL v2.0 RC1 Testnet funds to experiment with the Quantum Resistant Ledger network.',
    url: canonicalUrl('/faucet'),
  },
  twitter: {
    ...sharedMetadata.twitter,
    title: pageTitle('QRL v2.0 RC1 Testnet Faucet'),
    description:
      'Claim free QRL v2.0 RC1 Testnet funds to experiment with the Quantum Resistant Ledger network.',
  },
};

export default function FaucetPage(): JSX.Element {
  return (
    <section aria-labelledby="faucet-heading">
      <h1 id="faucet-heading" className="sr-only">QRL v2.0 RC1 Testnet Faucet</h1>
      <FaucetClient />
    </section>
  );
}
