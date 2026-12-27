'use client';

import type { ClipboardEvent } from 'react';

/**
 * The short form of an address on screen, and the whole one for screen
 * readers. The hidden copy cannot be selected, so a selection holds what is
 * visible. Whoever selects exactly the short form copies the whole address,
 * because the short one is of no use anywhere else.
 */
export default function ShortAddress({
  address,
  short,
  className = '',
}: {
  address: string;
  short: string;
  className?: string;
}): JSX.Element {
  const copyWhole = (event: ClipboardEvent<HTMLSpanElement>): void => {
    if (window.getSelection()?.toString().trim() !== short) return;
    event.clipboardData.setData('text/plain', address);
    event.preventDefault();
  };
  return (
    <>
      <span className={`sr-only select-none ${className}`.trim()}>{address}</span>
      <span aria-hidden="true" className={className || undefined} onCopy={copyWhole}>
        {short}
      </span>
    </>
  );
}
