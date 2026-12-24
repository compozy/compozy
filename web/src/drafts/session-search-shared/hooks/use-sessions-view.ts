/** The state of the palette's Sessions view: field text, filters, rows, selection and preview. */
import { useRef, useState, type KeyboardEvent } from "react";

import { ACTIVE, kindOf } from "../../session-list-filter-kit/fixtures";
import { corpusSession } from "../corpus";
import { matchesOf, search } from "../engine";
import {
  chipOf,
  chipToken,
  filterSuggestions,
  filterToken,
  type FilterSuggestion,
  type SearchChip,
} from "../filter-words";
import { goToMessage } from "../go-to-message";
import { rowValue } from "../rows";
import { parseQuery } from "../text";
import type { SearchAnswer, SearchFilter } from "../types";

export type StateFilter = "all" | "needs-you" | "working" | "finished" | "idle";

export const STATE_FILTERS: readonly { id: StateFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "needs-you", label: "Needs you" },
  { id: "working", label: "Working" },
  { id: "finished", label: "Finished" },
  { id: "idle", label: "Idle" },
];

const BADGE_STATE: Record<string, StateFilter> = {
  running: "working",
  done: "finished",
  idle: "idle",
  "waiting-for-input": "needs-you",
};

function inState(badge: string | null | undefined, state: StateFilter): boolean {
  return state === "all" || BADGE_STATE[badge ?? ""] === state;
}

/** Without text the view lists every session the operator started. */
const ROOTS: SearchAnswer = {
  terms: [],
  filters: [],
  sessions: ACTIVE.flatMap(session =>
    kindOf(session) === "child" || kindOf(session) === "subagent"
      ? []
      : [
          {
            session,
            titleSegments: [{ text: session.name ?? "" }],
            matchCount: 0,
            score: 0,
          },
        ]
  ),
  messages: [],
  targets: [],
};

function narrowed(answer: SearchAnswer, state: StateFilter): SearchAnswer {
  const keep = (hit: { session: { badge?: string | null } }) => inState(hit.session.badge, state);
  return {
    ...answer,
    sessions: answer.sessions.filter(keep),
    messages: answer.messages.filter(keep),
    targets: answer.targets.filter(keep),
  };
}

function rowsOf(answer: SearchAnswer): string[] {
  return [
    ...answer.sessions.map(hit => rowValue.session(hit.session.id)),
    ...answer.messages.map(hit => rowValue.message(hit.session.id)),
    ...answer.targets.map(hit => rowValue.target(hit.session.id)),
  ];
}

function bestSequence(answer: SearchAnswer, id: string, query: string): number | null {
  const message = answer.messages.find(hit => hit.session.id === id);
  if (message) return message.match.sequence;
  const entry = corpusSession(id);
  return (entry && matchesOf(entry, query)[0]?.sequence) ?? null;
}

function merged(chips: readonly SearchChip[], next: readonly SearchChip[]): SearchChip[] {
  return [...chips.filter(chip => !next.some(item => item.field === chip.field)), ...next];
}

export interface SessionsViewPreset {
  text?: string;
  filters?: readonly Pick<SearchFilter, "key" | "value">[];
  state?: StateFilter;
  /** The row the arrows are on. Absent means the first one. */
  selected?: string;
  /** The match the preview shows. */
  sequence?: number;
}

/** What the field text and the chips search for, with the word in progress read as its first filter. */
function readField(text: string, chips: readonly SearchChip[], picked: string) {
  const suggestions = filterSuggestions(text);
  const suggested = suggestions.find(item => `suggest:${item.value}` === picked) ?? suggestions[0];
  const tokens = chips.flatMap(chip => chipToken(chip) || []);
  /** The search with one more filter in place of the word that is not finished. */
  const queryWith = (suggestion: FilterSuggestion) =>
    [...tokens, text.replace(/\S+$/, ""), filterToken(suggestion)].join(" ").trim();
  const query = suggested ? queryWith(suggested) : [...tokens, text].join(" ").trim();
  return { query, queryWith, suggested, suggestions };
}

/** The session the preview shows, with its matches and the one it is on. */
function previewOf(
  answer: SearchAnswer,
  shown: string | undefined,
  query: string,
  sequencePick: number | null
) {
  const shownId = shown?.split(":")[1] ?? null;
  const entry = shownId ? corpusSession(shownId) : undefined;
  return {
    shownId,
    entry,
    matches: entry ? matchesOf(entry, query) : [],
    sequence: sequencePick ?? (shownId ? bestSequence(answer, shownId, query) : null),
  };
}

/** The caret is after the last character and no modifier is down. */
function plainAtEnd(event: KeyboardEvent<HTMLElement>, input: HTMLInputElement): boolean {
  const modified = event.shiftKey || event.metaKey || event.ctrlKey || event.altKey;
  return !modified && input.selectionStart === input.value.length;
}

