import { ArrowRight, ChevronRight, History, MonitorUp, X } from "@compozy/ui/icons";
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
} from "@compozy/ui";

import type {
  SessionMoveNote,
  SessionMoveTargetRow,
  SessionMoveWriter,
} from "../lib/session-move-view";
import {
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
  | "refused"
  | "dismissed"
  | "dismissed-by-message"
  | "superseded"
  | "closed"
  | "moved";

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
  /** The target the session moved to (`moved`). */
  movedTo?: string;
  onConfirm: () => void;
  onDismiss: () => void;
  onCancelPending?: () => void;
  onOpenMoved?: () => void;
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

/**
 * The agent's move proposal, docked above the composer like a clarification (`_uiux.md` S6): the
 * agent's reason, the computers, what it does next, and Move or Dismiss. Confirming expands the
 * dialog's checks inline, so the operator never meets a second dialog. Settled requests leave a
 * one-line receipt in the transcript instead.
 */
export function SessionMoveRequestCardView(props: SessionMoveRequestCardViewProps) {
  const { status, targets, selectedId } = props;
  const [nextOpen, setNextOpen] = useState(false);
  if (
    status === "dismissed" ||
    status === "dismissed-by-message" ||
    status === "superseded" ||
    status === "closed" ||
    status === "moved"
  ) {
    return <SettledReceipt {...props} />;
  }
  const target = targets.find(row => row.computerId === selectedId) ?? null;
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
        <Dock.Status role="alert" tone="destructive">
          {props.error}
        </Dock.Status>
      ) : null}
    </Dock>
  );
}
