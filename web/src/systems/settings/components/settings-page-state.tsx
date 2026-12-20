import * as m from "@compozy/i18n/messages/settings_nav";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty, SkeletonRegion } from "@compozy/ui";

import { findSettingsSection } from "../lib/sections";
import type { SettingsSectionSlug } from "../types";
import { SettingsSectionSkeleton } from "./settings-section-skeletons";

export interface SettingsPageStateProps {
  slug: SettingsSectionSlug;
  state: "loading" | "error";
  /** Raw failure; shown only behind the "Details" fold, never as the headline. */
  error?: unknown;
  onRetry?: () => void;
  /** Overrides the section label used in the error title ("Couldn't load <label>"). */
  sectionLabel?: string;
}

function errorCause(error: unknown): string | undefined {
  if (error instanceof Error) return error.message || undefined;
  if (typeof error === "string") return error || undefined;
  return undefined;
}

/**
 * Whole-page loading or load-failure state for a settings section. Loading is the section's own
 * content-shaped skeleton under one status region; keeps the `settings-page-<slug>-loading` /
 * `-error` test ids every page exposes.
 */
export function SettingsPageState({
  slug,
  state,
  error,
  onRetry,
  sectionLabel,
}: SettingsPageStateProps) {
  const locale = useLocale();
  const label =
    sectionLabel ??
    findSettingsSection(slug, locale)?.label ??
    m.settings_nav_current({}, { locale });

  if (state === "loading") {
    return (
      <SkeletonRegion
        className="flex min-h-0 flex-1 flex-col overflow-hidden"
        data-testid={`settings-page-${slug}-loading`}
        label={m.settings_nav_loading({ label }, { locale })}
      >
        <SettingsSectionSkeleton slug={slug} />
      </SkeletonRegion>
    );
  }

  return (
    <div
      className="flex min-h-0 min-w-0 flex-1 items-center-safe justify-center overflow-y-auto overscroll-contain p-4"
      data-testid={`settings-page-${slug}-error`}
    >
      <Empty
        action={
          onRetry ? (
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              {m.settings_nav_retry({}, { locale })}
            </Button>
          ) : undefined
        }
        cause={errorCause(error)}
        description={m.settings_nav_check_connection({}, { locale })}
        icon={AlertCircle}
        title={m.settings_nav_failed({ label }, { locale })}
        titleAs="h3"
      />
    </div>
  );
}
