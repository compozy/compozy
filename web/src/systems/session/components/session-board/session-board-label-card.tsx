import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { sessionLabelPickerAnchors } from "../../lib/session-label-picker-helpers";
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
  cn,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import { useSessionLeaving } from "../../hooks/use-session-departures";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { isAlwaysOnSession } from "../../lib/always-on-session-view";
import { sessionBoardColumns, type SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionBoardCardRollup, sessionBoardCardWaiting } from "../../lib/session-board-card";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "../../lib/session-board-label-columns";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import {
  collectBoardLabelMoveOptions,
  type BoardLabelMoveOption,
} from "../../lib/session-board-label-move-plan";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import {
  sessionSectionKey,
  sessionComputerOf,
  sessionOwnerKeyFor,
  withSessionComputer,
} from "../../lib/session-row-ref";
import type { SessionPayload } from "../../types";
import { SessionLabelMarks } from "../session-labels/session-label-marks";
import { buildBoardLabelDescendantTree } from "../../lib/session-board-label-tree";
import { SessionBoardCard } from "./session-board-card";
import { SessionBoardCardRollupMark } from "./session-board-card-rollup-mark";
import { SessionBoardLabelCardBranch } from "./session-board-label-card-tree";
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

function formatMoveOptionLabel(option: BoardLabelMoveOption) {
  const { plan, column } = option;
  if ((plan.kind === "set" && plan.skipAdd) || (plan.kind === "clear" && plan.removeLabelIds)) {
    return `${column.label} · ${plan.preview}`;
  }
  return plan.kind === "clear" || plan.kind === "set" || plan.kind === "remote_create"
    ? plan.preview
    : column.label;
}

function resolveCardMetaStatusColumn(root: SessionBoardPayload, locale: Locale) {
  if (isAlwaysOnSession(root)) return null;
  const statusCol = sessionBoardColumns(locale).find(c => c.id === root.board_column);
  if (!statusCol || statusCol.id === "needs_you" || sessionBoardCardWaiting(root, locale)) {
    return null;
  }
  return statusCol;
}

