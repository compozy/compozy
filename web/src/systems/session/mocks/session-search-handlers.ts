import { delay, HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { distinctNeedles } from "../lib/session-search-text";
import type {
  SessionSearchIndexSummary,
  SessionSearchMatch,
  SessionSearchResponse,
  SessionSearchSegment,
  SessionSearchSessionResult,
  SessionSearchTargetResult,
} from "../types";
import { sessionFixtures } from "./fixtures";
import { searchFixtureFilters, type SearchFixtureFilters } from "./session-search-filter-fixtures";
import type { SearchableMessage, SearchableSession } from "./session-search-fixtures";

const READY: SessionSearchIndexSummary = {
  state: "ready",
  indexed_sessions: 5_200,
  total_sessions: 5_200,
};

/** One folded unit for each character, so that the offsets stay those of the text. */
function fold(text: string): string {
  return Array.from(text, char =>
    (char.normalize("NFD").charAt(0).toLowerCase() || char).padEnd(char.length, "\u0000")
  ).join("");
}

/** Whether a text has every word, without case or accents. */
export function searchFixtureHasWords(text: string, words: readonly string[]): boolean {
  const folded = fold(text);
  return words.length > 0 && words.every(word => folded.includes(fold(word)));
}

/** Marks the words as the daemon does: "sessao" also marks "sessão". */
export function searchFixtureSegments(
  text: string,
  words: readonly string[]
): SessionSearchSegment[] {
  const folded = fold(text);
  const hits = Array.from({ length: text.length }, () => false);
  for (const word of distinctNeedles(words).map(fold)) {
    for (let at = folded.indexOf(word); at >= 0; at = folded.indexOf(word, at + 1)) {
      hits.fill(true, at, at + word.length);
    }
  }
  const segments: SessionSearchSegment[] = [];
  let start = 0;
  for (let index = 1; index <= text.length; index += 1) {
    if (index < text.length && hits[index] === hits[start]) continue;
    segments.push({ text: text.slice(start, index), ...(hits[start] ? { hit: true } : {}) });
    start = index;
  }
  return segments;
}

/** The part of a message around its first word, so that the marks stay in a short row. */
export function searchFixtureSnippet(text: string, words: readonly string[], lead = 18): string {
  const line = text.replace(/[`*]/g, "").replace(/\s+/g, " ").trim();
  const folded = fold(line);
  const first = Math.min(
    ...words.flatMap(word => {
      const position = folded.indexOf(fold(word));
      return position < 0 ? [] : [position];
    })
  );
  return first <= lead ? line : `…${line.slice(line.indexOf(" ", first - lead) + 1)}`;
}

function bestMatch(
  { session }: SearchableSession,
  matches: readonly SearchableMessage[],
  words: readonly string[]
): SessionSearchMatch {
  // The words of the operator stand for the session before those of anybody else.
  const best = matches.find(message => message.author === "operator") ?? matches[0]!;
  const text = searchFixtureSnippet(best.text, words);
  return {
    session_id: best.child?.id ?? session.id,
    sequence: best.sequence,
    author: best.author,
    at: best.at,
    agent_name: best.child?.agentName ?? session.agent_name,
    session_title: best.child?.title,
    sender_title: best.senderTitle,
    snippet: text,
    segments: searchFixtureSegments(text, words),
  };
}

/** The best message of a title row: one of the session itself before any one of a child. */
function titleMatch(
  entry: SearchableSession,
  matches: readonly SearchableMessage[],
  words: readonly string[]
): Pick<SessionSearchSessionResult, "match"> {
  if (matches.length === 0) return {};
  const own = matches.filter(({ child }) => child === undefined);
  return { match: bestMatch(entry, own.length > 0 ? own : matches, words) };
}

/** The last use of a target that has the text of a `file:` or of a `cmd:`. */
function targetResult(
  { session, targets = [] }: SearchableSession,
  { targets: wanted }: SearchFixtureFilters
): SessionSearchTargetResult[] {
  const used = targets.filter(({ kind, target }) =>
    wanted.some(filter => filter.kind === kind && searchFixtureHasWords(target, [filter.text]))
  );
  const last = used[0];
  if (last === undefined) return [];
  return [
    {
      session,
      match: { ...last, session_id: session.id, agent_name: session.agent_name },
      match_count: used.length,
      score: Date.parse(last.at),
    },
  ];
}

/** The answer of the daemon over a list of sessions, the best one first. */
export function searchSessionFixtures(
  sessions: readonly SearchableSession[],
  text: string,
  index: SessionSearchIndexSummary = READY
): SessionSearchResponse {
  const filters = searchFixtureFilters(text, sessions);
  const { words } = filters;
  const response: SessionSearchResponse = {
    index,
    query: { terms: words.map(word => ({ text: word })), filters: filters.read },
    sessions: [],
    messages: [],
    targets: [],
    truncated: { sessions: false, messages: false, targets: false },
  };
  if (filters.read.some(filter => filter.status !== "applied")) return response;
  const kept = sessions.filter(filters.hasSession);
  if (words.length === 0) {
    const targets = kept.flatMap(entry => targetResult(entry, filters));
    return { ...response, targets: targets.sort((left, right) => right.score - left.score) };
  }
  for (const [position, entry] of kept.entries()) {
    const score = kept.length - position;
    const title = entry.session.name ?? "";
    const matches =
      index.state === "unavailable"
        ? []
        : entry.messages.filter(
            message => filters.hasMessage(message) && searchFixtureHasWords(message.text, words)
          );
    if (filters.hasTitles && searchFixtureHasWords(title, words)) {
      response.sessions.push({
        session: entry.session,
        title_segments: searchFixtureSegments(title, words),
        ...titleMatch(entry, matches, words),
        match_count: matches.length,
        score,
      });
    } else if (matches.length > 0) {
      response.messages.push({
        session: entry.session,
        match: bestMatch(entry, matches, words),
        match_count: matches.length,
        score,
      });
    }
  }
  return response;
}

export interface SessionSearchHandlerOptions {
  readonly sessions?: readonly SearchableSession[];
  readonly index?: SessionSearchIndexSummary;
  /** The answer never comes. */
  readonly loading?: boolean;
  /** The daemon does not answer the search. */
  readonly failed?: boolean;
  /** A linked computer has a version without this route. */
  readonly olderComputers?: boolean;
}

const TITLES_ONLY: readonly SearchableSession[] = sessionFixtures.map(session => ({
  session,
  messages: [],
}));

/** `exclude` leaves out the flagged rows, `only` keeps them alone, and any other value keeps all. */
function inShelf(mode: string | null, flagged: boolean): boolean {
  if (mode === "only") return flagged;
  return mode !== "exclude" || !flagged;
}

export function sessionSearchHandler({
  sessions = TITLES_ONLY,
  index,
  loading = false,
  failed = false,
  olderComputers = false,
}: SessionSearchHandlerOptions = {}) {
  return compozyApiMock.get("/api/sessions/search", async ({ request }) => {
    const url = new URL(request.url);
    if (loading) await delay("infinite");
    if (failed) return HttpResponse.json({ error: "unavailable" }, { status: 503 });
    if (olderComputers && url.pathname.startsWith("/c/")) {
      return HttpResponse.json({ error: "not found" }, { status: 404 });
    }
    const project = url.searchParams.get("workspace_id");
    const scoped = sessions.filter(
      ({ session }) =>
        (project === null || session.workspace_id === project) &&
        inShelf(url.searchParams.get("archive"), session.archived_at != null) &&
        inShelf(url.searchParams.get("later"), session.later != null)
    );
    return HttpResponse.json(searchSessionFixtures(scoped, url.searchParams.get("q") ?? "", index));
  });
}
