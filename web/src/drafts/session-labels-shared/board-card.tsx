import { Button, Checkbox, Spinner, TreeBranch, TreeBranchNode, cn } from "@compozy/ui";
import { ChevronDown, ChevronRight, GripVertical } from "@compozy/ui/icons";
import { SessionBoardCardView } from "@/systems/session/components/session-board/session-board-card-view";
import { SessionBoardCardRollupMark } from "@/systems/session/components/session-board/session-board-card-rollup-mark";
import { SessionsBoardColumnGlyph } from "@/systems/session/components/session-board/sessions-board-column-glyph";
import {
  sessionBoardCardRollup,
  sessionBoardCardWaiting,
} from "@/systems/session/lib/session-board-card";
import { SESSION_BOARD_COLUMNS } from "@/systems/session/lib/session-board-contract";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { assigned, type Facet, type Machine, type Tree } from "./model";
import { rollupFor } from "./move-helpers";
import { useLabels } from "./workbench";
import { Marks, RowContext, RowMenu } from "./actions";
import { MoveMenu } from "./moves";
function LinkedTree({ nodes }: { nodes: Tree[] }) {
  const { open } = useLabels();
  return (
    <TreeBranch>
      {nodes.map(node => {
        const row = node.row;
        const status = SESSION_BOARD_COLUMNS.find(c => c.id === row.session.board_column)!;
        return (
          <TreeBranchNode key={row.id}>
            <Button
              size="sm"
              variant="quiet"
              className="h-8 w-full justify-start gap-2 px-2"
              title={row.session.name + " · " + status.label}
              onClick={() => open(row.id)}
            >
              <SessionsBoardColumnGlyph id={status.id} />
              <span className="truncate">{row.session.name}</span>
              <span className="sr-only">{status.label}</span>
            </Button>
            {node.children.length > 0 && <LinkedTree nodes={node.children} />}
          </TreeBranchNode>
        );
      })}
    </TreeBranch>
  );
}
function BoardCardFooter({
  row,
  editable,
  pending,
  selected,
  selectionActive,
  labelsCount,
  group,
  band,
  onToggleSelect,
}: {
  row: Tree["row"];
  editable: boolean;
  pending: boolean;
  selected: boolean;
  selectionActive: boolean;
  labelsCount: number;
  group?: Facet;
  band?: Machine;
  onToggleSelect: () => void;
}) {
  return (
    <div className="flex min-w-0 items-center gap-1.5 px-3 pb-2.5">
      {labelsCount > 0 ? (
        <div className="min-w-0 flex-1">
          <Marks row={row} editable={editable} />
        </div>
      ) : (
        <div className="flex-1" />
      )}
      {pending ? (
        <Spinner aria-label="Moving session" />
      ) : editable ? (
        <>
          {!selectionActive && group && <MoveMenu row={row} group={group} band={band} />}
          {selectionActive ? (
            <Checkbox
              checked={selected}
              aria-label={"Select " + row.session.name}
              onCheckedChange={onToggleSelect}
            />
          ) : (
            <RowMenu row={row} />
          )}
        </>
      ) : null}
    </div>
  );
}

function BoardCardChildren({
  id,
  session,
  childRows,
  counts,
  disclosure,
}: {
  id: string;
  session: Tree["row"]["session"];
  childRows: Tree[];
  counts: ReturnType<typeof rollupFor>;
  disclosure: { expanded: boolean; toggle: () => void };
}) {
  const agentCount = childRows.filter(child => child.row.roster).length;
  const rollup = sessionBoardCardRollup({ ...session, children: counts });
  const countLabel = counts.total
    ? counts.total + (counts.total === 1 ? " child session" : " child sessions")
    : "Subagents";
  return (
    <div className="border-t border-line-soft px-2 py-1.5">
      <Button
        size="sm"
        variant="quiet"
        className="w-full justify-start gap-2 px-1.5 text-muted-foreground"
        aria-expanded={disclosure.expanded}
        aria-label={countLabel + " under " + session.name}
        onClick={disclosure.toggle}
      >
        {disclosure.expanded ? <ChevronDown /> : <ChevronRight />}
        {rollup ? (
          <SessionBoardCardRollupMark rollup={rollup} sessionId={id} />
        ) : (
          <span>Subagents</span>
        )}
        {rollup && <span>{counts.total === 1 ? "child session" : "child sessions"}</span>}
        {agentCount > 0 && (
          <span className="ml-auto text-eyebrow text-subtle">
            {agentCount} {agentCount === 1 ? "subagent" : "subagents"}
          </span>
        )}
      </Button>
      {disclosure.expanded && <LinkedTree nodes={childRows} />}
    </div>
  );
}

