import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";

import { requestSessionTerminalInputFocus } from "@/systems/session/lib/session-terminal-input-focus";
import { terminalAttentionLocation } from "@/systems/terminal";
import { ownerDataScope } from "@/systems/workspace";

import type { OsTerminalInputAttentionRow } from "../lib/attention-model";
import { useAttentionJump } from "./use-attention-jump";
import { useOpenTarget } from "./use-open-target";

export type TerminalInputJump = (
  row: Pick<OsTerminalInputAttentionRow, "id" | "sessionId" | "terminalId" | "workspaceId">
) => void;

/**
 * Lands on a terminal request from the bell or a notification: the conversation of its session,
 * with the caret in the card. A terminal without a session opens its own window.
 */
export function useTerminalInputJump(): TerminalInputJump {
  const locale = useLocale();
  const jumpToSession = useAttentionJump();
  const openItem = useOpenTarget();
  return row => {
    if (row.sessionId) {
      // The card can mount after the jump: the focus request waits for it.
      requestSessionTerminalInputFocus(row.sessionId, row.id);
      jumpToSession({
        sessionId: row.sessionId,
        workspaceId: row.workspaceId,
        reuseSessionWindow: true,
      });
      return;
    }
    // Opens in place under All projects, bound to the terminal's own scope.
    openItem(
      {
        app: "terminal",
        instanceKey: row.terminalId,
        binding: ownerDataScope(row.workspaceId),
        route: terminalAttentionLocation(row.terminalId),
      },
      m.shell_commands_couldnt_open_this_notification_try_again({}, { locale })
    );
  };
}
