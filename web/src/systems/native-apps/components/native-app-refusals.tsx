import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";

import { SettingRow, SettingsGroup } from "@/systems/settings";

import { fixedRefusals } from "../lib/refusals";

/** The apps that no agent gets. The rows have no control because nothing can change them. */
export function NativeAppRefusals() {
  const locale = useLocale();
  return (
    <SettingsGroup
      data-testid="desktop-apps-refused"
      description={m.desktop_apps_refused_hint({}, { locale })}
      title={m.desktop_apps_refused({}, { locale })}
    >
      {fixedRefusals(locale).map(({ id, name, reason }) => (
        <SettingRow
          className="py-2.5"
          data-testid={`desktop-apps-refused-${id}`}
          description={reason}
          key={id}
          label={name}
        />
      ))}
    </SettingsGroup>
  );
}
