import { Button, cn, DropdownMenuItem, TreeBranch, TreeBranchNode } from "@compozy/ui";
import { ArrowUpRight, ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { use, useState, type MouseEventHandler } from "react";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { SUBAGENT_ROSTER_ROW_FRAME } from "@/systems/session/components/subagents/subagent-roster-frame";

import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";
import type { PanelBoundSession } from "../../lib/panel-bound-session";
import { panelRowActionSlots, panelRowDetail } from "../../lib/panel-list-row";
import type { PanelAction, PanelBlock, PanelRow } from "../../types";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelListRow } from "../../hooks/use-panel-list-row";
import { WorkProgressContext } from "../overview/work-views";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelBlockDialog } from "./panel-block-dialog";
import {
  DeletedSessionRow,
  PanelRowTags,
  PanelSessionRowText,
  UnavailableSessionRow,
} from "./panel-session-row";

type RowSession = Extract<PanelBoundSession, { kind: "live" | "loading" }>;

/** One `list` row: plain, or bound to a session that the host fills (ADR-007 decision 8). */
interface RowProps {
  row: PanelRow;
  depth?: number;
  blockId?: string;
  onInspect?: (row: PanelRow) => void;
  initiallyExpanded?: boolean;
}

export function PanelListRow({ depth = 0, ...props }: RowProps) {
  const sessionId = props.row.session_id?.trim();
  if (sessionId) return <SessionBoundRow {...props} depth={depth} sessionId={sessionId} />;
  return <ListRowFrame {...props} depth={depth} />;
}

function SessionBoundRow({ sessionId, ...props }: RowProps & { sessionId: string; depth: number }) {
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(sessionId, workspaceId);
  if (bound.kind === "unavailable") return <UnavailableSessionRow rowId={props.row.id} />;
  if (bound.kind === "deleted") return <ListRowFrame {...props} deleted />;
  return <ListRowFrame {...props} bound={bound} sessionId={sessionId} />;
}

function RowLeading({
  row,
  bound,
  hasDetail,
  detailOpen,
  depth,
}: {
  row: PanelRow;
  bound?: RowSession;
  hasDetail: boolean;
  detailOpen: boolean;
  depth: number;
}) {
  if (bound) {
    return <PanelMemberAvatar name={row.title} size={depth > 0 ? 24 : 30} />;
  }
  if (hasDetail) {
    const Chevron = detailOpen ? ChevronDown : ChevronRight;
    return <Chevron aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />;
  }
  return <span aria-hidden="true" className="size-1.5 shrink-0 rounded-pill bg-indicator" />;
}

function PlainRowText({ row }: { row: PanelRow }) {
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span className="flex min-w-0 flex-nowrap items-center gap-1.5 overflow-hidden">
        <span
          className="min-w-0 truncate text-small-body font-medium text-fg-strong"
          title={row.title}
        >
          {row.title}
        </span>
        {row.secondary_state ? (
          <span className="shrink-0 text-micro text-muted-foreground">{row.secondary_state}</span>
        ) : null}
        <PanelRowTags tags={row.tags} />
      </span>
      {row.subtitle ? (
        <span className="truncate text-micro text-muted-foreground" title={row.subtitle}>
          {row.subtitle}
        </span>
      ) : null}
    </span>
  );
}

function RowText({
  row,
  bound,
  deleted,
  compact,
}: {
  row: PanelRow;
  bound?: RowSession;
  deleted: boolean;
  compact: boolean;
}) {
  if (deleted) return <DeletedSessionRow row={row} />;
  if (bound) return <PanelSessionRowText bound={bound} row={row} compact={compact} />;
  return <PlainRowText row={row} />;
}

/** The row actions: a primary button and the overflow menu, which also opens the row dialogs. */
export function RowActions({
  title,
  actions,
  dialogs,
}: {
  title: string;
  actions: readonly PanelAction[];
  dialogs: readonly PanelBlock[];
}) {
  const [dialogId, setDialogId] = useState<string>();
  const dialog = dialogs.find(block => block.id === dialogId);
  const { primary, menuItems } = panelRowActionSlots(actions, dialogs);
  const hasDialogs = dialogs.length > 0;
  return (
    <>
      {primary ? <PanelActionButton action={primary} /> : null}
      {menuItems.length > 0 || hasDialogs ? (
        <PanelActionMenu
          iconOnly
          items={menuItems}
          label={`More actions for ${title}`}
          trailing={
            hasDialogs
              ? dialogs.map(block => (
                  <DropdownMenuItem key={block.id} onClick={() => setDialogId(block.id)}>
                    {block.type === "composer" ? "Message" : block.title}
                  </DropdownMenuItem>
                ))
              : undefined
          }
        />
      ) : null}
      {dialog ? <PanelBlockDialog block={dialog} onClose={() => setDialogId(undefined)} /> : null}
    </>
  );
}

