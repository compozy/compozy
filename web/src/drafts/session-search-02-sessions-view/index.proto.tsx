/**
 * The palette's Sessions view: every result, and the conversation around the selected match. The
 * arrows move in the results. `→` goes to the next match of the session, `←` returns.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { PaletteDesk } from "../session-search-shared/behind";
import {
  SessionsViewPalette,
  type SessionsViewPaletteProps,
} from "../session-search-shared/sessions-view";

export const meta = definePrototype({
  title: "All results, with a preview",
  spec: "session-search",
  surface: "Command palette, Sessions view",
  route: "/sessions",
  states: [
    { id: "results", label: "A message selected: the preview shows the talk around it" },
    { id: "browse-matches", label: "→ goes to the next match of the same session" },
    { id: "title-match", label: "A title selected: the preview shows its messages" },
    { id: "from-me", label: "from:me keeps only what you wrote" },
    { id: "suggest-project", label: "project: lists the projects while you type" },
    { id: "file", label: "file: lists the sessions that used a file" },
    { id: "command", label: "cmd: lists the sessions that ran a command" },
    { id: "empty", label: "No text: your sessions, with the last messages" },
    { id: "unknown-project", label: "A filter with a value nobody has" },
    { id: "no-match", label: "Filters leave nothing" },
    { id: "building", label: "The index is not complete" },
    { id: "message-gone", label: "The message was removed after the search" },
  ],
});

const HERO = "message:r4";

const PRESETS: Record<string, SessionsViewPaletteProps> = {
  results: { text: "gateway timeout", selected: HERO },
  "browse-matches": { text: "gateway timeout", selected: HERO, sequence: 48 },
  "title-match": { text: "gateway timeout" },
  "from-me": { text: "timeout", filters: [{ key: "from", value: "me" }] },
  "suggest-project": { text: "timeout project:" },
  file: { filters: [{ key: "file", value: "tokens.css" }] },
  command: { filters: [{ key: "cmd", value: "make gate" }] },
  empty: {},
  "unknown-project": { text: "timeout", filters: [{ key: "project", value: "nope" }] },
  "no-match": {
    text: "gateway timeout",
    filters: [
      { key: "from", value: "me" },
      { key: "project", value: "proto" },
    ],
  },
  building: { text: "gateway timeout", selected: HERO, index: "building" },
  "message-gone": { text: "gateway timeout", selected: HERO, gone: true },
};

export default function SessionSearchViewDraft({ state }: PrototypeProps) {
  return (
    <PaletteDesk
      palette={<SessionsViewPalette key={state} {...(PRESETS[state] ?? PRESETS.results)} />}
    />
  );
}
