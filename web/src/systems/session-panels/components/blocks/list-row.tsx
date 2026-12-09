import { AgentAvatar, Button, cn, TreeBranch, TreeBranchNode } from "@compozy/ui";
import { ArrowUpRight, ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { SUBAGENT_ROSTER_ROW_FRAME } from "@/systems/session/components/subagents/subagent-roster-frame";

import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";
import type { PanelBoundSession } from "../../lib/panel-bound-session";
import type { PanelRow } from "../../types";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";
import { usePanelBlockHost } from "./panel-block-context";
import {
  DeletedSessionRow,
  PanelRowTags,
  PanelSessionRowText,
  UnavailableSessionRow,
} from "./panel-session-row";

type RowSession = Extract<PanelBoundSession, { kind: "live" | "loading" }>;

/** One `list` row: plain, or bound to a session that the host fills (ADR-007 decision 8). */
export function PanelListRow({ row, depth = 0 }: { row: PanelRow; depth?: number }) {
  const sessionId = row.session_id?.trim() ?? "";
  if (sessionId) return <SessionBoundRow depth={depth} row={row} sessionId={sessionId} />;
  return <ListRowFrame depth={depth} row={row} />;
}

function SessionBoundRow({
  row,
  sessionId,
  depth,
}: {
  row: PanelRow;
  sessionId: string;
  depth: number;
}) {
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(sessionId, workspaceId);
  if (bound.kind === "unavailable") return <UnavailableSessionRow rowId={row.id} />;
  if (bound.kind === "deleted") return <DeletedSessionRow row={row} />;
  return <ListRowFrame bound={bound} depth={depth} row={row} sessionId={sessionId} />;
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
}: {
  row: PanelRow;
  openSession: (() => void) | null;
  hasDetail: boolean;
  detailOpen: boolean;
  onToggleDetail: () => void;
}) {
  const actions = row.actions ?? [];
  const [primary, ...overflow] = actions;
  if (!openSession && actions.length === 0 && !hasDetail) return null;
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
      {overflow.length > 0 ? (
        <PanelActionMenu iconOnly items={overflow} label={`More actions for ${row.title}`} />
      ) : null}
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
}: {
  row: PanelRow;
  depth: number;
  bound?: RowSession;
  sessionId?: string;
}) {
  const { renderBlocks, onOpenSession } = usePanelBlockHost();
  const [detailOpen, setDetailOpen] = useState(false);
  const hasDetail = (row.detail?.length ?? 0) > 0;
  const toggleDetail = () => setDetailOpen(open => !open);
  const openSession =
    bound?.kind === "live" && sessionId && onOpenSession ? () => onOpenSession(sessionId) : null;
  const children = row.children ?? [];
  return (
    <div
      className="flex min-w-0 flex-col"
      data-row-id={row.id}
      data-testid={`panel-list-row-${row.id}`}
    >
      <div className={cn(SUBAGENT_ROSTER_ROW_FRAME, "min-h-10 items-center pl-2")}>
        <button
          aria-expanded={hasDetail ? detailOpen : undefined}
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
          {bound ? <PanelSessionRowText bound={bound} row={row} /> : <PlainRowText row={row} />}
        </button>
        <RowTrail
          detailOpen={detailOpen}
          hasDetail={hasDetail}
          onToggleDetail={toggleDetail}
          openSession={openSession}
          row={row}
        />
      </div>
      {hasDetail && detailOpen ? (
        <div
          className="mt-1 mb-1 ml-2 flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-canvas-soft p-2.5"
          data-testid={`panel-list-row-${row.id}-detail`}
        >
          {renderBlocks(row.detail)}
        </div>
      ) : null}
      {children.length > 0 ? (
        <div className="pl-3">
          <TreeBranch>
            {children.map(child => (
              <TreeBranchNode key={child.id}>
                <PanelListRow depth={depth + 1} row={child} />
              </TreeBranchNode>
            ))}
          </TreeBranch>
        </div>
      ) : null}
    </div>
  );
}
