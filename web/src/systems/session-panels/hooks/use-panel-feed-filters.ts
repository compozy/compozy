import { useEffect, useRef, useState } from "react";

import {
  FEED_EVENT,
  FEED_SEARCH_DEBOUNCE_MS,
  feedAuthors,
  feedFilterFor,
  feedFilterGroups,
  type FeedFilterOption,
} from "../lib/panel-feed";
import type { PanelBlock } from "../types";

export type PanelFeedSend = (handler: string, payload: Record<string, unknown>) => void;

export interface PanelFeedFilters {
  /** Filters that name a member: avatar chips. */
  members: readonly FeedFilterOption[];
  /** Every other filter: the kind menu. */
  kinds: readonly FeedFilterOption[];
  searchable: boolean;
  member: string | null;
  kind: string | null;
  query: string;
  searchOpen: boolean;
  filtering: boolean;
  selectMember: (id: string | null) => void;
  selectKind: (id: string | null) => void;
  selectEveryone: () => void;
  /** An author or a mention selects the filter that names it, or clears it. */
  selectName: (name: string) => void;
  setQuery: (query: string) => void;
  openSearch: () => void;
  closeSearch: () => void;
  clearFilters: () => void;
  resetFilters: () => void;
}

/**
 * The feed's filter row state (US-021 AC-3): one member and one kind at a time, and a search.
 * Each change is a program event; the program answers with the matching items.
 */
export function usePanelFeedFilters(block: PanelBlock, send: PanelFeedSend): PanelFeedFilters {
  const filters = block.filters ?? [];
  const [member, setMember] = useState<string | null>(null);
  const [kind, setKind] = useState<string | null>(null);
  const [query, setQueryState] = useState("");
  const [searchOpen, setSearchOpen] = useState(false);
  const searchTimer = useRef<number | undefined>(undefined);

  // A member filter keeps its chip while the program shows only that member's items.
  const seen = feedAuthors(block.items ?? []);
  const [authors, setAuthors] = useState<readonly string[]>(seen);
  const known = new Set(authors);
  const unseen = seen.filter(author => !known.has(author));
  if (unseen.length > 0) setAuthors([...authors, ...unseen]);
  const { members, kinds } = feedFilterGroups(filters, authors);

  useEffect(() => {
    const timer = searchTimer;
    return () => window.clearTimeout(timer.current);
  }, []);

  const sendFilters = (nextMember: string | null, nextKind: string | null) => {
    setMember(nextMember);
    setKind(nextKind);
    send(FEED_EVENT.filter, { filters: [nextMember, nextKind].filter(id => id !== null) });
  };

  const sendQuery = (next: string) => {
    window.clearTimeout(searchTimer.current);
    setQueryState(next);
    if (next === "") {
      send(FEED_EVENT.search, { query: "" });
      return;
    }
    searchTimer.current = window.setTimeout(
      () => send(FEED_EVENT.search, { query: next.trim() }),
      FEED_SEARCH_DEBOUNCE_MS
    );
  };

  const clearQuery = () => {
    window.clearTimeout(searchTimer.current);
    if (query === "") return;
    setQueryState("");
    send(FEED_EVENT.search, { query: "" });
  };

  const resetFilters = () => {
    window.clearTimeout(searchTimer.current);
    setMember(null);
    setKind(null);
    setQueryState("");
    setSearchOpen(false);
  };

  const isMember = (id: string) => members.some(filter => filter.id === id);
  return {
    members,
    kinds,
    searchable: block.search === true,
    member,
    kind,
    query,
    searchOpen: searchOpen || query !== "",
    filtering: member !== null || kind !== null || query.trim() !== "",
    selectMember: id => sendFilters(id, kind),
    selectKind: id => sendFilters(member, id),
    selectEveryone: () => {
      if (member !== null || kind !== null) sendFilters(null, null);
    },
    selectName: name => {
      const id = feedFilterFor(filters, name);
      if (id === null) return;
      if (isMember(id)) sendFilters(member === id ? null : id, kind);
      else sendFilters(member, kind === id ? null : id);
    },
    setQuery: sendQuery,
    openSearch: () => setSearchOpen(true),
    closeSearch: () => {
      clearQuery();
      setSearchOpen(false);
    },
    resetFilters,
    clearFilters: () => {
      resetFilters();
      if (member !== null || kind !== null) {
        send(FEED_EVENT.filter, { filters: [], ...(query !== "" ? { query: "" } : {}) });
      } else if (query !== "") {
        send(FEED_EVENT.search, { query: "" });
      }
    },
  };
}
