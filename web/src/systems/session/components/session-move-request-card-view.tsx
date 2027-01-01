import type { SessionMoveCapture } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, MonitorUp } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Dock,
  HelpTip,
  KindIcon,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Skeleton,
  Spinner,
} from "@compozy/ui";

import {
  type SessionMoveComputer,
  type SessionMoveNote,
  type SessionMoveProfileChoice,
  type SessionMoveReleaseHold,
  type SessionMoveRequestStatus,
  type SessionMoveTargetRow,
  type SessionMoveWriter,
  type SessionMoveWritersNotice,
  sessionMoveCaptureHelp,
  sessionMoveProfileName,
} from "../lib/session-move-view";
import {
  SessionMoveHeadsUp,
  SessionMoveLedger,
  SessionMoveNotes,
  SessionMoveSection,
  SessionMoveWriterList,
} from "./session-move-dialog-parts";
import {
  ConfirmRouteBar,
  MoveRefusalNotice,
  MovingRequestLine,
  SettledMoveReceipt,
  WritersReviewCard,
} from "./session-move-request-card-parts";
import { SessionMoveReleaseBlock } from "./session-move-release-block";
import { SessionMoveTargetList } from "./session-move-target-list";

export interface SessionMoveRequestCardViewProps {
  status: SessionMoveRequestStatus;
  /** Who proposes, for the title ("Claude"). */
  agentName: string;
  /** The agent's reason, in its own words. */
  reason: string;
  /** What the agent does first on the target. */
  continuationPrompt: string;
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Shown while confirming: what stops and the notes that apply (the dialog's checks). */
  writers?: readonly SessionMoveWriter[];
  /** `writers-changed`: `changed-again` after a stale confirm (`409 move_writers_changed`). */
  writersNotice?: SessionMoveWritersNotice | null;
  notes?: readonly SessionMoveNote[];
  /** Optional target profile selector shown inline while confirming. */
  profile?: SessionMoveProfileChoice | null;
  /** Optional source computer mark for the confirming route strip. */
  source?: SessionMoveComputer;
  /**
   * This session's kept worktree on the target holds the branch. Confirming shows the dialog's
   * release block: the files and the ignored items deleted with it ("Release and move").
   */
  releaseHold?: SessionMoveReleaseHold | null;
  /** Start answered `409 release_preview_stale`: the block shows the fresh preview. */
  releaseStale?: boolean;
  /** The confirm action while confirming: the dialog's primary label ("Release and move"). */
  confirmLabel?: string;
  /** False while a read the start depends on runs: the confirm action waits. */
  canConfirm?: boolean;
  /** The chosen profile's preflight reads: the chosen computer's facts show as loading. */
  targetLoading?: boolean;
  sourceName: string;
  /** "1/2" when more decisions wait behind this card. */
  countLabel?: string | null;
  /** The refusal, or the status word of a request closed elsewhere (`closed`). */
  error?: string | null;
  /** Visual tone for refusals. Plan/Pro upgrades stay brand; real failures stay destructive. */
  errorTone?: "brand" | "destructive";
  /** The target the session moved to (`moved`), or the target of a failed move (`failed`). */
  movedTo?: string;
  /** What moves, under the computers: branch, commits, files and size. */
  capture?: SessionMoveCapture | null;
  /** The live step while the move runs (`moving`), for example "Copying 2.6 of 4.2 MB". */
  progressLabel?: string | null;
  /** The action that fixes a refusal (`refused`), for example "Upgrade". */
  errorAction?: { label: string; onAction: () => void } | null;
  onConfirm: () => void;
  onDismiss: () => void;
  /** Steps back from inline confirmation to computer selection. */
  onBack?: () => void;
  onCancelPending?: () => void;
  onOpenMoved?: () => void;
}

const SETTLED_REQUEST_STATUSES: ReadonlySet<SessionMoveRequestStatus> = new Set([
  "dismissed",
  "dismissed-by-message",
  "superseded",
  "closed",
  "failed",
  "expired",
  "moved",
]);

/**
 * The agent's move proposal, docked above the composer like a clarification (`_uiux.md` S6):
 * flat computer rows (never nested cards), a compact transfer ledger with contextual HelpTip,
 * and inline confirmation checks so the operator never meets a second dialog. Capped height
 * keeps the composer visible below. Settled requests leave a crisp receipt in the transcript.
 */
export function SessionMoveRequestCardView(props: SessionMoveRequestCardViewProps) {
  const locale = useLocale();

  const { status, targets, selectedId } = props;
  if (SETTLED_REQUEST_STATUSES.has(status)) {
    return <SettledMoveReceipt {...props} />;
  }
  const target = targets.find(row => row.computerId === selectedId) ?? null;
  if (status === "moving") {
    return (
      <MovingRequestLine
        progressLabel={props.progressLabel}
        targetName={target?.name ?? m.session_moves_the_other_computer({}, { locale })}
      />
    );
  }
  if (status === "writers-changed") {
    return (
      <WritersReviewCard
        countLabel={props.countLabel}
        onCancel={props.onCancelPending ?? props.onDismiss}
        notice={props.writersNotice ?? "changed"}
        onConfirm={props.onConfirm}
        targetName={target?.name ?? m.session_moves_the_other_computer({}, { locale })}
        writers={props.writers ?? []}
      />
    );
  }
  return <OpenMoveRequestCard props={props} target={target} />;
}

function OpenMoveRequestCard({
  props,
  target,
}: {
  props: SessionMoveRequestCardViewProps;
  target: SessionMoveTargetRow | null;
}) {
  const locale = useLocale();

  const { status, targets, selectedId } = props;
  const confirming = status === "confirming" && target !== null;
  const pending = status === "pending-after-turn";
  const canMove = target !== null && target.refusal === null && status !== "refused";
  const title = confirming
    ? m.session_moves_confirm_move_to_name({ name: target.name }, { locale })
    : target && status !== "refused"
      ? m.session_moves_agent_name_suggests_moving_to_name(
          { agent_name: props.agentName, name: target.name },
          { locale }
        )
      : m.session_moves_agent_name_suggests_continuing_on_another_computer(
          { agent_name: props.agentName },
          { locale }
        );

  return (
    <Dock
      aria-label={m.session_moves_move_request({}, { locale })}
      className="max-h-[min(50dvh,430px)] overflow-y-auto wrap-anywhere"
      data-status={status}
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">{title}</Dock.Title>
        {props.countLabel ? <Dock.Count>{props.countLabel}</Dock.Count> : null}
      </Dock.Head>

      <Dock.Body
        tabIndex={0}
        className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto focus-visible:shadow-focus-inset focus-visible:outline-none"
      >
        {status === "refused" && props.error ? (
          <MoveRefusalNotice
            error={props.error}
            errorAction={props.errorAction}
            errorTone={props.errorTone}
          />
        ) : null}

        <p className="text-small-body text-muted-foreground">{props.reason}</p>

        {confirming ? (
          <MoveRequestConfirmation props={props} target={target} />
        ) : (
          <SessionMoveTargetList
            disabled={pending || status === "refused"}
            onSelect={props.onSelect}
            selectedId={selectedId}
            targets={targets}
          />
        )}

        <MoveRequestDetails
          {...props}
          targetName={target?.name ?? m.session_moves_the_other_computer({}, { locale })}
        />
      </Dock.Body>

      <MoveRequestActions
        props={props}
        target={target}
        confirming={confirming}
        pending={pending}
        canMove={canMove}
      />
    </Dock>
  );
}

function MoveRequestConfirmation({
  props,
  target,
}: {
  props: SessionMoveRequestCardViewProps;
  target: SessionMoveTargetRow;
}) {
  const locale = useLocale();

  return (
    <>
      <ConfirmRouteBar
        onBack={props.onBack}
        source={props.source}
        sourceName={props.sourceName}
        target={target}
      />
      {props.profile && props.profile.options.length > 1 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 text-small-body">
          <span className="text-muted-foreground">
            {m.session_moves_profile_on({}, { locale })} {target.name}
          </span>
          <Select
            onValueChange={v => {
              if (v) props.profile?.onChange(v);
            }}
            value={props.profile.value}
          >
            <SelectTrigger
              aria-label={m.session_moves_profile_on_target({ target: target.name }, { locale })}
              className="h-7 w-auto min-w-32 text-small-body"
            >
              <SelectValue>{sessionMoveProfileName(props.profile)}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {props.profile.options.map(option => (
                <SelectItem key={option.id} value={option.id}>
                  {option.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {target.refusal ? <MoveRefusalNotice error={target.refusal} errorTone="destructive" /> : null}
      {props.targetLoading ? (
        <Skeleton
          aria-busy="true"
          className="h-4 w-48 rounded-sm"
          data-testid="session-move-target-loading"
        />
      ) : props.releaseHold ? (
        <SessionMoveReleaseBlock
          branch={props.releaseHold.branch}
          files={props.releaseHold.files}
          ignoredCount={props.releaseHold.ignoredCount}
          stale={props.releaseStale}
          targetName={target.name}
        />
      ) : null}
      <SessionMoveHeadsUp
        notes={props.notes ?? []}
        sourceName={props.sourceName}
        targetName={target.name}
      />
      {props.writers && props.writers.length > 0 ? (
        <SessionMoveSection
          helpContent={m.session_moves_running_processes_stop_cleanly_on_source_name_before(
            { source_name: props.sourceName },
            { locale }
          )}
          helpLabel={m.session_moves_about_stopping_processes({}, { locale })}
          label={m.session_moves_stops_before_copy({}, { locale })}
        >
          <SessionMoveWriterList writers={props.writers} />
        </SessionMoveSection>
      ) : null}
      <SessionMoveNotes
        notes={props.notes ?? []}
        sourceName={props.sourceName}
        targetName={target.name}
      />
    </>
  );
}

function MoveRequestDetails(
  props: Pick<
    SessionMoveRequestCardViewProps,
    "agentName" | "capture" | "sourceName" | "continuationPrompt" | "notes"
  > & { targetName: string }
) {
  const locale = useLocale();

  const [nextOpen, setNextOpen] = useState(false);
  return (
    <Collapsible className="flex flex-col gap-2" onOpenChange={setNextOpen} open={nextOpen}>
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-t border-line-soft pt-2.5">
        {props.capture ? (
          <div className="flex min-w-0 items-center gap-1.5">
            <SessionMoveLedger capture={props.capture} />
            <HelpTip label={m.session_moves_about_what_moves({}, { locale })}>
              {sessionMoveCaptureHelp(
                props.notes ?? [],
                props.sourceName,
                props.targetName,
                locale
              )}
            </HelpTip>
          </div>
        ) : (
          <span />
        )}
        <CollapsibleTrigger
          render={
            <Button
              className="h-6 shrink-0 gap-1 px-1.5 text-meta text-muted-foreground hover:text-fg"
              size="xs"
              type="button"
              variant="ghost"
            />
          }
        >
          <ChevronRight
            aria-hidden="true"
            className={cn("size-3 transition-transform duration-base", nextOpen && "rotate-90")}
          />
          {m.session_moves_what({}, { locale })} {props.agentName}{" "}
          {m.session_moves_does_next({}, { locale })}
        </CollapsibleTrigger>
      </div>
      <CollapsibleContent>
        <Dock.Pre
          tabIndex={0}
          className="focus-visible:shadow-focus-inset focus-visible:outline-none"
        >
          {props.continuationPrompt}
        </Dock.Pre>
      </CollapsibleContent>
    </Collapsible>
  );
}

function MoveRequestActions({
  props,
  target,
  confirming,
  pending,
  canMove,
}: {
  props: SessionMoveRequestCardViewProps;
  target: SessionMoveTargetRow | null;
  confirming: boolean;
  pending: boolean;
  canMove: boolean;
}) {
  const locale = useLocale();

  return pending ? (
    <Dock.Status className="flex items-center gap-2 border-t border-line-soft pt-2.5" role="status">
      <Spinner aria-hidden="true" className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1">
        {m.session_moves_moves_to({}, { locale })} {target?.name}{" "}
        {m.session_moves_after_this_turn({}, { locale })}
      </span>
      {props.onCancelPending ? (
        <Button
          className="h-auto px-0"
          onClick={props.onCancelPending}
          size="xs"
          type="button"
          variant="link"
        >
          {m.session_moves_cancel({}, { locale })}
        </Button>
      ) : null}
    </Dock.Status>
  ) : (
    <Dock.Actions className="flex-wrap justify-end border-t border-line-soft pt-3">
      {confirming && props.onBack ? (
        <Button
          className="mr-auto text-muted-foreground"
          onClick={props.onBack}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.session_moves_back({}, { locale })}
        </Button>
      ) : null}
      <Button onClick={props.onDismiss} size="sm" type="button" variant="ghost">
        {m.session_moves_dismiss({}, { locale })}
        <Dock.Key>Esc</Dock.Key>
      </Button>
      <Button
        data-testid="session-move-request-confirm"
        disabled={!canMove || (confirming && props.canConfirm === false)}
        onClick={props.onConfirm}
        size="sm"
        type="button"
      >
        {confirming && props.confirmLabel
          ? props.confirmLabel
          : target
            ? m.session_moves_move_to_name({ name: target.name }, { locale })
            : m.session_moves_move({}, { locale })}
        <Dock.Key>⏎</Dock.Key>
      </Button>
    </Dock.Actions>
  );
}
