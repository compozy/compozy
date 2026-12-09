/**
 * Swarm sessions rail built on `SessionListRowView` (`showActions={false}`, no `rowActions`
 * or `wrapRow` so it never touches the network guard). Lead row carries the panel mark and
 * trailing "{n} members · {m} need you" summary (counting live members in needs-you state,
 * agreeing with the header legend and rail footer).
 */
import { useState } from "react";

import { SearchInput, StateGlyph, TreeBranch, TreeBranchNode } from "@compozy/ui";

import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  buildLeadSessionPayload,
  memberToSessionPayload,
  SIBLING_RAIL_SESSIONS,
} from "./fixtures/sessions";
import { selectCounts, selectLeadRowSummary, selectLiveMembers } from "./fixtures/selectors";
import { SWARM_NOW_MS } from "./fixtures/time";
import type { SwarmMember, SwarmSnapshot } from "./model";
import { SwarmLeadRow } from "./swarm-rail-lead-row";
import { alignIsoToWallClock } from "./swarm-time";

const LIFECYCLE_ACTIONS = sessionLifecycleActionsFixture();

export type SwarmRailPreset = "folded" | "unfolded" | "search" | "empty-members";

export interface SwarmRailProps {
  swarm: SwarmSnapshot;
  preset?: SwarmRailPreset;
  searchQuery?: string;
  currentSessionId?: string;
  onSelectSession?: (sessionId: string) => void;
  width?: number;
}

function PlainSessionRow({
  session,
  current,
  trailing,
  onSelect,
  descendantsRunning,
  wallNowMs,
  referenceMs = SWARM_NOW_MS,
}: {
  session: SessionPayload;
  current: boolean;
  trailing?: React.ReactNode;
  onSelect: () => void;
  descendantsRunning?: boolean;
  wallNowMs: number;
  referenceMs?: number;
}) {
  // Production `SessionListRowView` formats `session.updated_at` against `Date.now()`
  // with no `now` prop; preserve each fixture's pinned delta against `referenceMs`.
  const pinnedSession: SessionPayload = {
    ...session,
    updated_at: alignIsoToWallClock(session.updated_at, wallNowMs, referenceMs),
  };
  return (
    <SessionListRowView
      current={current}
      descendantsRunning={descendantsRunning}
      onSelect={onSelect}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      runtime={boardRuntimeFixture(pinnedSession)}
      session={pinnedSession}
      sessionActions={LIFECYCLE_ACTIONS}
      showActions={false}
      testIdPrefix="swarm-rail"
      trailing={trailing}
    />
  );
}

function MemberBranchNode({
  member,
  helpers,
  swarmId,
  leadTitle,
  currentSessionId,
  onSelect,
  wallNowMs,
}: {
  member: SwarmMember;
  helpers: readonly SwarmMember[];
  swarmId: string;
  leadTitle: string;
  currentSessionId: string;
  onSelect: (sessionId: string) => void;
  wallNowMs: number;
}) {
  const row = memberToSessionPayload(member, swarmId, leadTitle);
  return (
    <TreeBranchNode>
      <PlainSessionRow
        current={currentSessionId === row.session.id}
        onSelect={() => onSelect(row.session.id)}
        session={row.session}
        wallNowMs={wallNowMs}
      />
      {helpers.length > 0 ? (
        <TreeBranch>
          {helpers.map(helper => {
            const helperRow = memberToSessionPayload(helper, swarmId, member.name);
            return (
              <TreeBranchNode key={helper.id}>
                <PlainSessionRow
                  current={currentSessionId === helperRow.session.id}
                  onSelect={() => onSelect(helperRow.session.id)}
                  session={helperRow.session}
                  wallNowMs={wallNowMs}
                />
              </TreeBranchNode>
            );
          })}
        </TreeBranch>
      ) : null}
    </TreeBranchNode>
  );
}

/** Plural-correct rail footer using normal tabular sans (production SessionListTotals hardcodes singular + mono). */
function SwarmRailTotals({
  needsYou,
  working,
  idle,
}: {
  needsYou: number;
  working: number;
  idle: number;
}) {
  const items = [
    {
      key: "needsYou",
      count: needsYou,
      label: needsYou === 1 ? "needs you" : "need you",
      glyph: "attention" as const,
    },
    { key: "working", count: working, label: "working", glyph: "running" as const },
    { key: "idle", count: idle, label: "idle", glyph: "idle" as const },
  ].filter(item => item.count > 0);

  if (items.length === 0) return null;
  return (
    <footer
      aria-label="Session totals"
      className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-4 py-2 text-micro text-subtle tabular-nums"
      data-testid="swarm-rail-totals"
    >
      {items.map(item => (
        <span
          className="flex items-center gap-1.5"
          data-testid={`swarm-rail-totals-${item.key}`}
          key={item.key}
        >
          <StateGlyph size="sm" state={item.glyph} still />
          <span>
            <span className="font-medium text-muted-foreground">{item.count}</span> {item.label}
          </span>
        </span>
      ))}
    </footer>
  );
}

