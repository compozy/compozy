import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useSelector } from "@xstate/store-react";

import {
  profileViewStore,
  usePinnedProfile,
  useProfileReadScope,
  useRememberedProfile,
} from "@/systems/profiles";
import { useProviderUsage } from "@/systems/provider-usage";
import { isProviderEnabled } from "@/systems/providers";

import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { providerLogoKey } from "../lib/provider-logo-key";
import {
  PROVIDER_USAGE_COLLECTOR_IDS,
  providerUsageCollectorFamily,
  sameProviderUsageConfig,
  type ProviderUsageFamilySettings,
  type ProviderUsageSettingsConfig,
} from "../lib/provider-usage-settings";
import { useSettingsProviders } from "./use-settings-collections";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsPage } from "./use-settings-page";
import {
  useSettingsProviderUsage,
  useUpdateSettingsProviderUsage,
} from "./use-settings-provider-usage";

export interface ProviderUsageSettingsProvider {
  id: string;
  name: string;
  /** Logo key: the provider's own brand, else its runtime family. */
  logo: string;
  /** Turned off in Settings → Providers: the row shows that instead of its switch. */
  disabled: boolean;
}

type ConfiguredProvider = {
  name: string;
  settings?: ProviderUsageFamilySettings & { display_name?: string; enabled?: boolean };
};

/**
 * Configured providers with a usage collector — built-ins in collector order,
 * then aliases eligible by config, by name — plus any the config already
 * names (a provider turned off stays listed so it can be turned back on).
 * Names follow the usage rows — the daemon's catalog display name — then the
 * provider's own display name, then its ID.
 */
function usageProviders(
  configured: ReadonlyArray<ConfiguredProvider>,
  config: ProviderUsageSettingsConfig | null,
  catalogNames: ReadonlyMap<string, string>
): ProviderUsageSettingsProvider[] {
  const settings = new Map(configured.map(entry => [entry.name, entry.settings]));
  const named = new Set(Object.keys(config?.providers ?? {}));
  const entry = (id: string): ProviderUsageSettingsProvider => ({
    id,
    name: catalogNames.get(id) || settings.get(id)?.display_name?.trim() || id,
    logo: providerLogoKey({ name: id, settings: settings.get(id) }),
    disabled: !isProviderEnabled(settings.get(id)),
  });
  const builtins = PROVIDER_USAGE_COLLECTOR_IDS.filter(id => settings.has(id) || named.has(id));
  const aliases: ProviderUsageSettingsProvider[] = [];
  for (const id of new Set([...settings.keys(), ...named])) {
    if (PROVIDER_USAGE_COLLECTOR_IDS.includes(id)) continue;
    if (!named.has(id) && providerUsageCollectorFamily(id, settings.get(id)) === null) continue;
    aliases.push(entry(id));
  }
  aliases.sort((left, right) => left.name.localeCompare(right.name));
  return [...builtins.map(entry), ...aliases];
}

/** Display names the usage rows show, by provider ID. */
function useUsageCatalogNames(profile: string, enabled: boolean): ReadonlyMap<string, string> {
  const { viewModel } = useProviderUsage(profile, { enabled });
  return new Map([
    // A provider that uses the proxy has no row while its accounts are hidden.
    ...(viewModel?.proxy?.providers ?? []).map(({ id, name }) => [id, name.trim()] as const),
    ...(viewModel?.rows ?? []).map(
      row => [row.providerId, row.target.provider_name.trim()] as const
    ),
  ]);
}

/**
 * Local draft over the provider usage section: the page edits a copy, Save
 * sends the whole config through the apply lifecycle, Discard returns to the
 * envelope. User scope only — the daemon rejects these keys in overlays.
 */
