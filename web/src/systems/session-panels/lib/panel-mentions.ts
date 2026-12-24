const MENTION_TAIL = /(?:^|\s)@([a-z0-9-]*)$/i;
const MAX_SUGGESTIONS = 8;

export interface MentionSuggestions {
  /** The letters after the `@` at the end of the draft. Absent when the draft ends without one. */
  typed: string | undefined;
  suggestions: readonly string[];
}

/** The names that complete the `@` mention at the end of the draft. */
export function mentionSuggestions(
  draft: string,
  mentions: readonly string[],
  limit = MAX_SUGGESTIONS
): MentionSuggestions {
  const mention = MENTION_TAIL.exec(draft);
  if (!mention) return { typed: undefined, suggestions: [] };
  const typed = mention[1] ?? "";
  return {
    typed,
    suggestions: mentions.filter(name => name.startsWith(typed)).slice(0, limit),
  };
}

/** The draft with a complete mention in the place of the one that the operator types. */
export function withMention(previous: string, name: string): string {
  const base = previous.replace(/(^|\s)@[a-z0-9-]*$/i, "$1");
  return `${base}${base === "" || base.endsWith(" ") ? "" : " "}@${name} `;
}
