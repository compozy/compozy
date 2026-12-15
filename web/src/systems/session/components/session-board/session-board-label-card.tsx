import { use, useState } from "react";
import { ArrowRightLeft, ChevronDown, ChevronRight, GripVertical } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Pill,
  Spinner,
  TreeBranch,
  TreeBranchNode,
  cn,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { SESSION_BOARD_COLUMNS, type SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionBoardCardRollup, sessionBoardCardWaiting } from "../../lib/session-board-card";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../../lib/session-board-label-columns";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import { sessionComputerOf } from "../../lib/session-row-ref";
import type { SessionPayload } from "../../types";
import { SessionLabelMarks } from "../session-labels/session-label-marks";
import { SessionBoardCard } from "./session-board-card";
import { SessionBoardCardRollupMark } from "./session-board-card-rollup-mark";
import { SessionsBoardColumnGlyph } from "./sessions-board-column-glyph";

export interface SessionBoardLabelCardProps {
  root: SessionBoardPayload;
  /** Linked descendants belonging to this root's thread (rendered only when disclosure is open). */
  descendants: readonly SessionPayload[];
  computerId: ComputerId;
  workspaceName?: string | null;
  currentSessionId?: string | null;
  pending?: boolean;
  readOnly?: boolean;
  columns: readonly SessionBoardLabelColumnIdentity[];
  planMoveToColumn: (column: SessionBoardLabelColumnIdentity) => BoardLabelDropPlan;
  onMoveToColumn: (column: SessionBoardLabelColumnIdentity) => void;
  onDragStartCard?: () => void;
  onDragEndCard?: () => void;
  onOpen: (session: SessionBoardPayload) => void;
  actions?: SessionLifecycleActionHandlers;
}

/**
 * One root card inside Kanban label-column mode (`_uiux.md` §F, Q11):
 * - Integrates the root body, live runtime status, root label marks, Move-to-column menu, and single
 *   linked child disclosure inside one unified `bg-card shadow-card` surface matching the frozen prototype.
 * - Eliminates duplicate child counts (`hideRollup`) and avoids orphan action rows under unlabeled cards.
 * - Preserves drag & keyboard transitions and opens descendants without dragging or opening the root.
 */