export function useSettingsProviderUsagePage() {
  const locale = useLocale();

  const query = useSettingsProviderUsage();
  const providersQuery = useSettingsProviders();
  const mutation = useUpdateSettingsProviderUsage();
  const pinnedProfile = usePinnedProfile();
  const localProfile = useSelector(profileViewStore, state => state.context.view);
  const needsRememberedProfile = pinnedProfile === null && localProfile?.kind !== "profile";
  const rememberedProfileQuery = useRememberedProfile(needsRememberedProfile);
  const isProfilePending =
    needsRememberedProfile &&
    (rememberedProfileQuery.isPending ||
      (localProfile === null &&
        rememberedProfileQuery.isFetching &&
        !rememberedProfileQuery.isError));
  // The shell's active profile: usage names come from it, and a consent
  // change collects for it.
  const profile = useProfileReadScope().destination;
  const catalogNames = useUsageCatalogNames(profile, !isProfilePending);
  const page = useSettingsPage({ currentSlug: "provider-usage" });
  const envelope = query.data ?? null;
  const draftStore = useSettingsDraftStore<ProviderUsageSettingsConfig>(
    "settings-provider-usage",
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const isDirty =
    envelope !== null && draft !== null && !sameProviderUsageConfig(envelope.config, draft);

  const submitSave = (
    submittedDraft: ProviderUsageSettingsConfig,
    expectedRevision: string | undefined
  ) => {
    if (isProfilePending) return;
    mutation.mutate(
      {
        body: withExpectedRevision({ config: submittedDraft }, expectedRevision),
        collectionProfile: profile,
      },
      {
        onSuccess: result => {
          draftStore.markSaved(
            submittedDraft,
            result.revision,
            result.restart_required
              ? m.settings_providers_saved_restart_required_to_apply({}, { locale })
              : m.settings_providers_saved_applied_immediately({}, { locale })
          );
        },
      }
    );
  };

  return {
    // One loading area: the section, the provider list its rows come from, and the active profile
    // selection arrive together, so the Providers group is never inserted into a page that has
    // already rendered and Save never submits against an unresolved fallback profile.
    isLoading: query.isPending || providersQuery.isPending || isProfilePending,
    error: query.error,
    // Reported in the Providers section only: the collection and privacy controls stay usable, and
    // eligible aliases the config does not name would otherwise drop out silently.
    providersError: providersQuery.error,
    envelope,
    draft,
    providers: usageProviders(providersQuery.data?.providers ?? [], draft, catalogNames),
    setDraft: (next: ProviderUsageSettingsConfig) => draftStore.setDraft(next),
    isDirty,
    isSaving: mutation.isPending,
    isSaveConflict: isSettingsStaleError(mutation.error),
    saveError: mutation.error instanceof Error ? mutation.error.message : null,
    warnings: mutation.data?.warnings,
    lastAppliedLabel: draftStore.lastAppliedLabel,
    restart: page.restart,
    handleReset: () => {
      draftStore.resetDraft();
      mutation.reset();
    },
    handleReloadLatest: () => {
      draftStore.resetDraft();
      mutation.reset();
      void query.refetch();
    },
    handleReapply: () => {
      const clickedDraft = draftStore.readDirtyDraft();
      if (isProfilePending || draft === null || !isDirty || clickedDraft === null) return;
      const clickedVersion = draftStore.readDraftVersion();
      const fallbackRevision = staleErrorCurrentRevision(mutation.error);
      void query.refetch().then(result => {
        if (!draftStore.isScopeActive()) return;
        const latestDraft = draftStore.readDirtyDraft();
        if (latestDraft !== clickedDraft || draftStore.readDraftVersion() !== clickedVersion)
          return;
        const nextRevision = resolveRefetchedRevision(result, fallbackRevision, envelope?.revision);
        draftStore.pinBaseRevision(nextRevision);
        submitSave(latestDraft, nextRevision);
      });
    },
    handleRetry: () => void query.refetch(),
    handleRetryProviders: () => void providersQuery.refetch(),
    handleSave: () => {
      const currentDraft = draftStore.readDraft();
      if (isProfilePending || currentDraft === null || !isDirty) return;
      submitSave(currentDraft, draftStore.readBaseRevision());
    },
  };
}
