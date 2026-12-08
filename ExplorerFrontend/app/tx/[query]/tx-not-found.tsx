'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { isTxHash } from '@/app/lib/helpers';
import { canonicalizeQrlAddress } from '@/app/lib/qrlAddress';
import GenericNotFound from '../../not-found';
import AwaitingTransaction from './awaiting-transaction';

/**
 * A 64-byte hash has the shape of an address written with 0x. The search
 * reads such a value as a hash only, so the not-found view offers the
 * address page of the same value in its Q form.
 */
function AddressHint({ hash }: { hash: string }): JSX.Element | null {
  const address = canonicalizeQrlAddress('Q' + hash.slice(2).toLowerCase());
  if (!address) return null;
  return (
    <div className="container mx-auto px-4">
      <div className="bg-background/40 border border-border rounded-xl p-6 shadow-lg mt-4">
        <p className="text-text-secondary">
          An address is written with Q. If you pasted an address, open its page:
        </p>
        <Link
          href={`/address/${address}`}
          className="mt-2 block font-mono text-sm break-all text-accent hover:text-accent-hover transition-colors"
        >
          {address}
        </Link>
      </div>
    </div>
  );
}

/**
 * Not-found content for /tx/<hash> and /pending/tx/<hash>. The response is
 * HTTP 404. A well-formed hash gets a view that checks again by itself, since
 * a fresh transaction can be unknown to the explorer for a few seconds, and
 * the way to the address page of the same value.
 */
export default function TxNotFound(): JSX.Element {
  const hash = usePathname().split('/').filter(Boolean).at(-1) ?? '';
  if (!isTxHash(hash)) return <GenericNotFound />;
  return (
    <>
      <AwaitingTransaction hash={hash} />
      <AddressHint hash={hash} />
    </>
  );
}
