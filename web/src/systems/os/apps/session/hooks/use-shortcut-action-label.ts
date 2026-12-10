import { use, useSyncExternalStore } from "react";

import { OsShellContext } from "../../../contexts/os-shell-context";
import { shortcutActionLabel } from "../../../lib/window-manager-shortcuts";

const noSubscription = () => () => undefined;
const noShortcut = () => null;

/**
 * The effective chord of one keymap action, for a toggle's tooltip; null outside the OS shell (a
 * standalone route, a test).
 */
export function useShortcutActionLabel(action: string): string | null {
  const projection = use(OsShellContext)?.projection;
  return useSyncExternalStore(
    projection
      ? onChange => {
          const subscription = projection.subscribe(onChange);
          return () => subscription.unsubscribe();
        }
      : noSubscription,
    projection
      ? () =>
          shortcutActionLabel(
            projection.get().windowManagerConfig?.effectiveShortcuts,
            action,
            typeof navigator === "undefined" ? "" : navigator.platform
          )
      : noShortcut,
    noShortcut
  );
}

const noToken = () => "";

/** This window's client attachment token; empty outside the OS shell or before it attaches. */
export function useClientAttachmentToken(): string {
  const projection = use(OsShellContext)?.projection;
  return useSyncExternalStore(
    projection
      ? onChange => {
          const subscription = projection.subscribe(onChange);
          return () => subscription.unsubscribe();
        }
      : noSubscription,
    projection ? () => projection.get().clientAttachmentToken ?? "" : noToken,
    noToken
  );
}