function RowDetailsToggle({
  title,
  open,
  compact,
  onToggle,
}: {
  title: string;
  open: boolean;
  compact: boolean;
  onToggle: () => void;
}) {
  const Chevron = open ? ChevronDown : ChevronRight;
  const label = open ? "Hide" : "Details";
  return (
    <Button
      aria-label={`${open ? "Hide" : "Show"} details for ${title}`}
      onClick={onToggle}
      size={compact ? "icon-xs" : "xs"}
      type="button"
      variant="quiet"
    >
      {compact ? <Chevron aria-hidden="true" /> : label}
    </Button>
  );
}

function RowTrail({
  row,
  openSession,
  hasDetail,
  detailOpen,
  onToggleDetail,
  dialogs,
}: {
  row: PanelRow;
  openSession: (() => void) | null;
  hasDetail: boolean;
  detailOpen: boolean;
  onToggleDetail: () => void;
  dialogs: readonly PanelBlock[];
}) {
  const actions = row.actions ?? [];
  if (!openSession && actions.length === 0 && !hasDetail && !dialogs.length) return null;
  const showDetailsToggle = hasDetail && (actions.length === 0 || dialogs.length > 0);
  return (
    <div className="flex shrink-0 items-center gap-1 self-center">
      {openSession ? (
        <Button
          aria-label={`Open ${row.title}`}
          data-testid={`panel-list-row-${row.id}-open`}
          onClick={openSession}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <ArrowUpRight aria-hidden="true" className="size-3.5" />
        </Button>
      ) : null}
      <RowActions actions={actions} dialogs={dialogs} title={row.title} />
      {showDetailsToggle ? (
        <RowDetailsToggle
          compact={dialogs.length > 0}
          open={detailOpen}
          onToggle={onToggleDetail}
          title={row.title}
        />
      ) : null}
    </div>
  );
}

/** The fold toggle of a member row's helpers, shown in the inspector layout only. */
function HelpersToggle({
  title,
  count,
  folded,
  onToggle,
}: {
  title: string;
  count: number;
  folded: boolean;
  onToggle: () => void;
}) {
  if (count === 0) return null;
  const Chevron = folded ? ChevronRight : ChevronDown;
  return (
    <Button
      aria-expanded={!folded}
      aria-label={`${folded ? "Show" : "Hide"} ${count} helpers for ${title}`}
      onClick={onToggle}
      size="xs"
      type="button"
      variant="quiet"
    >
      <Chevron aria-hidden="true" />+{count}
    </Button>
  );
}

function RowChildren({
  rows,
  depth,
  blockId,
  onInspect,
}: {
  rows: readonly PanelRow[];
  depth: number;
  blockId?: string;
  onInspect?: (row: PanelRow) => void;
}) {
  if (rows.length === 0) return null;
  return (
    <div className="ps-3">
      <TreeBranch>
        {rows.map(child => (
          <TreeBranchNode key={child.id}>
            <PanelListRow blockId={blockId} depth={depth + 1} onInspect={onInspect} row={child} />
          </TreeBranchNode>
        ))}
      </TreeBranch>
    </div>
  );
}

type RowInteraction = "member" | "static" | "assignment" | "inspect" | "expand";

function rowInteraction(
  { row, blockId, onInspect }: RowProps,
  hasDetail: boolean,
  assignment: boolean
): RowInteraction {
  if (hasDetail) return onInspect ? "inspect" : "expand";
  if (assignment && !blockId && !onInspect && !row.detail?.length && !row.actions?.length) {
    return "assignment";
  }
  return "static";
}

