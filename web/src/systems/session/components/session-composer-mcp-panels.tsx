import { useState } from "react";

import { Button, PopoverPanel } from "@compozy/ui";
import { ChevronRight, CircleAlert } from "@compozy/ui/icons";
import {
  MCPAllowPanel,
  MCPAnchoredPanel,
  MCPIssuePanel,
  MCPSignInPopover,
  mcpAllowPanelLaunch,
  mcpPanelAnchor,
  type MCPPanelAnchor,
} from "@/systems/settings";

import type { SessionMCPActions } from "../hooks/use-session-mcp-actions";
import { sessionMCPServerTarget, type SessionMCPHostedIssue } from "../lib/session-mcp-view";

export interface SessionComposerMCPPanelsProps {
  actions: SessionMCPActions;
  onOpenSettings?: () => void;
}

/**
 * The composer's row panels, each beside the row button that opened it and inside the popover so
 * pressing them keeps it open: sign in, review a project server before allowing it, and why a
 * server is not working. The allow and issue panels show the server's live row from the session's
 * MCP read, so a check's answer shows in the open panel.
 */
export function SessionComposerMCPPanels({
  actions,
  onOpenSettings,
}: SessionComposerMCPPanelsProps) {
  const panel = actions.panel;
  const row = panel?.row;
  const source = row?.source.path?.trim() || undefined;
  return (
    <>
      <MCPSignInPopover
        authorize={actions.authorization.authorize}
        server={actions.authorization.server}
        appliesOn="next-message"
        side="right"
        align="start"
      />
      <MCPAnchoredPanel
        anchor={panel?.anchor ?? null}
        open={panel !== null}
        onClose={actions.closePanel}
        side="right"
        align="start"
      >
        {panel?.kind === "allow" && row ? (
          <MCPAllowPanel
            server={row.name}
            reason={row.approval?.reason === "changed" ? "changed" : "added"}
            source={source}
            launch={mcpAllowPanelLaunch(row)}
            appliesOn="next-message"
            allowing={actions.panelAllowing}
            onAllow={() => actions.allow(row)}
            onClose={actions.closePanel}
          />
        ) : null}
        {panel?.kind === "check" && row ? (
          <MCPIssuePanel
            server={row.name}
            reason={row.reason}
            failureClass={row.failure_class}
            local={row.transport === "stdio"}
            checking={actions.panelChecking}
            stillFailing={actions.panelStillFailing}
            onCheck={() => actions.check(sessionMCPServerTarget(row))}
            onOpenSettings={
              onOpenSettings
                ? () => {
                    actions.closePanel();
                    onOpenSettings();
                  }
                : undefined
            }
            onClose={actions.closePanel}
          />
        ) : null}
      </MCPAnchoredPanel>
    </>
  );
}

// The runtime owns delivery. The Settings issue panel always offers a daemon check.
export function SessionMCPHostedIssueAction({ issue }: { issue: SessionMCPHostedIssue }) {
  const [anchor, setAnchor] = useState<MCPPanelAnchor | null>(null);
  const close = () => setAnchor(null);
  return (
    <>
      <Button
        type="button"
        size="xs"
        variant="quiet"
        className="ms-auto shrink-0 text-muted-foreground"
        aria-label={issue.title}
        aria-haspopup="dialog"
        aria-expanded={anchor !== null}
        onClick={event => setAnchor(anchor ? null : mcpPanelAnchor(event.currentTarget))}
      >
        {issue.label}
        <ChevronRight data-icon="inline-end" />
      </Button>
      <MCPAnchoredPanel
        anchor={anchor}
        open={anchor !== null}
        onClose={close}
        side="right"
        align="start"
      >
        <PopoverPanel
          data-testid="mcp-issue-panel"
          icon={CircleAlert}
          tone="destructive"
          title={<span className="whitespace-normal wrap-anywhere">{issue.title}</span>}
          onClose={close}
        >
          {issue.explanation ? (
            <p className="text-small-body text-fg">{issue.explanation}</p>
          ) : null}
          {issue.runtimeReason ? (
            <p className="text-small-body whitespace-pre-wrap text-fg wrap-anywhere">
              {issue.runtimeReason}
            </p>
          ) : null}
        </PopoverPanel>
      </MCPAnchoredPanel>
    </>
  );
}
