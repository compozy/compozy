import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import { useComputers } from "@/systems/computers";

import { sessionRowKey } from "../lib/session-row-ref";
import { sessionSearchOptions } from "../lib/session-search-options";
import {
  joinAnswers,
  NOOP_QUERY_CLIENT,
  searchSources,
  type SessionSearchResults,
  type UseSessionSearchOptions,
} from "./use-session-search";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

/** What one of several texts would find. */
export interface SessionSearchCount extends Pick<
  SessionSearchResults,
  "sessions" | "messages" | "targets" | "query"
> {
  /** The number of sessions. `null` until every computer answers. */
  readonly count: number | null;
  /** There can be more sessions than the count: an answer is cut, incomplete or absent. */
  readonly truncated: boolean;
}

export interface UseSessionSearchCountsOptions extends Omit<UseSessionSearchOptions, "text"> {
  /** The texts to compare. An empty one has no count. */
  readonly texts: readonly string[];
}

/**
 * Searches several texts at a time, for a list of filter values with what each one leaves. An
 * answer goes to the same entry as the search of that text, so an accepted value shows at once.
 */
export function useSessionSearchCounts({
  texts,
  local,
  remote,
}: UseSessionSearchCountsOptions): ReadonlyMap<string, SessionSearchCount> {
  const contextClient = useContext(QueryClientContext);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const wanted = texts.filter(text => text !== "");
  // The list changes with each letter of the value. The searches wait until the letters stop.
  const settled = useDebouncedValue(JSON.stringify(wanted));
  const searched = JSON.parse(settled) as string[];
  const computers = useComputers({
    enabled: searched.length > 0 && remote !== null,
    passive: true,
  });
  const sources = searched.flatMap(text =>
    searchSources(text, local, remote, computers.enabledComputers, id =>
      Boolean(denialStore?.isDenied(id))
    ).map(source => ({ ...source, text }))
  );
  const queries = useQueries(
    {
      queries: sources.map(source => ({
        ...sessionSearchOptions(source.request, source.computer.id),
        enabled: source.enabled,
      })),
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );
  return new Map(
    searched.map(text => {
      const asked = sources.flatMap((source, index) =>
        source.text === text ? [{ ...source, query: queries[index] }] : []
      );
      const waiting = asked.some(({ enabled, query }) => enabled && query?.isPending !== false);
      const answers = asked.map(({ computer, query }) => ({
        computer,
        answer: query?.data,
        failed: query?.isError === true,
      }));
      const answered = !waiting && answers.some(({ answer }) => answer !== undefined);
      return [text, countOf(joinAnswers(answers), answered)] as const;
    })
  );
}

function countOf(joined: ReturnType<typeof joinAnswers>, answered: boolean): SessionSearchCount {
  const { sessions, messages, targets, query, index } = joined;
  // A session can have a message and a use, and it is still one session of its computer.
  const found = new Set(
    [...sessions, ...messages, ...targets].map(({ session, computer }) =>
      sessionRowKey({ sessionId: session.id, computerId: computer?.id })
    )
  );
  return {
    sessions,
    messages,
    targets,
    query,
    truncated:
      joined.truncated ||
      joined.incompleteComputers.length > 0 ||
      joined.olderComputers.length > 0 ||
      (index !== null && index.state !== "ready"),
    count: answered ? found.size : null,
  };
}
