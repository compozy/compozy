import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { useSessionComposerMCP } from "../hooks/use-session-composer-mcp";
import { sessionKeys } from "../lib/query-keys";
import type { SessionPayload } from "../types";
import { MCPComposerControl } from "./mcp-composer-control";
import { SessionComposerMCPPanels } from "./session-composer-mcp-panels";

export interface SessionComposerMCPProps {
  session: SessionPayload;
}

/**
 * Feeds the composer's MCP control. The session's `mcp_summary` drives the trigger; the session MCP
 * route is read while the popover is open or a change is pending (where a failed reload shows), and
 * the stream's `session.mcp_changed` / `session.mcp_reloaded` events reread both.
 */
export function SessionComposerMCP({ session }: SessionComposerMCPProps) {
  const { summary, model, actions, open, changeOpen, manage } = useSessionComposerMCP(session);
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const revision = summary?.hosted_revision;
  const previous = useRef(revision);
  // A refreshed summary can arrive without a transcript event, even with unchanged counts.
  useEffect(() => {
    if (previous.current === revision) return;
    previous.current = revision;
    void queryClient.invalidateQueries({
      queryKey: sessionKeys.forComputer(computerId).mcp(session.workspace_id ?? "", session.id),
      exact: true,
    });
  }, [computerId, queryClient, revision, session.id, session.workspace_id]);

  if (summary === null) return null;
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
      onManage={manage}
      rowPanel={<SessionComposerMCPPanels actions={actions} onOpenSettings={manage} />}
      open={open}
      onOpenChange={changeOpen}
    />
  );
}
