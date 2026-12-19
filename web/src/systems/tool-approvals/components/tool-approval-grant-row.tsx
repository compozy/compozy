import * as m from "@compozy/i18n/messages/approvals";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { Shield } from "@compozy/ui/icons";

import { Button, ListingRow, Pill, Time } from "@compozy/ui";

import { humanizeToolId } from "@/systems/session";

import { toolApprovalDecisionTone } from "../lib/decision-tone";
import type { ToolApprovalGrant } from "../types";
import { approvalGrantDecisionLabel, approvalGrantScopeLabel } from "./tool-approval-grant-labels";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

export interface ToolApprovalGrantRowProps {
  grant: ToolApprovalGrant;
  onRevoke: (grant: ToolApprovalGrant) => void;
}

/**
 * One remembered decision. The row states whether daemon truth is exact, agent-wide,
 * input-wide, or tool-wide in plain words; the grant id, raw tool id, and input
 * digest ride on data attributes and the title tooltip.
 */
export function ToolApprovalGrantRow({ grant, onRevoke }: ToolApprovalGrantRowProps) {
  const locale = useLocale();

  const scopeId = useId();
  const decisionId = useId();
  const scopeLabel = approvalGrantScopeLabel(grant, locale);
  const toolLabel = humanizeToolId(grant.tool_id);
  return (
    <ListingRow
      data-testid="tool-approval-grant-row"
      data-grant-id={grant.id}
      data-access-scope={grant.access_scope || undefined}
      data-input-digest={grant.input_digest || undefined}
      data-tool-id={grant.tool_id}
      interactive={false}
    >
      <ListingRow.Icon>
        <Shield aria-hidden="true" className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title className="wrap-anywhere whitespace-normal" title={grant.tool_id}>
            {toolLabel}
          </ListingRow.Title>
          <Pill
            data-testid={`tool-approval-grant-decision-${grant.id}`}
            id={decisionId}
            form="plain"
            size="sm"
            tone={toolApprovalDecisionTone(grant.decision)}
          >
            <Pill.Dot />
            {approvalGrantDecisionLabel(grant.decision, locale)}
          </Pill>
        </ListingRow.Name>
        <ListingRow.Meta>
          <span
            id={scopeId}
            className="inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-form-hint text-muted-foreground"
          >
            <span data-testid={`tool-approval-grant-scope-${grant.id}`}>{scopeLabel}</span>
            {grant.agent_name ? (
              <AgentIdentityChip
                name={grant.agent_name}
                labelClassName="wrap-anywhere whitespace-normal"
              />
            ) : null}
          </span>
          <span className="inline-flex flex-wrap items-center gap-x-1">
            {m.approvals_last_used({}, { locale })}
            <Time
              className="tabular-nums"
              data-testid={`tool-approval-grant-last-used-${grant.id}`}
              iso={grant.last_used_at}
            />
          </span>
        </ListingRow.Meta>
      </ListingRow.Main>
      <ListingRow.Trail>
        {/* A worded control, like the terminal permission rows in the same list. */}
        <Button
          aria-describedby={`${decisionId} ${scopeId}`}
          aria-label={m.approvals_revoke_tool_label_decision({ tool_label: toolLabel }, { locale })}
          data-testid={`tool-approval-grant-revoke-${grant.id}`}
          onClick={() => onRevoke(grant)}
          size="sm"
          type="button"
          variant="quiet"
        >
          {m.approvals_revoke({}, { locale })}
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}