function RowSummary({
  interaction,
  bound,
  deleted,
  depth,
  onToggle,
  open,
  row,
}: {
  interaction: RowInteraction;
  bound?: RowSession;
  deleted: boolean;
  depth: number;
  onToggle: MouseEventHandler<HTMLButtonElement>;
  open: boolean;
  row: PanelRow;
}) {
  const assignment = interaction === "assignment";
  const member = interaction === "member";
  const compact = member && !row.detail?.length;
  const hasDetail = interaction === "expand" || interaction === "inspect";
  return (
    <button
      aria-label={member ? `Inspect ${row.title}` : undefined}
      aria-expanded={assignment || interaction === "expand" ? open : undefined}
      className={cn(
        "flex min-h-10 min-w-0 flex-1 items-center gap-2.5 rounded-lg py-1 text-start outline-none focus-visible:shadow-focus-inset disabled:cursor-default",
        bound && "items-start py-2",
        (assignment || compact) && "items-center py-1.5"
      )}
      disabled={interaction === "static"}
      onClick={onToggle}
      type="button"
    >
      <RowLeading bound={bound} depth={depth} detailOpen={open} hasDetail={hasDetail} row={row} />
      <RowText
        bound={bound}
        compact={compact || (assignment && !open)}
        deleted={deleted}
        row={row}
      />
      {assignment || member ? (
        <ChevronRight
          aria-hidden="true"
          className={cn("size-3.5 shrink-0 text-subtle", open && "rotate-90")}
        />
      ) : null}
    </button>
  );
}

interface ListRowFrameProps extends RowProps {
  depth: number;
  bound?: RowSession;
  sessionId?: string;
  deleted?: boolean;
}

/** The primary member destination replaces redundant open and roster detail controls. */
function useRowControls({
  row,
  blockId,
  onInspect,
  initiallyExpanded = false,
  bound,
  sessionId,
  deleted = false,
}: ListRowFrameProps) {
  const { inspectMember } = usePanelBlockHost();
  const placement = use(WorkProgressContext);
  const liveSessionId = bound?.kind === "live" ? sessionId : undefined;
  const state = usePanelListRow({ row, blockId, onInspect, initiallyExpanded, liveSessionId });
  const { details, dialogs } = panelRowDetail(row.detail, deleted);
  const hasDetail = details.length > 0;
  if (inspectMember && liveSessionId) {
    const inspect: MouseEventHandler<HTMLButtonElement> = event =>
      inspectMember(liveSessionId, event.currentTarget);
    return {
      state,
      details,
      dialogs,
      interaction: "member" as const,
      onToggle: inspect,
      openSession: null,
      showDetailsToggle: hasDetail && !onInspect,
    };
  }
  return {
    state,
    details,
    dialogs,
    interaction: rowInteraction(
      { row, blockId, onInspect },
      hasDetail,
      placement === "assignment" && bound?.kind === "live"
    ),
    onToggle: state.toggleDetail,
    openSession: state.openSession,
    showDetailsToggle: hasDetail,
  };
}

/** The row frame: leading mark, text, trailing controls, the inline detail and nested rows. */
function ListRowFrame(props: ListRowFrameProps) {
  const { row, depth, bound, blockId, deleted = false, onInspect } = props;
  const { state, details, dialogs, interaction, onToggle, openSession, showDetailsToggle } =
    useRowControls(props);
  const showDetail = details.length > 0 && state.detailOpen;
  const children = row.children ?? [];
  return (
    <div
      className="flex min-w-0 flex-col"
      data-row-id={row.id}
      data-session-access={deleted ? "deleted" : undefined}
      data-testid={`panel-list-row-${row.id}`}
    >
      <div
        className={cn(
          SUBAGENT_ROSTER_ROW_FRAME,
          "min-h-10 items-center ps-2",
          bound && "gap-x-1 py-1.5 pe-1",
          interaction === "assignment" && "py-0",
          onInspect && children.length > 0 && "grid-cols-[minmax(0,1fr)_auto_auto]"
        )}
      >
        <RowSummary
          interaction={interaction}
          bound={bound}
          deleted={deleted}
          depth={depth}
          onToggle={onToggle}
          open={state.detailOpen}
          row={row}
        />
        {onInspect ? (
          <HelpersToggle
            count={children.length}
            folded={state.helpersFolded}
            onToggle={state.toggleHelpers}
            title={row.title}
          />
        ) : null}
        <RowTrail
          detailOpen={state.detailOpen}
          dialogs={dialogs}
          hasDetail={showDetailsToggle}
          onToggleDetail={state.toggleDetail}
          openSession={openSession}
          row={deleted ? { ...row, actions: [] } : row}
        />
      </div>
      {showDetail ? (
        <div
          className="my-2 ms-2 flex min-w-0 flex-col gap-3 border-s border-line-strong px-3 py-1"
          data-testid={`panel-list-row-${row.id}-detail`}
        >
          {state.renderBlocks(details)}
        </div>
      ) : null}
      {state.helpersFolded ? null : (
        <RowChildren blockId={blockId} depth={depth} onInspect={onInspect} rows={children} />
      )}
    </div>
  );
}
