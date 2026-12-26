import Constants from "expo-constants";
import { useRouter } from "expo-router";

import { useDataSource } from "@/data/data-source-context";
import type { AccountSession } from "@/data/types";
import { useSession } from "@/features/auth/session-context";
import { useAccountOverview } from "@/features/billing/use-account-overview";
import { useRestorePurchases } from "@/features/billing/use-restore-purchases";
import { PASSWORD_APPROVALS_ROUTE } from "@/features/credentials/credential-routes";
import { copyDiagnostics } from "@/features/diagnostics/copy-diagnostics";
import { LanguageRow } from "@/features/language/language-row";
import { useAppLock } from "@/features/lock/app-lock-provider";
import { useNotificationSummary } from "@/features/notifications/use-notification-summary";
import { useAppearance } from "@/features/settings/appearance";
import { SettingsView } from "@/features/settings/settings-view";
import { useDevices } from "@/features/settings/use-devices";
import { openStoreSubscriptions } from "@/lib/links";

export default function SettingsRoute() {
  const { state } = useSession();
  // The screen renders once more while it closes after a sign-out.
  if (state.status !== "signed_in") return null;
  return <Settings session={state.session} />;
}

function Settings({ session }: { session: AccountSession }) {
  const router = useRouter();
  const { storage } = useDataSource();
  const lock = useAppLock();
  const overview = useAccountOverview();
  const appearance = useAppearance();
  const notifications = useNotificationSummary();
  const { state: devices } = useDevices();
  const { restoring, restore } = useRestorePurchases(overview.reload);
  return (
    <SettingsView
      session={session}
      appearance={{ mode: appearance.mode, onChange: appearance.change }}
      language={<LanguageRow onPress={() => router.push("/language")} />}
      notifications={notifications}
      deviceCount={devices.status === "ready" ? devices.devices.length : null}
      appLock={{
        enabled: lock.enabled,
        available: lock.available,
        onChange: next => void lock.setEnabled(next),
      }}
      subscription={{
        state: overview.state,
        restoring,
        onManage: openStoreSubscriptions,
        onRestore: () => void restore(),
        onRetry: overview.retry,
      }}
      version={Constants.expoConfig?.version ?? "0.0.0"}
      onAccount={() => router.push("/account")}
      onDevices={() => router.push("/settings/devices")}
      onNotifications={() => router.push("/settings/notifications")}
      onPasswordApprovals={() => router.push(PASSWORD_APPROVALS_ROUTE)}
      onCopyDiagnostics={() => void copyDiagnostics(storage)}
    />
  );
}
