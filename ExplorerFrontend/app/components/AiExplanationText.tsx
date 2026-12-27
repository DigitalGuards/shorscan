import type { ReactNode } from 'react';

const MARKED = /(\*\*[^*\n]+\*\*|`[^`\n]+`)/g;
const POINT = /^\s*[-*\u2022]\s+(.+)$/;

function inline(text: string): ReactNode[] {
  return text.split(MARKED).map((part, index) => {
    if (part.length > 4 && part.startsWith('**') && part.endsWith('**')) {
      return <strong key={index}>{inline(part.slice(2, -2))}</strong>;
    }
    if (part.length > 2 && part.startsWith('`') && part.endsWith('`')) {
      return (
        <code key={index} className="font-mono text-[0.95em]">
          {part.slice(1, -1)}
        </code>
      );
    }
    return part;
  });
}

/**
 * The marks the explainer asks the model for: bold titles, "- " points and
 * `code`. Everything else stays as typed. Links, images and HTML are left
 * alone on purpose: the text describes source code that strangers wrote, and
 * must not be able to put a link on this site.
 */
export default function AiExplanationText({ text }: { text: string }): JSX.Element {
  const blocks: { points: boolean; lines: string[] }[] = [];
  let open: { points: boolean; lines: string[] } | null = null;
  for (const line of text.split('\n')) {
    const point = POINT.exec(line)?.[1];
    if (point === undefined && line.trim() === '') {
      open = null;
      continue;
    }
    if (open === null || open.points !== (point !== undefined)) {
      open = { points: point !== undefined, lines: [] };
      blocks.push(open);
    }
    open.lines.push((point ?? line).trim());
  }
  return (
    <div className="space-y-2">
      {blocks.map((block, index) =>
        block.points ? (
          <ul key={index} className="list-disc space-y-1 pl-5">
            {block.lines.map((line, i) => (
              <li key={i}>{inline(line)}</li>
            ))}
          </ul>
        ) : (
          <p key={index}>
            {block.lines.map((line, i) => (
              <span key={i} className="block">
                {inline(line)}
              </span>
            ))}
          </p>
        )
      )}
    </div>
  );
}
