/**
 * ⌘K at its root: two characters are enough to reach a session by its title or by what somebody
 * said in it. The field is live: type other words to search the sessions of this draft.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { PaletteDesk } from "../session-search-shared/behind";
import { RootPalette, type RootPaletteProps } from "../session-search-shared/root-palette";

export const meta = definePrototype({
  title: "Search in the command palette",
  spec: "session-search",
  surface: "Command palette",
  route: "/sessions",
  states: [
    { id: "results", label: "Two words: titles first, then who said it" },
    { id: "message-only", label: "No title has the words: the messages answer" },
    { id: "accents", label: "sessao arquivada finds “sessão … arquivada”" },
    { id: "one-project", label: "One project in scope: a row searches all of them" },
    { id: "file-name", label: "A file name: one more row lists the sessions that used it" },
    { id: "loading", label: "First search: two rows wait in “In messages”" },
    { id: "building", label: "The index is not complete" },
    { id: "unavailable", label: "Message search is off: titles still answer" },
    { id: "older-computer", label: "One computer is too old to search messages" },
    { id: "no-match", label: "Nothing matches in this project" },
  ],
});

const PRESETS: Record<string, RootPaletteProps> = {
  results: { query: "gateway timeout" },
  "message-only": { query: "friday staging" },
  accents: { query: "sessao arquivada" },
  "one-project": { query: "gateway timeout", project: "compozy" },
  "file-name": { query: "tokens.css" },
  loading: { query: "gateway timeout", loading: true },
  building: { query: "gateway timeout", index: "building" },
  unavailable: { query: "gateway timeout", index: "unavailable" },
  "older-computer": { query: "gateway timeout", oldComputer: "devbox" },
  "no-match": { query: "kubernetes", project: "compozy" },
};

export default function SessionSearchPaletteDraft({ state }: PrototypeProps) {
  const preset = PRESETS[state] ?? PRESETS.results!;
  return (
    <PaletteDesk
      palette={<RootPalette key={state} {...preset} />}
      scope={preset.project ?? "All projects"}
    />
  );
}
