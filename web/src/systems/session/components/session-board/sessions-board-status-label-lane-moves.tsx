import { createContext, use, useMemo, type ComponentType, type ReactNode } from "react";

import { cn } from "@compozy/ui";

import type { BoardStatusLaneLabelMoves } from "../../hooks/use-board-status-lane-label-moves";
import type { BoardLabelDropPlan } from "../../lib/session-board-label-columns";
import { sessionOwnerKeyFor } from "../../lib/session-row-ref";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import type { SessionBoardCardProps } from "./session-board-card";
import { SessionBoardCardSlot, slottedCard } from "./session-board-card-slot";
import { collectBoardLabelMoveOptions } from "../../lib/session-board-label-move-plan";
import { BoardLabelCardMoveMenu } from "./session-board-label-card";

interface StatusLaneMoveContextValue {
  moves: BoardStatusLaneLabelMoves;
  laneKey: string;
  card: ComponentType<SessionBoardCardProps>;
}

const StatusLaneMoveContext = createContext<StatusLaneMoveContextValue | null>(null);

/**
 * The board card inside a movable Status label swimlane: the card drags to another lane and
 * offers `Move to lane` for keyboard users. It wraps the card the board slot provides.
 */
function StatusLaneMovableBoardCard(props: SessionBoardCardProps) {
  const ctx = use(StatusLaneMoveContext);
  if (!ctx) throw new Error("StatusLaneMoveContext is not provided");
  const { moves, laneKey, card: BoardCard } = ctx;
  const { session } = props;
  const pending = moves.pendingCardId === sessionOwnerKeyFor(session, props.computerId);
  const owner = isSessionLabelOwner(session);
  const moveOptions =
    owner && !pending
      ? collectBoardLabelMoveOptions(moves.targets, target =>
          moves.planFor(session, target.key, laneKey)
        )
      : [];
  const draggable = owner && !pending && moveOptions.length > 0;
  const moveMenu =
    moveOptions.length > 0 ? (
      <BoardLabelCardMoveMenu
        moveOptions={moveOptions}
        onMoveToColumn={target => void moves.move(session, target.key, laneKey)}
        pending={pending}
        root={session}
        targetNoun="lane"
      />
    ) : null;
  return (
    <div
      aria-busy={pending || undefined}
      className={cn("flex shrink-0 flex-col", pending && "pointer-events-none opacity-65")}
      data-testid={`board-label-lane-card-${laneKey}-${session.id}`}
      draggable={draggable}
      onDragEnd={moves.endDrag}
      onDragStart={event => {
        if (!draggable) {
          event.preventDefault();
          return;
        }
        event.dataTransfer.effectAllowed = "move";
        event.dataTransfer.setData("text/plain", session.id);
        moves.startDrag(session, laneKey);
      }}
    >
      <BoardCard {...props} trailingAction={moveMenu ?? props.trailingAction} />
    </div>
  );
}

/** Makes the cards of one Status label swimlane movable when the lane group allows moves. */
export function StatusLaneMoveProvider({
  moves,
  laneKey,
  children,
}: {
  moves: BoardStatusLaneLabelMoves;
  laneKey: string;
  children: ReactNode;
}) {
  const slot = use(SessionBoardCardSlot);
  const context = useMemo(
    () => (moves.enabled ? { moves, laneKey, card: slottedCard(slot) } : null),
    [moves, laneKey, slot]
  );
  if (!context) return children;
  return (
    <StatusLaneMoveContext value={context}>
      <SessionBoardCardSlot value={StatusLaneMovableBoardCard}>{children}</SessionBoardCardSlot>
    </StatusLaneMoveContext>
  );
}

/** Spoken and visible preview of the drop on a lane under a drag. */
export function StatusLaneDropHint({
  hoverPlan,
  testId,
}: {
  hoverPlan: BoardLabelDropPlan | null;
  testId: string;
}) {
  if (!hoverPlan || hoverPlan.kind === "noop") return null;
  return (
    <div
      className={cn(
        "rounded-sm px-2 py-1 text-micro",
        hoverPlan.kind === "refuse"
          ? "bg-destructive-tint text-destructive"
          : "bg-brand-tint/30 text-brand-strong"
      )}
      data-testid={`${testId}-drop-hint`}
      role="status"
    >
      {hoverPlan.kind === "refuse" ? hoverPlan.reason : hoverPlan.preview}
    </div>
  );
}
