import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { ownerDataScope } from "@/systems/workspace";
import { notifyUser } from "@/lib/user-feedback";
import type { OsOpenTarget } from "../lib/os-types";
import { loopRequestLocation } from "@/systems/loops";
import { mcpAuthNoticeLocation } from "@/systems/settings";
import { restartNoticeLocation } from "@/systems/settings/lib/restart-notice-target";

import type { DesktopOverlay } from "./use-desktop-overlays";
import type { OsAttentionRow } from "../lib/attention-model";
import { BROWSER_LOGINS_RESOURCE } from "../lib/browser-login-notice";
import { useAttentionJump } from "./use-attention-jump";
import { useOpenTarget } from "./use-open-target";
import { useOsShell } from "./use-os-shell";
import { useTerminalInputJump } from "./use-terminal-input-jump";

export function useMenubarAttentionSelection(
  onOverlayOpenChange: (overlay: DesktopOverlay, open: boolean) => void
) {
  const locale = useLocale();
  const failureMessage = m.shell_commands_couldnt_open_this_notification_try_again({}, { locale });
  const { coordinator } = useOsShell();
  const jumpToSession = useAttentionJump();
  const jumpToTerminalInput = useTerminalInputJump();
  const openItem = useOpenTarget();
  const open = (target: OsOpenTarget) => {
    void coordinator.userOpen(target).catch(() =>
      notifyUser({
        message: failureMessage,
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
      case "operator-notice": {
        const restartReport = restartNoticeLocation(row, row.id);
        if (restartReport) {
          open({ app: "settings", route: restartReport });
          return;
        }
        if (row.resource === BROWSER_LOGINS_RESOURCE) {
          open({ app: "settings", route: { pathname: "/settings/browser", search: {} } });
          return;
        }
        jumpToSession({
          sessionId: row.sessionId,
          workspaceId: row.workspaceId,
          reuseSessionWindow: true,
        });
        return;
      }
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
        openItem({ app: "loops", binding: ownerDataScope(row.workspaceId), route }, failureMessage);
        return;
      }
      case "loop-request":
        openItem(
          {
            app: "loops",
            binding: ownerDataScope(row.workspaceId),
            route: loopRequestLocation(row),
          },
          failureMessage
        );
        return;
      case "terminal-input":
        jumpToTerminalInput(row);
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
          failureMessage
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
