import { createStore } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";

import type { ProviderUsagePeriod } from "../lib/limits";

export const PROVIDER_USAGE_PREFERENCES_STORAGE_KEY = "compozy:provider-usage:preferences:v1";

/** How one profile's operator reads Usage. Client-local: the daemon does not know it. */
export interface ProviderUsagePreferences {
  period: ProviderUsagePeriod;
  /** The row that holds the menu bar item. */
  pinnedId: string | null;
  namesHidden: boolean;
  byNextReset: boolean;
}

export const DEFAULT_PROVIDER_USAGE_PREFERENCES: ProviderUsagePreferences = {
  period: "week",
  pinnedId: null,
  namesHidden: false,
  byNextReset: false,
};

interface ProviderUsagePreferencesContext {
  byProfile: Record<string, ProviderUsagePreferences>;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function normalized(value: unknown): ProviderUsagePreferences | null {
  if (!isRecord(value)) return null;
  return {
    period: value.period === "session" ? "session" : "week",
    pinnedId: typeof value.pinnedId === "string" && value.pinnedId ? value.pinnedId : null,
    namesHidden: value.namesHidden === true,
    byNextReset: value.byNextReset === true,
  };
}

/** The saved preferences replace the ones in memory, so a change in another window arrives whole. */
export function mergeProviderUsagePreferences(
  persisted: Partial<ProviderUsagePreferencesContext>,
  current: ProviderUsagePreferencesContext
): ProviderUsagePreferencesContext {
  const byProfile = { ...current.byProfile };
  if (isRecord(persisted.byProfile)) {
    for (const [profile, value] of Object.entries(persisted.byProfile)) {
      const preferences = normalized(value);
      if (profile !== "" && preferences) byProfile[profile] = preferences;
    }
  }
  return { byProfile };
}

export const providerUsagePreferencesStore = createStore({
  context: { byProfile: {} } as ProviderUsagePreferencesContext,
  on: {
    changed: (
      context,
      { profile, patch }: { profile: string; patch: Partial<ProviderUsagePreferences> }
    ) => {
      if (profile === "") return context;
      const current = context.byProfile[profile] ?? DEFAULT_PROVIDER_USAGE_PREFERENCES;
      return { byProfile: { ...context.byProfile, [profile]: { ...current, ...patch } } };
    },
  },
}).with(
  persist({
    name: PROVIDER_USAGE_PREFERENCES_STORAGE_KEY,
    merge: mergeProviderUsagePreferences,
    pick: context => ({ byProfile: context.byProfile }),
  })
);

// The menu bar and each Usage window read the same choice, also across browser tabs.
if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === PROVIDER_USAGE_PREFERENCES_STORAGE_KEY) {
      void rehydrateStore(providerUsagePreferencesStore);
    }
  });
}
