import { ArrowLeft, ArrowUpRight, Eye, Square } from "@compozy/ui/icons";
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
import { SessionSideMainStatus } from "@/systems/session/components/side-chat/session-side-main-status";
import { sideMainStatusOf, type SideMainStatusKind } from "@/systems/session/lib/session-side";
import {
  isSubagentStoppable,
  subagentDisplay,
} from "@/systems/session/components/subagents/subagent-format";
import { SubagentRuntimeMeta } from "@/systems/session/components/subagents/subagent-runtime-meta";

import { agentDisplayLabel } from "./fixtures";
import { HelpHint } from "./help-hint";
import { SideChatHideButton } from "./side-tab-strip";
import type {
  SideChatClarificationRequest,
  SideChatMessage,
  SideChatSubagentRecord,
} from "./types";

const EMPTY_OBSERVED_STEPS: NonNullable<SideChatSubagentRecord["observedSteps"]> = [];

interface SubagentHeaderProps {
  sideTitle: string;
  record: SideChatSubagentRecord;
  mainStatusKind: SideMainStatusKind;
  onMainStatusActivate?: () => void;
  onHide: () => void;
  onBack: () => void;
  onStop?: () => void;
}

function SubagentDrillInHeader({
  sideTitle,
  record,
  mainStatusKind,
  onMainStatusActivate,
  onHide,
  onBack,
  onStop,
  isDelegated,
}: SubagentHeaderProps & { isDelegated: boolean }) {
  const { view } = record;
  const { glyph, word } = subagentDisplay(view);
  return (
    <header className="flex shrink-0 flex-col gap-1.5 border-b border-line-soft px-3 pt-2.5 pb-3">
      <div className="flex min-h-7 items-center gap-1.5">
        <Button
          className="min-w-0 shrink justify-start"
          data-testid="side-subagent-back"
          onClick={onBack}
          size="sm"
          type="button"
          variant="quiet"
          title={sideTitle}
        >
          <ArrowLeft aria-hidden="true" data-icon="inline-start" />
          <span className="truncate">Back to {sideTitle}</span>
        </Button>
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <SessionSideMainStatus
            onActivate={onMainStatusActivate}
            status={sideMainStatusOf(mainStatusKind)}
          />
          <SideChatHideButton onHide={onHide} />
        </div>
      </div>
      <div className="flex min-h-8 items-center gap-2 pl-2">
        <StateGlyph size="sm" state={glyph} label={word} />
        <Tooltip>
          <TooltipTrigger
            render={<span className="min-w-0 truncate text-body font-medium text-fg-strong" />}
          >
            {view.title}
          </TooltipTrigger>
          <TooltipContent className="flex max-w-80 flex-col gap-1">
            <span>
              {view.title} · {word}
            </span>
            <SubagentRuntimeMeta subagent={view} />
          </TooltipContent>
        </Tooltip>
        <div className="ml-auto flex shrink-0 items-center gap-1">
          {onStop ? (
            <Button
              data-testid="side-subagent-stop"
              onClick={onStop}
              size="sm"
              type="button"
              variant="secondary"
            >
              <Square aria-hidden="true" className="size-2.5 fill-current" />
              Stop
            </Button>
          ) : null}
          {isDelegated ? (
            <Button
              aria-label="Open subagent as session"
              data-testid="side-subagent-open"
              onClick={() => toast.message(`Opening “${view.title}”`)}
              size="sm"
              type="button"
              variant="quiet"
            >
              Open
              <ArrowUpRight aria-hidden="true" data-icon="inline-end" />
            </Button>
          ) : (
            <span
              className="inline-flex items-center gap-1.5 text-small-body text-muted-foreground"
              data-testid="side-subagent-native-badge"
            >
              <Eye aria-hidden="true" className="size-3.5" />
              Read-only
              <HelpHint content="You can follow this subagent’s activity here. The agent that started it controls the work." />
            </span>
          )}
        </div>
      </div>
    </header>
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
        <div className="text-small-body text-fg-2">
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
        <Dock.Title>{clarification.question}</Dock.Title>
        <HelpHint content={clarification.description} />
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
        className="flex shrink-0 flex-col gap-3 bg-canvas px-3 pb-3"
        data-testid="side-subagent-decision-dock"
      >
        {pendingPermission ? (
          <PermissionDockView
            agentName={agentDisplayLabel(view.runtime.agent ?? "sql-analyst")}
            countLabel={openClarification ? "1/2" : null}
            decide={onDecidePermission}
            decisionOptions={["allow-once", "allow-always", "reject-once", "reject-always"]}
            isSubmitting={false}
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

  return null;
}

export interface SideSubagentDrillInProps extends SubagentHeaderProps {
  viewer?: boolean;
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
  mainStatusKind,
  onMainStatusActivate,
  onHide,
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
        mainStatusKind={mainStatusKind}
        onMainStatusActivate={onMainStatusActivate}
        onHide={onHide}
        isDelegated={isDelegated}
        onBack={onBack}
        onStop={canStop ? onStop : undefined}
        record={record}
        sideTitle={sideTitle}
      />

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-4">
        {isDelegated ? (
          <DelegatedSubagentBody
            messages={messages}
            resultPreview={view.result_preview}
            showResult={messages.length === 0 && Boolean(view.result_preview) && !pendingPermission}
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
