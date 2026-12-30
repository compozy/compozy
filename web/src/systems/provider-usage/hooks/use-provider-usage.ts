"use client";

import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";

import { ProviderUsageApiError } from "../adapters/provider-usage-error";
import { providerUsageErrorMessage } from "../lib/status";
import { providerUsageAccountNamesOptions, providerUsageOptions } from "../lib/query-options";
import {
  buildProviderUsageViewModel,
  withAccountNames,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { useProviderUsagePreferences } from "./use-provider-usage-preferences";

export interface UseProviderUsageOptions {
  enabled?: boolean;
}

export interface ProviderUsageState {
  /** `null` until the first envelope arrives. Kept across later read failures. */
  viewModel: ProviderUsageViewModel | null;
  /**
   * No envelope yet and no failure either: the first read is in flight, held back, or paused. A
   * refresh behind a cached envelope is not loading.
   */
  loading: boolean;
  /**
   * The daemon cannot be reached. Cached rows stay on screen under a banner
   * and refresh actions are withdrawn until it answers again.
   */
  daemonUnavailable: boolean;
  /** A read failure other than reachability (unknown profile, …). */
  errorMessage: string | null;
  /** Reads again after a failure. The stream does not repeat a first read that failed. */
  retry: () => void;
}

/**
 * The complete names of the proxy accounts, for a local operator who shows them. Every other view
 * keeps the masked names of the envelope. Without a proxy account there is nothing to read.
 */
function useAccountNames(
  profile: string,
  viewModel: ProviderUsageViewModel | null,
  enabled: boolean
): Record<string, string> | null {
  const profileId = viewModel?.profileId ?? "";
  const { namesHidden } = useProviderUsagePreferences(profileId);
  const accountIds = (viewModel?.rows ?? []).flatMap(row => (row.account ? [row.id] : []));
  const visible = enabled && !namesHidden && !isHostedBrowserMode() && accountIds.length > 0;
  const { data } = useQuery({
    ...providerUsageAccountNamesOptions(profile, profileId, accountIds),
    enabled: visible,
  });
  // A read that is turned off keeps its last answer.
  return visible ? (data ?? null) : null;
}

/** The one view model behind the tray, the popover, and the Usage app. */
export function useProviderUsage(
  profile: string,
  { enabled = true }: UseProviderUsageOptions = {}
): ProviderUsageState {
  const locale = useLocale();
  const scoped = profile.trim();
  const query = useQuery({
    ...providerUsageOptions(scoped),
    enabled: enabled && scoped !== "",
    select: buildProviderUsageViewModel,
  });
  const masked = query.data ?? null;
  const names = useAccountNames(scoped, masked, enabled);
  const error = query.error;
  const daemonUnavailable = error instanceof ProviderUsageApiError && error.unreachable;
  return {
    viewModel: masked && names ? withAccountNames(masked, names) : masked,
    loading: query.isPending,
    daemonUnavailable,
    errorMessage:
      error instanceof Error && !daemonUnavailable
        ? providerUsageErrorMessage(error, locale)
        : null,
    retry: () => void query.refetch(),
  };
}
