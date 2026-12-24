/** The state of the palette root while the field has text. */
import { useState } from "react";

import { useMediaQuery } from "@/hooks/use-media-query";

import { search } from "../engine";
import { rowValue } from "../rows";
import type { IndexState, SearchAnswer } from "../types";

// Few enough that “Show all results” stays in view. A short window has room for one row less.
const MESSAGES = 3;
const SHORT_WINDOW = "(max-height: 760px)";

/** One word with a dot or a slash reads as a file name. */
function fileWord(query: string): string | null {
  const word = query.trim();
  return /^[^\s:"]*[./][^\s:"]+$/.test(word) ? word : null;
}

function firstRow(answer: SearchAnswer): string {
  const [session] = answer.sessions;
  const [message] = answer.messages;
  if (session) return rowValue.session(session.session.id);
  return message ? rowValue.message(message.session.id) : "";
}

export interface RootPalettePreset {
  query: string;
  project?: string;
  index: IndexState;
  loading: boolean;
}

export function useRootPalette({
  query: initialQuery,
  project: initialProject,
  index,
  loading,
}: RootPalettePreset) {
  const short = useMediaQuery(SHORT_WINDOW);
  const [query, setQuery] = useState(initialQuery);
  const [project, setProject] = useState(initialProject);
  const [waiting, setWaiting] = useState(loading);
  const active = query.trim().length >= 2;
  const found: SearchAnswer = active
    ? search(query, { project })
    : { terms: [], filters: [], sessions: [], messages: [], targets: [] };
  const answer = index === "unavailable" ? { ...found, messages: [] } : found;
  const [selected, setSelected] = useState(() => firstRow(answer));
  const total = answer.sessions.length + answer.messages.length;
  const file = fileWord(query);
  const change = (next: string) => {
    setQuery(next);
    setWaiting(false);
    setSelected(firstRow(search(next, { project })));
  };
  return {
    active,
    answer,
    change,
    file,
    messageLimit: short ? MESSAGES - 1 : MESSAGES,
    project,
    query,
    searchAll: () => setProject(undefined),
    selected,
    setSelected,
    total,
    waiting,
  };
}
