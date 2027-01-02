/**
 * The dialog that moves an always-on agent: the frame, the destination and the steps of the
 * session move, around the plan of the agent. Pure: the container owns the reads and the calls.
 */
import * as m from "@compozy/i18n/messages/agent_moves";
import * as sessionMoves from "@compozy/i18n/messages/session_moves";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { Check, MonitorUp, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  dialogShellClass,
} from "@compozy/ui";

import type { AgentMove } from "@/systems/agent/companion-view";
import {
  StepProgressList,
  type StepProgressItem,
  type StepProgressStatus,
} from "@/systems/computers/components/step-progress-list";

import type { AgentMoveBlockerPlace } from "../../lib/agent-move-blockers";
import { agentMoveFailure, agentMoveRow } from "../../lib/agent-move-copy";
import { agentMovePlace, agentMoveStep, type AgentMovePlace } from "../../lib/agent-move-place";
import type { SessionMoveComputer, SessionMoveTargetRow } from "../../lib/session-move-view";
import { SessionMoveDestinationHero } from "../session-move-destination-hero";
import { SessionMoveRoute } from "../session-move-dialog-parts";
import { AgentMovePlanLoading, AgentMovePlanView } from "./agent-move-plan-view";

export interface AgentMoveDialogViewProps {
  /** The agent as the person knows it. */
  agent: string;
  mainSessionId: string;
  /** The agent runs on another computer. */
  remote?: boolean;
  source: SessionMoveComputer;
  target: SessionMoveTargetRow | null;
  targets: readonly SessionMoveTargetRow[];
  targetsLoading?: boolean;
  /** The plan of the chosen computer; null while it loads or when the daemon refused it. */
  plan: AgentMove | null;
  planLoading?: boolean;
  /** The move that runs or that ended while this dialog was open. */
  move: AgentMove | null;
  /** The last step that this dialog saw, for a move that failed in front of the person. */
  lastStep?: number | null;
  /** A failure of an earlier move, above a new plan. */
  earlier?: AgentMove | null;
  /** A call to the daemon that failed. */
  error?: string | null;
  pending?: boolean;
  defaultPickerOpen?: boolean;
  onSelect: (computerId: string) => void;
  onMove: () => void;
  onCheckAgain: () => void;
  onCancelMove: () => void;
  onOpenThere: () => void;
  onOpenBlocker: (place: AgentMoveBlockerPlace) => void;
  onClose: () => void;
}

/** What the dialog shows: the choice of a computer, the steps, or one of the two ends. */
type DialogStage = "choose" | "progress" | "failed" | "done";

const STAGE_OF_PLACE: Partial<Record<AgentMovePlace, DialogStage>> = {
  moving: "progress",
  canceling: "progress",
  confirmed: "progress",
  "no-answer": "progress",
  moved: "done",
  failed: "failed",
};

function stageOf(move: AgentMove | null): DialogStage {
  return (move && STAGE_OF_PLACE[agentMovePlace(move)]) || "choose";
}

function titleOf(stage: DialogStage, agent: string, target: string, locale: Locale): string {
  switch (stage) {
    case "choose":
      return m.agent_moves_title({ agent }, { locale });
    case "progress":
      return m.agent_moves_moving_to({ target }, { locale });
    case "failed":
      return m.agent_moves_failed_to({ target }, { locale });
    case "done":
      return m.agent_moves_moved({ agent, target }, { locale });
  }
}

