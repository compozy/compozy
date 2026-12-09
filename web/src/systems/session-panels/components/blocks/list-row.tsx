import { AgentAvatar, Button, cn, DropdownMenuItem, TreeBranch, TreeBranchNode } from "@compozy/ui";
import { ArrowUpRight, ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { SUBAGENT_ROSTER_ROW_FRAME } from "@/systems/session/components/subagents/subagent-roster-frame";

import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";
import type { PanelBoundSession } from "../../lib/panel-bound-session";
import type { PanelBlock, PanelRow } from "../../types";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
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
    // Member identity is the avatar by name; the state mark sits beside the title.
    return (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: row.title }}
        className="shrink-0"
        label={row.title}
        quietIdle
        size={depth > 0 ? 20 : 24}
        state="idle"
      />
    );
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
  const [dialogId, setDialogId] = useState<string>();
  const dialog = dialogs.find(block => block.id === dialogId);
  const [primary, ...overflow] = dialogs.length ? [] : actions;
  const menuItems = dialogs.length ? actions : overflow;
  if (!openSession && actions.length === 0 && !hasDetail && !dialogs.length) return null;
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
      {primary ? <PanelActionButton action={primary} /> : null}
      {menuItems.length || dialogs.length ? (
        <PanelActionMenu
          iconOnly
          items={menuItems}
          label={`More actions for ${row.title}`}
          trailing={
            dialogs.length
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
      {actions.length === 0 && hasDetail ? (
        <Button
          aria-label={
            detailOpen ? `Hide details for ${row.title}` : `Show details for ${row.title}`
          }
          onClick={onToggleDetail}
          size="xs"
          type="button"
          variant="quiet"
        >
          {detailOpen ? "Hide" : "Details"}
        </Button>
      ) : null}
    </div>
  );
}

/** The row frame: leading mark, text, trailing controls, the inline detail and nested rows. */
function ListRowFrame({
  row,
  depth,
  bound,
  sessionId,
  blockId,
  deleted = false,
  onInspect,
  initiallyExpanded = false,
}: RowProps & {
  depth: number;
  bound?: RowSession;
  sessionId?: string;
  deleted?: boolean;
}) {
  const { renderBlocks, onOpenSession, sendEvent } = usePanelBlockHost();
  const [detailOpen, setDetailOpen] = useState(() => initiallyExpanded);
  const [helpersFolded, setHelpersFolded] = useState(() => Boolean(onInspect));
  const details = (row.detail ?? []).filter(
    block => !block.title || (block.type !== "form" && block.type !== "composer")
  );
  const dialogs = deleted
    ? []
    : (row.detail ?? []).filter(block => !details.includes(block) && block.id);
  const hasDetail = details.length > 0;
  const toggleDetail = () => {
    if (onInspect) {
      onInspect(row);
      return;
    }
    setDetailOpen(!detailOpen);
    if (blockId) sendEvent?.("focus", [{ block: blockId, member: detailOpen ? "" : row.id }]);
  };
  const openSession =
    bound?.kind === "live" && sessionId && onOpenSession ? () => onOpenSession(sessionId) : null;
  const children = row.children ?? [];
  return (
    <div
      className="flex min-w-0 flex-col"
      data-row-id={row.id}
      data-session-access={deleted ? "deleted" : undefined}
      data-testid={`panel-list-row-${row.id}`}
    >
      <div className={cn(SUBAGENT_ROSTER_ROW_FRAME, "min-h-10 items-center pl-2")}>
        <button
          aria-expanded={hasDetail && !onInspect ? detailOpen : undefined}
          className="flex min-h-10 min-w-0 flex-1 items-center gap-2.5 rounded-lg py-1 text-left outline-none focus-visible:shadow-focus-inset disabled:cursor-default"
          disabled={!hasDetail}
          onClick={toggleDetail}
          type="button"
        >
          <RowLeading
            bound={bound}
            depth={depth}
            detailOpen={detailOpen}
            hasDetail={hasDetail}
            row={row}
          />
          {deleted ? (
            <DeletedSessionRow row={row} />
          ) : bound ? (
            <PanelSessionRowText bound={bound} row={row} />
          ) : (
            <PlainRowText row={row} />
          )}
        </button>
        {onInspect && children.length > 0 ? (
          <Button
            aria-expanded={!helpersFolded}
            aria-label={`${helpersFolded ? "Show" : "Hide"} ${children.length} helpers for ${row.title}`}
            onClick={() => setHelpersFolded(folded => !folded)}
            size="xs"
            type="button"
            variant="quiet"
          >
            {helpersFolded ? (
              <ChevronRight aria-hidden="true" />
            ) : (
              <ChevronDown aria-hidden="true" />
            )}
            +{children.length}
          </Button>
        ) : null}
        <RowTrail
          detailOpen={detailOpen}
          dialogs={dialogs}
          hasDetail={hasDetail}
          onToggleDetail={toggleDetail}
          openSession={openSession}
          row={deleted ? { ...row, actions: [] } : row}
        />
      </div>
      {hasDetail && detailOpen ? (
        <div
          className="mt-1 mb-1 ml-2 flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-canvas-soft p-2.5"
          data-testid={`panel-list-row-${row.id}-detail`}
        >
          {renderBlocks(details)}
        </div>
      ) : null}
      {children.length > 0 && !helpersFolded ? (
        <div className="pl-3">
          <TreeBranch>
            {children.map(child => (
              <TreeBranchNode key={child.id}>
                <PanelListRow
                  blockId={blockId}
                  depth={depth + 1}
                  onInspect={onInspect}
                  row={child}
                />
              </TreeBranchNode>
            ))}
          </TreeBranch>
        </div>
      ) : null}
    </div>
  );
}
