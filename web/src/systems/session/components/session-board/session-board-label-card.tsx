import { use, useState } from "react";
import { ArrowRightLeft, ChevronDown, ChevronRight, ListTree } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Pill,
  Spinner,
  cn,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionBoardCardRollup } from "../../lib/session-board-card";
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
 * - Preserves live runtime status on the root card (`SessionBoardCard`) + root labels (`SessionLabelMarks`).
 * - Renders an accessible direct-child disclosure alongside the open button: Enter/Space/click toggles
 *   the linked descendant tree WITHOUT starting a drag, selecting the root, or opening the root.
 * - Expanded descendants stay navigable with no independent label editor or drag handle, and leave
 *   column counts unchanged.
 * - Provides keyboard-accessible `Move to column` menu mirroring every valid drag transition.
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

  return (
    <div
      draggable={draggable}
      onDragStart={event => {
        if (!draggable) {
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
      className={cn(
        "flex flex-col gap-1.5 rounded-lg",
        pending && "pointer-events-none opacity-65"
      )}
    >
      <SessionBoardCard
        session={root}
        computerId={resolvedComputer}
        workspaceName={workspaceName}
        current={currentSessionId !== null && currentSessionId?.endsWith(root.id)}
        hideLabelMarks
        onOpen={onOpen}
        actions={actions}
      />

      <div className="flex flex-wrap items-center gap-1.5 px-1">
        {labels.length > 0 ? (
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
        ) : null}

        {directChildCount > 0 ? (
          <Button
            type="button"
            size="xs"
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
            className="gap-1 text-micro tabular-nums text-muted-foreground"
          >
            {expanded ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}
            <ListTree aria-hidden="true" className="size-3" />
            <span>{directChildCount}</span>
            {rollup?.needsYou ? <Pill.Dot tone="attn" /> : null}
          </Button>
        ) : null}

        {!readOnly && moveOptions.length > 0 ? (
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
        ) : null}
      </div>

      {expanded && descendants.length > 0 ? (
        <ul
          aria-label={`Child sessions of ${getSessionDisplayTitle(root)}`}
          data-testid={`board-label-card-children-list-${root.id}`}
          className="ml-2 flex flex-col gap-0.5 border-l border-line-soft pl-2"
        >
          {descendants.map(child => (
            <li key={child.id}>
              <button
                type="button"
                data-testid={`board-label-child-${child.id}`}
                onClick={event => {
                  event.stopPropagation();
                  onOpen(child as SessionBoardPayload);
                }}
                className="flex w-full items-center gap-1.5 rounded-sm px-2 py-1 text-left text-eyebrow text-fg-2 hover:bg-hover focus-visible:shadow-focus-ring focus-visible:outline-none"
              >
                <span className="min-w-0 flex-1 truncate">{getSessionDisplayTitle(child)}</span>
                <span className="shrink-0 text-micro text-subtle">{child.state}</span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
