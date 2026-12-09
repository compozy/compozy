import {
  ArrowRight,
  ChevronRight,
  History,
  MonitorUp,
  TimerOff,
  TriangleAlert,
  X,
} from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Dock,
  KindIcon,
  Receipt,
  Spinner,
} from "@compozy/ui";

import type {
  SessionMoveCapture,
  SessionMoveNote,
  SessionMoveTargetRow,
  SessionMoveWriter,
} from "../lib/session-move-view";
import {
  SessionMoveLedger,
  SessionMoveNotes,
  SessionMoveSection,
  SessionMoveWriterList,
} from "./session-move-dialog-parts";
import { SessionMoveTargetList } from "./session-move-target-list";

/** Live statuses render the dock card; settled statuses leave a receipt row in the transcript. */
export type SessionMoveRequestStatus =
  | "proposed"
  | "confirming"
  | "pending-after-turn"
  | "writers-changed"
  | "moving"
  | "refused"
  | "dismissed"
  | "dismissed-by-message"
  | "superseded"
  | "closed"
  | "failed"
  | "expired"
  | "moved";

const SETTLED_STATUSES: ReadonlySet<SessionMoveRequestStatus> = new Set([
  "dismissed",
  "dismissed-by-message",
  "superseded",
  "closed",
  "failed",
  "expired",
  "moved",
]);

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
  notes?: readonly SessionMoveNote[];
  sourceName: string;
  /** "1/2" when more decisions wait behind this card. */
  countLabel?: string | null;
  /** The refusal, or the status word of a request closed elsewhere (`closed`). */
  error?: string | null;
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
  onCancelPending?: () => void;
  onOpenMoved?: () => void;
  /** Opens the move dialog, for the target profile and a message for the agent. */
  onOpenDialog?: () => void;
}

function SettledReceipt({
  status,
  movedTo,
  error,
  onOpenMoved,
}: Pick<SessionMoveRequestCardViewProps, "status" | "movedTo" | "error" | "onOpenMoved">) {
  if (status === "moved") {
    return (
      <Receipt data-testid="session-move-request-receipt" icon={<ArrowRight />} tone="allowed">
        Moved to <b>{movedTo}</b>
        {onOpenMoved ? (
          <>
            {" · "}
            <Button className="h-auto px-0" onClick={onOpenMoved} size="xs" variant="link">
              Open on {movedTo}
            </Button>
          </>
        ) : null}
      </Receipt>
    );
  }
  if (status === "failed") {
    return (
      <Receipt data-testid="session-move-request-receipt" icon={<TriangleAlert />} tone="rejected">
        Move to <b>{movedTo}</b> failed: {error}
      </Receipt>
    );
  }
  if (status === "expired") {
    return (
      <Receipt data-testid="session-move-request-receipt" icon={<TimerOff />} tone="neutral">
        Expired
      </Receipt>
    );
  }
  const text =
    status === "dismissed-by-message"
      ? "Dismissed: you sent a message"
      : status === "superseded"
        ? "A newer move request replaced this one."
        : status === "closed"
          ? `This move request was ${error ?? "closed"}.`
          : "Dismissed";
  return (
    <Receipt
      data-testid="session-move-request-receipt"
      icon={status === "superseded" ? <History /> : <X />}
      tone="neutral"
    >
      {text}
    </Receipt>
  );
}

/** `moving`: the card folds into one progress line until the move settles. */
function MovingLine({
  targetName,
  progressLabel,
}: {
  targetName: string;
  progressLabel?: string | null;
}) {
  return (
    <Dock aria-label="Move request" data-status="moving" data-testid="session-move-request" role="region">
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">Moving to {targetName}…</Dock.Title>
        {progressLabel ? (
          <span
            className="inline-flex shrink-0 items-center gap-2 text-form-label text-subtle tabular-nums"
            role="status"
          >
            <Spinner aria-hidden="true" className="size-3.5" />
            {progressLabel}
          </span>
        ) : null}
      </Dock.Head>
    </Dock>
  );
}

/** `writers-changed` (Q21): new processes started after the confirm, so the card asks again. */
function WritersReview({
  targetName,
  writers,
  countLabel,
  onConfirm,
  onCancel,
}: {
  targetName: string;
  writers: readonly SessionMoveWriter[];
  countLabel?: string | null;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <Dock
      aria-label="Move request"
      data-status="writers-changed"
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">Move to {targetName} needs your review</Dock.Title>
        {countLabel ? <Dock.Count>{countLabel}</Dock.Count> : null}
      </Dock.Head>
      <Dock.Body className="flex flex-col gap-4">
        <p className="text-small-body text-fg">
          The running processes changed. Nothing has stopped yet. These stop before the copy:
        </p>
        <SessionMoveWriterList writers={writers} />
      </Dock.Body>
      <Dock.Actions className="justify-end border-t border-line pt-3">
        <Button onClick={onCancel} size="sm" type="button" variant="ghost">
          Cancel move
          <Dock.Key>Esc</Dock.Key>
        </Button>
        <Button onClick={onConfirm} size="sm" type="button">
          Stop and move
          <Dock.Key>⏎</Dock.Key>
        </Button>
      </Dock.Actions>
    </Dock>
  );
}

