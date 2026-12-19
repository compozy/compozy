import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { ownerDataScope } from "@/systems/workspace";
import { notifyUser } from "@/lib/user-feedback";
import type { OsOpenTarget } from "../lib/os-types";
import { loopRequestLocation } from "@/systems/loops";
import { mcpAuthNoticeLocation } from "@/systems/settings";
import { terminalAttentionLocation } from "@/systems/terminal";

import type { DesktopOverlay } from "./use-desktop-overlays";
import type { OsAttentionRow } from "../lib/attention-model";
import { useAttentionJump } from "./use-attention-jump";
import { useOpenTarget } from "./use-open-target";
import { useOsShell } from "./use-os-shell";

export function useMenubarAttentionSelection(
  onOverlayOpenChange: (overlay: DesktopOverlay, open: boolean) => void
) {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const jumpToSession = useAttentionJump();
  const openItem = useOpenTarget();
  const open = (target: OsOpenTarget) => {
    void coordinator
      .userOpen(target)
      .catch(() =>
        notifyUser({
          message: m.shell_commands_couldnt_open_this_notification_try_again(),
          tone: "error",
        })
      );
  };

  return (row: OsAttentionRow) => {
    onOverlayOpenChange("bell", false);
    switch (row.kind) {
      case "session":
        jumpToSession({
          sessionId: row.id,
          agentName: row.agentName,
          workspaceId: row.workspaceId,
          reuseSessionWindow: true,
        });
        return;
      case "operator-notice":
        jumpToSession({
          sessionId: row.sessionId,
          workspaceId: row.workspaceId,
          reuseSessionWindow: true,
        });
        return;
      // Loop rows open in place under All projects, bound to their own scope.
      case "loop-node": {
        const route = row.runId
          ? { pathname: `/loop-runs/${encodeURIComponent(row.runId)}`, search: {} }
          : { pathname: "/loop-runs", search: { nodes: row.state } };
        // A summary row names no owner: it opens the Runs view of the current scope.
        if (row.workspaceId === undefined) {
          open({ app: "loops", route });
          return;
        }
        openItem(
          { app: "loops", binding: ownerDataScope(row.workspaceId), route },
          m.shell_commands_couldnt_open_this_notification_try_again()
        );
        return;
      }
      case "loop-request":
        openItem(
          {
            app: "loops",
            binding: ownerDataScope(row.workspaceId),
            route: loopRequestLocation(row),
          },
          m.shell_commands_couldnt_open_this_notification_try_again()
        );
        return;
      case "terminal-input":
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
        return;
      case "retired-hook":
        open({ app: "settings", route: { pathname: "/settings/hooks", search: {} } });
        return;
      case "automation-failure": {
        const collection = row.automationKind === "job" ? "jobs" : "triggers";
        openItem(
          {
            app: "automations",
            binding: ownerDataScope(row.workspaceId),
            route: {
              pathname: `/automations/${collection}/${encodeURIComponent(row.automationId)}`,
              search: { from_bell: true },
            },
          },
          m.shell_commands_couldnt_open_this_notification_try_again()
        );
        return;
      }
      // Settings is not bound to a project: it opens on the exact server whose sign-in ended.
      case "mcp-auth":
        open({ app: "settings", route: mcpAuthNoticeLocation(row.target, row.id) });
        return;
      // Nothing to open: the bell marks it read where it is activated.
      case "layout-upgrade":
        return;
    }
  };
}
