import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { SettingsDurationSelect } from "@/systems/settings";

const IDLE_RELEASE_PRESETS = (
  locale: Locale
): ReadonlyArray<{ seconds: number; label: string }> => [
  {
    seconds: 0,
    label: m.web_routes_never({}, { locale }),
  },
  {
    seconds: 15 * 60,
    label: m.web_routes_15_minutes({}, { locale }),
  },
  {
    seconds: 30 * 60,
    label: m.web_routes_30_minutes({}, { locale }),
  },
  {
    seconds: 60 * 60,
    label: m.web_routes_1_hour({}, { locale }),
  },
  {
    seconds: 4 * 60 * 60,
    label: m.web_routes_4_hours({}, { locale }),
  },
  {
    seconds: 24 * 60 * 60,
    label: m.web_routes_1_day({}, { locale }),
  },
];

/** Idle-agent release delay as presets; a value that matches none stays selectable as-is. */
export function IdleReleaseSelect(
  props: Omit<ComponentProps<typeof SettingsDurationSelect>, "options">
) {
  const locale = useLocale();
  return (
    <SettingsDurationSelect
      {...props}
      aria-label={m.web_routes_pause_idle_agents_after({}, { locale })}
      data-testid="settings-page-general-idle-release-input"
      options={IDLE_RELEASE_PRESETS(locale)}
    />
  );
}