export function BoardLabelCardMoveMenu({
  root,
  pending,
  moveOptions,
  onMoveToColumn,
  targetNoun = "column",
}: {
  root: SessionBoardPayload;
  pending: boolean;
  moveOptions: readonly BoardLabelMoveOption[];
  onMoveToColumn: (column: SessionBoardLabelColumnIdentity) => void;
  /** Kanban Status swimlanes move cards between lanes, not columns. */
  targetNoun?: "column" | "lane";
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.session_board_move_value_to_target_noun(
          { value: getSessionDisplayTitle(root, undefined, locale), target_noun: targetNoun },
          { locale }
        )}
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
        {moveOptions.map(option => (
          <DropdownMenuItem
            key={option.column.key}
            data-testid={`board-label-card-move-${root.id}-to-${option.column.bucketId ?? "none"}`}
            onClick={event => {
              event.stopPropagation();
              onMoveToColumn(option.column);
            }}
          >
            {option.column.color ? <Pill.Dot color={option.column.color} /> : null}
            <span className="truncate">{formatMoveOptionLabel(option)}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function BoardLabelCardLabelsRow({
  root,
  labels,
  resolvedComputer,
  readOnly,
  pending,
  moveMenu,
}: {
  root: SessionBoardPayload;
  labels: NonNullable<SessionBoardPayload["session_labels"]>;
  resolvedComputer: ComputerId;
  readOnly: boolean;
  pending: boolean;
  moveMenu: React.ReactNode;
}) {
  const locale = useLocale();

  const labelGroupsLookup = use(SessionLabelGroupsContext);
  const openLabelPicker = use(SessionLabelPickerContext);
  const labelGroups = labelGroupsLookup?.(resolvedComputer, root.profile_name) ?? [];
  const onOpenPicker =
    !readOnly && openLabelPicker
      ? (trigger: HTMLButtonElement) =>
          openLabelPicker({
            targets: [root],
            computerId: resolvedComputer,
            profileName: root.profile_name,
            ...sessionLabelPickerAnchors(trigger, root.id),
          })
      : undefined;
  return (
    <div className="flex min-w-0 items-center gap-1.5 px-3 pb-2.5">
      <div className="min-w-0 flex-1">
        <SessionLabelMarks
          computerId={resolvedComputer}
          sectionKey={sessionSectionKey(root)}
          sessionId={root.id}
          labels={labels}
          groups={labelGroups}
          layout="board"
          editable={!readOnly && openLabelPicker !== null}
          onOpenPicker={onOpenPicker}
          testIdPrefix="board-labels"
        />
      </div>
      {pending ? (
        <Spinner aria-label={m.session_board_moving_session({}, { locale })} className="size-3.5" />
      ) : (
        moveMenu
      )}
    </div>
  );
}

function BoardLabelCardChildDisclosure({
  root,
  directChildCount,
  rollup,
  directChildren,
  onOpen,
}: {
  root: SessionBoardPayload;
  directChildCount: number;
  rollup: ReturnType<typeof sessionBoardCardRollup>;
  directChildren: ReturnType<typeof buildBoardLabelDescendantTree>["directChildren"];
  onOpen: (session: SessionBoardPayload) => void;
}) {
  const locale = useLocale();

  const [expanded, setExpanded] = useState(false);
  const childNoun =
    directChildCount === 1
      ? m.session_board_child_session({}, { locale })
      : m.session_board_child_sessions({}, { locale });
  return (
    <div data-board-child-disclosure="" className="border-t border-line-soft px-2 py-1.5">
      <Button
        type="button"
        size="sm"
        variant="quiet"
        draggable={false}
        aria-expanded={expanded}
        aria-label={m.session_board_action_count_noun_for_title(
          {
            action: expanded
              ? m.session_board_collapse({}, { locale })
              : m.session_board_expand({}, { locale }),
            count: directChildCount,
            noun: childNoun,
            title: getSessionDisplayTitle(root, undefined, locale),
          },
          { locale }
        )}
        data-testid={`board-label-card-children-toggle-${root.id}`}
        onPointerDown={event => event.stopPropagation()}
        onClick={event => {
          event.stopPropagation();
          setExpanded(prev => !prev);
        }}
        className="h-7 w-full justify-start gap-1.5 px-1.5 text-eyebrow text-muted-foreground"
      >
        {expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
        {rollup ? (
          <SessionBoardCardRollupMark rollup={rollup} sessionId={root.id} />
        ) : (
          <span className="tabular-nums">{directChildCount}</span>
        )}
        <span>{childNoun}</span>
      </Button>

      {expanded && directChildren.length > 0 ? (
        <div
          aria-label={m.session_board_child_sessions_of_value(
            { value: getSessionDisplayTitle(root, undefined, locale) },
            { locale }
          )}
          data-testid={`board-label-card-children-list-${root.id}`}
          className="mt-1"
        >
          <SessionBoardLabelCardBranch nodes={directChildren} depth={1} onOpen={onOpen} />
        </div>
      ) : null}
    </div>
  );
}

/**
 * One root card inside Kanban label-column mode (`_uiux.md` §F, Q11):
 * - Integrates the root body, live runtime status, root label marks, Move-to-column menu, and single
 *   linked child disclosure inside one unified `bg-card shadow-card` surface matching the frozen prototype.
 * - Eliminates duplicate child counts (`hideRollup`) and avoids orphan action rows under unlabeled cards.
 * - Preserves drag & keyboard transitions and opens descendants without dragging or opening the root.
 */
function handleBoardLabelCardDragStart(
  event: React.DragEvent<HTMLDivElement>,
  draggable: boolean,
  rootId: string,
  onDragStartCard?: () => void
) {
  const target = event.target as HTMLElement | null;
  if (!draggable || target?.closest("[data-board-child-disclosure]")) {
    event.preventDefault();
    return;
  }
  event.dataTransfer.effectAllowed = "move";
  event.dataTransfer.setData("text/plain", rootId);
  onDragStartCard?.();
}

function deriveBoardLabelCardMeta(
  {
    root,
    descendants,
    computerId,
    currentSessionId,
    readOnly,
    pending,
    columns,
    planMoveToColumn,
  }: {
    root: SessionBoardPayload;
    descendants: readonly SessionPayload[];
    computerId: ComputerId;
    currentSessionId?: string | null;
    readOnly: boolean;
    pending: boolean;
    columns: readonly SessionBoardLabelColumnIdentity[];
    planMoveToColumn: (column: SessionBoardLabelColumnIdentity) => BoardLabelDropPlan;
  },
  locale: Locale
) {
  const resolvedComputer = computerId ?? sessionComputerOf(root);
  const descendantTree = buildBoardLabelDescendantTree(root, descendants, resolvedComputer);
  const rollup = sessionBoardCardRollup(root, locale);
  const directChildCount = rollup?.total ?? descendantTree.directChildren.length;
  const owner = isSessionLabelOwner(root);
  const labels = owner ? (root.session_labels ?? []) : [];
  const draggable = !readOnly && !pending && owner;
  const statusCol = resolveCardMetaStatusColumn(root, locale);
  const moveOptions = readOnly ? [] : collectBoardLabelMoveOptions(columns, planMoveToColumn);
  const ownerKey = sessionOwnerKeyFor(root, resolvedComputer);
  const current = currentSessionId === ownerKey;
  return {
    resolvedComputer,
    ownerKey,
    descendantTree,
    rollup,
    directChildCount,
    labels,
    draggable,
    statusCol,
    moveOptions,
    current,
  };
}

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
  const locale = useLocale();

  const leaving = useSessionLeaving(withSessionComputer(root, computerId));
  if (leaving) return null;

  const meta = deriveBoardLabelCardMeta(
    {
      root,
      descendants,
      computerId,
      currentSessionId,
      readOnly,
      pending,
      columns,
      planMoveToColumn,
    },
    locale
  );
  const moveMenu =
    meta.moveOptions.length > 0 ? (
      <BoardLabelCardMoveMenu
        moveOptions={meta.moveOptions}
        onMoveToColumn={onMoveToColumn}
        pending={pending}
        root={root}
      />
    ) : null;

  return (
    <div
      draggable={meta.draggable}
      onDragStart={event =>
        handleBoardLabelCardDragStart(event, meta.draggable, root.id, onDragStartCard)
      }
      onDragEnd={() => onDragEndCard?.()}
      data-testid={`board-label-card-${root.id}`}
      data-label-owner={meta.ownerKey}
      data-pending={pending ? "true" : undefined}
      aria-busy={pending || undefined}
      className={cn(
        "group/label-card relative flex shrink-0 flex-col rounded-lg bg-card shadow-card transition-colors duration-base ease-out",
        meta.draggable && "hover:bg-surface-2",
        pending && "pointer-events-none opacity-65"
      )}
    >
      {meta.draggable ? (
        <GripVertical
          aria-hidden="true"
          className="pointer-events-none absolute top-4 -left-1.5 hidden size-3 text-subtle group-hover/label-card:block"
        />
      ) : null}

      <div className={cn(meta.draggable && "[&_button[data-session-id]]:cursor-grab")}>
        <SessionBoardCard
          session={root}
          computerId={meta.resolvedComputer}
          workspaceName={workspaceName}
          current={meta.current}
          embedded
          hideLabelMarks
          hideRollup
          metaStatus={
            meta.statusCol ? (
              <span className="ml-auto flex shrink-0 items-center gap-1 font-sans text-eyebrow text-muted-foreground transition-opacity duration-fast group-focus-within/session-card:opacity-0 group-hover/session-card:opacity-0 group-has-data-popup-open/session-card:opacity-0 motion-reduce:transition-none">
                <SessionsBoardColumnGlyph id={meta.statusCol.id} />
                {meta.statusCol.label}
              </span>
            ) : undefined
          }
          metaStatusLabel={meta.statusCol?.label}
          trailingAction={meta.labels.length === 0 ? moveMenu : undefined}
          onOpen={onOpen}
          actions={actions}
        />
      </div>

      {meta.labels.length > 0 ? (
        <BoardLabelCardLabelsRow
          labels={meta.labels}
          moveMenu={moveMenu}
          pending={pending}
          readOnly={readOnly}
          resolvedComputer={meta.resolvedComputer}
          root={root}
        />
      ) : null}

      {meta.directChildCount > 0 ? (
        <BoardLabelCardChildDisclosure
          directChildCount={meta.directChildCount}
          directChildren={meta.descendantTree.directChildren}
          onOpen={onOpen}
          rollup={meta.rollup}
          root={root}
        />
      ) : null}
    </div>
  );
}
