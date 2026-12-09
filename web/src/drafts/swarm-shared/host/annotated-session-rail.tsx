/**
 * Generic sessions rail supporting annotated child sessions (`_uiux.md` §S5, US-018).
 * Uses one consistent width (`264 px`, matching `swarm-05-overview` at `325 px` with dock).
 * Annotated parent rows show one leading status dot before the title and line 2 with avatar,
 * runtime mark, and extension summary only (no competing state text or duplicate status dot).
 */
import type { LucideIcon } from "@compozy/ui/icons";
import { useState } from "react";

import { SearchInput, StateGlyph, TreeBranch } from "@compozy/ui";

import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import type { SessionPayload } from "@/systems/session/types";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  AnnotatedParentRow,
  NestedChildNode,
  PureSessionRow,
} from "./annotated-session-rail-parts";
import {
  filterAnnotatedTree,
  formatAnnotatedSummary,
  type AnnotatedChildItem,
  type AnnotatedParentSummary,
} from "./host-model";

const HOST_RAIL_DEFAULT_WIDTH = 264;

function RailFooterTotals({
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
      data-testid="host-rail-totals"
    >
      {items.map(item => (
        <span className="flex items-center gap-1.5" key={item.key}>
          <StateGlyph size="sm" state={item.glyph} still />
          <span>
            <span className="font-medium text-muted-foreground">{item.count}</span> {item.label}
          </span>
        </span>
      ))}
    </footer>
  );
}

export interface AnnotatedSessionRailProps {
  projectName?: string;
  parentSession: SessionPayload;
  panelIcon: LucideIcon;
  childrenItems: readonly AnnotatedChildItem[];
  summary: AnnotatedParentSummary;
  siblings: readonly SessionPayload[];
  /** Renders the parent row as a plain session with no panel mark, summary, or children. */
  plainParent?: boolean;
  defaultExpanded?: boolean;
  /** Child ids whose nested sub-branches start unfolded (e.g. nested helpers). */
  defaultExpandedChildren?: readonly string[];
  initialSearchQuery?: string;
  currentSessionId?: string;
  onSelectSession?: (sessionId: string) => void;
  onOpenPanel?: () => void;
  /** Reference epoch in ms for the parent row's elapsed timestamp. */
  parentReferenceMs?: number;
  width?: number;
}

