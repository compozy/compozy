import { createFileRoute } from "@tanstack/react-router";

import { AccountUpgradeSheetProvider } from "@/systems/account";
import { NativeAppActivityHost } from "@/systems/native-apps";
import {
  DesktopShell,
  DesktopShellSkeleton,
  OsRouteNotFound,
  preloadWindowManagerClientId,
} from "@/systems/os";

import { preloadAppRoute, prepareAppProfile } from "./_app/-app-preload";

function AppShellWithBilling() {
  return (
    <AccountUpgradeSheetProvider>
      <DesktopShell />
      <NativeAppActivityHost />
    </AccountUpgradeSheetProvider>
  );
}

export const Route = createFileRoute("/_app")({
  beforeLoad: ({ context }) => prepareAppProfile(context.queryClient),
  loader: ({ context, preload }) => {
    if (!preload) preloadWindowManagerClientId();
    return preloadAppRoute(context.queryClient);
  },
  component: AppShellWithBilling,
  // Shown only when identity and workspace reads outlast the router's pending threshold.
  pendingComponent: DesktopShellSkeleton,
  notFoundComponent: OsRouteNotFound,
});
