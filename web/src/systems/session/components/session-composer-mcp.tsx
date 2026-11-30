import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { useSessionMCP } from "../hooks/use-session-mcp";
import { useSessionMCPActions } from "../hooks/use-session-mcp-actions";
import { sessionMCPStateView, sessionMCPSummary } from "../lib/session-mcp-view";
import type { SessionPayload } from "../types";
import { MCPComposerControl } from "./mcp-composer-control";
import { SessionComposerMCPPanels } from "./session-composer-mcp-panels";

const MCP_SETTINGS_PATH = "/settings/mcp";

export interface SessionComposerMCPProps {
  session: SessionPayload;
}

/**
 * Feeds the composer's MCP control. The session's `mcp_summary` drives the trigger; the session MCP
 * route is read while the popover is open or a change is pending (where a failed reload shows), and
 * the stream's `session.mcp_changed` / `session.mcp_reloaded` events reread both.
 */
export function SessionComposerMCP({ session }: SessionComposerMCPProps) {
  const remote = isRemoteComputerId(useCurrentComputerId(session.computerId));
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const summary = sessionMCPSummary(session);
  const workspaceId = session.workspace_id ?? "";
  const model = useSessionMCP(workspaceId, session.id, session.profile_name, {
    open: open && summary !== null,
    pendingReload: summary?.pending_reload === true,
  });
  // Settings takes the composer's place on screen, so the popover closes before it opens instead
  // of floating detached from a composer that is no longer shown.
  const openSettings = () => {
    setOpen(false);
    if (remote) return;
    void navigate({ to: MCP_SETTINGS_PATH });
  };
  // Sign in resolves its Settings definition; Review and Not working act on the row itself.
  const hasSignIn =
    model.data?.compozy_servers.some(row => sessionMCPStateView(row.state).action === "sign_in") ??
    false;
  const actions = useSessionMCPActions({
    workspaceId,
    sessionId: session.id,
    profile: session.profile_name,
    data: model.data,
    enabled: open && hasSignIn,
    onUnresolved: openSettings,
  });
  if (summary === null) return null;
  const changeOpen = (next: boolean) => {
    setOpen(next);
    // Row panels live inside the popover: closing it ends a sign-in and closes the panel.
    if (!next) {
      actions.authorization.authorize.cancel();
      actions.closePanel();
    }
    // A pending change keeps the read running while closed, so opening alone would not
    // reread an answer that has gone out of date.
    if (next && summary.pending_reload) model.refresh();
  };
  const manage = () => {
    changeOpen(false);
    openSettings();
  };
  return (
    <MCPComposerControl
      summary={summary}
      data={model.data}
      loading={model.loading}
      failed={model.failed}
      onRetry={model.retry}
      onAction={actions.act}
      actingServer={actions.actingServer}
      actionsDisabled={actions.resolving || actions.allowing}
      activeServer={actions.activeServer}
      onManage={remote ? undefined : manage}
      rowPanel={
        <SessionComposerMCPPanels actions={actions} onOpenSettings={remote ? undefined : manage} />
      }
      open={open}
      onOpenChange={changeOpen}
    />
  );
}
