import { useState } from "react";
import { Button, Pill, cn } from "@compozy/ui";
import { ChevronDown, ChevronLeft, ChevronRight, Monitor, Plus } from "@compozy/ui/icons";
import type { SessionBoardCardProps } from "@/systems/session/components/session-board/session-board-card";
import { SessionBoardCardSlot } from "@/systems/session/components/session-board/session-board-card-slot";
import { SessionsBoardColumnsRow } from "@/systems/session/components/session-board/sessions-board-columns-row";
import { SessionsBoardLoadMore } from "@/systems/session/components/session-board/sessions-board-column";
import { SessionsBoardShelfBar } from "@/systems/session/components/session-board/sessions-board-shelf-bar";
import { SessionsBoardSkeleton } from "@/systems/session/components/session-board/sessions-board-skeleton";
import {
  SESSIONS_BOARD_COLUMN_BODY,
  SESSIONS_BOARD_COLUMN_COUNT,
  SESSIONS_BOARD_COLUMN_FRAME,
  SESSIONS_BOARD_COLUMN_HEADER,
  SESSIONS_BOARD_COLUMN_RAIL,
  SESSIONS_BOARD_COLUMN_TITLE,
  SESSIONS_BOARD_FRAME,
  SESSIONS_BOARD_SCROLLER,
} from "@/systems/session/components/session-board/sessions-board-frame";
import { sessionsBoardViewFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { computerName, machines } from "@/systems/session/mocks/session-labels.fixtures";
import {
  facetFor,
  facets,
  flatten,
  sections,
  sortThreads,
  toggle,
  trees,
  type Facet,
  type Machine,
  type Tree,
} from "./model";
import { useLabels } from "./workbench";
import { FilterMenu, FilterChips, ViewOptions } from "./controls";
import { BulkBar } from "./actions";
import { SessionSearch, NothingFound } from "./list";
import { BoardCard } from "./board-card";
import { proposed, requestMove } from "./move-helpers";

const baseline = sessionsBoardViewFixture();

function BoardStatusCard({ session }: SessionBoardCardProps) {
  const { s, visible } = useLabels();
  const node = visible.find(n => n.row.id === session.id);
  const row = s.rows.find(r => r.id === session.id);
  return row ? (
    <BoardCard node={node ?? { row, children: [], context: false, pin: false }} />
  ) : null;
}
function StatusRow({ nodes, lane }: { nodes: Tree[]; lane: boolean }) {
  const { s, open, patch } = useLabels();
  const [limit, setLimit] = useState<Record<string, number>>({});
  const members = (s.showChildren ? flatten(nodes) : nodes).filter(n => !n.row.roster);
  const foldedSet = new Set(s.folded);
  const columns = baseline.columns.map(column => {
    const sessions: (typeof members)[number]["row"]["session"][] = [];
    for (const n of members) {
      if (n.row.session.board_column === column.id) sessions.push(n.row.session);
    }
    const count = sessions.filter(r => !s.offline || r.computerId !== "omarchy").length;
    const size = limit[column.id] ?? 8;
    return {
      ...column,
      count,
      sessions: sessions.slice(0, size),
      hasMore: sessions.length > size,
      loadMore: () => setLimit({ ...limit, [column.id]: size + 8 }),
    };
  });
  return (
    <SessionsBoardColumnsRow
      columns={columns}
      currentSessionId={null}
      workspaceNameOf={session => session.workspace_id ?? "User"}
      onOpen={session => open(session.id)}
      collapsedColumns={Object.fromEntries(
        columns.map(c => [c.id, foldedSet.has("status-" + c.id)])
      )}
      onColumnCollapsedChange={id => patch({ folded: toggle(s.folded, "status-" + id) })}
      layout={lane ? "lane" : "fill"}
    />
  );
}

interface LaneProps {
  group: Facet;
  band?: Machine;
  dragging: string;
  drag: (id: string) => void;
}
function LabelColumnBody({
  columnKey,
  part,
  group,
  band,
  drag,
  failed,
  limit,
  onLoadMore,
  onRetry,
}: {
  columnKey: string;
  part: ReturnType<typeof sections>[number];
  group: Facet;
  band?: Machine;
  drag: (id: string) => void;
  failed: boolean;
  limit: number;
  onLoadMore: () => void;
  onRetry: () => void;
}) {
  if (failed) {
    return (
      <div className={SESSIONS_BOARD_COLUMN_BODY}>
        <div
          className="m-auto flex flex-col items-center gap-3 text-small-body text-subtle"
          role="alert"
        >
          Couldn’t load High sessions.
          <Button size="sm" variant="secondary" onClick={onRetry}>
            Retry
          </Button>
        </div>
      </div>
    );
  }
  return (
    <div className={SESSIONS_BOARD_COLUMN_BODY}>
      {part.nodes.slice(0, limit).map(node => (
        <BoardCard key={node.row.id} node={node} group={group} band={band} drag={drag} />
      ))}
      {!part.nodes.length && (
        <p className="m-auto p-5 text-center text-small-body text-subtle">No sessions</p>
      )}
      {part.nodes.length > limit && (
        <SessionsBoardLoadMore
          loaded={limit}
          count={part.nodes.length}
          loadingMore={false}
          onLoadMore={onLoadMore}
          testId={columnKey + "-more"}
        />
      )}
    </div>
  );
}

function LabelColumn({
  part,
  group,
  band,
  dragging,
  drag,
}: LaneProps & { part: ReturnType<typeof sections>[number] }) {
  const wb = useLabels();
  const { s, patch } = wb;
  const key = "column-" + (band ?? "all") + "-" + group.group.id + "-" + part.id;
  const folded = s.folded.includes(key);
  const [over, setOver] = useState(false);
  const [limit, setLimit] = useState(8);
  const moving = s.rows.find(r => r.id === dragging);
  const dest = { group, option: part.option, band };
  const plan = moving ? proposed(moving, dest, wb) : undefined;
  const count = part.nodes.filter(n => !(n.row.computer === "omarchy" && s.offline)).length;
  const failed = s.scenario === "column-error" && part.option?.label.name === "High";
  const changeFold = () => patch({ folded: toggle(s.folded, key) });
  const mark = part.option ? <Pill.Dot color={part.option.label.color} /> : null;
  const displayCount = failed ? "—" : count;
  const isDragOver = Boolean(moving && over);
  return (
    <section
      id={key}
      aria-label={part.title + ", " + (failed ? "unavailable" : count + " top-level sessions")}
      className={cn(
        SESSIONS_BOARD_COLUMN_FRAME,
        "min-h-52",
        folded ? "w-11" : "w-[min(19rem,calc(100vw-3rem))] grow basis-auto max-w-[26rem]",
        isDragOver && "shadow-inset-strong",
        isDragOver && plan?.move && "bg-selected"
      )}
      onDragOver={e => {
        if (!moving) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = plan?.move ? "move" : "none";
        setOver(true);
      }}
      onDragLeave={e => {
        if (!(e.relatedTarget instanceof Node) || !e.currentTarget.contains(e.relatedTarget))
          setOver(false);
      }}
      onDrop={e => {
        e.preventDefault();
        setOver(false);
        drag("");
        if (moving) requestMove(wb, moving, dest);
      }}
    >
      {folded ? (
        <button
          type="button"
          aria-expanded={false}
          className={SESSIONS_BOARD_COLUMN_RAIL}
          onClick={changeFold}
        >
          {mark}
          <span className="text-item-title [writing-mode:vertical-rl]">{part.title}</span>
          <span className={SESSIONS_BOARD_COLUMN_COUNT}>{displayCount}</span>
        </button>
      ) : (
        <>
          <div className={SESSIONS_BOARD_COLUMN_HEADER}>
            {mark}
            <button
              type="button"
              aria-expanded
              className={cn(
                SESSIONS_BOARD_COLUMN_TITLE,
                "min-w-0 truncate rounded-sm focus-visible:shadow-focus-ring"
              )}
              title={part.title}
              onClick={changeFold}
            >
              {part.title}
            </button>
            <span className={SESSIONS_BOARD_COLUMN_COUNT}>{displayCount}</span>
            <Button
              className="ml-auto"
              size="icon-xs"
              variant="quiet"
              aria-label={"Fold " + part.title}
              onClick={changeFold}
            >
              <ChevronLeft />
            </Button>
          </div>
          {isDragOver && (
            <p role="status" className="mx-2 mb-2 rounded-md bg-card px-2.5 py-2 text-small-body">
              {plan?.hint}
            </p>
          )}
          <LabelColumnBody
            columnKey={key}
            part={part}
            group={group}
            band={band}
            drag={drag}
            failed={failed}
            limit={limit}
            onLoadMore={() => setLimit(limit + 8)}
            onRetry={() => patch({ scenario: "recovered" })}
          />
        </>
      )}
    </section>
  );
}

function Band({
  band,
  nodes,
  dragging,
  drag,
}: {
  band?: Machine;
  nodes: Tree[];
  dragging: string;
  drag: (key: string) => void;
}) {
  const { s, patch, groups } = useLabels();
  const order = band ? facets(s.books, [band]) : groups;
  const resolve = (id: string) => {
    const f = facetFor(groups, id);
    return band && f ? facetFor(order, f.groups[band] ?? "absent") : f;
  };
  const column = resolve(s.columns);
  const lane = resolve(s.lanes);
  const sorted = sortThreads(nodes, resolve(s.sort)?.group.id ?? s.sort, order);
  const key = "band-" + band;
  const collapsed = s.folded.includes(key);
  const lanes = () => {
    if (lane) return sections(sorted, lane).filter(p => p.nodes.length);
    const name = (n: Tree) =>
      s.lanes === "project" ? n.row.session.workspace_id : n.row.session.profile_name;
    return [...new Set(sorted.map(name))].map(title => ({
      title,
      id: title,
      nodes: sorted.filter(n => name(n) === title),
    }));
  };
  return (
    <div className={cn("flex min-h-0 min-w-full flex-col gap-2", band ? "mb-5" : "h-full")}>
      {band && (
        <div className="sticky left-0 w-fit">
          <Button
            size="sm"
            variant="quiet"
            aria-expanded={!collapsed}
            onClick={() => patch({ folded: toggle(s.folded, key) })}
          >
            {collapsed ? <ChevronRight /> : <ChevronDown />}
            <Monitor />
            {computerName(band)}
            {s.offline && band === "omarchy" && " · Offline"}
          </Button>
        </div>
      )}
      {!collapsed &&
        (column ? (
          <div
            className={cn(
              "flex min-h-0 w-max min-w-full gap-3",
              band ? "h-[min(25rem,50dvh)]" : "flex-1"
            )}
          >
            {sections(sorted, column).map(part => (
              <LabelColumn
                key={part.id}
                group={column}
                part={part}
                band={band}
                dragging={dragging}
                drag={drag}
              />
            ))}
          </div>
        ) : s.columns !== "status" ? (
          <p className="px-2 text-small-body text-subtle">This computer has no matching group.</p>
        ) : s.lanes === "none" ? (
          <StatusRow nodes={sorted} lane={!!band} />
        ) : (
          (() => {
            const foldedSet = new Set(s.folded);
            return lanes().map(p => {
              const id = key + "-" + p.id;
              return (
                <div key={id} className="mb-3">
                  <Button
                    className="mb-2"
                    size="sm"
                    variant="quiet"
                    onClick={() => patch({ folded: toggle(s.folded, id) })}
                  >
                    {foldedSet.has(id) ? <ChevronRight /> : <ChevronDown />}
                    {p.title}
                  </Button>
                  {!foldedSet.has(id) && <StatusRow nodes={p.nodes} lane />}
                </div>
              );
            });
          })()
        ))}
    </div>
  );
}

export function Board() {
  const { s, open, patch, standard, groups, rows, canEdit } = useLabels();
  const [dragging, drag] = useState("");
  const bands = s.scope === "all" && !s.together;
  const empty = !standard.length && (!!s.query || s.filters.length > 0 || s.project);
  return (
    <SessionBoardCardSlot value={BoardStatusCard}>
      <div className={SESSIONS_BOARD_FRAME}>
        {s.selected.length ? (
          <BulkBar />
        ) : (
          <div className="flex flex-wrap items-center gap-1.5 px-4 py-2">
            <div className="mr-auto min-w-28 flex-1 sm:max-w-72">
              <SessionSearch />
            </div>
            <FilterMenu />
            <ViewOptions />
            {canEdit(s.scope === "omarchy" ? "omarchy" : "local") && (
              <Button
                size="sm"
                variant="secondary"
                aria-label="New session"
                onClick={() => patch({ request: { kind: "new", id: "" } })}
              >
                <Plus />
                <span className="hidden sm:inline">New session</span>
              </Button>
            )}
          </div>
        )}
        <FilterChips />
        <div className={cn(SESSIONS_BOARD_SCROLLER, "border-t border-line-soft")}>
          {s.loading ? (
            <SessionsBoardSkeleton />
          ) : empty ? (
            <NothingFound />
          ) : bands ? (
            machines.map(band => (
              <Band
                key={band}
                band={band}
                nodes={standard.filter(n => n.row.computer === band)}
                drag={drag}
                dragging={dragging}
              />
            ))
          ) : (
            <Band nodes={standard} drag={drag} dragging={dragging} />
          )}
        </div>
        {(["later", "archive"] as const).map(shelf => {
          const flattened = flatten(
            trees(rows, groups, s.filters, s.query, shelf, true, s.project).standard
          );
          const sessions: (typeof flattened)[number]["row"]["session"][] = [];
          for (const n of flattened) {
            if (!n.context) sessions.push(n.row.session);
          }
          const count = sessions.filter(r => !(s.offline && r.computerId === "omarchy")).length;
          return (
            <SessionsBoardShelfBar
              key={shelf}
              shelf={shelf}
              page={{ ...baseline[shelf], sessions, count, total: count, hasMore: false }}
              workspaceNameOf={r => r.workspace_id ?? "User"}
              onOpen={r => open(r.id)}
            />
          );
        })}
      </div>
    </SessionBoardCardSlot>
  );
}
