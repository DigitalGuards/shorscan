import { renderToStaticMarkup } from 'react-dom/server';
import { usePathname } from 'next/navigation';
import TxNotFound from './tx-not-found';
import { canonicalizeQrlAddress } from '@/app/lib/qrlAddress';

jest.mock('next/navigation', () => ({
  usePathname: jest.fn(),
  useRouter: () => ({ replace: jest.fn(), refresh: jest.fn() }),
}));

const hash = `0x${'a'.repeat(128)}`;

it.each([`/tx/${hash}`, `/pending/tx/${hash}`])('waits for a well-formed hash at %s', (path) => {
  jest.mocked(usePathname).mockReturnValue(path);
  expect(renderToStaticMarkup(<TxNotFound />)).toContain(
    'Waiting for the network to pick this transaction up'
  );
});

it('offers the Q-form address page of the same value while it waits', () => {
  const pasted = `0x${'AB'.repeat(64)}`;
  jest.mocked(usePathname).mockReturnValue(`/tx/${pasted}`);
  const html = renderToStaticMarkup(<TxNotFound />);
  const address = canonicalizeQrlAddress(`Q${'ab'.repeat(64)}`);
  expect(address).not.toBeNull();
  expect(html).toContain('Waiting for the network');
  expect(html).toContain('An address is written with Q.');
  expect(html).toContain(`href="/address/${address}"`);
});

it.each(['/tx/0x1234', `/tx/0x${'a'.repeat(64)}`])(
  'shows the normal not-found content at %s',
  (path) => {
    jest.mocked(usePathname).mockReturnValue(path);
    const html = renderToStaticMarkup(<TxNotFound />);
    expect(html).toContain('Page not found');
    expect(html).not.toContain('Waiting for the network');
    expect(html).not.toContain('An address is written with Q.');
  }
);
