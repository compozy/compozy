import { useWindowQuery } from "@/hooks/use-window-query";
import { useProfileReadScope } from "@/systems/profiles";

import { isNativeAppsForbidden } from "../adapters/native-apps-api";
import { nativeAppShell } from "../lib/desktop-permissions";
import { groupByHolder, holderKey, holderOf } from "../lib/holders";
import { nativeAppGrantsOptions, nativeAppSettingsStatusOptions } from "../lib/query-options";
import { nativeAppReadiness } from "../lib/readiness";
import { useNativeAppsSwitch } from "./use-native-apps-switch";

/** A refused read is an answer: this page is on another computer. */
function loadFailure(query: { data: unknown; error: Error | null }): Error | null {
  if (query.data !== undefined || isNativeAppsForbidden(query.error)) return null;
  return query.error;
}

/** The desktop apps of one profile. Another profile has other keys, so its rows never show here. */
export function useNativeAppsPage() {
  const { destination: profile } = useProfileReadScope();
  const toggle = useNativeAppsSwitch();
  const statusQuery = useWindowQuery(nativeAppSettingsStatusOptions(profile));
  const grantsQuery = useWindowQuery(nativeAppGrantsOptions(profile));
  const status = isNativeAppsForbidden(statusQuery.error) ? null : (statusQuery.data ?? null);
  const grants = grantsQuery.data ?? [];
  const holders = groupByHolder(grants);
  const blocks = new Set(holders.map(holder => holder.key));
  const stopped = status?.stopped ?? [];

  return {
    profile,
    toggle,
    isLoading: toggle.isLoading || statusQuery.isLoading || grantsQuery.isLoading,
    error: toggle.loadError ?? loadFailure(statusQuery) ?? loadFailure(grantsQuery),
    retry() {
      toggle.reload();
      void statusQuery.refetch();
      void grantsQuery.refetch();
    },
    readiness: nativeAppReadiness(status, nativeAppShell()),
    apps: status?.apps ?? [],
    active: status?.active ?? null,
    grants,
    holders,
    stopped,
    /** A stopped agent without a permission has no block, so its line goes above the list. */
    stoppedWithoutBlock: stopped.filter(run => !blocks.has(holderKey(holderOf(run)))),
  };
}

export type NativeAppsPageView = ReturnType<typeof useNativeAppsPage>;
