/**
 * S5 Kanban view state using the real `SessionsBoardView` and `SessionBoardCardView`
 * pure views inside `DraftShell` (`_uiux.md` §S5, US-018 AC-5).
 * Annotated children stay hidden on the board; the lead card shows its child rollup mark.
 */
import { LayoutList, Plus, SquareKanban } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { Button, PillGroup, cn, toast, type TopbarSlotValue } from "@compozy/ui";

import type { SessionBoardCardProps } from "@/systems/session/components/session-board/session-board-card";
import { SessionBoardCardSlot } from "@/systems/session/components/session-board/session-board-card-slot";
import { SessionBoardCardView } from "@/systems/session/components/session-board/session-board-card-view";
import { SessionsBoardView } from "@/systems/session/components/session-board/sessions-board-view";
import type { SessionsBoardView as SessionsBoardModel } from "@/systems/session/hooks/use-sessions-board";
import type { SessionBoardColumnId } from "@/systems/session/lib/session-board-contract";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { goToState } from "../swarm-shared/go-to-state";
import { useWindowWidth } from "../swarm-shared/host/hooks/use-window-width";
import { buildHostKanbanSessions } from "../swarm-shared/host/host-example-adapters";
import { COMPACT_MENUBAR_CLASS } from "../swarm-shared/host/host-window-constants";
import type { SwarmSnapshot } from "../swarm-shared/model";

const COLUMN_ORDER: readonly { id: SessionBoardColumnId; label: string }[] = [
  { id: "needs_you", label: "Needs you" },
  { id: "working", label: "Working" },
  { id: "waiting", label: "Waiting" },
  { id: "in_review", label: "In review" },
  { id: "done", label: "Done" },
];

const noop = () => undefined;

function PureBoardCard({ actions: _actions, ...props }: SessionBoardCardProps) {
  return <SessionBoardCardView {...props} runtime={boardRuntimeFixture(props.session)} />;
}

function buildBoardModel(swarm: SwarmSnapshot, wallNowMs: number): SessionsBoardModel {
  const byColumn = buildHostKanbanSessions(swarm, wallNowMs);
  return {
    columns: COLUMN_ORDER.map(({ id, label }) => {
      const sessions = byColumn[id];
      return {
        id,
        label,
        count: sessions.length,
        sessions,
        loading: false,
        failure: null,
        retrying: false,
        fetching: false,
        hasMore: false,
        loadingMore: false,
        loadMore: noop,
        retry: noop,
        total: sessions.length,
      };
    }),
    lanes: null,
    focusedWorkspaceId: "ws-compozy",
    lanesLoading: false,
    groupBy: "none",
    groupByOptions: ["none"],
    archive: {
      sessions: [],
      count: 0,
      loading: false,
      failure: null,
      retrying: false,
      fetching: false,
      hasMore: false,
      loadingMore: false,
      loadMore: noop,
      retry: noop,
      total: 0,
    },
    later: {
      sessions: [],
      count: 0,
      loading: false,
      failure: null,
      retrying: false,
      fetching: false,
      hasMore: false,
      loadingMore: false,
      loadMore: noop,
      retry: noop,
      total: 0,
    },
    workspaceNameOf: () => null,
    selectionKey: "host-kanban",
  };
}

export function SessionKanbanScreen({ swarm }: { swarm: SwarmSnapshot }) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [wallNowMs] = useState(() => Date.now());
  const shellRef = useRef<HTMLDivElement>(null);
  const shellWidth = useWindowWidth(shellRef);
  const compactMenubar = shellWidth !== null && shellWidth < 640;
  const counts = selectCounts(swarm);
  const board = buildBoardModel(swarm, wallNowMs);

  const topbar: TopbarSlotValue = {
    actions: (
      <>
        <PillGroup
          aria-label="Sessions view"
          items={[
            {
              value: "list",
              label: (
                <span className="inline-flex items-center gap-1.5">
                  <LayoutList aria-hidden="true" className="size-3.5" />
                  List
                </span>
              ),
            },
            {
              value: "board",
              label: (
                <span className="inline-flex items-center gap-1.5">
                  <SquareKanban aria-hidden="true" className="size-3.5" />
                  Board
                </span>
              ),
            },
          ]}
          onChange={value => {
            if (value === "list") goToState("folded");
          }}
          size="sm"
          value="board"
        />
        <Button
          onClick={() => toast.message("New session")}
          size="sm"
          type="button"
          variant="primary"
        >
          <Plus aria-hidden="true" className="size-3.5" />
          New session
        </Button>
      </>
    ),
  };

  return (
    <div className="h-dvh w-full overflow-hidden" ref={shellRef}>
      <DraftShell
        app="sessions"
        className={cn("h-full", compactMenubar && COMPACT_MENUBAR_CLASS)}
        glyph={<SquareKanban />}
        leading={
          <WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />
        }
        notifications={counts.needsOperator}
        scope="compozy"
        sessionBadge={counts.needsOperator}
        title="Sessions"
        topbar={topbar}
      >
        <SessionBoardCardSlot value={PureBoardCard}>
          <SessionsBoardView
            board={board}
            collapsedColumns={collapsed}
            currentSessionId="sess-sw-lead"
            onColumnCollapsedChange={(id, next) => setCollapsed(prev => ({ ...prev, [id]: next }))}
            onOpen={session => toast.message(`Open session: ${session.name || session.id}`)}
          />
        </SessionBoardCardSlot>
      </DraftShell>
    </div>
  );
}
