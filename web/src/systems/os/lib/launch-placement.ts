import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { notifyUser } from "@/lib/user-feedback";

import type { OsOpenTarget, WindowManagerCommandOutcome } from "./os-types";

/**
 * Explicit launch destinations (shell-rail P6). Plain activation stays
 * focus-first and lets the daemon's new-window policy — a tab after the active
 * tab by default — place whatever it has to open; these always create a new
 * instance where the operator asked for it.
 */
export type LaunchPlacement = "tab" | "split" | "desktop";

export interface LaunchModifiers {
  altKey: boolean;
  shiftKey: boolean;
}

/** Rail grammar: ⇧ opens on a new desktop, ⌥ splits beside focus; neither is plain activation. */
export function launchPlacementForModifiers(modifiers?: LaunchModifiers): LaunchPlacement | null {
  if (modifiers?.shiftKey) return "desktop";
  if (modifiers?.altKey) return "split";
  return null;
}

export interface LaunchPorts {
  manager: {
    getState(): { focusedId: string | null; activeDesktopId: string | null };
    createDesktop(desktopId: string): WindowManagerCommandOutcome;
    switchDesktop(desktopId: string): void;
    deleteDesktop(desktopId: string, destinationId: string | null): void;
  };
  coordinator: { userOpen(target: OsOpenTarget): Promise<string | null> };
}

/** Matches the daemon's `desktop-<32 hex>` generator, so client-created desktops look native. */
export function randomOsDesktopId(): string {
  const bytes = new Uint8Array(16);
  globalThis.crypto.getRandomValues(bytes);
  return `desktop-${Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("")}`;
}

/** Opens a new instance of `target` at an explicit destination; resolves its window ID. */
export async function launchInPlacement(
  ports: LaunchPorts,
  target: OsOpenTarget,
  placement: LaunchPlacement
): Promise<string | null> {
  const fresh: OsOpenTarget = { ...target, forceNewInstance: true };
  switch (placement) {
    case "tab": {
      // Named explicitly so the tab lands after the focused window's tab under
      // any configured policy; with nothing focused the daemon places it.
      const focusedId = ports.manager.getState().focusedId;
      return ports.coordinator.userOpen(
        focusedId === null ? fresh : { ...fresh, afterWindowId: focusedId }
      );
    }
    case "split":
      return ports.coordinator.userOpen({ ...fresh, placement: "split" });
    case "desktop": {
      // Commands run in order, so the open lands after the switch: the empty
      // desktop gives the window the whole panel and the client its focus.
      const previousDesktopId = ports.manager.getState().activeDesktopId;
      const desktopId = randomOsDesktopId();
      if (!(await ports.manager.createDesktop(desktopId).completion)) {
        notifyUser({
          message: m.shell_commands_couldnt_create_a_new_desktop_try_again(
            {},
            { locale: getLocale() }
          ),
          tone: "error",
        });
        return null;
      }
      ports.manager.switchDesktop(desktopId);
      let windowId: string | null;
      try {
        windowId = await ports.coordinator.userOpen({ ...fresh, desktopId });
      } catch {
        windowId = null;
      }
      if (windowId !== null) return windowId;
      // The open failed: return the operator to where they were and drop the
      // desktop it would have filled, so a failed launch leaves nothing behind.
      if (previousDesktopId !== null) ports.manager.switchDesktop(previousDesktopId);
      ports.manager.deleteDesktop(desktopId, null);
      notifyUser({
        message: m.shell_commands_couldnt_open_it_on_a_new_desktop_try({}, { locale: getLocale() }),
        tone: "error",
      });
      return null;
    }
  }
}
