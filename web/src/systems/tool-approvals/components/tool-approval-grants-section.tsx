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
function terminalAgentLabel(grant: { agentName: string }) {
  return grant.agentName === "any agent" ? grant.agentName : humanizeAgentSlug(grant.agentName);
}

const TEST_ID = "settings-page-general-tool-approvals";
const LIST_CLASS = "overflow-hidden rounded-lg bg-card shadow-card";

/**
 * Permissions → "Remembered decisions": the active workspace's remembered native-tool
 * approval decisions, with explicit wider set and per-row revoke. All states are local so
 * they never block editing the rest of general settings.
 */
export function ToolApprovalGrantsSection() {
  const { hasWorkspace, state, grants, total, error, onRetry, set, revoke } =
    useToolApprovalGrantsPanel();
  const target = revoke.target;

  return (
    <Section
      divided
      label="Remembered decisions"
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
          Add rule
        </Button>
      }
    >
      <DataSurface state={state}>
        <DataSurface.Loading
          className={LIST_CLASS}
          data-testid={`${TEST_ID}-loading`}
          label="Loading remembered decisions"
        >
          <ListingRowSkeleton count={3} trail="pill" />
        </DataSurface.Loading>
        <DataSurface.Error
          action={
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              Retry
            </Button>
          }
          data-testid={`${TEST_ID}-error`}
          description={error?.message}
          icon={Shield}
          size="compact"
          title="Couldn't load remembered decisions"
        />
        <DataSurface.Empty
          data-testid={`${TEST_ID}-empty`}
          description="When you choose Always allow or Never allow on a prompt, it shows up here."
          icon={Shield}
          size="compact"
          title="No remembered decisions yet"
        />
        <DataSurface.Content className={LIST_CLASS} data-testid={`${TEST_ID}-list`}>
          {renderGrantRows(grants, revoke.open)}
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
        cancelLabel="Cancel"
        confirmButtonProps={{ "data-testid": `${TEST_ID}-revoke-confirm` }}
        confirmIcon={Trash2}
        confirmLabel="Revoke decision"
        contentProps={{ "data-testid": `${TEST_ID}-revoke` }}
        description={revokeDescription(target)}
        error={revoke.error}
        errorProps={{ "data-testid": `${TEST_ID}-revoke-error` }}
        isPending={revoke.isPending}
        note={target ? revokeSummary(target) : undefined}
        noteProps={{ className: "text-form-hint wrap-anywhere" }}
        descriptionProps={{ className: "wrap-anywhere" }}
        onConfirm={revoke.confirm}
        onOpenChange={next => {
          if (!next) revoke.close();
        }}
        open={revoke.isOpen}
        title="Revoke this decision?"
        tone="destructive"
      />
    </Section>
  );
}

function renderGrantRows(
  grants: ToolApprovalGrant[],
  onRevoke: (grant: ToolApprovalGrant) => void
) {
  const terminalGrants: {
    source: ToolApprovalGrant;
    grant: NonNullable<ReturnType<typeof terminalGrantFromToolGrant>>;
  }[] = [];
  const other: ToolApprovalGrant[] = [];
  for (const grant of grants) {
    const terminalGrant = terminalGrantFromToolGrant(grant);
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
          label="Terminal"
        >
          {terminalGrants.map(({ source, grant }) => (
            <TerminalGrantRow
              agentLabel={terminalAgentLabel(grant)}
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

function revokeSummary(target: ToolApprovalGrant) {
  return [
    approvalGrantDecisionLabel(target.decision),
    approvalGrantScopeLabel(target),
    target.agent_name ? humanizeAgentSlug(target.agent_name) : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function revokeDescription(target: ToolApprovalGrant | null): string | null {
  if (!target) return null;
  const owner = target.workspace_id ? "this project" : "User scope";
  const terminal = terminalGrantFromToolGrant(target);
  if (terminal) {
    return `CompozyOS will forget this exact command in ${owner}. The next matching run will ask again.`;
  }
  return `CompozyOS will forget the decision for "${humanizeToolId(target.tool_id)}" in ${owner}. The next matching request will ask again.`;
}
