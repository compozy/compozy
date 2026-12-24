/**
 * The search text as the field shows it: words, and `key:value` filters that can be chips. The
 * daemon owns the meaning of each filter. This module only cuts the text where the daemon cuts it.
 */
import type { Filter } from "@compozy/ui";

import type { SessionSearchPreviewRequest, SessionSearchQueryFilter } from "../types";
import { caseFoldForSearch } from "./session-find-text";

const FILTER_KEYS = ["from", "project", "agent", "before", "after", "is", "file", "cmd"] as const;

export type SessionSearchFilterKey = (typeof FILTER_KEYS)[number];

export interface SessionSearchFilterWord {
  readonly key: SessionSearchFilterKey;
  readonly value: string;
}

/** One filter in the row under the field. A chip can wait for its value. */
export type SessionSearchChip = Filter<string>;

/** The two dates share one chip, and its values keep their key: `after:7d`. */
export const SESSION_SEARCH_DATE_FIELD = "date";
export const SESSION_SEARCH_CHIP_OPERATOR = "is";

interface SearchToken {
  /** Absent on a word. */
  readonly key?: SessionSearchFilterKey;
  readonly value: string;
  readonly start: number;
  readonly end: number;
  /** It starts with a quote that has no pair yet. */
  readonly open: boolean;
}

function isFilterKey(key: string): key is SessionSearchFilterKey {
  return FILTER_KEYS.some(known => known === key);
}

/** The end of a word or of a quoted phrase, and its value. A quote without its pair is text. */
function readValue(text: string, start: number): Pick<SearchToken, "value" | "end" | "open"> {
  const quoted = text[start] === '"';
  const close = quoted ? text.indexOf('"', start + 1) : -1;
  const inner = close < 0 ? "" : text.slice(start + 1, close);
  if (inner.trim() !== "") return { value: inner, end: close + 1, open: false };
  const space = text.slice(start).search(/\s/);
  const end = space < 0 ? text.length : start + space;
  return { value: text.slice(start, end), end, open: quoted && close < 0 };
}

function searchTokens(text: string): SearchToken[] {
  const tokens: SearchToken[] = [];
  let start = 0;
  while (start < text.length) {
    if (/\s/.test(text[start] ?? "")) {
      start += 1;
      continue;
    }
    const named = /^([a-z]+):/i.exec(text.slice(start))?.[1] ?? "";
    const key = named.toLowerCase();
    const filter = isFilterKey(key);
    const { value, end, open } = readValue(text, filter ? start + key.length + 1 : start);
    tokens.push({
      ...(filter ? { key } : {}),
      value: filter && value === '""' ? "" : value,
      start,
      end,
      open,
    });
    start = end;
  }
  return tokens;
}

/** A chip can not hold a quote without its pair, so that filter stays in the text. */
function isFinishedFilter(token: SearchToken): token is SearchToken & SessionSearchFilterWord {
  return token.key !== undefined && token.value !== "" && !token.open;
}

/**
 * Moves the finished filters out of a text. A filter is finished when something follows it, so a
 * value that the operator still types stays in the field. After an open quote, the rest of the text
 * can be a part of the value.
 */
export function takeFinishedFilters(
  text: string,
  { last = false }: { last?: boolean } = {}
): { filters: SessionSearchFilterWord[]; text: string } {
  const filters: SessionSearchFilterWord[] = [];
  let rest = "";
  let kept = 0;
  for (const token of searchTokens(text)) {
    if (!last && (token.open || token.end === text.length)) break;
    if (!isFinishedFilter(token)) continue;
    filters.push({ key: token.key, value: token.value });
    rest += text.slice(kept, token.start);
    kept = token.end + (/^\s*/.exec(text.slice(token.end))?.[0].length ?? 0);
  }
  return filters.length === 0 ? { filters, text } : { filters, text: rest + text.slice(kept) };
}

/** Every filter of a text that has a value, as the daemon reads it. */
export function searchFilterWords(text: string): SessionSearchFilterWord[] {
  return searchTokens(text).flatMap(({ key, value }) =>
    key === undefined || value === "" ? [] : [{ key, value }]
  );
}

/**
 * A name or a value as the daemon compares it, without case, accents or spaces around it: `from:ME`
 * is `from:me`.
 */
export function searchFilterKey(text: string): string {
  const plain = text
    .trim()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]|[\u1ab0-\u1aff]|[\u1dc0-\u1dff]/g, "");
  return caseFoldForSearch(plain).folded.replaceAll("ς", "σ");
}

/** What a message quotes from a search: its words, or the whole text when it has only filters. */
export function searchedWords(text: string): string {
  return takeFinishedFilters(text, { last: true }).text.trim() || text;
}

