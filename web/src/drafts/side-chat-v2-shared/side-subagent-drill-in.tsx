import { ArrowLeft, ArrowUpRight, Check, Eye, Square } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  Dock,
  Markdown,
  StateGlyph,
  ToolCallRow,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";

import { PermissionDockView } from "@/systems/session/components/permission-dock-view";
import { isSubagentStoppable } from "@/systems/session/components/subagents/subagent-format";
import { SubagentRowTrail } from "@/systems/session/components/subagents/subagent-row-trail";
import { SubagentRuntimeMeta } from "@/systems/session/components/subagents/subagent-runtime-meta";

import { agentDisplayLabel } from "./fixtures";
import type {
  SideChatClarificationRequest,
  SideChatMessage,
  SideChatSubagentRecord,
} from "./types";

const EMPTY_OBSERVED_STEPS: NonNullable<SideChatSubagentRecord["observedSteps"]> = [];

function SubagentDrillInHeader({
  sideTitle,
  record,
  isDelegated,
  canStop,
  onBack,
  onStop,
}: {
  sideTitle: string;
  record: SideChatSubagentRecord;
  isDelegated: boolean;
  canStop: boolean;
  onBack: () => void;
  onStop?: () => void;
}) {
  const { view } = record;
  return (
    <div className="flex shrink-0 flex-col gap-2 border-b border-line-soft px-3.5 py-2.5">
      <div className="flex items-center gap-2">
        <Button
          className="-ml-1.5 max-w-full"
          data-testid="side-subagent-back"
          onClick={onBack}
          size="xs"
          type="button"
          variant="quiet"
        >
          <ArrowLeft aria-hidden="true" data-icon="inline-start" />
          <span className="truncate">Back to {sideTitle}</span>
        </Button>

        <div className="ml-auto flex shrink-0 items-center gap-1">
          {canStop && onStop ? (
            <Button
              data-testid="side-subagent-stop"
              onClick={onStop}
              size="xs"
              type="button"
              variant="secondary"
            >
              <Square aria-hidden="true" className="size-2.5 fill-current" />
              Stop
            </Button>
          ) : null}
          {isDelegated ? (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    aria-label="Open subagent as session"
                    data-testid="side-subagent-open"
                    onClick={() => toast.message(`Opening subagent session "${view.title}"`)}
                    size="xs"
                    type="button"
                    variant="quiet"
                  />
                }
              >
                Open
                <ArrowUpRight aria-hidden="true" data-icon="inline-end" />
              </TooltipTrigger>
              <TooltipContent>Open subagent as session</TooltipContent>
            </Tooltip>
          ) : (
            <span
              className="inline-flex items-center gap-1 text-micro text-subtle"
              data-testid="side-subagent-native-badge"
            >
              <Eye aria-hidden="true" className="size-3" />
              Observed only
            </span>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1">
        <p className="text-body font-medium text-fg-strong">{view.title}</p>
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
          <SubagentRuntimeMeta subagent={view} />
          <SubagentRowTrail glyph subagent={view} />
        </div>
      </div>
    </div>
  );
}

function DelegatedSubagentBody({
  messages,
  resultPreview,
  showResult,
}: {
  messages: readonly SideChatMessage[];
  resultPreview: string;
  showResult: boolean;
}) {
  return (
    <>
      {messages.map(msg =>
        msg.role === "user" ? (
          <div className="flex w-full justify-end" key={msg.id}>
            <div className="max-w-[90%] rounded-lg bg-surface-2 px-3.5 py-2.5 text-small-body leading-relaxed text-fg">
              {msg.text}
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-1" key={msg.id}>
            <Markdown className="text-small-body text-fg" compact="relaxed">
              {msg.text}
            </Markdown>
          </div>
        )
      )}
      {showResult ? (
        <div className="rounded-md border border-line-soft bg-canvas-soft px-3.5 py-2.5 text-small-body text-fg-2">
          <span className="font-medium text-fg-strong">Result: </span>
          {resultPreview}
        </div>
      ) : null}
    </>
  );
}

function NativeSubagentActivityBody({
  steps,
}: {
  steps: NonNullable<SideChatSubagentRecord["observedSteps"]>;
}) {
  return (
    <div className="flex flex-col gap-3" data-testid="side-subagent-native-activity">
      <p className="text-small-body text-muted-foreground">
        This subagent runs inside the provider&apos;s own runtime. CompozyOS observes its activity
        read-only; stop, open, and approval controls are unavailable.
      </p>
      <div className="flex flex-col gap-1.5">
        {steps.map(step => (
          <ToolCallRow
            key={step.id}
            preview={step.detail}
            status={step.status === "running" ? "running" : "success"}
            toolName={step.tool}
          />
        ))}
      </div>
    </div>
  );
}

function SubagentClarificationDock({
  clarification,
  onAnswer,
}: {
  clarification: SideChatClarificationRequest;
  onAnswer: (optionId: string) => void;
}) {
  const [selectedChoice, setSelectedChoice] = useState<string>(
    () =>
      clarification.options.find(opt => opt.recommended)?.id ?? clarification.options[0]?.id ?? ""
  );

  return (
    <Dock aria-label="Subagent question" role="region">
      <Dock.Head>
        <StateGlyph size="sm" state="attention" />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Dock.Title>{clarification.question}</Dock.Title>
          <span className="text-micro text-subtle">{clarification.description}</span>
        </span>
      </Dock.Head>
      <Dock.Body>
        <ChoiceList>
          {clarification.options.map((opt, idx) => (
            <ChoiceRow
              aria-pressed={selectedChoice === opt.id}
              key={opt.id}
              onClick={() => setSelectedChoice(opt.id)}
            >
              <ChoiceKey>{idx + 1}</ChoiceKey>
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="text-small-body font-medium text-fg">
                  {opt.label}
                  {opt.recommended ? (
                    <span className="ml-1.5 text-micro font-normal text-subtle">Recommended</span>
                  ) : null}
                </span>
                {opt.detail ? (
                  <span className="text-micro text-muted-foreground">{opt.detail}</span>
                ) : null}
              </span>
            </ChoiceRow>
          ))}
        </ChoiceList>
      </Dock.Body>
      <Dock.Actions className="justify-end border-t border-line pt-2.5">
        <Button
          data-testid="side-subagent-send-answer"
          onClick={() => onAnswer(selectedChoice)}
          size="sm"
          type="button"
          variant="primary"
        >
          Send answer
        </Button>
      </Dock.Actions>
    </Dock>
  );
}

function SubagentDecisionFooter({
  record,
  viewer,
  onDecidePermission,
  onAnswerClarification,
}: {
  record: SideChatSubagentRecord;
  viewer: boolean;
  onDecidePermission: (decision: string) => void;
  onAnswerClarification: (optionId: string) => void;
}) {
  const { view, pendingPermission, pendingClarification } = record;
  const openClarification =
    pendingClarification && !pendingClarification.answeredOptionId ? pendingClarification : null;

  if (!viewer && (pendingPermission || openClarification)) {
    return (
      <div
        className="flex shrink-0 flex-col gap-3 border-t border-line-soft bg-canvas px-3.5 py-3"
        data-testid="side-subagent-decision-dock"
      >
        {pendingPermission ? (
          <PermissionDockView
            agentName={agentDisplayLabel(view.runtime.agent ?? "sql-analyst")}
            countLabel={openClarification ? "1/2" : null}
            decide={onDecidePermission}
            decisionOptions={["allow-once", "allow-always", "reject-once", "reject-always"]}
            isSubmitting={false}
            origin={
              <span className="text-micro text-subtle">
                Scoped to subagent · Main session untouched
              </span>
            }
            permission={pendingPermission}
            subject="sqlite3 .compozy/global.db 'EXPLAIN QUERY PLAN SELECT id, updated_at FROM ledger_entries WHERE invoice_id = ? ORDER BY created_at DESC LIMIT 50;'"
            terminalDetail={null}
          />
        ) : openClarification ? (
          <SubagentClarificationDock
            clarification={openClarification}
            onAnswer={onAnswerClarification}
          />
        ) : null}
      </div>
    );
  }

  return (
    <div className="flex shrink-0 items-center gap-2 border-t border-line-soft px-4 py-2.5 text-small-body text-muted-foreground">
      <Check aria-hidden="true" className="size-3.5 text-success" />
      <span>Read-only subagent view · No pending approvals</span>
    </div>
  );
}

export interface SideSubagentDrillInProps {
  sideTitle: string;
  record: SideChatSubagentRecord;
  viewer?: boolean;
  onBack: () => void;
  onStop?: () => void;
  onDecidePermission: (decision: string) => void;
  onAnswerClarification: (optionId: string) => void;
}

/**
 * S5 Inline subagent drill-in inside the side panel (`_uiux.md` S5, `US-007`).
 *
 * - `origin === "delegated"` (with `child_session_id`): shows `← Back to {side title}`,
 *   status trail, Stop (when live), Open as session, read-only transcript (no prompt composer),
 *   and child-scoped permission & clarification decision controls targeting `child_session_id`.
 * - `origin === "provider_native"`: strictly omits Stop, Open, and decision controls;
 *   renders read-only observed activity only.
 */
export function SideSubagentDrillIn({
  sideTitle,
  record,
  viewer = false,
  onBack,
  onStop,
  onDecidePermission,
  onAnswerClarification,
}: SideSubagentDrillInProps) {
  const { view, messages, pendingPermission, observedSteps } = record;
  const isDelegated = view.origin === "delegated" && Boolean(view.child_session_id);
  const canStop = isDelegated && isSubagentStoppable(view) && !viewer;

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-origin={view.origin}
      data-testid="side-subagent-drill-in"
    >
      <SubagentDrillInHeader
        canStop={canStop}
        isDelegated={isDelegated}
        onBack={onBack}
        onStop={onStop}
        record={record}
        sideTitle={sideTitle}
      />

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-4">
        {isDelegated ? (
          <DelegatedSubagentBody
            messages={messages}
            resultPreview={view.result_preview}
            showResult={Boolean(view.result_preview) && !pendingPermission}
          />
        ) : (
          <NativeSubagentActivityBody steps={observedSteps ?? EMPTY_OBSERVED_STEPS} />
        )}
      </div>

      {isDelegated ? (
        <SubagentDecisionFooter
          onAnswerClarification={onAnswerClarification}
          onDecidePermission={onDecidePermission}
          record={record}
          viewer={viewer}
        />
      ) : null}
    </div>
  );
}
