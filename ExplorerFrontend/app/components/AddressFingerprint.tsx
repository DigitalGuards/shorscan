import { compactQrlAddress } from '../lib/qrlAddress';

interface AddressFingerprintProps {
  address: string;
  className?: string;
  /**
   * Opt in on detail page headers. From the xl breakpoint (1280px) the whole
   * address is shown and wraps onto further lines; below it the short form
   * stays.
   */
  fullOnWide?: boolean;
}

/**
 * Compact QIP-55 identity for passive UI. The complete value remains the
 * accessible name and browser tooltip, while malformed values stay visible.
 */
export default function AddressFingerprint({
  address,
  className = '',
  fullOnWide = false,
}: AddressFingerprintProps): JSX.Element {
  const fingerprint = compactQrlAddress(address);
  const classes = `inline-block min-w-0 max-w-full break-words [overflow-wrap:anywhere] ${className}`.trim();

  if (fingerprint === address) {
    return (
      <span className={classes} title={address}>
        {address}
      </span>
    );
  }

  if (fullOnWide) {
    return (
      <span className={classes} title={address}>
        {/* Below xl screen readers read this copy and the short form is visual only. */}
        <span className="sr-only xl:hidden">{address}</span>
        <span aria-hidden="true" data-short-address className="xl:hidden">
          {fingerprint}
        </span>
        {/* From xl the visible address is the only copy, so selecting it copies it once. */}
        <span className="hidden xl:inline break-all" data-full-address>
          {address}
        </span>
      </span>
    );
  }

  return (
    <span className={classes} title={address}>
      <span className="sr-only">{address}</span>
      <span aria-hidden="true" data-short-address>
        {fingerprint}
      </span>
    </span>
  );
}
