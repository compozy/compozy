import {
  QueryClient,
  QueryClientContext,
  useQueries,
  type UseQueryResult,
} from "@tanstack/react-query";
import { useContext, useState } from "react";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useComputers, type ComputerPayload } from "@/systems/computers";

import { isRemoteSessionScopeDenied } from "../lib/session-list-computer-filter";
import {
  sessionSearchOptions,
  sessionSearchRequest,
  type OwnedSessionSearchMessage,
  type OwnedSessionSearchSession,
  type SessionSearchAnswer,
} from "../lib/session-search-options";
import type { SessionListFilters, SessionSearchIndexSummary, SessionSearchRequest } from "../types";
import {
  useRemoteSessionEviction,
  useUnlabeledCatalogDenialStore,
} from "./use-unlabeled-catalog-denial";

const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

/** Where a result came from. Absent on a row of this computer. */
export interface SessionSearchComputer {
  readonly id: ComputerId;
  readonly name: string;
  readonly offline: boolean;
}

export type SessionSearchSessionRow = OwnedSessionSearchSession & {
  readonly computer?: SessionSearchComputer;
};
export type SessionSearchMessageRow = OwnedSessionSearchMessage & {
  readonly computer?: SessionSearchComputer;
};

export interface SessionSearchResults {
  /** Sessions whose title, agent, branch or pull request matches. Best first. */
  readonly sessions: readonly SessionSearchSessionRow[];
  /** Sessions where only the messages match, one row each. Best first. */
  readonly messages: readonly SessionSearchMessageRow[];
  /** What the text was read as. Empty until the first answer. */
  readonly query: SessionSearchAnswer["query"];
  /** The state of the message index of this computer, or of the only one that was searched. */
  readonly index: SessionSearchIndexSummary | null;
  /** Names of the computers that can only search titles. */
  readonly olderComputers: readonly string[];
  /** One computer or more had more rows than it sent. */
  readonly truncated: boolean;
  /** The answer is on its way and there are no earlier rows to show. */
  readonly pending: boolean;
  /** The rows still answer an earlier text or scope. */
  readonly stale: boolean;
  /** No computer still owes an answer to this text. */
  readonly settled: boolean;
  /** The computer whose answer leads the search could not answer. */
  readonly failed: boolean;
}

export interface UseSessionSearchOptions {
  /** The text to search. Send the settled text of the field. Empty searches nothing. */
  readonly text: string;
  /** The scope on this computer. `null` leaves this computer out. */
  readonly local: SessionListFilters | null;
  /** The scope on a linked computer. `null` leaves that computer out. */
  readonly remote: ((computer: ComputerPayload) => SessionListFilters | null) | null;
}

interface SearchSource {
  readonly computer: SessionSearchComputer;
  readonly request: SessionSearchRequest;
  readonly enabled: boolean;
}

interface SourceAnswer {
  readonly computer: SessionSearchComputer;
  readonly answer: SessionSearchAnswer | undefined;
}

const NOTHING_HELD: readonly SourceAnswer[] = [];
const NO_QUERY: SessionSearchAnswer["query"] = { terms: [], filters: [] };
const LOCAL_SOURCE: SessionSearchComputer = {
  id: LOCAL_COMPUTER_ID,
  name: "",
  offline: false,
};

/**
 * Searches every connected computer and joins the answers by score.
 *
 * Each computer has its own query for each text, so a late answer to an earlier text stays in its
 * own cache entry. The rows on screen change only when the first computer answers the new text.
 */
