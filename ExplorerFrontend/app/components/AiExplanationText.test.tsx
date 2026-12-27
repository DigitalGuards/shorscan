import { describe, expect, it } from '@jest/globals';
import { renderToStaticMarkup } from 'react-dom/server';

import AiExplanationText from './AiExplanationText';

const render = (text: string): string =>
  renderToStaticMarkup(<AiExplanationText text={text} />)
    .replace(/ class="[^"]*"/g, '')
    .replace(/<\/?span>/g, '');

describe('AiExplanationText', () => {
  it('turns the marks the explainer asks for into bold text, points and code', () => {
    const text = [
      '**Purpose**  ',
      'A token contract that can be paused.',
      '',
      '**What it does**',
      '- Tracks balances with `balanceOf`.',
      '- Lets the **owner** call `pause()` and `unpause()`.',
    ].join('\n');

    expect(render(text)).toBe(
      '<div>' +
        '<p><strong>Purpose</strong>A token contract that can be paused.</p>' +
        '<p><strong>What it does</strong></p>' +
        '<ul>' +
        '<li>Tracks balances with <code>balanceOf</code>.</li>' +
        '<li>Lets the <strong>owner</strong> call <code>pause()</code> and <code>unpause()</code>.</li>' +
        '</ul>' +
        '</div>'
    );
  });

  it('leaves marks without a partner, sums and names with underscores as typed', () => {
    for (const text of ['2 ** 8 and `open', 'a*b*c', '_total_supply_', '**', '``']) {
      expect(render(text)).toBe(`<div><p>${text}</p></div>`);
    }
  });

  it('never makes a link, a picture or HTML out of the text', () => {
    const html = render(
      '[claim](https://evil.example) ![x](https://evil.example/x.png) <img src=x onerror=alert(1)> **<a href="//evil.example">go</a>**'
    );
    expect(html).not.toMatch(/<(a|img|script|iframe)\b/);
    expect(html).toContain('[claim](https://evil.example)');
    expect(html).toContain('<strong>&lt;a href=&quot;//evil.example&quot;&gt;go&lt;/a&gt;</strong>');
  });
});
