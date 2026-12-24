/** The list of cases for one address: pages read from the daemon, the search text and the filters. */
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import type { Filter } from "@compozy/ui";

import { useProfileReadScope, type ProfileOwner } from "@/systems/profiles";

import type { CaseListSearch } from "../lib/case-search";
import { stageOf } from "../lib/case-search";
import { searchFromChips } from "../lib/list-filters";
import {
  casesListOptions,
  casesNewerOptions,
  casesNowOptions,
  casesQuery,
} from "../lib/query-options";
import type { CaseSummary } from "../types";

const TYPING_MS = 300;

const withoutProfile = ({ profile: _profile, ...rest }: CaseListSearch) => rest;
const withoutQ = ({ q: _q, ...rest }: CaseListSearch) => rest;

export interface CaseListModel {
  search: CaseListSearch;
  rows: readonly CaseSummary[];
  /** The profile of a row, only while the list shows every profile. */
  ownerOf: (row: CaseSummary) => ProfileOwner | null;
  /** From the daemon, for the whole query. `null` until the first page arrives. */
  total: number | null;
  noWorkTotal: number;
  /** The list also shows signals with no work started. */
  showsNoWork: boolean;
  loading: boolean;
  /** The last read failed. Rows read before it stay on screen. */
  failed: boolean;
  retrying: boolean;
  readAt: number;
  hasMore: boolean;
  loadMore: () => void;
  retry: () => void;
  /** Cases that changed or left the list after the rows were read, counted by the daemon. Nothing moved yet. */
  newCount: number;
  showNew: () => void;
  text: string;
  setText: (text: string) => void;
  setFilters: (filters: Filter<string>[]) => void;
  toggleNoWork: () => void;
  clear: () => void;
}

export function useCaseList(
  address: CaseListSearch,
  onSearch: (next: CaseListSearch) => void,
  /** The stream reported a change or a new connection since the list opened. */
  changed = false
): CaseListModel {
  // A period counts back from when the list opened, so the query, and its pages, hold still.
  const [openedAt] = useState(() => Date.now());
  const scope = useProfileReadScope();
  // One profile on screen is already the answer, so a profile in the address says nothing more.
  const search = scope.aggregate ? address : withoutProfile(address);
  const read = casesQuery(search, openedAt, scope.params);
  const query = useInfiniteQuery(casesListOptions(read));
  const [text, setTextState] = useState(search.q ?? "");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    []
  );

  const first = query.data?.pages[0];
  const rows = query.data?.pages.flatMap(page => page.cases) ?? [];
  // The newest change the rows know, on the daemon's own clock.
  const latest = rows.reduce((high, row) => Math.max(high, Date.parse(row.updated_at)), 0);
  const newer = useQuery({
    ...casesNewerOptions(read, latest ? new Date(latest + 1).toISOString() : ""),
    enabled: changed && latest > 0,
  });
  const current = useQuery({ ...casesNowOptions(read), enabled: changed && latest > 0 });
  // Cases on screen that no longer match, such as a finished one in a list of work in progress.
  const gone = first && current.data ? Math.max(0, first.total - current.data.total) : 0;
  const commit = (next: CaseListSearch) => {
    if (timer.current) clearTimeout(timer.current);
    onSearch(next);
  };

  return {
    search,
    rows,
    ownerOf: ({ profile_id, profile_name, ...row }) =>
      scope.aggregate && profile_id && profile_name
        ? scope.ownerOf({ ...row, profile_id, profile_name })
        : null,
    total: first ? first.total : null,
    noWorkTotal: first?.no_work_total ?? 0,
    showsNoWork: stageOf(search) !== "worked",
    loading: query.isPending,
    failed: query.isError,
    retrying: query.isFetching,
    readAt: query.dataUpdatedAt,
    hasMore: query.hasNextPage,
    loadMore: () => {
      if (query.hasNextPage && !query.isFetchingNextPage && !query.isError) {
        void query.fetchNextPage();
      }
    },
    retry: () => void query.refetch(),
    newCount: (newer.data?.total ?? 0) + gone,
    showNew: () => void query.refetch(),
    text,
    setText: value => {
      setTextState(value);
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => {
        const q = value.trim();
        onSearch(q ? { ...search, q } : withoutQ(search));
      }, TYPING_MS);
    },
    setFilters: filters => commit(searchFromChips(filters, search)),
    toggleNoWork: () => {
      const { stage: _stage, ...rest } = search;
      // Searching already covers every signal, so hiding them needs the stage spelled out.
      const showing = stageOf(search) !== "worked";
      if (showing) commit(search.q ? { ...rest, stage: "worked" } : rest);
      else commit({ ...rest, stage: "all" });
    },
    clear: () => {
      setTextState("");
      commit({});
    },
  };
}