interface FieldKeys {
  /** Tab writes the suggestion. Absent while there is none. */
  accept?: () => void;
  /** ⌫ in an empty field removes the last chip. Absent with text or without chips. */
  dropChip?: () => void;
  /** → goes to the next match. Absent with fewer than two matches. */
  next?: () => void;
  /** ← returns. Absent at the first match, where it moves the caret again. */
  previous?: () => void;
}

/** Runs one key of the field. `false` leaves the key to the list and the input. */
function runFieldKey(event: KeyboardEvent<HTMLElement>, keys: FieldKeys): boolean {
  const input = event.target;
  if (!(input instanceof HTMLInputElement) || !input.matches("[cmdk-input]")) return false;
  const actions: Record<string, (() => void) | undefined> = {
    Tab: keys.accept,
    Backspace: keys.dropChip,
    ...(plainAtEnd(event, input) ? { ArrowRight: keys.next, ArrowLeft: keys.previous } : {}),
  };
  const run = actions[event.key];
  if (!run) return false;
  run();
  return true;
}

export function useSessionsView(preset: SessionsViewPreset) {
  const [text, setText] = useState(preset.text ?? "");
  const [chips, setChips] = useState<SearchChip[]>(() => (preset.filters ?? []).map(chipOf));
  const [state, setState] = useState<StateFilter>(preset.state ?? "all");
  const [picked, setPicked] = useState(preset.selected ?? "");
  const [sequencePick, setSequencePick] = useState<number | null>(preset.sequence ?? null);

  // The list picks its first row when it mounts. A state that opens on another row keeps it.
  const touched = useRef(preset.selected === undefined);

  const { query, queryWith, suggested, suggestions } = readField(text, chips, picked);
  const suggesting = suggestions.length > 0;
  const searching = query !== "";
  const found = searching ? search(query) : ROOTS;
  const answer = narrowed(found, state);
  const results = rowsOf(answer);
  const rows = suggesting ? suggestions.map(item => `suggest:${item.value}`) : results;
  const selected = rows.includes(picked) ? picked : (rows[0] ?? "");
  const { shownId, entry, matches, sequence } = previewOf(
    answer,
    suggesting ? results[0] : selected,
    query,
    sequencePick
  );
  const at = matches.findIndex(match => match.sequence === sequence);
  const steps = matches.length > 1;

  const reset = () => {
    setPicked("");
    setSequencePick(null);
  };
  const change = (next: string) => {
    reset();
    // A finished `key:value` leaves the text and becomes a chip.
    const done = /\s$/.test(next) ? parseQuery(next).filters : [];
    if (done.length === 0) {
      setText(next);
      return;
    }
    setChips(current => merged(current, done.map(chipOf)));
    setText(parseQuery(next).terms.join(" "));
  };
  const accept = (suggestion: FilterSuggestion) => {
    reset();
    setChips(current => merged(current, [chipOf(suggestion)]));
    setText(current => current.replace(/\S+$/, "").trimEnd());
  };
  const dropChip = () => {
    setChips(current => current.slice(0, -1));
    reset();
  };
  const select = (value: string) => {
    if (!touched.current) return;
    setPicked(value);
    setSequencePick(null);
  };
  const step = (delta: 1 | -1) => {
    const next = matches[(at + delta + matches.length) % matches.length];
    if (next) setSequencePick(next.sequence);
  };
  const stepKeys = steps && !suggesting;

  /** Runs before the list's own keys. */
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    touched.current = true;
    const used = runFieldKey(event, {
      accept: suggested ? () => accept(suggested) : undefined,
      dropChip: text === "" && chips.length > 0 ? dropChip : undefined,
      next: stepKeys ? () => step(1) : undefined,
      previous: stepKeys && at > 0 ? () => step(-1) : undefined,
    });
    if (!used) return;
    event.preventDefault();
    event.stopPropagation();
  };

  return {
    accept,
    answer,
    change,
    chips,
    countOf: (suggestion: FilterSuggestion) => rowsOf(search(queryWith(suggestion))).length,
    counts: (id: StateFilter) => rowsOf(narrowed(found, id)).length,
    entry,
    onKeyDown,
    onPointerMove: () => {
      touched.current = true;
    },
    open: () => {
      if (shownId) goToMessage(shownId, text, sequence ?? undefined);
    },
    query,
    results: results.length,
    searching,
    select,
    selected,
    sequence,
    setChips: (next: SearchChip[]) => {
      reset();
      setChips(next);
    },
    setState: (next: StateFilter) => {
      reset();
      setState(next);
    },
    state,
    step,
    steps,
    suggesting,
    suggestions,
    text,
    unknown: found.filters.find(filter => filter.status === "unknown_value"),
  };
}

export type SessionsViewModel = ReturnType<typeof useSessionsView>;