export function useSessionSearch({
  text,
  local,
  remote,
}: UseSessionSearchOptions): SessionSearchResults {
  const contextClient = useContext(QueryClientContext);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const searching = text.trim() !== "";
  const computers = useComputers({ enabled: searching && remote !== null, passive: true });
  useRemoteSessionEviction(computers.enabledComputers, denialStore);
  const sources = searching
    ? searchSources(text, local, remote, computers.enabledComputers, id =>
        Boolean(denialStore?.isDenied(id))
      )
    : [];
  const queries = useQueries(
    {
      queries: sources.map(source => ({
        ...sessionSearchOptions(source.request, source.computer.id),
        enabled: source.enabled,
      })),
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );

  const answers = sources.map((source, index) => ({
    computer: source.computer,
    answer: queries[index]?.data,
  }));
  const ready = sources.map((source, index) => isReady(source, queries[index]));
  const answered = isAnswered(sources, queries, ready);
  const [held, setHeld] = useState(NOTHING_HELD);
  if (answered && !sameAnswers(held, answers)) setHeld(answers);
  const present = new Set(sources.map(source => source.computer.id));
  const shown = answered ? answers : held.filter(entry => present.has(entry.computer.id));
  const failed = queries[0]?.isError === true;
  const joined = joinAnswers(shown);
  const hasRows = joined.sessions.length > 0 || joined.messages.length > 0;

  return {
    ...joined,
    pending: !answered && !hasRows,
    stale: !answered && hasRows,
    settled: ready.every(Boolean) && !failed,
    failed,
  };
}

function searchSources(
  text: string,
  local: SessionListFilters | null,
  remote: UseSessionSearchOptions["remote"],
  computers: readonly ComputerPayload[],
  isDenied: (computerId: ComputerId) => boolean
): SearchSource[] {
  const sources: SearchSource[] = [];
  if (local !== null) {
    sources.push({
      computer: LOCAL_SOURCE,
      request: sessionSearchRequest(text, local),
      enabled: true,
    });
  }
  if (remote === null) return sources;
  for (const computer of computers) {
    // A denied computer keeps its cached rows until the eviction runs, so it gets no observer.
    if (isRemoteSessionScopeDenied(computer) || isDenied(computer.id)) continue;
    const filters = remote(computer);
    if (filters === null) continue;
    const connected = computer.status === "connected";
    sources.push({
      computer: { id: computer.id, name: computer.name, offline: !connected },
      request: sessionSearchRequest(text, filters),
      enabled: connected,
    });
  }
  return sources;
}

type SearchQuery = UseQueryResult<SessionSearchAnswer>;

/** A computer that is not connected has nothing to wait for. */
function isReady(source: SearchSource, query: SearchQuery | undefined): boolean {
  return !source.enabled || query?.isSuccess === true || query?.isError === true;
}

/** This computer answers for the new text. Without it, the first linked one that has rows does. */
function isAnswered(
  sources: readonly SearchSource[],
  queries: readonly SearchQuery[],
  ready: readonly boolean[]
): boolean {
  const first = sources[0];
  if (first !== undefined && !isRemoteComputerId(first.computer.id)) return ready[0] === true;
  return queries.some(query => query.isSuccess) || ready.every(Boolean);
}

function sameAnswers(left: readonly SourceAnswer[], right: readonly SourceAnswer[]): boolean {
  return (
    left.length === right.length &&
    left.every(
      (entry, index) =>
        entry.computer.id === right[index]?.computer.id && entry.answer === right[index]?.answer
    )
  );
}

function joinAnswers(
  answers: readonly SourceAnswer[]
): Pick<
  SessionSearchResults,
  "sessions" | "messages" | "query" | "index" | "olderComputers" | "truncated"
> {
  const sessions: SessionSearchSessionRow[] = [];
  const messages: SessionSearchMessageRow[] = [];
  const olderComputers: string[] = [];
  const received = answers.flatMap(({ computer, answer }) =>
    answer === undefined ? [] : [{ computer, answer }]
  );
  for (const { computer, answer } of received) {
    const owner = isRemoteComputerId(computer.id) ? { computer } : {};
    sessions.push(...answer.sessions.map(row => ({ ...row, ...owner })));
    messages.push(...answer.messages.map(row => ({ ...row, ...owner })));
    if (answer.index === null) olderComputers.push(computer.name);
  }
  // Array sort is stable: with equal scores, this computer comes first.
  sessions.sort((left, right) => right.score - left.score);
  messages.sort((left, right) => right.score - left.score);
  const first = received[0]?.answer;
  return {
    sessions,
    messages,
    query: first?.query ?? NO_QUERY,
    index: first?.index ?? null,
    olderComputers,
    truncated: received.some(({ answer }) => answer.truncated),
  };
}
