import { describe, expect, it } from '@jest/globals';
import { renderToStaticMarkup } from 'react-dom/server';

import AddressFingerprint from './AddressFingerprint';

const ADDRESS = `Q${'01234567'.repeat(16)}`;

describe('AddressFingerprint', () => {
  it('renders the first, middle, and final eight characters while exposing the full address', () => {
    const html = renderToStaticMarkup(<AddressFingerprint address={ADDRESS} />);

    expect(html).toContain('Q01234567...45670123...01234567');
    // The whole form stands right in front of the short one: AddressCopy relies on that.
    expect(html).toContain(
      `<span class="sr-only">${ADDRESS}</span><span aria-hidden="true" data-short-address="true">`
    );
    expect(html).toContain(`title="${ADDRESS}"`);
    expect(html).toContain('[overflow-wrap:anywhere]');
  });

  it('leaves malformed and legacy-width values visible', () => {
    const legacy = `Q${'a'.repeat(40)}`;
    const html = renderToStaticMarkup(<AddressFingerprint address={legacy} />);

    expect(html).toContain(`>${legacy}</span>`);
    expect(html).not.toContain('aria-hidden="true"');
  });

  it('shows the whole address from the xl breakpoint when fullOnWide is set', () => {
    const html = renderToStaticMarkup(<AddressFingerprint address={ADDRESS} fullOnWide />);

    expect(html).toContain('<span aria-hidden="true" data-short-address="true" class="xl:hidden">Q01234567...45670123...01234567</span>');
    expect(html).toContain(`<span class="hidden xl:inline break-all" data-full-address="true">${ADDRESS}</span>`);
    // One readable copy at each width, so a selection copies the address once.
    expect(html).toContain(`<span class="sr-only xl:hidden">${ADDRESS}</span>`);
    expect(html.split(ADDRESS).length - 1).toBe(3); // title, sr-only below xl, visible from xl
  });
});
