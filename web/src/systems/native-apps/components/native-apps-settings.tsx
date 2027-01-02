import { useState } from "react";

import { SettingsPageFrame, SettingsPageState } from "@/systems/settings";

import { useNativeAppsPage } from "../hooks/use-native-apps-page";
import type { NativeAppHolder } from "../types";
import { NativeAppAddDialog } from "./native-app-add-dialog";
import { NativeAppHolders } from "./native-app-holders";
import { NativeAppRefusals } from "./native-app-refusals";
import { NativeAppsNotice } from "./native-apps-notice";
import { NativeAppsStatusGroup } from "./native-apps-status-group";

const SLUG = "desktop-apps";

/** Settings → Desktop apps: who can use the apps of this computer, and which ones. */
export function NativeAppsSettings() {
  const view = useNativeAppsPage();
  const [adding, setAdding] = useState<{ holder: NativeAppHolder | null } | null>(null);

  if (view.isLoading) return <SettingsPageState slug={SLUG} state="loading" />;
  if (view.error) {
    return <SettingsPageState error={view.error} onRetry={view.retry} slug={SLUG} state="error" />;
  }
  return (
    <>
      <SettingsPageFrame slug={SLUG}>
        <NativeAppsNotice notice={view.readiness.notice} />
        <NativeAppsStatusGroup readiness={view.readiness} toggle={view.toggle} />
        {view.readiness.local ? (
          <NativeAppHolders onAdd={holder => setAdding({ holder })} view={view} />
        ) : null}
        <NativeAppRefusals />
      </SettingsPageFrame>
      {adding ? (
        <NativeAppAddDialog
          apps={view.apps}
          grants={view.grants}
          initialHolder={adding.holder}
          onClose={() => setAdding(null)}
          profile={view.profile}
        />
      ) : null}
    </>
  );
}
