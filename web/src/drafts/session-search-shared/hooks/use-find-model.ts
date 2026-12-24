/** `useSessionFind` without the daemon: the matches of one fixture session. */
import { useState } from "react";

import type { SessionFindModel } from "@/systems/session/hooks/use-session-navigation";

import { matchesOf } from "../engine";
import type { CorpusSession, SearchAuthor } from "../types";

export type FindMode = "words" | "literal";

function literal(text: string) {
  return `"${text}"`;
}

/** The bar shows a role it does not know as written, so a sender keeps its title. */
function roleOf(author: SearchAuthor): string {
  if (typeof author === "object") return author.from;
  return author === "operator" ? "user" : "assistant";
}

export function useFindModel({
  entry,
  initialText,
  initialSequence,
  initialMode,
}: {
  entry: CorpusSession;
  initialText: string;
  initialSequence: number | null;
  initialMode: FindMode;
}) {
  const [text, setText] = useState(initialText);
  const [mode, setMode] = useState<FindMode>(initialMode);
  const [picked, setPicked] = useState<number | null>(initialSequence);
  const words = mode === "words" ? text : literal(text);
  const hits = text.trim() === "" ? [] : matchesOf(entry, words);
  const matches = hits.map(hit => ({
    content_hash: String(hit.sequence),
    message_id: String(hit.sequence),
    role: roleOf(hit.author),
    sequence: hit.sequence,
    snippet: hit.segments.map(segment => segment.text).join(""),
  }));
  const active = matches.some(match => match.sequence === picked)
    ? picked
    : (matches[0]?.sequence ?? null);
  const step = (direction: 1 | -1) => {
    const at = matches.findIndex(match => match.sequence === active);
    const next = matches[(at + direction + matches.length) % matches.length];
    if (next) setPicked(next.sequence);
  };
  const find = {
    activeSequence: active,
    appended: 0,
    committedQuery: text.trim(),
    draftQuery: text,
    error: null,
    isError: false,
    isFetching: false,
    isPending: false,
    jump: null,
    jumpError: null,
    jumpTo: setPicked,
    matches,
    retry: () => undefined,
    select: setPicked,
    setDraftQuery: setText,
    step,
    truncated: false,
  } as unknown as SessionFindModel;
  const segmentsOf = (sequence: number) =>
    (hits.find(hit => hit.sequence === sequence)?.segments ?? []).map(segment => ({
      match: segment.hit === true,
      text: segment.text,
    }));
  // The page marks the words as written, so "sessao" still marks "sessão".
  const needles = [
    ...new Set(
      hits.flatMap(hit => hit.segments.flatMap(segment => (segment.hit ? [segment.text] : [])))
    ),
  ];
  return { find, mode, setMode, segmentsOf, needles, active };
}
