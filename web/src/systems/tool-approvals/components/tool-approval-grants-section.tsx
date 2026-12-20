import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/approvals";
import { useLocale } from "@compozy/i18n/react";
import { Plus, Shield, Trash2 } from "@compozy/ui/icons";

import {
  Button,
  ConfirmDialog,
  DataSurface,
  ListGroup,
  ListingRowSkeleton,
  Section,
} from "@compozy/ui";

// Narrow entry: this section must not pull the emulator into settings.
import { humanizeToolId } from "@/systems/session";
import { TerminalGrantRow, terminalGrantFromToolGrant } from "@/systems/terminal/parts";

import { useToolApprovalGrantsPanel } from "../hooks/use-tool-approval-grants-panel";
import type { ToolApprovalGrant } from "../types";
import { ToolApprovalGrantSetDialog } from "./tool-approval-grant-set-dialog";
import { approvalGrantDecisionLabel, approvalGrantScopeLabel } from "./tool-approval-grant-labels";
import { ToolApprovalGrantRow } from "./tool-approval-grant-row";
import { humanizeAgentSlug } from "@/systems/agent/lib/agent-identity";

/** The row reads a slug here; a grant for any agent keeps its words. */
function terminalAgentLabel(grant: { agentName: string }, locale: Locale) {
  return grant.agentName === "any agent"
    ? m.approvals_any_agent({}, { locale })
    : humanizeAgentSlug(grant.agentName);
}

const TEST_ID = "settings-page-general-tool-approvals";
const LIST_CLASS = "overflow-hidden rounded-lg bg-card shadow-card";

/**
 * Permissions → "Remembered decisions": the active workspace's remembered native-tool
 * approval decisions, with explicit wider set and per-row revoke. All states are local so
 * they never block editing the rest of general settings.
 */
export function ToolApprovalGrantsSection() {
  const locale = useLocale();

  const { hasWorkspace, state, grants, total, error, onRetry, set, revoke } =
    useToolApprovalGrantsPanel();
  const target = revoke.target;

  return (
    <Section
      divided
      label={m.approvals_remembered_decisions({}, { locale })}
      count={state === "ready" ? total : undefined}
      data-testid={`${TEST_ID}-section`}
      right={
        <Button
          data-testid={`${TEST_ID}-set-open`}
          disabled={!hasWorkspace}
          onClick={set.open}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" />
          {m.approvals_add_rule({}, { locale })}
        </Button>
      }
    >
      <DataSurface state={state}>
        <DataSurface.Loading
          className={LIST_CLASS}
          data-testid={`${TEST_ID}-loading`}
          label={m.approvals_loading_remembered_decisions({}, { locale })}
        >
          <ListingRowSkeleton count={3} trail="pill" />
        </DataSurface.Loading>
        <DataSurface.Error
          action={
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              {m.approvals_retry({}, { locale })}
            </Button>
          }
          data-testid={`${TEST_ID}-error`}
          description={error?.message}
          icon={Shield}
          size="compact"
          title={m.approvals_couldnt_load_remembered_decisions({}, { locale })}
        />
        <DataSurface.Empty
          data-testid={`${TEST_ID}-empty`}
          description={m.approvals_empty_description({}, { locale })}
          icon={Shield}
          size="compact"
          title={m.approvals_no_remembered_decisions_yet({}, { locale })}
        />
        <DataSurface.Content className={LIST_CLASS} data-testid={`${TEST_ID}-list`}>
          {renderGrantRows(grants, revoke.open, locale)}
        </DataSurface.Content>
      </DataSurface>
      <ToolApprovalGrantSetDialog
        canSubmit={set.canSubmit}
        draft={set.draft}
        error={set.error}
        isPending={set.isPending}
        onChange={set.change}
        onOpenChange={open => {
          if (!open) set.close();
        }}
        onSubmit={set.submit}
        open={set.isOpen}
      />
      <ConfirmDialog
        cancelButtonProps={{
          "data-testid": `${TEST_ID}-revoke-cancel`,
          disabled: revoke.isPending,
        }}
        cancelLabel={m.approvals_cancel({}, { locale })}
        confirmButtonProps={{ "data-testid": `${TEST_ID}-revoke-confirm` }}
        confirmIcon={Trash2}
        confirmLabel={m.approvals_revoke_decision({}, { locale })}
        contentProps={{ "data-testid": `${TEST_ID}-revoke` }}
        description={revokeDescription(target, locale)}
        error={revoke.error}
        errorProps={{ "data-testid": `${TEST_ID}-revoke-error` }}
        isPending={revoke.isPending}
        note={target ? revokeSummary(target, locale) : undefined}
        noteProps={{ className: "text-form-hint wrap-anywhere" }}
        descriptionProps={{ className: "wrap-anywhere" }}
        onConfirm={revoke.confirm}
        onOpenChange={next => {
          if (!next) revoke.close();
        }}
        open={revoke.isOpen}
        title={m.approvals_revoke_this_decision({}, { locale })}
        tone="destructive"
      />
    </Section>
  );
}

function renderGrantRows(
  grants: ToolApprovalGrant[],
  onRevoke: (grant: ToolApprovalGrant) => void,
  locale: Locale
) {
  const terminalGrants: {
    source: ToolApprovalGrant;
    grant: NonNullable<ReturnType<typeof terminalGrantFromToolGrant>>;
  }[] = [];
  const other: ToolApprovalGrant[] = [];
  for (const grant of grants) {
    const terminalGrant = terminalGrantFromToolGrant(grant, locale);
    if (terminalGrant) {
      terminalGrants.push({ source: grant, grant: terminalGrant });
    } else {
      other.push(grant);
    }
  }
  return (
    <>
      {terminalGrants.length > 0 ? (
        <ListGroup
          className={other.length > 0 ? "border-b border-line" : undefined}
          data-testid={`${TEST_ID}-terminal-group`}
          label={m.approvals_terminal({}, { locale })}
        >
          {terminalGrants.map(({ source, grant }) => (
            <TerminalGrantRow
              agentLabel={terminalAgentLabel(grant, locale)}
              grant={grant}
              key={source.id}
              onRevoke={() => onRevoke(source)}
            />
          ))}
        </ListGroup>
      ) : null}
      {other.map(grant => (
        <ToolApprovalGrantRow grant={grant} key={grant.id} onRevoke={onRevoke} />
      ))}
    </>
  );
}

function revokeSummary(target: ToolApprovalGrant, locale: Locale) {
  return [
    approvalGrantDecisionLabel(target.decision, locale),
    approvalGrantScopeLabel(target, locale),
    target.agent_name ? humanizeAgentSlug(target.agent_name) : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function revokeDescription(target: ToolApprovalGrant | null, locale: Locale): string | null {
  if (!target) return null;
  const owner = target.workspace_id
    ? m.approvals_this_project({}, { locale })
    : m.approvals_user_scope({}, { locale });
  const terminal = terminalGrantFromToolGrant(target, locale);
  if (terminal) {
    return m.approvals_forget_command({ owner }, { locale });
  }
  return m.approvals_forget_decision({ tool: humanizeToolId(target.tool_id), owner }, { locale });
}