export function AgentMoveDialogView(props: AgentMoveDialogViewProps) {
  const locale = useLocale();
  const { agent, move, onClose } = props;
  const stage = stageOf(move);
  const target = move?.target.computer_name ?? props.target?.name ?? "";
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-stage={stage}
        data-testid="agent-move-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          icon={MonitorUp}
          onClose={onClose}
          title={titleOf(stage, agent, target, locale)}
        />
        <EntityDialogBody className="flex flex-col gap-4 pb-5">
          {move && stage !== "choose" ? (
            <MoveProgress {...props} move={move} stage={stage} />
          ) : (
            <MoveChoice {...props} />
          )}
          {props.error ? (
            <p className="text-small-body text-pretty text-destructive" role="alert">
              {props.error}
            </p>
          ) : null}
        </EntityDialogBody>
        {move && stage !== "choose" ? (
          <ProgressFooter {...props} move={move} stage={stage} />
        ) : (
          <ChoiceFooter {...props} />
        )}
      </DialogContent>
    </Dialog>
  );
}

function MoveChoice(props: AgentMoveDialogViewProps) {
  const locale = useLocale();
  const { agent, earlier, mainSessionId, plan, planLoading, target, targets } = props;
  const empty = targets.length === 0 && !props.targetsLoading;
  return (
    <>
      {earlier ? <EarlierFailure move={earlier} /> : null}
      {empty ? (
        <p className="text-small-body text-pretty text-muted-foreground">
          {sessionMoves.session_moves_link_another_computer_to_continue_there({}, { locale })}
        </p>
      ) : (
        <SessionMoveDestinationHero
          defaultPickerOpen={props.defaultPickerOpen}
          loading={props.targetsLoading}
          onSelect={props.onSelect}
          pending={props.pending}
          selectedId={target?.computerId ?? null}
          source={props.source}
          target={target}
          targets={targets}
        />
      )}
      {planLoading || plan ? (
        <div className="border-t border-line-soft pt-4">
          {planLoading || !plan ? (
            <AgentMovePlanLoading />
          ) : (
            <AgentMovePlanView
              agent={agent}
              mainSessionId={mainSessionId}
              move={plan}
              onOpenBlocker={props.onOpenBlocker}
              remote={props.remote}
            />
          )}
        </div>
      ) : null}
    </>
  );
}

function EarlierFailure({ move }: { move: AgentMove }) {
  const locale = useLocale();
  return (
    <Alert data-testid="agent-move-earlier-failure" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>
        {m.agent_moves_last_failed({ target: move.target.computer_name }, { locale })}
      </AlertTitle>
      <AlertDescription>{agentMoveFailure(move, locale)}</AlertDescription>
    </Alert>
  );
}

function stepStatus(index: number, current: number, failed: boolean): StepProgressStatus {
  if (index < current) return "done";
  if (index > current) return "pending";
  return failed ? "failed" : "running";
}

function stepsOf(
  move: AgentMove,
  current: number,
  failed: boolean,
  locale: Locale
): StepProgressItem[] {
  const target = move.target.computer_name;
  const titles = [
    { id: "pausing", title: m.agent_moves_step_pausing({}, { locale }) },
    { id: "copying", title: m.agent_moves_step_copying({}, { locale }) },
    { id: "confirming", title: m.agent_moves_step_confirming({}, { locale }) },
    { id: "starting", title: m.agent_moves_step_starting({ target }, { locale }) },
  ];
  const waits = agentMovePlace(move) === "no-answer";
  return titles.map(({ id, title }, index) => ({
    id,
    title,
    status: waits && index === current ? "needs_input" : stepStatus(index, current, failed),
    ...(index === current && failed ? { caption: agentMoveFailure(move, locale) } : {}),
    ...(index === current && waits
      ? { caption: m.agent_moves_no_answer({ target }, { locale }) }
      : {}),
  }));
}

type StagedProps = AgentMoveDialogViewProps & { move: AgentMove; stage: DialogStage };

