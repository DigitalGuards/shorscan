'use client';

import { useEffect } from 'react';

const SHORT = '[data-short-address]';

function shortFormAt(node: Node): Element | null | undefined {
  return (node instanceof Element ? node : node.parentElement)?.closest(SHORT);
}

/**
 * A page holds an address twice: whole for screen readers and, right behind it,
 * short for the eye. A copied text holds it once, and whole. A selection that
 * begins or ends inside a short form grows to the whole address, and the short
 * forms stay out of it while the browser copies (see globals.css).
 */
export default function AddressCopy(): null {
  useEffect(() => {
    const root = document.documentElement;
    const onCopy = (event: ClipboardEvent) => {
      // A field has a selection of its own, beside the one of the page.
      if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement) return;
      const selection = document.getSelection();
      if (!selection?.rangeCount) return;
      const first = selection.getRangeAt(0);
      const last = selection.getRangeAt(selection.rangeCount - 1);
      const from = shortFormAt(first.startContainer);
      const to = shortFormAt(last.endContainer);
      // A few characters of one short form: the visitor wants exactly those.
      if (from && from === to && selection.toString() !== from.textContent) return;
      if (from?.previousElementSibling && first.startOffset < from.textContent.length)
        first.setStartBefore(from.previousElementSibling);
      if (to && last.endOffset > 0) last.setEndAfter(to);

      const shown = [...document.querySelectorAll(SHORT)].filter((element) => selection.containsNode(element, true));
      if (shown.length === 0) return;
      const whole = shown[0].previousElementSibling?.textContent;
      if (whole && selection.toString().trim() === whole + shown[0].textContent) {
        // One address and nothing else, also without the line ends that a triple click adds.
        event.clipboardData?.setData('text/plain', whole);
        event.preventDefault();
        return;
      }
      root.toggleAttribute('data-copying', true);
      setTimeout(() => { root.removeAttribute('data-copying'); });
    };
    document.addEventListener('copy', onCopy);
    return () => { document.removeEventListener('copy', onCopy); };
  }, []);
  return null;
}
