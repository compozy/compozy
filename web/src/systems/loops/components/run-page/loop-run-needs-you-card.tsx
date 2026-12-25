import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { Bell, Check, PenLine, X } from "@compozy/ui/icons";

import { Button, cn, Eyebrow, StateGlyph } from "@compozy/ui";

import type {
  LoopApprovalFact,
  LoopApprovalRequest,
  LoopGateDecision,
} from "../../lib/loop-events";
import { isTerminalLoopStatus } from "../../lib/loop-formatters";
import type { LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import { humanizeLoopNodeId } from "../../lib/loop-node-labels";
import { partitionQuarantinedNodes } from "../../lib/loop-quarantine-recovery";
import type { LoopRequestView } from "../../lib/loop-request-model";
import type { LoopRunRecord } from "../../types";
import { LoopSection } from "../loop-section";
import {
  LoopQuarantineRows,
  type LoopQuarantineGroupAction,
} from "./recovery/loop-quarantine-rows";
import {
  LoopRequestQuestionnaire,
  type LoopRequestFocusTarget,
  type LoopRunRequestState,
} from "./requests/loop-request-questionnaire";

interface LoopRunNeedsYouCardProps {
  run: LoopRunRecord;
  /** Current approval context from durable detail or a matching live frame. */
  request: LoopApprovalRequest | null;

  fallbackFacts: LoopApprovalFact[];
  isPending?: boolean;
  isQuarantinePending?: boolean;
  /** When true, the approval decision block renders. */
  showApproval?: boolean;
  /** Quarantined lanes that need an entry point above the fold. */
  quarantinedNodes?: readonly LoopNodeLifecycle[];

  requests?: readonly LoopRequestView[];
  requestFocus?: LoopRequestFocusTarget;
  requestState?: LoopRunRequestState;
  workspaceId?: string;
  onOpenQuarantine?: (nodeId: string) => void;
  onOpenQuarantineGroup?: (reason: string) => void;
  onQuarantineGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
  onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
  onDecision: (decision: LoopGateDecision, gateId: string) => void;
}

const gateDecisionsForLocale = (locale = getLocale()) =>
  [
    {
      decision: "approve",
      testId: "loop-approval-approve",
      variant: "primary",
      className: undefined,
      icon: Check,
      label: m.loops_approve_resume({}, { locale }),
    },
    {
      decision: "request_changes",
      testId: "loop-approval-request-changes",
      variant: "secondary",
      className: undefined,
      icon: PenLine,
      label: m.loops_request_changes({}, { locale }),
    },
    {
      decision: "reject",
      testId: "loop-approval-reject",
      variant: "ghost",
      className: undefined,
      icon: X,
      label: m.loops_reject_halt({}, { locale }),
    },
  ] as const;

const NO_QUARANTINED_NODES: readonly LoopNodeLifecycle[] = [];
const NO_REQUEST_VIEWS: readonly LoopRequestView[] = [];

/**
 * The "Needs you" region: a neutral panelbox whose signal colour is the warning
 * state glyph. Requests present as a one-at-a-time questionnaire; approval decisions
 * and grouped or individual quarantine rows share the same shell.
 */
export function LoopRunNeedsYouCard({
  run,
  request,
  fallbackFacts,
  isPending,
  isQuarantinePending = false,
  showApproval = true,
  quarantinedNodes = NO_QUARANTINED_NODES,
  requests = NO_REQUEST_VIEWS,
  requestFocus,
  requestState,
  workspaceId = "",
  onOpenQuarantine,
  onOpenQuarantineGroup,
  onQuarantineGroupAction,
  onSingleWatchAmend,
  onSingleNodeVerb,
  onDecision,
}: LoopRunNeedsYouCardProps) {
  const locale = useLocale();

  if (!showApproval && quarantinedNodes.length === 0 && requests.length === 0) return null;
  const partition = partitionQuarantinedNodes(quarantinedNodes);
  const quarantineRowCount = partition.groups.length + partition.genericNodes.length;
  const gistCount = (showApproval ? 1 : 0) + quarantineRowCount + requests.length;
  const runEnded = isTerminalLoopStatus(run.status);

  return (
    <LoopSection
      data-testid="loop-run-needs-you"
      gist={`${gistCount} ${gistCount === 1 ? m.loops_item({}, { locale }) : m.loops_items({}, { locale })}`}
      icon={<Bell aria-hidden="true" />}
      title={m.loops_needs_you({}, { locale })}
    >
      <div className="overflow-hidden rounded-lg bg-card shadow-card">
        {requests.length > 0 ? (
          <LoopRequestQuestionnaire
            requestFocus={requestFocus}
            requests={requests}
            requestState={requestState}
            workspaceId={workspaceId}
          />
        ) : null}
        {showApproval ? (
          <LoopRunApprovalDecision
            run={run}
            request={request}
            fallbackFacts={fallbackFacts}
            isPending={isPending}
            onDecision={onDecision}
            followsRequests={requests.length > 0}
          />
        ) : null}
        {quarantinedNodes.length > 0 ? (
          <LoopQuarantineRows
            hasLeadingRows={showApproval || requests.length > 0}
            isPending={isQuarantinePending}
            nodes={quarantinedNodes}
            onGroupAction={onQuarantineGroupAction}
            onOpenQuarantine={onOpenQuarantine}
            onOpenQuarantineGroup={onOpenQuarantineGroup}
            onSingleNodeVerb={onSingleNodeVerb}
            onSingleWatchAmend={onSingleWatchAmend}
            runEnded={runEnded}
          />
        ) : null}
      </div>
    </LoopSection>
  );
}

/** Renders approval context and its decisions independently of requests and quarantine rows. */
function LoopRunApprovalDecision({
  run,
  request,
  fallbackFacts,
  isPending,
  onDecision,
  followsRequests,
  className,
  ...props
}: ComponentProps<"div"> &
  Pick<
    LoopRunNeedsYouCardProps,
    "run" | "request" | "fallbackFacts" | "isPending" | "onDecision"
  > & { followsRequests: boolean }) {
  const locale = useLocale();

  const gateId = request?.gateId ?? run.active_gate_id ?? "approve";
  const facts = request?.facts && request.facts.length > 0 ? request.facts : fallbackFacts;
  const gateName = request?.gateId ?? run.active_gate_id ?? "";
  const micro = [
    gateName === "" ? null : humanizeLoopNodeId(gateName),
    run.generation > 0
      ? m.loops_round_generation({ generation: run.generation }, { locale })
      : null,
  ]
    .filter((part): part is string => part !== null)
    .join(" · ");
  return (
    <div
      className={cn(
        "flex items-start gap-3 px-4 py-3.5",
        followsRequests && "border-t border-line-soft",
        className
      )}
      data-testid="loop-run-needs-approval"
      {...props}
    >
      <StateGlyph className="mt-1" state="attention" />
      <div className="min-w-0 flex-1">
        <div className="text-ws-name font-medium text-fg-strong">
          {request?.title ?? m.loops_approve_to_continue_this_run({}, { locale })}
        </div>
        <p className="mt-1 max-w-[62ch] text-small-body leading-relaxed text-muted-foreground">
          {request?.prompt ??
            m.loops_this_run_is_waiting_for_your_approval_approving({}, { locale })}
        </p>
        {facts.length > 0 ? (
          <div className="mt-3 flex flex-wrap gap-x-6 gap-y-2">
            {facts.map(fact => (
              <div key={fact.label} className="flex flex-col gap-0.5" data-testid="loop-run-fact">
                <Eyebrow className="text-faint">{fact.label}</Eyebrow>
                <span className="font-mono text-mono-id tabular-nums text-fg">{fact.value}</span>
              </div>
            ))}
          </div>
        ) : null}
        <div className="mt-4 flex flex-wrap gap-2">
          {gateDecisionsForLocale(locale).map(
            ({ decision, testId, variant, className, icon: Icon, label }) => (
              <Button
                key={decision}
                className={className}
                data-testid={testId}
                disabled={isPending}
                onClick={() => onDecision(decision, gateId)}
                size="sm"
                type="button"
                variant={variant}
              >
                <Icon aria-hidden="true" className="size-3.5" />
                {label}
              </Button>
            )
          )}
        </div>
        {micro === "" ? null : (
          <div
            className="mt-3 text-form-hint text-faint"
            data-testid="loop-run-needs-approval-origin"
          >
            {micro}
          </div>
        )}
      </div>
    </div>
  );
}