export function SwarmRail({
  swarm,
  preset = "folded",
  searchQuery = "",
  currentSessionId = "sess-sw-lead",
  onSelectSession,
  width = SESSION_SIDEBAR_DEFAULT_WIDTH,
}: SwarmRailProps) {
  const [open, setOpen] = useState(preset === "unfolded" || preset === "search");
  const [query, setQuery] = useState(preset === "search" ? searchQuery || "backfill" : searchQuery);
  const [wallNowMs] = useState(() => Date.now());
  const select = (id: string) => onSelectSession?.(id);

  const counts = selectCounts(swarm);
  const liveMembers = preset === "empty-members" ? [] : selectLiveMembers(swarm.members);
  const normalizedQuery = query.trim().toLowerCase();
  const visibleMembers = normalizedQuery
    ? liveMembers.filter(
        member =>
          member.name.toLowerCase().includes(normalizedQuery) ||
          member.assignmentTitle.toLowerCase().includes(normalizedQuery)
      )
    : liveMembers;

  const topLevelMembers = visibleMembers.filter(
    member => !member.helperOf || !visibleMembers.some(other => other.name === member.helperOf)
  );
  const swarmNeedsAttention =
    swarm.state === "stalled" ||
    (swarm.state === "paused" && swarm.pauseCause === "limit_reached");
  const leadBadge =
    swarm.state === "finished"
      ? "done"
      : swarmNeedsAttention
        ? "needs-attention"
        : counts.membersNeedYou > 0
          ? "waiting-for-input"
          : swarm.state === "paused"
            ? "idle"
            : "running";
  const leadReferenceMs = swarm.finishedAt ? Date.parse(swarm.finishedAt) : SWARM_NOW_MS;
  const leadRow = buildLeadSessionPayload(swarm.title, swarm.id, leadBadge, swarm.startedAt);
  const summaryText = liveMembers.length === 0 ? "No live members" : selectLeadRowSummary(counts);
  const branchId = `swarm-rail-branch-${swarm.id}`;
  const isExpanded = normalizedQuery.length > 0 ? visibleMembers.length > 0 : open;
  const activeWorking = counts.working + counts.starting + (swarm.state === "open" ? 1 : 0);
  const leadDescendantsRunning = swarm.state === "open" && counts.working + counts.starting > 0;
  const idleSiblings = SIBLING_RAIL_SESSIONS.filter(session => session.badge === "idle").length;
  const needsYouTotal = counts.membersNeedYou + (swarmNeedsAttention ? 1 : 0);
  const leadIsIdle = swarm.state === "paused" && !swarmNeedsAttention;
  const idleTotal = counts.standingBy + (leadIsIdle ? 1 : 0) + idleSiblings;

  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width }}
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
        testIdPrefix="swarm-rail"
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
              <SwarmLeadRow
                branchId={branchId}
                current={currentSessionId === leadRow.session.id}
                descendantsRunning={leadDescendantsRunning}
                expanded={isExpanded}
                liveCount={liveMembers.length}
                onSelect={() => select(leadRow.session.id)}
                onToggleExpand={() => setOpen(prev => !prev)}
                referenceMs={Number.isFinite(leadReferenceMs) ? leadReferenceMs : SWARM_NOW_MS}
                session={leadRow.session}
                summaryText={summaryText}
                wallNowMs={wallNowMs}
              />
              <div id={branchId}>
                <SessionListBranch
                  render={() => (
                    <TreeBranch>
                      {topLevelMembers.map(member => (
                        <MemberBranchNode
                          currentSessionId={currentSessionId}
                          helpers={visibleMembers.filter(item => item.helperOf === member.name)}
                          key={member.id}
                          leadTitle={swarm.title}
                          member={member}
                          onSelect={select}
                          swarmId={swarm.id}
                          wallNowMs={wallNowMs}
                        />
                      ))}
                    </TreeBranch>
                  )}
                  segment={isExpanded && visibleMembers.length > 0 ? "children" : null}
                />
              </div>
            </div>

            {normalizedQuery.length === 0
              ? SIBLING_RAIL_SESSIONS.map(session => (
                  <PlainSessionRow
                    current={currentSessionId === session.id}
                    key={session.id}
                    onSelect={() => select(session.id)}
                    session={session}
                    wallNowMs={wallNowMs}
                  />
                ))
              : null}
          </div>
        </section>
      </div>
      <SwarmRailTotals
        idle={idleTotal}
        needsYou={needsYouTotal}
        working={activeWorking}
      />
    </aside>
  );
}