function MoveProgress(props: StagedProps) {
  const locale = useLocale();
  const { agent, move, stage, source, target } = props;
  const failed = stage === "failed";
  const current = failed ? (props.lastStep ?? null) : agentMoveStep(move);
  const other: SessionMoveComputer = target ?? { ...source, name: move.target.computer_name };
  return (
    <>
      <SessionMoveRoute source={source} target={other} />
      {current === null ? (
        <p className="text-small-body text-pretty text-destructive">
          {agentMoveFailure(move, locale)}
        </p>
      ) : (
        <StepProgressList
          data-testid="agent-move-steps"
          steps={stepsOf(move, current, failed, locale)}
        />
      )}
      {failed ? (
        <p className="border-t border-line-soft pt-4 text-small-body text-pretty text-fg">
          {m.agent_moves_active_again({ agent }, { locale })}
        </p>
      ) : null}
      {stage === "done" ? <MovedLine agent={agent} move={move} /> : null}
    </>
  );
}

function MovedLine({ agent, move }: { agent: string; move: AgentMove }) {
  const locale = useLocale();
  const line = agentMoveRow(move, agent, locale)?.line;
  if (!line) return null;
  return (
    <p className="flex items-start gap-2 border-t border-line-soft pt-4 text-small-body text-fg">
      <Check aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-success" />
      <span className="text-pretty">{line}</span>
    </p>
  );
}

function progressHint(place: AgentMovePlace, agent: string, locale: Locale): string {
  if (place === "canceling") return m.agent_moves_canceling({ agent }, { locale });
  if (place === "moving") return m.agent_moves_keeps_going({}, { locale });
  return m.agent_moves_confirmed({}, { locale });
}

function ProgressFooter(props: StagedProps) {
  const locale = useLocale();
  const { agent, move, pending, stage, onClose } = props;
  if (stage === "failed" || stage === "done") {
    const done = stage === "done";
    return (
      <EntityDialogFooter
        cancelLabel={m.agent_moves_close({}, { locale })}
        isSaving={pending}
        onCancel={onClose}
        onPrimary={done ? props.onOpenThere : props.onMove}
        primaryLabel={
          done ? m.agent_moves_open_there({}, { locale }) : m.agent_moves_try_again({}, { locale })
        }
      />
    );
  }
  return (
    <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
      <span className="min-w-0 flex-1 text-form-hint text-pretty text-muted-foreground">
        {progressHint(agentMovePlace(move), agent, locale)}
      </span>
      {move.can_cancel ? (
        <Button disabled={pending} onClick={props.onCancelMove} type="button" variant="outline">
          {m.agent_moves_cancel_move({}, { locale })}
        </Button>
      ) : null}
      {move.can_retry ? (
        <Button disabled={pending} onClick={props.onMove} type="button">
          {pending
            ? m.agent_moves_asking_again({}, { locale })
            : m.agent_moves_try_again({}, { locale })}
        </Button>
      ) : null}
    </DialogFooter>
  );
}

function choiceHint(plan: AgentMove | null, agent: string, locale: Locale): string | undefined {
  if (!plan) return undefined;
  return plan.eligible
    ? m.agent_moves_stops_here({ agent }, { locale })
    : m.agent_moves_blocked_hint({}, { locale });
}

function choiceLabel(stuck: boolean, target: string | undefined, locale: Locale): string {
  if (stuck) return m.agent_moves_check_again({}, { locale });
  return target
    ? m.agent_moves_move_to({ target }, { locale })
    : sessionMoves.session_moves_move({}, { locale });
}

function ChoiceFooter(props: AgentMoveDialogViewProps) {
  const locale = useLocale();
  const { agent, pending, plan, planLoading, target, onClose } = props;
  // A refused computer and a blocked plan both wait for a change, so the person checks again.
  const stuck = plan ? !plan.eligible : Boolean(target?.refusal);
  return (
    <EntityDialogFooter
      cancelLabel={m.agent_moves_cancel({}, { locale })}
      hint={planLoading ? undefined : choiceHint(plan, agent, locale)}
      isSaving={pending}
      onCancel={onClose}
      onPrimary={stuck ? props.onCheckAgain : props.onMove}
      primaryDisabled={!target || planLoading || (!plan && !stuck)}
      primaryLabel={choiceLabel(stuck, target?.name, locale)}
    />
  );
}