/**
 * The agent's move proposal, docked above the composer like a clarification (`_uiux.md` S6): the
 * agent's reason, the computers, what it does next, and Move or Dismiss. Confirming expands the
 * dialog's checks inline, so the operator never meets a second dialog. Settled requests leave a
 * one-line receipt in the transcript instead.
 */
export function SessionMoveRequestCardView(props: SessionMoveRequestCardViewProps) {
  const { status, targets, selectedId } = props;
  const [nextOpen, setNextOpen] = useState(false);
  if (SETTLED_STATUSES.has(status)) {
    return <SettledReceipt {...props} />;
  }
  const target = targets.find(row => row.computerId === selectedId) ?? null;
  if (status === "moving") {
    return (
      <MovingLine
        progressLabel={props.progressLabel}
        targetName={target?.name ?? "the other computer"}
      />
    );
  }
  if (status === "writers-changed") {
    return (
      <WritersReview
        countLabel={props.countLabel}
        onCancel={props.onCancelPending ?? props.onDismiss}
        onConfirm={props.onConfirm}
        targetName={target?.name ?? "the other computer"}
        writers={props.writers ?? []}
      />
    );
  }
  const pending = status === "pending-after-turn";
  const canMove = target !== null && target.refusal === null && status !== "refused";
  return (
    <Dock aria-label="Move request" data-status={status} data-testid="session-move-request" role="region">
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">
          {props.agentName} suggests continuing on another computer
        </Dock.Title>
        {props.countLabel ? <Dock.Count>{props.countLabel}</Dock.Count> : null}
      </Dock.Head>
      <Dock.Body className="flex flex-col gap-4">
        <p className="text-small-body text-fg">{props.reason}</p>
        <SessionMoveTargetList
          disabled={pending}
          onSelect={props.onSelect}
          selectedId={selectedId}
          targets={targets}
        />
        {props.capture ? (
          <SessionMoveSection label="What moves">
            <SessionMoveLedger capture={props.capture} />
          </SessionMoveSection>
        ) : null}
        <Collapsible className="flex flex-col gap-2" onOpenChange={setNextOpen} open={nextOpen}>
          <CollapsibleTrigger
            render={
              <Button
                className="w-fit gap-1.5 px-1 text-muted-foreground"
                size="sm"
                type="button"
                variant="ghost"
              />
            }
          >
            <ChevronRight
              aria-hidden="true"
              className={cn("size-3.5 transition-transform duration-base", nextOpen && "rotate-90")}
            />
            What the agent does next
          </CollapsibleTrigger>
          <CollapsibleContent>
            <Dock.Pre>{props.continuationPrompt}</Dock.Pre>
          </CollapsibleContent>
        </Collapsible>
        {status === "confirming" && props.writers && props.writers.length > 0 ? (
          <SessionMoveSection label="These stop before the copy">
            <SessionMoveWriterList writers={props.writers} />
          </SessionMoveSection>
        ) : null}
        {status === "confirming" ? (
          <SessionMoveNotes
            notes={props.notes ?? []}
            sourceName={props.sourceName}
            targetName={target?.name ?? "the other computer"}
          />
        ) : null}
      </Dock.Body>
      {pending ? (
        <Dock.Status className="flex items-center gap-2" role="status">
          Moves to {target?.name} after this turn.
          {props.onCancelPending ? (
            <Button className="h-auto px-0" onClick={props.onCancelPending} size="xs" variant="link">
              Cancel
            </Button>
          ) : null}
        </Dock.Status>
      ) : (
        <Dock.Actions className="justify-end border-t border-line pt-3">
          {props.onOpenDialog ? (
            <Button
              className="mr-auto text-muted-foreground"
              onClick={props.onOpenDialog}
              size="sm"
              type="button"
              variant="ghost"
            >
              More options…
            </Button>
          ) : null}
          <Button onClick={props.onDismiss} size="sm" type="button" variant="ghost">
            Dismiss
            <Dock.Key>Esc</Dock.Key>
          </Button>
          <Button disabled={!canMove} onClick={props.onConfirm} size="sm" type="button">
            {target ? `Move to ${target.name}` : "Move"}
            <Dock.Key>⏎</Dock.Key>
          </Button>
        </Dock.Actions>
      )}
      {status === "refused" && props.error ? (
        <Dock.Status className="flex items-center gap-2" role="alert" tone="destructive">
          {props.error}
          {props.errorAction ? (
            <Button
              className="h-auto px-0"
              onClick={props.errorAction.onAction}
              size="xs"
              variant="link"
            >
              {props.errorAction.label}
            </Button>
          ) : null}
        </Dock.Status>
      ) : null}
    </Dock>
  );
}
