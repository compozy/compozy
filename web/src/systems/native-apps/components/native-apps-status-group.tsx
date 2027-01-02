import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Switch } from "@compozy/ui";

import { SettingRow, SettingsGroup } from "@/systems/settings";

import type { NativeAppsPageView } from "../hooks/use-native-apps-page";
import { NativeAppPermissionRow } from "./native-app-permission-row";
import { NativeAppsTimes } from "./native-apps-times";

/** The switch for this computer, its two times, and the permissions that the desktop app reports. */
export function NativeAppsStatusGroup({
  toggle,
  readiness,
}: Pick<NativeAppsPageView, "toggle" | "readiness">) {
  const locale = useLocale();
  return (
    <SettingsGroup>
      <SettingRow
        control={
          <Switch
            aria-busy={toggle.isPending}
            checked={toggle.enabled}
            onCheckedChange={toggle.setEnabled}
          />
        }
        data-testid="desktop-apps-enabled"
        description={m.desktop_apps_enable_hint({}, { locale })}
        error={toggle.error}
        label={m.desktop_apps_enable({}, { locale })}
      />
      {toggle.enabled
        ? readiness.permissions.map(permission => (
            <NativeAppPermissionRow key={permission.name} {...permission} />
          ))
        : null}
      {toggle.enabled && readiness.local ? <NativeAppsTimes toggle={toggle} /> : null}
    </SettingsGroup>
  );
}
