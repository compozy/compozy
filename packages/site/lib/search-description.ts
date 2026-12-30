/** Search results and link previews cut a longer description at a point that nobody chose. */
export const LONGEST_DESCRIPTION = 160;
/** A shorter text does not tell a searcher what the page answers. */
export const SHORTEST_DESCRIPTION = 50;

/** The first sentences that fit, or whole words and an ellipsis when no sentence end is near. */
export function searchDescription(text: string): string {
  const line = text.replace(/\s+/g, " ").trim();
  if (line.length <= LONGEST_DESCRIPTION) return line;
  const sentences = Array.from(line.matchAll(/[.!?](?= \p{Lu})/gu), match => match.index + 1);
  const end = sentences.findLast(index => index <= LONGEST_DESCRIPTION) ?? 0;
  if (end >= SHORTEST_DESCRIPTION) return line.slice(0, end);
  const words = line.slice(0, LONGEST_DESCRIPTION).replace(/[\s,;:(–—-]+\S*$/, "");
  const trimmed =
    words.length >= LONGEST_DESCRIPTION ? words.slice(0, LONGEST_DESCRIPTION - 1) : words;
  return `${trimmed}…`;
}
