/**
 * Real CompozyOS session window shell for the "Release checks" block-catalog prototype.
 * Built directly from `DraftShell`, `SessionListRowView` (`showActions={false}`),
 * `TranscriptColumn`/`DraftComposer`, `PanelToggle`, and `RightRegion` so S4 renders
 * inside the real OS shell with zero swarm vocabulary or fixtures.
 */
import { ClipboardCheck, MessageSquare } from "@compozy/ui/icons";
import { useRef, useState, type ReactNode } from "react";

import { SearchInput, StateGlyph, type TopbarSlotValue } from "@compozy/ui";

import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SIDE_CHAT_PANEL_TOGGLE } from "@/systems/session/lib/session-side";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell, type DraftTab } from "../../always-on-agents-shared/draft-shell";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../../always-on-agents-shared/transcript";
import { useContainerNarrow } from "../hooks/use-container-narrow";
import { PanelToggle } from "../panel-toggle";
import { RightRegion } from "../right-region";
import { alignIsoToWallClock } from "../swarm-time";
import {
  RELEASE_MAIN_SESSION,
  RELEASE_NOW_MS,
  RELEASE_SIBLING_SESSIONS,
  RELEASE_SNAPSHOT,
  releaseTranscriptTurns,
} from "./fixtures-release";

const LIFECYCLE_ACTIONS = sessionLifecycleActionsFixture();
const RELEASE_RAIL_WIDTH = 264;
const RELEASE_WORKSPACE_LABEL = "mobile\u2011app";

function ReleaseRailRow({
  session,
  current,
  trailing,
  onSelect,
  wallNowMs,
}: {
  session: SessionPayload;
  current: boolean;
  trailing?: ReactNode;
  onSelect: () => void;
  wallNowMs: number;
}) {
  // Production `SessionListRowView` formats timestamps against `Date.now()` with no `now` prop;
  // project pinned deltas from `RELEASE_NOW_MS` onto the screen's single wall-clock capture.
  const pinnedSession: SessionPayload = {
    ...session,
    created_at: alignIsoToWallClock(session.created_at, wallNowMs, RELEASE_NOW_MS),
    updated_at: alignIsoToWallClock(session.updated_at, wallNowMs, RELEASE_NOW_MS),
  };
  return (
    <SessionListRowView
      current={current}
      onSelect={onSelect}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      runtime={boardRuntimeFixture(pinnedSession)}
      session={pinnedSession}
      sessionActions={LIFECYCLE_ACTIONS}
      showActions={false}
      testIdPrefix="release-rail"
      trailing={trailing}
    />
  );
}

function ReleaseSessionRail({
  attentionCount,
  currentSessionId,
  onSelectSession,
  wallNowMs,
}: {
  attentionCount: number;
  currentSessionId: string;
  onSelectSession: (id: string) => void;
  wallNowMs: number;
}) {
  const [query, setQuery] = useState("");
  const allSessions = [RELEASE_MAIN_SESSION, ...RELEASE_SIBLING_SESSIONS];
  const normalized = query.trim().toLowerCase();
  const visible = normalized
    ? allSessions.filter(s => (s.name ?? "").toLowerCase().includes(normalized))
    : allSessions;

  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width: RELEASE_RAIL_WIDTH }}
    >
      <SessionListToolbar
        foldAll={null}
        groupBy="project"
        groupByOptions={["none", "project"]}
        onFoldAllChange={() => undefined}
        onGroupByChange={() => undefined}
        onNewFolder={() => undefined}
        onNewSession={() => undefined}
        onShelfChange={() => undefined}
        onShowAutomationChange={() => undefined}
        onShowEmptyProjectsChange={() => undefined}
        onSortChange={() => undefined}
        shelf="active"
        showAutomation={false}
        showEmptyProjects={false}
        sort="created"
        testIdPrefix="release-rail"
      />
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Filter sessions"
          containerClassName="min-w-0"
          onChange={setQuery}
          placeholder="Filter sessions…"
          value={query}
        />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2.5 pt-0.5">
        <section>
          <div className="flex min-h-7 min-w-0 items-center gap-1 rounded-sm">
            <SessionListGroupToggle
              collapsed={false}
              count={allSessions.length}
              identity={
                <WorkspaceBadge
                  identity={{ kind: "project", name: RELEASE_WORKSPACE_LABEL }}
                  variant="chrome"
                />
              }
            />
          </div>
          <div className="flex flex-col gap-0.5 pl-2.5">
            {visible.map(session => (
              <ReleaseRailRow
                current={currentSessionId === session.id}
                key={session.id}
                onSelect={() => onSelectSession(session.id)}
                session={session}
                trailing={
                  session.id === RELEASE_MAIN_SESSION.id && attentionCount > 0 ? (
                    <span className="shrink-0 text-micro text-muted-foreground tabular-nums">
                      {attentionCount} {attentionCount === 1 ? "needs you" : "need you"}
                    </span>
                  ) : undefined
                }
                wallNowMs={wallNowMs}
              />
            ))}
          </div>
        </section>
      </div>
      <footer
        aria-label="Session totals"
        className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-4 py-2 text-micro text-subtle tabular-nums"
      >
        <span className="flex items-center gap-1.5">
          <StateGlyph size="sm" state="running" still />
          <span>
            <span className="font-medium text-muted-foreground">1</span> working
          </span>
        </span>
        <span className="flex items-center gap-1.5">
          <StateGlyph size="sm" state="idle" still />
          <span>
            <span className="font-medium text-muted-foreground">2</span> idle
          </span>
        </span>
      </footer>
    </aside>
  );
}

