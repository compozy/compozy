"use client";

import { useSelector, useStore } from "@xstate/store-react";

import type { ProviderUsagePeriod } from "../lib/limits";
import {
  buildProviderUsageGroups,
  filterProviderUsageGroups,
  PROVIDER_USAGE_ALL_TAB,
  providerUsageTabs,
} from "../lib/groups";
import { unreachablePinId } from "../lib/tray";
import {
  partitionProviderUsageRows,
  providerUsageRowNames,
  type ProviderUsageViewModel,
} from "../lib/view-model";
import {
  providerUsageViewLogic,
  type ProviderUsageView,
} from "../stores/provider-usage-view-store";

import { useProviderUsagePreferences } from "./use-provider-usage-preferences";

/** What one open panel shows: the live rows through the operator's filters and preferences. */
export function useProviderUsagePanelModel(viewModel: ProviderUsageViewModel | null) {
  const store = useStore(providerUsageViewLogic);
  const view = useSelector(store, ({ context }) => context);
  const proxy = viewModel?.proxy ?? null;
  // While the accounts are hidden the panel has no tabs and no search, so it shows every row.
  const whole = proxy?.state === "hidden";
  const query = whole ? null : view.query;
  const preferences = useProviderUsagePreferences(viewModel?.profileId ?? "");
  const { measured, quiet } = partitionProviderUsageRows(viewModel?.rows ?? []);
  const names = providerUsageRowNames(viewModel?.rows ?? [], preferences.namesHidden);
  const groups = buildProviderUsageGroups(measured, {
    ...preferences,
    beside: proxy !== null,
  });
  // The provider of the open tab can leave while the panel is open.
  const known = !whole && groups.some(group => group.family === view.tab);
  const tab = known ? view.tab : PROVIDER_USAGE_ALL_TAB;
  const shown = filterProviderUsageGroups(groups, { tab, query: query ?? "", names });
  return {
    ...view,
    ...preferences,
    proxy,
    query,
    tab,
    tabs: providerUsageTabs(groups),
    shown,
    quiet,
    names,
    total: measured.length,
    // Before the first reading no row is there, so none is missing.
    unreachablePinId: viewModel && unreachablePinId(viewModel.rows, preferences.pinnedId),
    setTab: (next: string) => store.trigger.tabSelected({ tab: next }),
    setView: (next: ProviderUsageView) => store.trigger.viewChanged({ view: next }),
    setPage: (page: number) => store.trigger.pageChanged({ page }),
    /** Opens the search, or keeps the text of an open one. */
    openSearch: () => store.trigger.queryChanged({ query: view.query ?? "" }),
    setQuery: (query: string | null) => store.trigger.queryChanged({ query }),
    setRowOpen: (id: string, open: boolean) => store.trigger.rowOpened({ id, open }),
    revealRow: (id: string) => store.trigger.rowRevealed({ id }),
    settleReveal: () => store.trigger.revealSettled(),
    setPeriod: (period: ProviderUsagePeriod) => {
      preferences.change({ period });
      store.trigger.pageChanged({ page: 0 });
    },
    setNamesHidden: (namesHidden: boolean) => preferences.change({ namesHidden }),
    setByNextReset: (byNextReset: boolean) => preferences.change({ byNextReset }),
    togglePin: (id: string) =>
      preferences.change({ pinnedId: preferences.pinnedId === id ? null : id }),
  };
}

export type ProviderUsagePanelModel = ReturnType<typeof useProviderUsagePanelModel>;
