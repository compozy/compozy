import {
  QueryClient,
  QueryClientContext,
  useQueries,
  type UseQueryResult,
} from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useContext, useState } from "react";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useComputers, type ComputerPayload } from "@/systems/computers";

import { isRemoteSessionScopeDenied } from "../lib/session-list-computer-filter";
import {
  isSearchRefusal,
  sessionSearchOptions,
  sessionSearchRequest,
  type OwnedSessionSearchMessage,
  type OwnedSessionSearchSession,
  type OwnedSessionSearchTarget,
  type SessionSearchAnswer,
  type SessionSearchTruncation,
} from "../lib/session-search-options";
import { sessionSearchRemovalStore } from "../lib/session-search-removal";
import type { SessionListFilters, SessionSearchIndexSummary, SessionSearchRequest } from "../types";
import {
  useRemoteSessionEviction,
  useUnlabeledCatalogDenialStore,
} from "./use-unlabeled-catalog-denial";

export const NOOP_QUERY_CLIENT = new QueryClient({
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
export type SessionSearchTargetRow = OwnedSessionSearchTarget & {
  readonly computer?: SessionSearchComputer;
};

/** A computer whose answer is not complete, beside the one that `index` is about. */
export interface SessionSearchIncompleteComputer {
  readonly id: ComputerId;
  readonly name: string;
  /** The state of its message index. `null`: it did not answer. */
  readonly index: SessionSearchIndexSummary | null;
}

export interface SessionSearchResults {
  /** Sessions whose title, agent, branch or pull request matches. Best first. */
  readonly sessions: readonly SessionSearchSessionRow[];
  /** Sessions where only the messages match, one row each. Best first. */
  readonly messages: readonly SessionSearchMessageRow[];
  /** Sessions that used the file or the command of a filter. Best first. */
  readonly targets: readonly SessionSearchTargetRow[];
  /** What the text was read as. Empty until the first answer. */
  readonly query: SessionSearchAnswer["query"];
  /**
   * The state of the message index of this computer, or of the only one that was searched. It is
   * `unavailable` when that computer did not answer.
   */
  readonly index: SessionSearchIndexSummary | null;
  /** Names of the computers that can only search titles. */
  readonly olderComputers: readonly string[];
  /** The other connected computers that miss some sessions or did not answer. */
  readonly incompleteComputers: readonly SessionSearchIncompleteComputer[];
  /** One computer or more had more rows than it sent. */
  readonly truncated: boolean;
  /** The same for each group. */
  readonly truncatedGroups: SessionSearchTruncation;
  /** The answer is on its way and there are no earlier rows to show. */
  readonly pending: boolean;
  /** The rows still answer an earlier text or scope. */
  readonly stale: boolean;
  /** No computer still owes an answer to this text. */
  readonly settled: boolean;
  /** The computer whose answer leads the search could not answer. */
  readonly failed: boolean;
  /** It failed because the search route does not take the request, so its index is not the reason. */
  readonly refused: boolean;
  /** Asks the computers whose last request failed again. */
  retry(): void;
}

/**
 * What to search on one computer. `null` leaves it out. A list has one request for each entry: the
 * id of a label belongs to one profile, so a label filter over several profiles needs one each.
 */
export type SessionSearchScope = SessionListFilters | readonly SessionListFilters[] | null;

export interface UseSessionSearchOptions {
  /** The text to search. Send the settled text of the field. Empty searches nothing. */
  readonly text: string;
  readonly badge?: string;
  readonly local: SessionSearchScope;
  readonly remote: ((computer: ComputerPayload) => SessionSearchScope) | null;
}

export interface SearchSource {
  readonly computer: SessionSearchComputer;
  readonly request: SessionSearchRequest;
  readonly enabled: boolean;
}

export interface SourceAnswer {
  readonly computer: SessionSearchComputer;
  /** Absent until the first answer, and while the last request failed. */
  readonly answer: SessionSearchAnswer | undefined;
  /** The last request to this computer failed. */
  readonly failed: boolean;
}

/** The last complete answers, with the sessions that they searched. */
interface HeldAnswers {
  readonly population: string;
  readonly answers: readonly SourceAnswer[];
}

const NOTHING_HELD: HeldAnswers = { population: "", answers: [] };
const NO_ANSWERS: readonly SourceAnswer[] = [];
const NO_QUERY: SessionSearchAnswer["query"] = { terms: [], filters: [] };
const NO_INDEX: SessionSearchIndexSummary = {
  state: "unavailable",
  indexed_sessions: 0,
  total_sessions: 0,
};
const LOCAL_SOURCE: SessionSearchComputer = {
  id: LOCAL_COMPUTER_ID,
  name: "",
  offline: false,
};

function isScopeList(scope: SessionSearchScope): scope is readonly SessionListFilters[] {
  return Array.isArray(scope);
}

function scopeRequests(text: string, scope: SessionSearchScope): SessionSearchRequest[] {
  if (scope === null) return [];
  return (isScopeList(scope) ? scope : [scope]).map(filters => sessionSearchRequest(text, filters));
}

/**
 * Searches every connected computer and joins the answers by score.
 *
 * Each computer has its own query for each text, so a late answer to an earlier text stays in its
 * own cache entry. The rows on screen change only when the first computer answers the new text, and
 * they never stay for another project, profile or set of computers.
 */
export function useSessionSearch({
  text,
  badge,
  local,
  remote,
}: UseSessionSearchOptions): SessionSearchResults {
  const contextClient = useContext(QueryClientContext);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const searching = text.trim() !== "";
  const computers = useComputers({ enabled: searching && remote !== null, passive: true });
  useRemoteSessionEviction(computers.enabledComputers, denialStore);
  const scoped = searching
    ? searchSources(text, local, remote, computers.enabledComputers, id =>
        Boolean(denialStore?.isDenied(id))
      )
    : [];
  const sources = badge
    ? scoped.map(source => ({ ...source, request: { ...source.request, badge } }))
    : scoped;
  const queries = useQueries(
    {
      queries: sources.map(source => ({
        ...sessionSearchOptions(source.request, source.computer.id),
        enabled: source.enabled,
      })),
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );

  const answers = sources.map((source, index) => sourceAnswer(source, queries[index]));
  const ready = sources.map((source, index) => isReady(source, queries[index]));
  const answered = isAnswered(sources, queries, ready);
  const shown = useShownAnswers(sources, answers, answered);
  const failed = answers.some(
    entry => entry.failed && entry.computer.id === sources[0]?.computer.id
  );
  const refusals = new Set(
    sources.flatMap(({ computer }, index) =>
      isSearchRefusal(queries[index]?.error) ? [computer.id] : []
    )
  );
  const refused = sources[0] !== undefined && refusals.has(sources[0].computer.id);
  const joined = joinAnswers(shown);
  const hasRows =
    joined.sessions.length > 0 || joined.messages.length > 0 || joined.targets.length > 0;

  return {
    ...joined,
    // The refusal already speaks for every computer that does not take the same text.
    incompleteComputers: refused
      ? joined.incompleteComputers.filter(({ id }) => !refusals.has(id))
      : joined.incompleteComputers,
    pending: !answered && !hasRows,
    stale: !answered && hasRows,
    settled: ready.every(Boolean) && !failed,
    failed,
    refused,
    retry: () => {
      for (const query of queries) if (query.isError) void query.refetch();
    },
  };
}

/** The new answers, or the last ones of the same sessions while the new ones come. */
function useShownAnswers(
  sources: readonly SearchSource[],
  answers: readonly SourceAnswer[],
  answered: boolean
): readonly SourceAnswer[] {
  const removals = useSelector(sessionSearchRemovalStore, state => state.context.count);
  const population = searchedPopulation(sources, removals);
  const [held, setHeld] = useState(NOTHING_HELD);
  const same = held.population === population;
  if (answered) {
    if (!same || !sameAnswers(held.answers, answers)) setHeld({ population, answers });
    return answers;
  }
  return same ? held.answers : NO_ANSWERS;
}

export function searchSources(
  text: string,
  local: SessionSearchScope,
  remote: UseSessionSearchOptions["remote"],
  computers: readonly ComputerPayload[],
  isDenied: (computerId: ComputerId) => boolean
): SearchSource[] {
  const sources: SearchSource[] = scopeRequests(text, local).map(request => ({
    computer: LOCAL_SOURCE,
    request,
    enabled: true,
  }));
  if (remote === null) return sources;
  for (const computer of computers) {
    // A denied computer keeps its cached rows until the eviction runs, so it gets no observer.
    if (isRemoteSessionScopeDenied(computer) || isDenied(computer.id)) continue;
    const connected = computer.status === "connected";
    const owner = { id: computer.id, name: computer.name, offline: !connected };
    for (const request of scopeRequests(text, remote(computer))) {
      sources.push({ computer: owner, request, enabled: connected });
    }
  }
  return sources;
}

/**
 * The sessions that the sources search, without the text. Earlier rows can stay only for the same
 * ones, and only while no removal took a message from them.
 */
function searchedPopulation(sources: readonly SearchSource[], removals: number): string {
  return JSON.stringify([
    removals,
    sources.map(({ computer, request }) => [computer.id, { ...request, q: undefined }]),
  ]);
}

type SearchQuery = UseQueryResult<SessionSearchAnswer>;

/**
 * What a computer gives to the joined results. After a failed refresh the cache still has the
 * earlier answer, but the note says that the computer did not answer, so its rows must not stay.
 */
export function sourceAnswer(
  { computer }: SearchSource,
  query: SearchQuery | undefined
): SourceAnswer {
  const failed = query?.isError === true;
  return { computer, answer: failed ? undefined : query?.data, failed };
}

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
  if (first !== undefined && !isRemoteComputerId(first.computer.id)) {
    return sources.every(
      (source, index) => source.computer.id !== first.computer.id || ready[index] === true
    );
  }
  return queries.some(query => query.isSuccess) || ready.every(Boolean);
}

function sameAnswers(left: readonly SourceAnswer[], right: readonly SourceAnswer[]): boolean {
  return (
    left.length === right.length &&
    left.every(
      (entry, index) =>
        entry.computer.id === right[index]?.computer.id &&
        entry.answer === right[index]?.answer &&
        entry.failed === right[index]?.failed
    )
  );
}

/** The computer that `index` is about: this one, or the only one. The others need their name. */
function unnamedComputer(answers: readonly SourceAnswer[]): ComputerId | null {
  const first = answers[0]?.computer.id;
  if (first === undefined) return null;
  const alone = answers.every(({ computer }) => computer.id === first);
  return alone || !isRemoteComputerId(first) ? first : null;
}

const INDEX_SEVERITY: Readonly<Record<SessionSearchIndexSummary["state"], number>> = {
  ready: 0,
  building: 1,
  degraded: 2,
  unavailable: 3,
};

/** One index for two profiles of a computer: the worst state, and the sessions of both. */
function joinIndexParts(
  left: SessionSearchIndexSummary | undefined,
  right: SessionSearchIndexSummary
): SessionSearchIndexSummary {
  if (left === undefined) return right;
  return {
    state: INDEX_SEVERITY[right.state] > INDEX_SEVERITY[left.state] ? right.state : left.state,
    indexed_sessions: left.indexed_sessions + right.indexed_sessions,
    total_sessions: left.total_sessions + right.total_sessions,
  };
}

/** What the answers of each computer lack. A computer has one answer for each profile. */
function joinIndexes(
  answers: readonly SourceAnswer[]
): Pick<SessionSearchResults, "index" | "incompleteComputers"> {
  const unnamed = unnamedComputer(answers);
  const indexes = new Map<ComputerId, SessionSearchIndexSummary>();
  const incomplete = new Map<ComputerId, SessionSearchIncompleteComputer>();
  for (const { computer, answer, failed } of answers) {
    const { id, name } = computer;
    const part = failed ? NO_INDEX : answer?.index;
    if (!part) continue;
    const index = joinIndexParts(indexes.get(id), part);
    indexes.set(id, index);
    if (id === unnamed || index.state === "ready") continue;
    const silent = failed || incomplete.get(id)?.index === null;
    incomplete.set(id, { id, name, index: silent ? null : index });
  }
  return {
    index: unnamed === null ? null : (indexes.get(unnamed) ?? null),
    incompleteComputers: [...incomplete.values()],
  };
}

function joinTruncation(
  answers: readonly SessionSearchAnswer[]
): Pick<SessionSearchResults, "truncated" | "truncatedGroups"> {
  const truncatedGroups = {
    sessions: answers.some(({ truncated }) => truncated.sessions),
    messages: answers.some(({ truncated }) => truncated.messages),
    targets: answers.some(({ truncated }) => truncated.targets),
  };
  return { truncated: Object.values(truncatedGroups).includes(true), truncatedGroups };
}

export function joinAnswers(
  answers: readonly SourceAnswer[]
): Omit<SessionSearchResults, "pending" | "stale" | "settled" | "failed" | "refused" | "retry"> {
  const sessions: SessionSearchSessionRow[] = [];
  const messages: SessionSearchMessageRow[] = [];
  const targets: SessionSearchTargetRow[] = [];
  const olderComputers = new Set<string>();
  const received = answers.flatMap(({ computer, answer }) =>
    answer === undefined ? [] : [{ computer, answer }]
  );
  for (const { computer, answer } of received) {
    const owner = isRemoteComputerId(computer.id) ? { computer } : {};
    sessions.push(...answer.sessions.map(row => ({ ...row, ...owner })));
    messages.push(...answer.messages.map(row => ({ ...row, ...owner })));
    targets.push(...answer.targets.map(row => ({ ...row, ...owner })));
    if (answer.index === null) olderComputers.add(computer.name);
  }
  // Array sort is stable: with equal scores, this computer comes first.
  sessions.sort((left, right) => right.score - left.score);
  messages.sort((left, right) => right.score - left.score);
  targets.sort((left, right) => right.score - left.score);
  return {
    ...joinIndexes(answers),
    ...joinTruncation(received.map(({ answer }) => answer)),
    sessions,
    messages,
    targets,
    query: joinQueries(received.map(({ answer }) => answer.query)),
    olderComputers: [...olderComputers],
  };
}

/**
 * What the text was read as. A project or an agent can exist on one computer only, so a filter that
 * one of them applied is not an unknown one.
 */
function joinQueries(
  queries: readonly SessionSearchAnswer["query"][]
): SessionSearchAnswer["query"] {
  const [first = NO_QUERY, ...others] = queries;
  if (others.length === 0 || first.filters.every(filter => filter.status === "applied")) {
    return first;
  }
  const applied = new Set(
    others.flatMap(query =>
      query.filters.flatMap(filter =>
        filter.status === "applied" ? [`${filter.key}:${filter.value}`] : []
      )
    )
  );
  return {
    ...first,
    filters: first.filters.map(filter =>
      applied.has(`${filter.key}:${filter.value}`)
        ? { ...filter, status: "applied" as const }
        : filter
    ),
  };
}