export interface ReleaseWindowProps {
  panelTitle?: string;
  attentionCount?: number;
  panel: ReactNode;
}

export function ReleaseWindow({
  panelTitle = "Release checks",
  attentionCount = RELEASE_SNAPSHOT.needsOperator,
  panel,
}: ReleaseWindowProps) {
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const narrowWindow = useContainerNarrow(windowBodyRef, 900);
  const [panelOpen, setPanelOpen] = useState(true);
  const [railOpen, setRailOpen] = useState(true);
  const [selectedSessionId, setSelectedSessionId] = useState(RELEASE_MAIN_SESSION.id);
  const [wallNowMs] = useState(() => Date.now());
  const showRail = railOpen && !narrowWindow;
  const transcriptTurns = releaseTranscriptTurns(attentionCount);

  const tabs: readonly DraftTab[] = [
    {
      id: "release-v24",
      title: "v2.4 mobile release",
      glyph: <ClipboardCheck aria-hidden="true" className="size-3.5 text-muted-foreground" />,
      pending: attentionCount,
    },
    { id: "push-entitlements", title: "iOS 18 push notification entitlements" },
  ];

  const topbar: TopbarSlotValue = {
    actions: (
      <>
        <SessionPanelToggle onToggle={() => undefined} open={false} panel="review" />
        <SessionPanelToggle
          {...SIDE_CHAT_PANEL_TOGGLE}
          attention={false}
          count={0}
          onToggle={() => undefined}
          open={false}
          shortcut="⌘⌥S"
        />
        <PanelToggle
          attention={attentionCount > 0}
          count={attentionCount}
          icon={ClipboardCheck}
          name={panelTitle}
          onToggle={() => setPanelOpen(prev => !prev)}
          open={panelOpen}
          shortcut="⌘⌥P"
          testId="release-checks-panel-toggle"
        />
        <SessionPanelToggle
          onToggle={() => setRailOpen(prev => !prev)}
          open={showRail}
          panel="sidebar"
        />
        <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />
      </>
    ),
  };

  return (
    <DraftShell
      activeTabId="release-v24"
      app="sessions"
      glyph={<MessageSquare />}
      leading={
        <WorkspaceBadge
          identity={{ kind: "project", name: RELEASE_WORKSPACE_LABEL }}
          variant="chrome"
        />
      }
      notifications={attentionCount}
      scope={RELEASE_WORKSPACE_LABEL}
      sessionBadge={attentionCount}
      tabs={tabs}
      title="v2.4 mobile release"
      topbar={topbar}
    >
      <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={windowBodyRef}>
        {showRail ? (
          <ReleaseSessionRail
            attentionCount={attentionCount}
            currentSessionId={selectedSessionId}
            onSelectSession={setSelectedSessionId}
            wallNowMs={wallNowMs}
          />
        ) : null}
        <div
          className={
            showRail
              ? "flex min-h-0 min-w-0 flex-1 overflow-hidden border-l border-line"
              : "flex min-h-0 min-w-0 flex-1 overflow-hidden"
          }
        >
          <RightRegion
            maxSize="75%"
            minSizePx={420}
            narrowWindow={narrowWindow}
            onPanelOpenChange={setPanelOpen}
            panel={panel}
            panelOpen={panelOpen}
            panelSize="default"
            panelTitle={panelTitle}
          >
            <TranscriptColumn>
              {transcriptTurns.map(turn =>
                turn.role === "user" ? (
                  <UserTurn key={turn.id}>{turn.text}</UserTurn>
                ) : (
                  <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
                )
              )}
              <WorkingLine who="Claude" />
            </TranscriptColumn>
            <DraftComposer placeholder="Ask about v2.4 mobile release…" />
          </RightRegion>
        </div>
      </div>
    </DraftShell>
  );
}
