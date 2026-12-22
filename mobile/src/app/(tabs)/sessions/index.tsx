import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useMemo, useState } from "react";

import {
  NO_FILTER,
  filterGroups,
  toggleFilter,
  type FilterFacet,
  type SessionListFilter,
} from "@/features/sessions/list/session-list-filter";
import type { SessionAction } from "@/features/sessions/list/session-menu";
import { sessionParams, titledSessionParams } from "@/features/sessions/list/session-sheet-routes";
import type { ListedSession } from "@/features/sessions/list/session-threads";
import { SessionsHeaderActions } from "@/features/sessions/list/sessions-header-actions";
import { SessionsList } from "@/features/sessions/list/sessions-list";
import { useSessionActions } from "@/features/sessions/list/use-session-actions";
import { useSessionSearch } from "@/features/sessions/list/use-session-search";
import { useSessionsList } from "@/features/sessions/list/use-sessions-list";
import { haptic } from "@/lib/haptics";
import { useNow } from "@/lib/use-now";
import { useThemeColor } from "@/theme/use-theme-color";

/** M4. `computer` filters the list. The Computers tab opens it with one (US-009.AC-2). */
export default function SessionsRoute() {
  const locale = useLocale();
  const router = useRouter();
  const params = useLocalSearchParams<{ computer?: string }>();
  const now = useNow();
  const { state: list, refreshing, loadingMore, refresh, loadMore } = useSessionsList();
  const [facets, setFacets] = useState(NO_FILTER);
  const [search, setSearch] = useState("");
  const run = useSessionActions();

  // A computer that left the account, or that refuses this phone, is not in the list.
  const computerId =
    list.status === "ready" &&
    list.computers.some(({ computer }) => computer.computer.id === params.computer)
      ? params.computer
      : undefined;
  const filter = useMemo<SessionListFilter>(
    () => ({ ...facets, computer: computerId ? [computerId] : [] }),
    [facets, computerId]
  );
  const found = useSessionSearch(list, filter, search);
  const groups = useMemo(
    () =>
      found.state.status === "ready" ? filterGroups(found.state.computers, filter, locale) : [],
    [found.state, filter, locale]
  );

  const setFilter = (next: SessionListFilter) => {
    setFacets(next);
    router.setParams({ computer: next.computer[0] });
  };
  const toggle = (facet: FilterFacet, value: string) =>
    setFilter(toggleFilter(filter, facet, value));
  const newSession = () =>
    router.push({ pathname: "/new-session", params: computerId ? { computer: computerId } : {} });
  const open = (row: ListedSession) =>
    router.push({ pathname: "/session", params: titledSessionParams(row) });
  const showMenu = (row: ListedSession) => {
    haptic("selection");
    router.push({ pathname: "/session-actions", params: sessionParams(row.ref) });
  };
  const act = (action: SessionAction, row: ListedSession) => {
    if (action === "open") open(row);
    else void run(action, row);
  };

  const field = useThemeColor("surface-2");
  const text = useThemeColor("foreground");
  const hint = useThemeColor("muted-foreground");

  return (
    <>
      <Stack.Screen
        options={{
          headerSearchBarOptions: {
            placeholder: m.mobile_list_search_sessions({}, { locale }),
            cancelButtonText: m.mobile_list_cancel({}, { locale }),
            autoCapitalize: "none",
            // The field stays under the title, as on the desktop list.
            placement: "stacked",
            hideWhenScrolling: false,
            barTintColor: field,
            tintColor: text,
            textColor: text,
            hintTextColor: hint,
            headerIconColor: text,
            onChangeText: ({ nativeEvent }) => setSearch(nativeEvent.text),
            onCancelButtonPress: () => setSearch(""),
            onClose: () => setSearch(""),
          },
          headerRight: () => (
            <SessionsHeaderActions
              groups={groups}
              filter={filter}
              onToggleFilter={toggle}
              onClearFilter={() => setFilter(NO_FILTER)}
              onNewSession={newSession}
            />
          ),
        }}
      />
      <SessionsList
        state={found.state}
        filter={filter}
        search={search}
        searching={found.searching}
        now={now}
        refreshing={refreshing}
        loadingMore={loadingMore || found.loadingMore}
        onRefresh={() => void Promise.all([refresh(), found.refresh()])}
        onEndReached={() => void (found.active ? found.loadMore() : loadMore(computerId ?? null))}
        onOpen={open}
        onMenu={showMenu}
        onAction={act}
        onToggleFilter={toggle}
        onClearFilter={() => setFilter(NO_FILTER)}
        onNewSession={newSession}
        onShowComputers={() => router.navigate("/computers")}
      />
    </>
  );
}
