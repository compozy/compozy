/**
 * The end of every search: the session opens at the message, with Find in conversation active on
 * the same words. Other drafts of this spec open it with the session and the words in the address.
 */
import { definePrototype, useSearch, type PrototypeProps } from "@protohq/cli";

import { SearchedConversation } from "../session-search-shared/conversation";
import { corpusSession, HERO_ID, HERO_QUERY, HERO_SEQUENCE } from "../session-search-shared/corpus";
import { SearchDesk } from "../session-search-shared/desk";
import { SearchRail } from "../session-search-shared/search-rail";

export const meta = definePrototype({
  title: "The conversation, at the match",
  spec: "session-search",
  surface: "Session",
  route: "/sessions/$id",
  states: [
    { id: "opened", label: "Opened from a search, at the message" },
    { id: "words-apart", label: "The last match: the words are apart in the message" },
    { id: "exact-text", label: "Find opened with ⌘F keeps the exact text search" },
    { id: "closed", label: "Find closed with Esc: the message stays in view" },
    { id: "from-another-session", label: "The message came from another session" },
  ],
});

interface Preset {
  session?: string;
  text?: string;
  sequence?: number;
  mode?: "literal";
  finding?: boolean;
}

const PRESETS: Record<string, Preset> = {
  opened: {},
  "words-apart": { sequence: 77 },
  "exact-text": { mode: "literal", text: "gateway idle timeout" },
  closed: { finding: false },
  "from-another-session": { session: "a1", sequence: 340 },
};

export default function SessionSearchConversationDraft({ state }: PrototypeProps) {
  const address = new URLSearchParams(useSearch());
  const preset = PRESETS[state] ?? {};
  // Only a result row sets these three. The other states carry their own session.
  const linked = state === "opened" ? address.get("session") : null;
  const id = linked ?? preset.session ?? HERO_ID;
  const entry = corpusSession(id) ?? corpusSession(HERO_ID)!;
  const text = linked ? (address.get("words") ?? "") : (preset.text ?? HERO_QUERY);
  const sequence = linked ? address.get("sequence") : (preset.sequence ?? HERO_SEQUENCE);
  return (
    <SearchDesk
      key={`${state}:${id}:${text}`}
      rail={<SearchRail currentRow={entry.session.id} />}
      session={entry.session}
    >
      <SearchedConversation
        entry={entry}
        finding={preset.finding}
        mode={preset.mode}
        sequence={sequence === null ? null : Number(sequence)}
        text={text}
      />
    </SearchDesk>
  );
}
