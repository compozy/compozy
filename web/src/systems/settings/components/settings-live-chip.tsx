import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Pill } from "@compozy/ui";

/**
 * Marks a control whose change takes effect immediately (no restart), pairing
 * with the page-level restart notice for everything else. Neutral on purpose:
 * "applies now" is information, not a recommendation.
 */
export function SettingsLiveChip() {
  const locale = useLocale();

  return (
    <Pill data-testid="settings-live-chip" size="xs" tone="neutral">
      {m.settings_forms_applies_now({}, { locale })}
    </Pill>
  );
}