export function SessionBoardLabelCard({
  root,
  descendants,
  computerId,
  workspaceName,
  currentSessionId,
  pending = false,
  readOnly = false,
  columns,
  planMoveToColumn,
  onMoveToColumn,
  onDragStartCard,
  onDragEndCard,
  onOpen,
  actions,
}: SessionBoardLabelCardProps) {
  const [expanded, setExpanded] = useState(false);
  const labelGroupsLookup = use(SessionLabelGroupsContext);
  const openLabelPicker = use(SessionLabelPickerContext);
  const resolvedComputer = computerId ?? sessionComputerOf(root);
  const rollup = sessionBoardCardRollup(root);
  const directChildCount = rollup?.total ?? descendants.length;
  const labels = isSessionLabelOwner(root) ? (root.session_labels ?? []) : [];
  const labelGroups = labelGroupsLookup?.(resolvedComputer, root.profile_name) ?? [];
  const draggable = !readOnly && !pending && isSessionLabelOwner(root);
  const statusCol = SESSION_BOARD_COLUMNS.find(c => c.id === root.board_column);
  const showMetaStatus =
    Boolean(statusCol) && statusCol?.id !== "needs_you" && !sessionBoardCardWaiting(root);

  const moveOptions: Array<{
    column: SessionBoardLabelColumnIdentity;
    plan: BoardLabelDropPlan;
  }> = [];
  for (const column of columns) {
    const plan = planMoveToColumn(column);
    if (plan.kind !== "noop" && plan.kind !== "refuse") {
      moveOptions.push({ column, plan });
    }
  }

  const moveMenu =
    !readOnly && moveOptions.length > 0 ? (
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={`Move ${getSessionDisplayTitle(root)} to column`}
          data-testid={`board-label-card-move-${root.id}`}
          render={
            <Button
              type="button"
              size="icon-xs"
              variant="quiet"
              disabled={pending}
              onPointerDown={event => event.stopPropagation()}
              onClick={event => event.stopPropagation()}
            />
          }
        >
          {pending ? (
            <Spinner className="size-3" />
          ) : (
            <ArrowRightLeft aria-hidden="true" className="size-3" />
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-48">
          {moveOptions.map(({ column, plan }) => (
            <DropdownMenuItem
              key={column.key}
              data-testid={`board-label-card-move-${root.id}-to-${column.bucketId ?? "none"}`}
              onClick={event => {
                event.stopPropagation();
                onMoveToColumn(column);
              }}
            >
              {column.color ? <Pill.Dot color={column.color} /> : null}
              <span className="truncate">
                {plan.kind === "clear" || plan.kind === "set" || plan.kind === "remote_create"
                  ? plan.preview
                  : column.label}
              </span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    ) : null;

  return (
    <div
      draggable={draggable}
      onDragStart={event => {
        const target = event.target as HTMLElement | null;
        if (!draggable || target?.closest("[data-board-child-disclosure]")) {
          event.preventDefault();
          return;
        }
        event.dataTransfer.effectAllowed = "move";
        event.dataTransfer.setData("text/plain", root.id);
        onDragStartCard?.();
      }}
      onDragEnd={() => onDragEndCard?.()}
      data-testid={`board-label-card-${root.id}`}
      data-pending={pending ? "true" : undefined}
      aria-busy={pending || undefined}
      className={cn(
        "group/label-card relative flex shrink-0 flex-col rounded-lg bg-card shadow-card transition-colors duration-base ease-out",
        draggable && "hover:bg-surface-2",
        pending && "pointer-events-none opacity-65"
      )}
    >
      {draggable ? (
        <GripVertical
          aria-hidden="true"
          className="pointer-events-none absolute top-4 -left-1.5 hidden size-3 text-subtle group-hover/label-card:block"
        />
      ) : null}

      <div className={cn(draggable && "[&_button[data-session-id]]:cursor-grab")}>
        <SessionBoardCard
          session={root}
          computerId={resolvedComputer}
          workspaceName={workspaceName}
          current={currentSessionId !== null && currentSessionId?.endsWith(root.id)}
          embedded
          hideLabelMarks
          hideRollup
          metaStatus={
            showMetaStatus && statusCol ? (
              <span className="ml-auto flex shrink-0 items-center gap-1 font-sans text-eyebrow text-muted-foreground transition-opacity duration-fast group-focus-within/session-card:opacity-0 group-hover/session-card:opacity-0 group-has-data-popup-open/session-card:opacity-0 motion-reduce:transition-none">
                <SessionsBoardColumnGlyph id={statusCol.id} />
                {statusCol.label}
              </span>
            ) : undefined
          }
          metaStatusLabel={showMetaStatus ? statusCol?.label : undefined}
          trailingAction={labels.length === 0 ? moveMenu : undefined}
          onOpen={onOpen}
          actions={actions}
        />
      </div>

      {labels.length > 0 ? (
        <div className="flex min-w-0 items-center gap-1.5 px-3 pb-2.5">
          <div className="min-w-0 flex-1">
            <SessionLabelMarks
              sessionId={root.id}
              labels={labels}
              groups={labelGroups}
              layout="board"
              editable={!readOnly && openLabelPicker !== null}
              onOpenPicker={
                !readOnly && openLabelPicker
                  ? () =>
                      openLabelPicker({
                        targets: [root],
                        computerId: resolvedComputer,
                        profileName: root.profile_name,
                        anchorElement: () =>
                          document.getElementById(`session-label-marks-${root.id}`),
                        fallbackAnchorElement: () =>
                          document.querySelector<HTMLElement>(
                            `[data-testid="session-row-actions-${root.id}"]`
                          ),
                      })
                  : undefined
              }
              testIdPrefix="board-labels"
            />
          </div>
          {pending ? <Spinner aria-label="Moving session" className="size-3.5" /> : moveMenu}
        </div>
      ) : null}

      {directChildCount > 0 ? (
        <div data-board-child-disclosure="" className="border-t border-line-soft px-2 py-1.5">
          <Button
            type="button"
            size="sm"
            variant="quiet"
            draggable={false}
            aria-expanded={expanded}
            aria-label={`${expanded ? "Collapse" : "Expand"} ${directChildCount} child ${directChildCount === 1 ? "session" : "sessions"} for ${getSessionDisplayTitle(root)}`}
            data-testid={`board-label-card-children-toggle-${root.id}`}
            onPointerDown={event => event.stopPropagation()}
            onClick={event => {
              event.stopPropagation();
              setExpanded(prev => !prev);
            }}
            className="h-7 w-full justify-start gap-1.5 px-1.5 text-eyebrow text-muted-foreground"
          >
            {expanded ? (
              <ChevronDown className="size-3.5" />
            ) : (
              <ChevronRight className="size-3.5" />
            )}
            {rollup ? (
              <SessionBoardCardRollupMark rollup={rollup} sessionId={root.id} />
            ) : (
              <span className="tabular-nums">{directChildCount}</span>
            )}
            <span>{directChildCount === 1 ? "child session" : "child sessions"}</span>
          </Button>

          {expanded && descendants.length > 0 ? (
            <div
              aria-label={`Child sessions of ${getSessionDisplayTitle(root)}`}
              data-testid={`board-label-card-children-list-${root.id}`}
              className="mt-1"
            >
              <TreeBranch>
                {descendants.map(child => {
                  const childStatus = SESSION_BOARD_COLUMNS.find(c => c.id === child.board_column);
                  return (
                    <TreeBranchNode key={child.id}>
                      <Button
                        type="button"
                        size="sm"
                        variant="quiet"
                        data-testid={`board-label-child-${child.id}`}
                        title={
                          getSessionDisplayTitle(child) +
                          (childStatus ? ` · ${childStatus.label}` : "")
                        }
                        onPointerDown={event => event.stopPropagation()}
                        onClick={event => {
                          event.stopPropagation();
                          onOpen(child as SessionBoardPayload);
                        }}
                        className="h-7 w-full justify-start gap-2 px-2 text-eyebrow"
                      >
                        {childStatus ? <SessionsBoardColumnGlyph id={childStatus.id} /> : null}
                        <span className="min-w-0 flex-1 truncate text-left">
                          {getSessionDisplayTitle(child)}
                        </span>
                        <span className="sr-only">{childStatus?.label ?? child.state}</span>
                      </Button>
                    </TreeBranchNode>
                  );
                })}
              </TreeBranch>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