function resolveBoardCardMeta(
  node: Tree,
  group: Facet | undefined,
  s: ReturnType<typeof useLabels>["s"],
  canEdit: ReturnType<typeof useLabels>["canEdit"]
) {
  const { row, context, children } = node;
  const { session, id } = row;
  const status = SESSION_BOARD_COLUMNS.find(c => c.id === session.board_column)!;
  const showStatus = Boolean(
    group && status.id !== "needs_you" && !sessionBoardCardWaiting(session)
  );
  const editable =
    !row.parent && !context && !row.roster && canEdit(row.computer) && row.shelf === "active";
  const pending = s.pending?.id === id;
  const draggable = Boolean(group && editable && !s.pending && !s.selected.length);
  const counts = rollupFor(node);
  const labels = assigned(row, s.books[row.computer]);
  const selected = s.selected.includes(id);
  const parent = s.rows.find(r => r.id === row.parent);
  return {
    status,
    showStatus,
    editable,
    pending,
    draggable,
    counts,
    labels,
    selected,
    parent,
    showFooter: labels.length > 0 || editable || children.length > 0,
  };
}

export function BoardCard({
  node,
  group,
  band,
  drag,
}: {
  node: Tree;
  group?: Facet;
  band?: Machine;
  drag?: (id: string) => void;
}) {
  const { s, branch, canEdit, open, selection } = useLabels();
  const { row, context, children } = node;
  const { session, id } = row;
  const meta = resolveBoardCardMeta(node, group, s, canEdit);
  const disclosure = branch(id, context);
  const handleActivate = (event: { metaKey: boolean; ctrlKey: boolean; shiftKey: boolean }) => {
    if (meta.editable && (s.selected.length || event.metaKey || event.ctrlKey || event.shiftKey)) {
      if (event.shiftKey) selection.toggleRange(sessionRowKeyFor(session));
      else selection.toggle(sessionRowKeyFor(session));
      return;
    }
    open(id);
  };
  const card = (
    <div
      id={"card-" + id}
      data-label-card=""
      aria-busy={meta.pending}
      className={cn(
        "group/session-card relative shrink-0 rounded-lg bg-card shadow-card",
        meta.selected && "bg-selected shadow-inset-strong",
        context && "opacity-80"
      )}
    >
      <div
        draggable={meta.draggable}
        className={cn(
          "[&>button]:bg-transparent [&>button]:shadow-none",
          meta.draggable && "[&>button]:cursor-grab [&>button]:active:cursor-grabbing"
        )}
        onDragStart={event => {
          if (!meta.draggable) {
            event.preventDefault();
            return;
          }
          event.dataTransfer.effectAllowed = "move";
          event.dataTransfer.setData("text/plain", session.name);
          event.dataTransfer.setDragImage(event.currentTarget, 24, 20);
          drag?.(id);
        }}
        onDragEnd={() => drag?.("")}
      >
        {meta.draggable && (
          <GripVertical
            aria-hidden
            className="absolute top-4 -left-1.5 hidden size-3 cursor-grab text-subtle group-hover/session-card:block"
          />
        )}
        <SessionBoardCardView
          session={{
            ...session,
            parent_title: meta.parent?.session.name,
            children: group ? null : meta.counts,
          }}
          runtime={boardRuntimeFixture(session)}
          workspaceName={session.workspace_id}
          archived={row.shelf === "archive"}
          linkedMore={meta.showStatus ? meta.status.label : undefined}
          onOpen={() => open(id)}
          metaExtra={
            meta.showStatus ? (
              <span className="ml-auto flex shrink-0 items-center gap-1.5 font-sans text-eyebrow text-muted-foreground">
                <SessionsBoardColumnGlyph id={meta.status.id} />
                {meta.status.label}
              </span>
            ) : undefined
          }
          onActivate={handleActivate}
        />
      </div>
      {meta.showFooter && (
        <BoardCardFooter
          row={row}
          editable={meta.editable}
          pending={meta.pending}
          selected={meta.selected}
          selectionActive={s.selected.length > 0}
          labelsCount={meta.labels.length}
          group={group}
          band={band}
          onToggleSelect={() => selection.toggle(sessionRowKeyFor(session))}
        />
      )}
      {group && children.length > 0 && (
        <BoardCardChildren
          id={id}
          session={session}
          childRows={children}
          counts={meta.counts}
          disclosure={disclosure}
        />
      )}
    </div>
  );
  return meta.editable ? <RowContext row={row}>{card}</RowContext> : card;
}
