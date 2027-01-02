import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";

import { durationOptions, SettingRow, SettingsDurationSelect } from "@/systems/settings";

import type { NativeAppsPageView } from "../hooks/use-native-apps-page";

/** The daemon accepts 1 second to 1 minute. */
const QUIET_TIMES = [1, 3, 5, 10, 30, 60];
/** The daemon accepts 5 seconds to 2 minutes. */
const TIMEOUTS = [5, 10, 30, 60, 120];

/** The two times of an action in a desktop app. An older daemon sends no value. */
export function NativeAppsTimes({ toggle }: Pick<NativeAppsPageView, "toggle">) {
  const locale = useLocale();
  const { quiet, timeout, isPending } = toggle;
  return (
    <>
      {quiet.value === undefined ? null : (
        <SettingRow
          control={
            <SettingsDurationSelect
              disabled={isPending}
              onChange={quiet.onChange}
              options={durationOptions(QUIET_TIMES, locale)}
              value={quiet.value}
            />
          }
          data-testid="desktop-apps-quiet"
          description={m.desktop_apps_quiet_hint({}, { locale })}
          error={quiet.error}
          label={m.desktop_apps_quiet({}, { locale })}
        />
      )}
      {timeout.value === undefined ? null : (
        <SettingRow
          control={
            <SettingsDurationSelect
              disabled={isPending}
              onChange={timeout.onChange}
              options={durationOptions(TIMEOUTS, locale)}
              value={timeout.value}
            />
          }
          data-testid="desktop-apps-timeout"
          description={m.desktop_apps_timeout_hint({}, { locale })}
          error={timeout.error}
          label={m.desktop_apps_timeout({}, { locale })}
        />
      )}
    </>
  );
}
