import { useState } from "react";

import { SearchInput, TreeBranch, TreeBranchNode } from "@compozy/ui";

import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  buildConductorSessionPayload,
  childToSessionPayload,
  SIBLING_RAIL_SESSIONS,
  SPEC_CONDUCTOR_SESSION_ID,
} from "./fixtures/sessions";
import { selectSpecCounts } from "./fixtures/snapshots";
import type { SpecChildSession, SpecCycleSnapshot } from "./model";
import { InertSpecSessionToolbar, SpecRailTotals } from "./rail-chrome";
import { SpecConductorRow } from "./spec-rail-lead-row";

const LIFECYCLE_ACTIONS = sessionLifecycleActionsFixture();

export interface SpecRailProps {
  snapshot: SpecCycleSnapshot;
  defaultExpanded?: boolean;
  currentSessionId?: string;
  onSelectSession?: (sessionId: string) => void;
  width?: number;
}

function PlainSessionRow({
  session,
  current,
  onSelect,
}: {
  session: SessionPayload;
  current: boolean;
  onSelect: () => void;
}) {
  return (
    <SessionListRowView
      current={current}
      onSelect={onSelect}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      runtime={boardRuntimeFixture(session)}
      session={session}
      sessionActions={LIFECYCLE_ACTIONS}
      showActions={false}
      testIdPrefix="spec-rail"
    />
  );
}

function filterChildren(children: readonly SpecChildSession[], query: string) {
  if (!query) return children;
  return children.filter(
    child =>
      child.name.toLowerCase().includes(query) ||
      (child.sliceId?.toLowerCase().includes(query) ?? false) ||
      child.statusLine.toLowerCase().includes(query)
  );
}

function formatConductorSummary(snapshot: SpecCycleSnapshot, liveCount: number): string {
  const counts = selectSpecCounts(snapshot);
  if (snapshot.totalChildSessions && snapshot.totalChildSessions > liveCount) {
    const needPart =
      counts.sessionsNeedYou > 0
        ? ` · ${counts.sessionsNeedYou} ${counts.sessionsNeedYou === 1 ? "needs" : "need"} you`
        : "";
    return `${liveCount} live of ${snapshot.totalChildSessions}${needPart}`;
  }
  if (liveCount === 0) {
    return snapshot.state === "delivered" ? "All sessions finished" : "No live sessions";
  }
  const base = `${liveCount} ${liveCount === 1 ? "session" : "sessions"}`;
  if (counts.sessionsNeedYou > 0) {
    const verb = counts.sessionsNeedYou === 1 ? "needs you" : "need you";
    return `${base} · ${counts.sessionsNeedYou} ${verb}`;
  }
  return base;
}

/** CompozyOS sessions sidebar showing the conductor, its child sessions, and sibling sessions. */
export function SpecRail({
  snapshot,
  defaultExpanded = false,
  currentSessionId = SPEC_CONDUCTOR_SESSION_ID,
  onSelectSession,
  width = SESSION_SIDEBAR_DEFAULT_WIDTH,
}: SpecRailProps) {
  const [expanded, setExpanded] = useState(defaultExpanded);
  const [query, setQuery] = useState("");
  const select = (id: string) => onSelectSession?.(id);

  const counts = selectSpecCounts(snapshot);
  const liveChildren = snapshot.children.filter(
    child =>
      child.state === "running" ||
      child.state === "waiting" ||
      child.state === "needs_you" ||
      child.state === "failed"
  );
  const normalizedQuery = query.trim().toLowerCase();
  const filtering = normalizedQuery.length > 0;
  const visibleChildren = filterChildren(liveChildren, normalizedQuery);
  const conductorSession = buildConductorSessionPayload(snapshot);
  const branchId = `spec-rail-branch-${snapshot.id}`;
  const showChildren = filtering
    ? visibleChildren.length > 0
    : expanded && visibleChildren.length > 0;

  const conductorRunning =
    counts.openAttention === 0 &&
    (snapshot.state === "running" ||
      snapshot.state === "authoring" ||
      snapshot.state === "review" ||
      snapshot.state === "delivering");
  const needsYouTotal =
    counts.sessionsNeedYou + (counts.openAttention > 0 && counts.sessionsNeedYou === 0 ? 1 : 0);
  const workingTotal =
    liveChildren.filter(c => c.state === "running").length + (conductorRunning ? 1 : 0);
  const idleTotal =
    liveChildren.filter(c => c.state === "waiting").length + SIBLING_RAIL_SESSIONS.length;

  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width }}
    >
      <InertSpecSessionToolbar testIdPrefix="spec-rail" />
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Filter sessions"
          containerClassName="min-w-0"
          onChange={setQuery}
          placeholder="Filter sessions…"
          value={query}
        />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2 pt-0.5">
        <section>
          <div className="flex min-h-7 min-w-0 items-center gap-1 rounded-sm">
            <SessionListGroupToggle
              collapsed={false}
              count={1 + SIBLING_RAIL_SESSIONS.length}
              identity={
                <WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />
              }
            />
          </div>
          <div className="flex flex-col gap-0.5 pl-1.5">
            <div>
              <SpecConductorRow
                branchId={branchId}
                childCount={liveChildren.length}
                current={currentSessionId === conductorSession.id}
                descendantsRunning={counts.liveSessions > 0 && snapshot.state !== "delivered"}
                expanded={showChildren}
                onSelect={() => select(conductorSession.id)}
                onToggleExpand={() => setExpanded(prev => !prev)}
                session={conductorSession}
                summaryText={formatConductorSummary(snapshot, liveChildren.length)}
              />
              <div id={branchId}>
                <SessionListBranch
                  render={() => (
                    <TreeBranch>
                      {visibleChildren.map(child => {
                        const rowSession = childToSessionPayload(child, snapshot);
                        return (
                          <TreeBranchNode key={child.id}>
                            <PlainSessionRow
                              current={currentSessionId === rowSession.id}
                              onSelect={() => select(rowSession.id)}
                              session={rowSession}
                            />
                          </TreeBranchNode>
                        );
                      })}
                    </TreeBranch>
                  )}
                  segment={showChildren ? "children" : null}
                />
              </div>
            </div>

            {filtering
              ? null
              : SIBLING_RAIL_SESSIONS.map(session => (
                  <PlainSessionRow
                    current={currentSessionId === session.id}
                    key={session.id}
                    onSelect={() => select(session.id)}
                    session={session}
                  />
                ))}
          </div>
        </section>
      </div>
      <SpecRailTotals
        idle={idleTotal}
        needsYou={needsYouTotal}
        testId="spec-rail-totals"
        working={workingTotal}
      />
    </aside>
  );
}
