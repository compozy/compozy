import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";

import { shownTerminalWindows, useDesktop, useOpenSessionTerminal, useOsShell } from "@/systems/os";

import type { SessionTerminalScope } from "../lib/session-terminal-stop";

/** The terminals among `terminalIds` that are on screen. */
export function useShownTerminals(terminalIds: readonly string[]): ReadonlySet<string> {
  const keys = useDesktop(state =>
    shownTerminalWindows(state.windows, state.activeDesktopId, terminalIds)
      .map(window => window.instanceKey ?? "")
      .join("\n")
  );
  return new Set(keys === "" ? [] : keys.split("\n"));
}

/** Opens and hides the terminals of one session beside its window. No action here ends a process. */
export function useSessionTerminalWindows({
  windowId,
  scope,
}: {
  windowId: string;
  scope: SessionTerminalScope;
}) {
  const locale = useLocale();
  const { coordinator, projection } = useOsShell();
  const openTerminal = useOpenSessionTerminal();
  // A second toggle brings back the terminal that the first one hid.
  const [hiddenId, setHiddenId] = useState<string | null>(null);

  const shownNow = (terminalIds: readonly string[]) => {
    const { windows, activeDesktopId } = projection.get();
    return shownTerminalWindows(windows, activeDesktopId, terminalIds);
  };
  return {
    available: openTerminal !== null,
    hiddenId,
    shownNow,
    open: (terminalId: string, terminalIds: readonly string[]) => {
      const opened = openTerminal?.({
        workspaceId: scope.workspaceId,
        computerId: scope.computerId,
        terminalId,
        siblingIds: terminalIds.filter(id => id !== terminalId),
      });
      opened?.catch(() => toast.error(m.session_work_terminal_open_failed({}, { locale })));
    },
    close: (terminalIds: readonly string[]) => {
      for (const window of shownNow(terminalIds)) void coordinator.userClose(window.id, true);
    },
    hide: async (terminalIds: readonly string[]) => {
      const windows = shownNow(terminalIds);
      setHiddenId(windows[0]?.instanceKey ?? null);
      for (const window of windows) {
        // The view only. The process keeps running, so nothing asks to end it.
        if (!(await coordinator.userClose(window.id, true))) return;
      }
      // This activation puts the caret back in the composer.
      await coordinator.userActivateWindow(windowId);
    },
  };
}
