// lib/seo/metaData.ts
import { BRAND, SITE_NAME, SITE_ORIGIN } from '../site';
import { Metadata } from 'next';

// The picture under a shared link, one for all sites: Discord takes twitter:image
// before og:image. Chats show it in its own shape, so it is flat; X cuts it to about
// 1.91:1 and still shows the words whole. metadataBase resolves the relative URL to
// the site origin.
const LINK_BANNER = {
  ...BRAND.linkBanner,
  alt: `${SITE_NAME}, the QRL 2.0 blockchain explorer`,
};

export const sharedMetadata: Partial<Metadata> = {
  metadataBase: new URL(SITE_ORIGIN),
  applicationName: SITE_NAME,
  keywords: `QRL, QRL 2.0, Quantum Resistant Ledger, ${BRAND.chainKeyword ? `${BRAND.chainKeyword}, ` : ''}blockchain explorer, post-quantum cryptography, Proof of Stake, Web3, EVM, quantum resistant, cryptocurrency, smart contracts, validators, transactions, blocks`,
  manifest: '/manifest.json',
  icons: {
    icon: [
      { url: BRAND.favicon },
      { url: BRAND.favicon16, sizes: '16x16', type: 'image/png' },
      { url: BRAND.favicon32, sizes: '32x32', type: 'image/png' },
      { url: BRAND.favicon48, sizes: '48x48', type: 'image/png' },
    ],
    apple: [{ url: BRAND.appleTouchIcon }],
    other: [{ rel: 'mask-icon', url: BRAND.maskIcon }],
  },
  openGraph: {
    type: 'website',
    locale: 'en_US',
    siteName: SITE_NAME,
    images: [LINK_BANNER],
  },
  twitter: {
    card: 'summary_large_image',
    creator: '@QRLedger',
    site: '@QRLedger',
    images: [BRAND.linkBanner.url],
  },
  authors: [{ name: 'DigitalGuards', url: 'https://digitalguards.nl' }],
  robots: {
    index: true,
    follow: true,
    googleBot: {
      index: true,
      follow: true,
    },
  },
};
