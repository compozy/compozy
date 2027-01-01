import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button, Pill } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";

import { SettingRow } from "@/systems/settings";

import { usePermissionSettings } from "../hooks/use-permission-settings";
import { nativeAppShell } from "../lib/desktop-permissions";
import type { NativeAppPermissionState } from "../lib/readiness";

function permissionText(name: NativeAppPermissionState["name"], locale: Locale) {
  switch (name) {
    case "accessibility":
      return {
        label: m.desktop_apps_permission_accessibility({}, { locale }),
        hint: m.desktop_apps_permission_accessibility_hint({}, { locale }),
      };
    case "screen_recording":
      return {
        label: m.desktop_apps_permission_screen_recording({}, { locale }),
        hint: m.desktop_apps_permission_screen_recording_hint({}, { locale }),
      };
    case "input_monitoring":
      return {
        label: m.desktop_apps_permission_input_monitoring({}, { locale }),
        hint: m.desktop_apps_permission_input_monitoring_hint({}, { locale }),
      };
  }
}

function PermissionPill({ granted }: { granted: boolean }) {
  const locale = useLocale();
  return (
    <Pill form="plain" tone={granted ? "success" : "warning"}>
      <Pill.Dot />
      {granted
        ? m.desktop_apps_permission_allowed({}, { locale })
        : m.desktop_apps_permission_missing({}, { locale })}
    </Pill>
  );
}

/** Only the desktop app can open the page of a permission, so a browser shows the state alone. */
function OpenSettingsButton({
  name,
  label,
}: {
  name: NativeAppPermissionState["name"];
  label: string;
}) {
  const locale = useLocale();
  const settings = usePermissionSettings();
  if (nativeAppShell() !== "ready") return null;
  return (
    <div>
      <Button
        aria-label={m.desktop_apps_open_settings_for({ permission: label }, { locale })}
        onClick={() => settings.mutate(name)}
        size="sm"
        type="button"
        variant="primary"
      >
        {m.desktop_apps_open_settings({}, { locale })}
        <ArrowUpRight aria-hidden="true" />
      </Button>
    </div>
  );
}

export function NativeAppPermissionRow({ name, granted }: NativeAppPermissionState) {
  const locale = useLocale();
  const { label, hint } = permissionText(name, locale);
  if (granted) {
    return (
      <SettingRow
        control={<PermissionPill granted />}
        data-testid={`desktop-apps-permission-${name}`}
        description={hint}
        label={label}
      />
    );
  }
  return (
    <SettingRow
      control={<OpenSettingsButton label={label} name={name} />}
      data-testid={`desktop-apps-permission-${name}`}
      description={m.desktop_apps_permission_missing_hint({}, { locale })}
      label={
        <span className="flex flex-wrap items-center gap-2">
          {label}
          <PermissionPill granted={false} />
        </span>
      }
    />
  );
}
