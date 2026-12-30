"use client";

import { useSelector } from "@xstate/store-react";

import {
  DEFAULT_PROVIDER_USAGE_PREFERENCES,
  providerUsagePreferencesStore,
  type ProviderUsagePreferences,
} from "../stores/provider-usage-preferences-store";

export interface ProviderUsagePreferencesModel extends ProviderUsagePreferences {
  change: (patch: Partial<ProviderUsagePreferences>) => void;
}

/** The profile's Usage preferences, shared by the menu bar item, its popover and the window. */
export function useProviderUsagePreferences(profile: string): ProviderUsagePreferencesModel {
  const preferences = useSelector(
    providerUsagePreferencesStore,
    ({ context }) => context.byProfile[profile] ?? DEFAULT_PROVIDER_USAGE_PREFERENCES
  );
  return {
    ...preferences,
    change: patch => providerUsagePreferencesStore.trigger.changed({ profile, patch }),
  };
}
