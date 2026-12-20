import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";

import { createTerminalQuoteHostActions, useSessionCreateActions } from "@/systems/session";
import {
  copySourcedTerminalQuote,
  holdChooseSessionTerminalQuote,
  type TerminalWindowActions,
} from "@/systems/terminal";

import { raisePaletteView } from "../../../lib/raise-palette-view";
import type { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { useTerminalWindowNewTab } from "./use-terminal-window-new-tab";

export interface TerminalWindowHostActionInput {
  coordinator: RoutingCoordinator;
  getActiveSessionId: () => string | null;
  activateSession: (sessionId: string) => void;
  hasActiveSession: boolean;
  openTerminal: (() => void) | undefined;
  openTerminalRefusal: number | null;
  retargetTerminal: (terminalId: string) => void;
  /** New opens the next terminal as the tab right after this window. */
  newTab: Parameters<typeof useTerminalWindowNewTab>[0];
  /** Resolves whether the daemon closed the terminal. */
  close: (terminalId: string) => Promise<boolean>;
  closePending: boolean;
  stop: (terminalId: string) => void;
  wait: (terminalId: string) => void;
  stopRecording: (terminalId: string) => void;
  answer: TerminalWindowActions["onAnswerInputRequest"];
  reject: TerminalWindowActions["onRejectInputRequest"];
}

/**
 * Host seams the terminal window must call: quote, wait, settings, create.
 *
 * Quote actions go through `createTerminalQuoteHostActions`. Choose holds the
 * quote in the choose-only slot and raises the Sessions palette view.
 */
export function useTerminalWindowHostActions(
  input: TerminalWindowHostActionInput
): TerminalWindowActions {
  const locale = useLocale();
  const sessionCreate = useSessionCreateActions();
  const newTab = useTerminalWindowNewTab(input.newTab);
  const quote = createTerminalQuoteHostActions({
    getActiveSessionId: input.getActiveSessionId,
    openSessionPicker: held => {
      holdChooseSessionTerminalQuote(held);
      raisePaletteView("sessions");
    },
    startSessionWithQuote: held => {
      sessionCreate.openWithTerminalQuote(held);
    },
    activateSession: input.activateSession,
  });
  return {
    onOpenTerminal: input.openTerminal,
    openTerminalRefusal: input.openTerminalRefusal,
    retargetTerminal: input.retargetTerminal,
    onOpenTerminalTab: () => newTab.openTab(null),
    onOpenTerminalTabIn: newTab.openTab,
    newTerminalWorktrees: newTab.worktrees,
    terminalWorktrees: newTab.checkouts,
    onCloseTerminal: input.close,
    closePending: input.closePending,
    onStop: input.stop,
    onWait: input.wait,
    onStopRecording: input.stopRecording,
    onAnswerInputRequest: input.answer,
    onRejectInputRequest: input.reject,
    onSendSelection: quote.onSendSelection,
    onCopySelection: (terminalId, selection) => {
      void copySourcedTerminalQuote(terminalId, selection).catch(() =>
        toast.error(m.shell_apps_copy_failed({}, { locale }))
      );
    },
    onChooseSession: quote.onChooseSession,
    onStartSession: quote.onStartSession,
    hasActiveSession: input.hasActiveSession,
    onOpenSettings: () => {
      void input.coordinator.userOpen({
        app: "settings",
        route: { pathname: "/settings/terminal", search: {} },
      });
    },
  };
}
