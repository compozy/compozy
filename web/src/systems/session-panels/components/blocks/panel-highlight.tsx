function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

interface HighlightPart {
  text: string;
  /** Offset of the part in the source text: a stable key for repeated words. */
  start: number;
  match: boolean;
}

function highlightParts(text: string, needle: string): HighlightPart[] {
  const parts: HighlightPart[] = [];
  let start = 0;
  for (const [index, part] of text.split(new RegExp(`(${escapeRegExp(needle)})`, "gi")).entries()) {
    if (part !== "") parts.push({ text: part, start, match: index % 2 === 1 });
    start += part.length;
  }
  return parts;
}

/**
 * `text` with each case-insensitive match of `query` marked, as the feed shows search matches
 * (`swarm-07-messages`). An empty query returns the text unchanged.
 */
export function PanelHighlight({ text, query }: { text: string; query?: string }) {
  const needle = query?.trim() ?? "";
  if (needle === "") return text;
  const parts = highlightParts(text, needle);
  if (!parts.some(part => part.match)) return text;
  return parts.map(part =>
    part.match ? (
      <mark
        className="rounded-xxs bg-bar-fill px-0.5 text-fg-strong ring-1 ring-line-strong"
        data-slot="search-highlight"
        key={part.start}
      >
        {part.text}
      </mark>
    ) : (
      <span key={part.start}>{part.text}</span>
    )
  );
}