export function AnnotatedSessionRail({
  projectName = "compozy",
  parentSession,
  panelIcon,
  childrenItems,
  summary,
  siblings,
  plainParent = false,
  defaultExpanded = false,
  defaultExpandedChildren = [],
  initialSearchQuery = "",
  currentSessionId = parentSession.id,
  onSelectSession,
  onOpenPanel,
  parentReferenceMs,
  width = HOST_RAIL_DEFAULT_WIDTH,
}: AnnotatedSessionRailProps) {
  const [expanded, setExpanded] = useState(defaultExpanded);
  const [query, setQuery] = useState(initialSearchQuery);
  const [wallNowMs] = useState(() => Date.now());

  const effectiveChildren = plainParent ? [] : childrenItems;
  const normalizedQuery = query.trim().toLowerCase();
  const filtered = filterAnnotatedTree(effectiveChildren, query);
  const visibleChildren = effectiveChildren.filter(item => filtered.visibleIds.has(item.id));
  const topLevel = visibleChildren.filter(
    item => !item.parentItemId || !visibleChildren.some(other => other.id === item.parentItemId)
  );
  const matchingSiblings =
    normalizedQuery.length === 0
      ? siblings
      : siblings.filter(session =>
          (session.name ?? "").toLowerCase().includes(normalizedQuery)
        );

  const summaryText = formatAnnotatedSummary(summary);
  const isSearchActive = normalizedQuery.length > 0;
  const isBranchOpen = !plainParent && (isSearchActive ? visibleChildren.length > 0 : expanded);
  const branchId = `host-rail-branch-${parentSession.id}`;
  const defaultOpenSet = new Set(defaultExpandedChildren);
  const select = (id: string) => onSelectSession?.(id);

  const plainSessions = [parentSession, ...siblings];
  const needsYouTotal = plainParent
    ? plainSessions.filter(
        session => session.badge === "waiting-for-input" || session.badge === "needs-attention"
      ).length
    : summary.needsYouCount;
  const workingTotal = plainParent
    ? plainSessions.filter(session => session.badge === "running").length
    : summary.workingCount + ((summary.parentActive ?? parentSession.badge === "running") ? 1 : 0);
  const idleTotal = plainParent
    ? Math.max(0, plainSessions.length - needsYouTotal - workingTotal)
    : (summary.standingByCount ??
        Math.max(
          0,
          summary.liveCount - summary.workingCount - summary.needsYouCount - summary.failedCount
        )) + siblings.length;
  const totalMatches = filtered.matchCount + matchingSiblings.length;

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
        testIdPrefix="host-rail"
      />
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Filter sessions"
          containerClassName="min-w-0"
          onChange={setQuery}
          placeholder="Filter sessions…"
          value={query}
        />
        {isSearchActive ? (
          <p
            aria-live="polite"
            className="m-0 mt-1 px-0.5 text-micro text-subtle tabular-nums"
            data-testid="host-rail-match-count"
          >
            {totalMatches === 0
              ? "No matching sessions"
              : `${totalMatches} ${totalMatches === 1 ? "match" : "matches"}`}
          </p>
        ) : null}
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2 pt-0.5">
        <section>
          <div className="flex min-h-7 min-w-0 items-center gap-1 rounded-sm">
            <SessionListGroupToggle
              collapsed={false}
              count={1 + matchingSiblings.length}
              identity={
                <WorkspaceBadge identity={{ kind: "project", name: projectName }} variant="chrome" />
              }
            />
          </div>
          <div className="flex flex-col gap-0.5 pl-1.5">
            <div>
              {plainParent ? (
                <PureSessionRow
                  current={currentSessionId === parentSession.id}
                  onSelect={() => select(parentSession.id)}
                  referenceMs={parentReferenceMs}
                  session={parentSession}
                  wallNowMs={wallNowMs}
                />
              ) : (
                <AnnotatedParentRow
                  branchId={branchId}
                  current={currentSessionId === parentSession.id}
                  descendantsRunning={summary.workingCount > 0}
                  expanded={isBranchOpen}
                  liveCount={summary.liveCount}
                  onSelect={() => select(parentSession.id)}
                  onToggleExpand={() => setExpanded(prev => !prev)}
                  panelIcon={panelIcon}
                  referenceMs={parentReferenceMs}
                  session={parentSession}
                  summaryText={summaryText}
                  wallNowMs={wallNowMs}
                />
              )}
              {!plainParent ? (
                <div id={branchId}>
                  <SessionListBranch
                    render={() => (
                      <div className="flex flex-col">
                        <TreeBranch>
                          {topLevel.map(item => (
                            <NestedChildNode
                              currentSessionId={currentSessionId}
                              defaultOpen={defaultOpenSet.has(item.id)}
                              forceOpen={isSearchActive}
                              item={item}
                              key={item.id}
                              matchedIds={filtered.matchedIds}
                              nestedItems={visibleChildren.filter(
                                child => child.parentItemId === item.id
                              )}
                              onSelect={select}
                              wallNowMs={wallNowMs}
                            />
                          ))}
                        </TreeBranch>
                        {summary.archivedCount > 0 && !isSearchActive ? (
                          <div className="flex items-center justify-between gap-2 py-1 pr-2 pl-6 text-micro text-subtle">
                            <span className="tabular-nums">{summary.archivedCount} archived</span>
                            {onOpenPanel ? (
                              <button
                                className="rounded-xs text-micro text-muted-foreground underline decoration-line-strong underline-offset-2 outline-none hover:text-fg focus-visible:shadow-focus-ring"
                                onClick={onOpenPanel}
                                type="button"
                              >
                                View in panel
                              </button>
                            ) : null}
                          </div>
                        ) : null}
                      </div>
                    )}
                    segment={isBranchOpen && visibleChildren.length > 0 ? "children" : null}
                  />
                </div>
              ) : null}
            </div>

            {matchingSiblings.map(session => (
              <PureSessionRow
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
      <RailFooterTotals idle={idleTotal} needsYou={needsYouTotal} working={workingTotal} />
    </aside>
  );
}
