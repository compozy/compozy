import {
  desktopShellBridge,
  type NativeAppPermission,
} from "@/systems/os/lib/desktop-shell-bridge";

import type { NativeAppShell } from "./readiness";

export function nativeAppShell(): NativeAppShell {
  const bridge = desktopShellBridge();
  if (!bridge) return "browser";
  return bridge.nativeApps ? "ready" : "outdated";
}

/** Sends only the name of the permission. The desktop app owns the address of its page. */
export async function openPermissionSettings(permission: NativeAppPermission): Promise<void> {
  const bridge = desktopShellBridge()?.nativeApps;
  if (!bridge) throw new Error("The desktop app cannot open the system settings.");
  await bridge.openPermission(permission);
}
