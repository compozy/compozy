/**
 * The session list's own field: it finds archived and Later sessions without a change of shelf, and
 * the sessions where somebody said the words. The field is live.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { OpenSession } from "../session-search-shared/behind";
import { corpusSession } from "../session-search-shared/corpus";
import { SearchDesk } from "../session-search-shared/desk";
import { SearchRail, type SearchRailProps } from "../session-search-shared/search-rail";

export const meta = definePrototype({
  title: "Search in the session list",
  spec: "session-search",
  surface: "Session list",
  route: "/sessions",
  states: [
    { id: "results", label: "Titles in their project, then “In messages”" },
    { id: "message-only", label: "No title has the words: only “In messages”" },
    { id: "archive-shelf", label: "On the Archived shelf the search stays there" },
    { id: "empty", label: "No text: the list of today" },
    { id: "building", label: "The index is not complete" },
    { id: "unavailable", label: "Message search is off: titles still answer" },
    { id: "older-computer", label: "One computer is too old to search messages" },
    { id: "no-match", label: "Nothing matches" },
  ],
});

const PRESETS: Record<string, SearchRailProps> = {
  results: { initialText: "gateway timeout" },
  "message-only": { initialText: "scroll position" },
  "archive-shelf": { initialText: "gateway timeout", initialShelf: "archive" },
  empty: {},
  building: { initialText: "gateway timeout", index: "building" },
  unavailable: { initialText: "gateway timeout", index: "unavailable" },
  "older-computer": { initialText: "gateway timeout", oldComputer: "devbox" },
  "no-match": { initialText: "kubernetes" },
};

const OPEN = corpusSession("a2")!.session;

export default function SessionSearchListDraft({ state }: PrototypeProps) {
  return (
    <SearchDesk
      narrowShows="list"
      rail={<SearchRail currentRow={OPEN.id} key={state} {...PRESETS[state]} />}
      session={OPEN}
    >
      <OpenSession />
    </SearchDesk>
  );
}
