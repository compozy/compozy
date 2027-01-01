import type { NativeAppPermission } from "@/systems/os/lib/desktop-shell-bridge";

import type { NativeAppStatus } from "../types";

/** Where the page runs: a browser, a desktop app without the permission action, or a current one. */
export type NativeAppShell = "browser" | "outdated" | "ready";

export type NativeAppNotice = "app_required" | "update_required" | "unsupported" | "driver_stopped";

export interface NativeAppPermissionState {
  name: NativeAppPermission;
  granted: boolean;
}

export interface NativeAppReadiness {
  /** The daemon answers to this page. It refuses a page on another computer. */
  local: boolean;
  notice: NativeAppNotice | null;
  /** Only the desktop app knows them, so the list is empty while it is closed or old. */
  permissions: NativeAppPermissionState[];
}

const PERMISSIONS: readonly NativeAppPermission[] = [
  "accessibility",
  "screen_recording",
  "input_monitoring",
];

function readNotice(status: NativeAppStatus, shell: NativeAppShell): NativeAppNotice | null {
  if (status.platform !== "darwin" || status.state === "unsupported_platform") {
    return "unsupported";
  }
  if (status.state === "driver_stopped") return "driver_stopped";
  if (shell === "browser" || status.state === "remote_session") return "app_required";
  if (!status.enabled) return null;
  if (shell === "outdated" || status.state === "desktop_app_update_required") {
    return "update_required";
  }
  return status.state === "desktop_app_required" ? "app_required" : null;
}

/**
 * What the page says about the desktop apps. `operator_active` is the usual state while a person
 * looks at this page, so it reads as ready. Only an activity can say that an agent waits.
 */
export function nativeAppReadiness(
  status: NativeAppStatus | null,
  shell: NativeAppShell
): NativeAppReadiness {
  if (!status) return { local: false, notice: "app_required", permissions: [] };
  const known = new Map(status.permissions?.map(item => [item.name, item.granted]));
  return {
    local: true,
    notice: readNotice(status, shell),
    permissions: status.enabled
      ? PERMISSIONS.flatMap(name => {
          const granted = known.get(name);
          return granted === undefined ? [] : [{ name, granted }];
        })
      : [],
  };
}
