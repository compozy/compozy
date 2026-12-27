import { Fragment, type ReactNode } from "react";

/**
 * Renders the restricted markdown a `Text` component may carry: headings,
 * bold, italic, inline code and line breaks. HTML and links are never parsed,
 * so model text cannot become markup or a navigation target.
 */
export function SurfaceMarkdown({ text }: { text: string }) {
  if (text === "") return null;
  return <>{renderBlocks(text)}</>;
}

function renderBlocks(text: string): ReactNode[] {
  const blocks: ReactNode[] = [];
  const lines = text.split(/\r?\n/);
  let paragraph: string[] = [];
  const flush = () => {
    if (paragraph.length === 0) return;
    blocks.push(
      <p className="text-body whitespace-pre-wrap" key={`p-${blocks.length}`}>
        {renderInline(paragraph.join("\n"))}
      </p>
    );
    paragraph = [];
  };
  for (const line of lines) {
    if (line.startsWith("# ")) {
      flush();
      blocks.push(
        <p className="text-card-title font-semibold" key={`h-${blocks.length}`}>
          {renderInline(line.slice(2))}
        </p>
      );
      continue;
    }
    if (line.trim() === "") {
      flush();
      continue;
    }
    paragraph.push(line);
  }
  flush();
  return blocks;
}

const INLINE_TOKEN = /(\*\*[^*]+\*\*|\*[^*]+\*|`[^`]+`|_[^_]+_)/g;

function renderInline(text: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  let lastIndex = 0;
  for (const match of text.matchAll(INLINE_TOKEN)) {
    const token = match[0];
    const index = match.index ?? 0;
    if (index > lastIndex) {
      nodes.push(<Fragment key={`t-${lastIndex}`}>{text.slice(lastIndex, index)}</Fragment>);
    }
    if (token.startsWith("**")) {
      nodes.push(<strong key={`b-${index}`}>{token.slice(2, -2)}</strong>);
    } else if (token.startsWith("`")) {
      nodes.push(
        <code className="rounded-xs bg-surface-2 px-1 font-mono text-code-block" key={`c-${index}`}>
          {token.slice(1, -1)}
        </code>
      );
    } else {
      nodes.push(<em key={`i-${index}`}>{token.slice(1, -1)}</em>);
    }
    lastIndex = index + token.length;
  }
  if (lastIndex < text.length) {
    nodes.push(<Fragment key={`t-${lastIndex}`}>{text.slice(lastIndex)}</Fragment>);
  }
  return nodes;
}
