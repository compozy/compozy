import type { NativeAppPermission } from "@/systems/os/lib/desktop-shell-bridge";

import type { NativeAppStatus } from "../types";

/** Where the page runs: a browser, a desktop app without the permission action, or a current one. */
export type NativeAppShell = "browser" | "outdated" | "ready";

export type NativeAppNotice =
  | "app_required"
  | "update_required"
  | "remote_session"
  | "unsupported"
  | "unsupported_linux"
  | "driver_stopped";

export interface NativeAppPermissionState {
  name: NativeAppPermission;
  granted: boolean;
}

export interface NativeAppReadiness {
  /** The daemon answers to this page. It refuses a page on another computer. */
  local: boolean;
  notice: NativeAppNotice | null;
  /** Only macOS has them, and only the desktop app knows them. Without both, the list is empty. */
  permissions: NativeAppPermissionState[];
}

const PLATFORMS: ReadonlySet<string> = new Set(["darwin", "windows", "linux"]);

const PERMISSIONS: readonly NativeAppPermission[] = [
  "accessibility",
  "screen_recording",
  "input_monitoring",
];

/** The desktop app is open and agents can use apps, so a browser asks for nothing. */
const WORKING_STATES: ReadonlySet<string> = new Set(["ready", "operator_active"]);

function readNotice(status: NativeAppStatus, shell: NativeAppShell): NativeAppNotice | null {
  if (!PLATFORMS.has(status.platform)) return "unsupported";
  if (status.state === "unsupported_platform") {
    return status.platform === "linux" ? "unsupported_linux" : "unsupported";
  }
  if (status.state === "driver_stopped") return "driver_stopped";
  // The daemon refuses a page on another computer, so this state is a remote session on this one.
  if (status.state === "remote_session") return "remote_session";
  if (shell === "browser") {
    return status.enabled && WORKING_STATES.has(status.state) ? null : "app_required";
  }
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
