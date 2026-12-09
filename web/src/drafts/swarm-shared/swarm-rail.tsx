/**
 * Swarm sessions rail built on `SessionListRowView` (`showActions={false}`, no `rowActions`
 * or `wrapRow` so it never touches the network guard). Lead row carries the panel mark and
 * trailing "{n} members · {m} need you" summary (counting live members in needs-you state,
 * agreeing with the header legend and rail footer).
 */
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
  buildLeadSessionPayload,
  memberToSessionPayload,
  SIBLING_RAIL_SESSIONS,
} from "./fixtures/sessions";
import { selectCounts, selectLeadRowSummary, selectLiveMembers } from "./fixtures/selectors";
import { SWARM_NOW_MS } from "./fixtures/time";
import type { SwarmMember, SwarmSnapshot } from "./model";
import { InertSessionListToolbar, RailTotals } from "./rail-chrome";
import { SwarmLeadRow } from "./swarm-rail-lead-row";
import { alignIsoToWallClock } from "./swarm-time-format";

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

type SwarmCounts = ReturnType<typeof selectCounts>;
type LeadBadge = Parameters<typeof buildLeadSessionPayload>[2];

function filterMembers(members: readonly SwarmMember[], normalizedQuery: string) {
  if (!normalizedQuery) return members;
  return members.filter(
    member =>
      member.name.toLowerCase().includes(normalizedQuery) ||
      member.assignmentTitle.toLowerCase().includes(normalizedQuery)
  );
}

/** A stalled swarm or one paused at its limit needs the operator on the lead row. */
function swarmNeedsAttention(swarm: SwarmSnapshot): boolean {
  return (
    swarm.state === "stalled" || (swarm.state === "paused" && swarm.pauseCause === "limit_reached")
  );
}

function leadBadgeFor(swarm: SwarmSnapshot, counts: SwarmCounts): LeadBadge {
  if (swarm.state === "finished") return "done";
  if (swarmNeedsAttention(swarm)) return "needs-attention";
  if (counts.membersNeedYou > 0) return "waiting-for-input";
  return swarm.state === "paused" ? "idle" : "running";
}

/** Footer totals: members plus the lead row and the idle sibling sessions. */
function railTotals(swarm: SwarmSnapshot, counts: SwarmCounts) {
  const attention = swarmNeedsAttention(swarm);
  const leadOpen = swarm.state === "open" ? 1 : 0;
  const leadIdle = swarm.state === "paused" && !attention ? 1 : 0;
  const idleSiblings = SIBLING_RAIL_SESSIONS.filter(session => session.badge === "idle").length;
  return {
    needsYou: counts.membersNeedYou + (attention ? 1 : 0),
    working: counts.working + counts.starting + leadOpen,
    idle: counts.standingBy + leadIdle + idleSiblings,
  };
}

/** Finished swarms pin lead-row times to their finish time. */
function leadReferenceMsFor(swarm: SwarmSnapshot): number {
  const ms = swarm.finishedAt ? Date.parse(swarm.finishedAt) : SWARM_NOW_MS;
  return Number.isFinite(ms) ? ms : SWARM_NOW_MS;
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
  const filtering = normalizedQuery.length > 0;
  const visibleMembers = filterMembers(liveMembers, normalizedQuery);
  const topLevelMembers = visibleMembers.filter(
    member => !member.helperOf || !visibleMembers.some(other => other.name === member.helperOf)
  );
  const leadRow = buildLeadSessionPayload(
    swarm.title,
    swarm.id,
    leadBadgeFor(swarm, counts),
    swarm.startedAt
  );
  const branchId = `swarm-rail-branch-${swarm.id}`;
  const hasVisibleMembers = visibleMembers.length > 0;
  const isExpanded = filtering ? hasVisibleMembers : open;
  const totals = railTotals(swarm, counts);

  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width }}
    >
      <InertSessionListToolbar testIdPrefix="swarm-rail" />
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
                descendantsRunning={swarm.state === "open" && counts.working + counts.starting > 0}
                expanded={isExpanded}
                liveCount={liveMembers.length}
                onSelect={() => select(leadRow.session.id)}
                onToggleExpand={() => setOpen(prev => !prev)}
                referenceMs={leadReferenceMsFor(swarm)}
                session={leadRow.session}
                summaryText={
                  liveMembers.length === 0 ? "No live members" : selectLeadRowSummary(counts)
                }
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
                  segment={isExpanded && hasVisibleMembers ? "children" : null}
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
                    wallNowMs={wallNowMs}
                  />
                ))}
          </div>
        </section>
      </div>
      <RailTotals
        idle={totals.idle}
        itemTestIds
        needsYou={totals.needsYou}
        testId="swarm-rail-totals"
        working={totals.working}
      />
    </aside>
  );
}