/** A quote inside a word is text. A value with spaces needs quotes, so it can not have its own. */
function filterWord(key: string, value: string): string | null {
  const word = value.trim();
  if (/^[^\s"]\S*$/.test(word)) return `${key}:${word}`;
  const plain = word.replaceAll('"', " ").trim();
  if (plain === "") return null;
  return `${key}:${/\s/.test(plain) ? `"${plain}"` : plain}`;
}

/** The words that a chip stands for. Two values of one key are alternatives. */
function chipWords({ field, values }: SessionSearchChip): string[] {
  return values.flatMap(value => {
    const cut = field === SESSION_SEARCH_DATE_FIELD ? value.indexOf(":") : -1;
    const word =
      cut < 0 ? filterWord(field, value) : filterWord(value.slice(0, cut), value.slice(cut + 1));
    return word ?? [];
  });
}

/** The search text that the daemon reads: the chips, then the field. */
export function sessionSearchText(chips: readonly SessionSearchChip[], text: string): string {
  return [...chips.flatMap(chipWords), text.trim()].filter(part => part !== "").join(" ");
}

/** Whether a text finds anything: a word, a file or a command. The other filters only narrow. */
export function canSearchSessions(text: string): boolean {
  return searchTokens(text).some(
    ({ key, value }) => key === undefined || ((key === "file" || key === "cmd") && value !== "")
  );
}

function freeChipId(chips: readonly SessionSearchChip[], field: string): string {
  let id = `search-${field}`;
  for (let count = 2; chips.some(chip => chip.id === id); count += 1) {
    id = `search-${field}-${count}`;
  }
  return id;
}

function newChip(chips: readonly SessionSearchChip[], field: string, value: string) {
  return {
    id: freeChipId(chips, field),
    field,
    operator: SESSION_SEARCH_CHIP_OPERATOR,
    values: [value],
  };
}

/** A file and a command have a chip for each value, because their chip holds one text. */
function addTextChip(
  chips: readonly SessionSearchChip[],
  { key, value }: SessionSearchFilterWord
): SessionSearchChip[] {
  const same = chips.filter(chip => chip.field === key);
  if (same.some(chip => chip.values[0] === value)) return [...chips];
  const waiting = same.find(chip => !chip.values[0]?.trim());
  if (waiting === undefined) return [...chips, newChip(chips, key, value)];
  return chips.map(chip => (chip === waiting ? { ...chip, values: [value] } : chip));
}

function addChip(
  chips: readonly SessionSearchChip[],
  word: SessionSearchFilterWord
): SessionSearchChip[] {
  const { key, value } = word;
  if (key === "file" || key === "cmd") return addTextChip(chips, word);
  const dated = key === "before" || key === "after";
  const field = dated ? SESSION_SEARCH_DATE_FIELD : key;
  const entry = dated ? `${key}:${value}` : value;
  const current = chips.find(chip => chip.field === field);
  if (current === undefined) return [...chips, newChip(chips, field, entry)];
  const kept = current.values.filter(item => item !== entry && item !== "");
  return chips.map(chip => (chip === current ? { ...chip, values: [...kept, entry] } : chip));
}

/** The chips with more filters. A key that is there takes the value into its chip. */
export function addSearchChips(
  chips: readonly SessionSearchChip[],
  filters: readonly SessionSearchFilterWord[]
): SessionSearchChip[] {
  return filters.reduce<SessionSearchChip[]>(addChip, [...chips]);
}

/**
 * The chips after a change in the filter menu. The menu sets one date, so a date from it takes the
 * place of all the typed ones.
 */
export function replaceSearchDate(
  chips: readonly SessionSearchChip[],
  next: readonly SessionSearchChip[]
): SessionSearchChip[] {
  const dates = new Set(chips.find(chip => chip.field === SESSION_SEARCH_DATE_FIELD)?.values);
  return next.map(chip => {
    if (chip.field !== SESSION_SEARCH_DATE_FIELD) return chip;
    const picked = chip.values.filter(value => !dates.has(value));
    return picked.length === 0 ? chip : { ...chip, values: picked };
  });
}

/** The keys whose values have a list. */
export type SessionSearchListKey = "project" | "agent" | "from" | "is";

/** The filter that the operator types now, at the end of the field. */
export interface OpenSessionSearchFilter {
  readonly key: SessionSearchListKey;
  /** What the value has so far. */
  readonly typed: string;
  /** The field without the filter. */
  readonly before: string;
}

export function openSearchFilter(text: string): OpenSessionSearchFilter | null {
  const open = /(?:^|\s)(project|agent|from|is):(?:"([^"]*)|([^\s"]*))$/i.exec(text);
  if (open === null) return null;
  const before = text.slice(0, open.index);
  // Inside an open quote it is a part of that value.
  if (searchTokens(before).some(token => token.open)) return null;
  return {
    key: (open[1] ?? "").toLowerCase() as SessionSearchListKey,
    typed: open[2] ?? open[3] ?? "",
    before,
  };
}

/** A text that can be the name of a file: one word with a dot or a slash inside it. */
export function fileOfSearchText(text: string): string | null {
  const word = text.trim();
  return /^[^\s:"]*[./][^\s:"]+$/.test(word) ? word : null;
}

/** The search for the sessions that used a file. */
export function fileSearchText(file: string): string {
  return filterWord("file", file) ?? "";
}

const SEARCH_AUTHORS = ["me", "agent"] as const;

/** The authors that the applied `from:` filters keep, one time each. Empty: everybody. */
export function searchFilterAuthors(
  filters: readonly SessionSearchQueryFilter[]
): NonNullable<SessionSearchPreviewRequest["from"]> {
  const named = new Set(
    filters.flatMap(({ key, value, status }) =>
      key === "from" && status === "applied" ? [searchFilterKey(value)] : []
    )
  );
  return SEARCH_AUTHORS.filter(author => named.has(author));
}
