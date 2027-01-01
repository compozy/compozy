import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { Stack, useRouter } from "expo-router";
import { useMemo, useState } from "react";

import { filterGroups } from "@/features/sessions/list/session-filter-options";
import { filteredComputers } from "@/features/sessions/list/session-list-filter";
import { selectedComputer } from "@/features/sessions/list/session-list-model";
import type { SessionAction } from "@/features/sessions/list/session-menu";
import { viewChoices } from "@/features/sessions/list/session-sections";
import { sessionParams, titledSessionParams } from "@/features/sessions/list/session-sheet-routes";
import type { ListedSession } from "@/features/sessions/list/session-threads";
import { useSessionListPreferences } from "@/features/sessions/list/session-view-store";
import { SessionsHeaderActions } from "@/features/sessions/list/sessions-header-actions";
import { SessionsList } from "@/features/sessions/list/sessions-list";
import { useSessionActions } from "@/features/sessions/list/use-session-actions";
import { useSessionSearch } from "@/features/sessions/list/use-session-search";
import { useFreshSessionsList, useSessionsList } from "@/features/sessions/list/use-sessions-list";
import { haptic } from "@/lib/haptics";
import { useNow } from "@/lib/use-now";
import { useThemeColor } from "@/theme/use-theme-color";

export default function SessionsRoute() {
  const locale = useLocale();
  const router = useRouter();
  const now = useNow();
  const { state: list, computers, refreshing, loadingMore, refresh, loadMore } = useSessionsList();
  useFreshSessionsList();
  const [search, setSearch] = useState("");
  // The list always opens with every session, as on the desktop.
  const [shelf, setShelf] = useState(false);
  const { view, filter, folds, setView, setFilter, setFolds } = useSessionListPreferences();
  const run = useSessionActions();
  const computerId = filter.facets.computer?.values[0];
  const { blocked, preferredId } = selectedComputer(computerId, computers, list);
  const found = useSessionSearch(list, filter, search, view);
  const groups = useMemo(
    () =>
      found.state.status === "ready"
        ? filterGroups(found.state.computers, filter, locale, blocked)
        : [],
    [found.state, filter, locale, blocked]
  );
  const choices = useMemo(
    () =>
      viewChoices(
        found.state.status === "ready" ? filteredComputers(found.state.computers, filter) : [],
        locale
      ),
    [found.state, filter, locale]
  );

  const newSession = () =>
    router.push({ pathname: "/new-session", params: preferredId ? { computer: preferredId } : {} });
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
              ready={found.state.status === "ready" && found.state.computers.length > 0}
              groups={groups}
              filter={filter}
              onFilterChange={setFilter}
              view={view}
              choices={choices}
              onViewChange={setView}
              shelf={shelf}
              onShelfChange={setShelf}
              onNewSession={newSession}
            />
          ),
        }}
      />
      <SessionsList
        state={found.state}
        blockedComputer={blocked}
        view={view}
        folds={folds}
        onFoldsChange={setFolds}
        filter={filter}
        search={search}
        searching={found.searching}
        shelf={shelf}
        onShelfChange={setShelf}
        now={now}
        refreshing={refreshing}
        loadingMore={loadingMore || found.loadingMore}
        onRefresh={() => void Promise.all([refresh(), found.refresh()])}
        onEndReached={() => void (found.active ? found.loadMore() : loadMore(computerId ?? null))}
        onOpen={open}
        onMenu={showMenu}
        onAction={act}
        onFilterChange={setFilter}
        onNewSession={newSession}
        onShowComputers={() => router.navigate("/computers")}
      />
    </>
  );
}
