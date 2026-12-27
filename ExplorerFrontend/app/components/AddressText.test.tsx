import { describe, expect, it } from '@jest/globals';
import { renderToStaticMarkup } from 'react-dom/server';

import AddressText from './AddressText';
import PreferencesProvider from './PreferencesProvider';

const ADDRESS = `Q${'01234567'.repeat(16)}`;

describe('AddressText', () => {
  it('puts the whole address right in front of its short form', () => {
    const html = renderToStaticMarkup(
      <PreferencesProvider>
        <AddressText address={ADDRESS} />
      </PreferencesProvider>
    );

    // AddressCopy relies on this order.
    expect(html).toContain(
      `<span class="sr-only">${ADDRESS}</span><span aria-hidden="true" data-short-address="true">Q0123456...234567</span>`
    );
    expect(html.split(ADDRESS).length - 1).toBe(2); // title and the hidden copy
  });
});
