// Invariant (UT-010): Active, Pinned, and Archive shelves include always-on main sessions by
// default (never injecting `exclude_instance_main: true`); explicit `exclude_instance_main: true`
// callers remain preserved; `Group by: Project` always places `User` first; the mutually exclusive
// `Needs you` | `Pinned` top tabs suppress `Needs you` under `Sort by: Attention first` and
// deduplicate lower rows per row; batch verbs refuse `Later`, `Stop`, and `Archive` for active always-on mains.
// Owning layer: lib (systems/session/lib).
import type { SessionInstanceSummaryPayload } from "@compozy/client-core/always-on";
import { describe, expect, it } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionApiError, throwSessionRequestError } from "../../adapters/session-api-errors";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { alwaysOnBoardStatusPill, alwaysOnRowSummary } from "../always-on-session-view";
import { batchSkipReason } from "../session-batch-eligibility";
import { projectSessionGroups, withInstanceProjectGroups } from "../session-list-groups";
import {
  resolveEffectiveTopTab,
  SESSION_LIST_NEEDS_YOU_LIMIT,
  sessionListActiveTopExcludedKeys,
  sessionListHasPriorityRows,
  sessionListNeedsYouCount,
  sessionListNeedsYouFilters,
  sessionListShowNeedsYouTab,
  sessionListThreadsWithoutExcluded,
} from "../session-list-needs-you";
import { normalizeSessionListFilters } from "../session-list-query";
import {
  SESSION_LIST_PINNED_LIMIT,
  sessionListPinnedFilters,
  sessionListShelfReadsPins,
} from "../session-list-pinned";
import { sessionListGroupFilters } from "../session-list-groups";
import { DEFAULT_SESSION_LIST_FILTERS } from "../session-list-filter";
import { sessionListShelfFilters, sessionListShelfPredicate } from "../session-list-shelf";
import { sessionListGroupFiltersFor } from "../session-list-view-helpers";
import type { SessionThreadModel } from "../session-list-threads";
import { buildTogetherProjectGroups } from "../session-list-together";
import { projectGroupsForView } from "../workspace-folders";

function makeSummary(
  overrides: Partial<SessionInstanceSummaryPayload> = {}
): SessionInstanceSummaryPayload {
  return {
    active_schedules_count: 2,
    checks_enabled: true,
    daily_budget_exceeded: false,
    instance_id: "ainst-1",
    last_check_at: "2026-12-18T00:00:00Z",
    last_check_status: "ok",
    next_wake_at: "2026-12-18T08:00:00Z",
    pause_reason: "",
    pending_proposals_count: 0,
    pending_skill_reviews_count: 0,
    state: "active",
    unread_failures_count: 0,
    ...overrides,
  };
}

function makeAlwaysOnSession(
  overrides: Partial<SessionPayload> = {},
  summaryOverrides: Partial<SessionInstanceSummaryPayload> = {}
): SessionPayload {
  return {
    ...primarySessionFixture,
    id: "sess-ao-1",
    agent_name: "release-captain",
    instance_id: "ainst-1",
    instance_summary: makeSummary(summaryOverrides),
    ...overrides,
  };
}

const facet = (all: number, needs_you = 0, working = 0) => ({
  all,
  working,
  needs_you,
  idle: Math.max(0, all - working - needs_you),
  finished: 0,
  terminal_approvals: 0,
  instances_needing_attention: 0,
  board: { needs_you, working, waiting: 0, in_review: 0, done: 0 },
});

describe("sessionListShelfFilters (UT-010)", () => {
  it("Should include always-on main sessions by default on active, pinned, archive, and later shelves", () => {
    expect(sessionListShelfFilters("active")).toEqual({ exclude_automation: true });
    expect(sessionListShelfFilters("active", true)).toEqual({});
    expect(sessionListShelfFilters("archive")).toEqual({ archive: "only" });
    expect(sessionListShelfFilters("later")).toEqual({ later: "only" });
    for (const shelf of ["active", "pinned", "archive", "later"] as const) {
      expect(sessionListShelfFilters(shelf).exclude_instance_main).toBeUndefined();
    }
  });

  it("UT-001: Should read the Pinned shelf as the active population's pins", () => {
    expect(sessionListShelfFilters("pinned")).toEqual({ pinned: "only", exclude_automation: true });
    expect(sessionListShelfFilters("pinned", true)).toEqual({ pinned: "only" });
    // An archived or parked pin stays out: the shelf names neither population.
    expect(sessionListShelfFilters("pinned")).not.toHaveProperty("archive");
    expect(sessionListShelfFilters("pinned")).not.toHaveProperty("later");
    // The pin read stays for the toolbar's Pinned count; the Always-on shelf no longer rides it.
    expect(sessionListShelfReadsPins("pinned")).toBe(true);
    expect(sessionListShelfReadsPins("always_on")).toBe(false);
  });

  it("UT-002: Should read the Always-on shelf as the agents' main sessions", () => {
    expect(sessionListShelfFilters("always_on")).toEqual({
      kind: ["always_on"],
      exclude_instance_main: false,
      exclude_automation: true,
    });
    expect(sessionListShelfFilters("always_on", true)).toEqual({
      kind: ["always_on"],
      exclude_instance_main: false,
    });
  });

  it("Should keep the top Pinned tab's read in Pinned order", () => {
    expect(
      sessionListPinnedFilters({
        q: "triage",
        include_ancestors: true,
        instance_threads: "exclude",
      })
    ).toEqual({ q: "triage", pinned: "only", sort: "pinned", limit: SESSION_LIST_PINNED_LIMIT });
  });

  // Operator decision Q3a: the daemon refuses `pinned=only` with the thread view, so a grouped
  // Pinned label read pages rows and a filter-only one sends no view; other reads are unchanged.
  it("Should read Pinned label pages by rows, or with no view, never by threads", () => {
    const label = { include_labels: true, label_view: "threads" as const };
    expect(
      normalizeSessionListFilters({ ...label, pinned: "only", label_group_by: "lg-1" })
    ).toMatchObject({ label_view: "rows", label_group_by: "lg-1" });
    expect(normalizeSessionListFilters({ ...label, pinned: "only" })).not.toHaveProperty(
      "label_view"
    );
    expect(normalizeSessionListFilters({ ...label, pinned: "exclude" })).toMatchObject({
      label_view: "threads",
    });
    expect(normalizeSessionListFilters(label)).toMatchObject({ label_view: "threads" });
  });

  it("Should keep explicit exclude_instance_main: true for opt-in API callers", () => {
    expect(normalizeSessionListFilters({ exclude_instance_main: true })).toMatchObject({
      exclude_instance_main: true,
    });
    expect(
      normalizeSessionListFilters(sessionListShelfFilters("active")).exclude_instance_main
    ).toBeUndefined();
  });
});

describe("Grouped Pinned and Always-on shelves", () => {
  const pair = { pair: { computerId: LOCAL_COMPUTER_ID, workspaceId: "ws-a", profile: "default" } };
  const spans = { pair: null };

  it.each([
    { shelf: "pinned", sort: "manual", group: pair, loaded: true, want: "manual" },
    { shelf: "pinned", sort: "manual", group: pair, loaded: false, want: "last_activity" },
    { shelf: "pinned", sort: "manual", group: spans, loaded: true, want: "last_activity" },
    { shelf: "pinned", sort: "last_activity", group: pair, loaded: false, want: "last_activity" },
    { shelf: "always_on", sort: "manual", group: pair, loaded: true, want: "manual" },
    { shelf: "always_on", sort: "manual", group: pair, loaded: false, want: "last_activity" },
    { shelf: "always_on", sort: "manual", group: spans, loaded: true, want: "last_activity" },
    { shelf: "always_on", sort: "attention", group: pair, loaded: false, want: "attention" },
  ] as const)(
    "UT-004: Should order the $shelf shelf by the window's $sort sort as Archived does (folders loaded: $loaded)",
    ({ shelf, sort, group, loaded, want }) => {
      const view = {
        groupFilters: sessionListGroupFiltersFor(
          "",
          undefined,
          shelf,
          DEFAULT_SESSION_LIST_FILTERS
        ),
        sort,
        shelf,
      };
      const filters = sessionListGroupFilters(view, group, loaded);
      expect(filters.sort).toBe(want);
      expect(filters.sort).not.toBe("pinned");
    }
  );

  it.each([
    { label: "is root", type: { values: ["root"], match: "is" } },
    { label: "is not always-on", type: { values: ["always_on"], match: "is_not" } },
  ] as const)(
    "UT-005: Should keep only the agents on the Always-on shelf whatever the Type facet ($label)",
    ({ type }) => {
      const filters = sessionListGroupFiltersFor("", undefined, "always_on", {
        ...DEFAULT_SESSION_LIST_FILTERS,
        type: { values: [...type.values], match: type.match },
        agent: { values: ["claude"], match: "is" },
      });
      expect(filters.kind).toEqual(["always_on"]);
      expect(filters.exclude_instance_main).toBe(false);
      expect(filters).not.toHaveProperty("kind_match");
      // Every other facet still narrows the shelf.
      expect(filters.agents).toEqual(["claude"]);
    }
  );

  it("UT-005: Should leave the Type facet alone on every other shelf", () => {
    expect(sessionListShelfPredicate("pinned", { kind: ["root"], kind_match: "is_not" })).toEqual({
      kind: ["root"],
      kind_match: "is_not",
    });
    expect(
      sessionListGroupFiltersFor("", undefined, "pinned", {
        ...DEFAULT_SESSION_LIST_FILTERS,
        type: { values: ["root"], match: "is_not" },
      })
    ).toMatchObject({ pinned: "only", kind: ["root"], kind_match: "is_not" });
  });
});

describe("Needs you | Pinned top tab policy (UT-010)", () => {
  it("Should suppress Needs you on Sort by: Attention first and non-active shelves", () => {
    expect(sessionListShowNeedsYouTab("active", "last_activity")).toBe(true);
    expect(sessionListShowNeedsYouTab("active", "manual")).toBe(true);
    expect(sessionListShowNeedsYouTab("active", "attention")).toBe(false);
    expect(sessionListShowNeedsYouTab("archive", "last_activity")).toBe(false);
    expect(sessionListShowNeedsYouTab("later", "last_activity")).toBe(false);
    expect(sessionListShowNeedsYouTab("pinned", "last_activity")).toBe(false);
  });

  it("Should build a paginated board_column=needs_you read across pinned and unpinned active sessions", () => {
    const filters = sessionListNeedsYouFilters({
      all_workspaces: true,
      profile: "default",
      pinned: "exclude",
      exclude_automation: true,
      subagents: "exclude",
      label_group_by: "grp-1",
    });
    expect(filters).toEqual({
      all_workspaces: true,
      profile: "default",
      exclude_automation: true,
      subagents: "exclude",
      board_column: ["needs_you"],
      sort: "attention",
      limit: SESSION_LIST_NEEDS_YOU_LIMIT,
    });
    expect(filters.pinned).toBeUndefined();
  });

  it("Should deduplicate lower rows per row and keep an excluded root as context for its children", () => {
    const parent = makeAlwaysOnSession({ id: "sess-parent", board_column: "needs_you" });
    const quietChild = makeAlwaysOnSession({
      id: "sess-quiet",
      tree_parent_session_id: "sess-parent",
    });
    const quietGrandchild = makeAlwaysOnSession({
      id: "sess-grandchild",
      tree_parent_session_id: "sess-quiet",
    });
    const urgentChild = makeAlwaysOnSession({ id: "sess-urgent", board_column: "needs_you" });
    const lone = makeAlwaysOnSession({ id: "sess-lone", board_column: "needs_you" });
    const other = makeAlwaysOnSession({ id: "sess-other" });
    const threads: SessionThreadModel[] = [
      { session: parent, childSessions: [quietChild, urgentChild, quietGrandchild] },
      { session: lone, childSessions: [] },
      { session: other, childSessions: [urgentChild] },
    ];
    const excluded = new Set(["sess-parent", "sess-urgent", "sess-lone"]);

    const visible = sessionListThreadsWithoutExcluded(threads, excluded);

    // The parent stays as context for its quiet children. The excluded child and lone row leave.
    // A root outside the tab stays a thread when the tab shows all of its children.
    expect(visible.map(thread => thread.session.id)).toEqual(["sess-parent", "sess-other"]);
    expect(visible[0]?.childSessions.map(child => child.id)).toEqual([
      "sess-quiet",
      "sess-grandchild",
    ]);
    expect(visible[0]?.childrenInNeedsYou).toBe(true);
    expect(visible[1]?.childSessions).toEqual([]);
    expect(visible[1]?.childrenInNeedsYou).toBe(true);
    expect(sessionListThreadsWithoutExcluded(threads, null)).toBe(threads);
  });

  it("Should keep tabs mutually exclusive and deduplicate lower rows only when Needs you is expanded", () => {
    expect(resolveEffectiveTopTab("needs_you", true, true)).toBe("needs_you");
    expect(resolveEffectiveTopTab("pinned", true, true)).toBe("pinned");
    expect(resolveEffectiveTopTab("needs_you", false, true)).toBe("pinned");
    expect(resolveEffectiveTopTab("pinned", true, false)).toBe("needs_you");
    expect(resolveEffectiveTopTab("needs_you", false, false)).toBeNull();

    const ao = makeAlwaysOnSession({ id: "sess-ao-1", board_column: "needs_you" });
    expect(
      sessionListActiveTopExcludedKeys({
        collapsed: false,
        activeTab: "needs_you",
        needsYouSessions: [ao],
      })
    ).toEqual(new Set(["sess-ao-1"]));
    expect(
      sessionListActiveTopExcludedKeys({
        collapsed: true,
        activeTab: "needs_you",
        needsYouSessions: [ao],
      })
    ).toBeNull();
    expect(
      sessionListActiveTopExcludedKeys({
        collapsed: false,
        activeTab: "pinned",
        needsYouSessions: [ao],
      })
    ).toBeNull();

    expect(sessionListNeedsYouCount({ sessions: [ao], more: false }, false)).toBe(1);
    expect(sessionListNeedsYouCount({ sessions: [ao], more: true }, false)).toBe("1+");
    expect(
      sessionListNeedsYouCount(
        { sessions: [ao, { ...ao, id: "child", tree_parent_session_id: ao.id }], more: false },
        false
      )
    ).toBe(2);
    expect(
      sessionListNeedsYouCount({ sessions: [ao], more: true, total: 1001 }, false, "pt-BR")
    ).toBe("1.001");

    expect(sessionListNeedsYouCount({ sessions: [ao], more: false }, true)).toBeNull();
    expect(
      sessionListHasPriorityRows({
        shelf: "active",
        sort: "last_activity",
        pinned: { sessions: [] },
        needsYou: { sessions: [ao] },
      })
    ).toBe(true);
    expect(
      sessionListHasPriorityRows({
        shelf: "active",
        sort: "attention",
        pinned: { sessions: [] },
        needsYou: { sessions: [ao] },
      })
    ).toBe(false);
  });
});

describe("Group by: Project ordering (User first, UT-010)", () => {
  const workspaces = [
    { id: "ws-beta", name: "Beta" },
    { id: "ws-alpha", name: "Alpha" },
  ];

  it("Should place User first in projectSessionGroups, projectGroupsForView, and Together mode", () => {
    const groups = projectSessionGroups(
      {
        by_workspace: [
          { workspace_id: "ws-alpha", facets: facet(2) },
          { workspace_id: "ws-beta", facets: facet(1) },
          { workspace_id: "", facets: facet(3) },
        ],
      },
      { workspaces, lens: { profile: "default" } },
      "en"
    );
    expect(groups.map(group => group.key)).toEqual(["user", "project:ws-beta", "project:ws-alpha"]);

    const withSoloInstance = withInstanceProjectGroups(
      groups.filter(group => group.key !== "project:ws-alpha"),
      ["ws-alpha"],
      { workspaces, lens: { profile: "default" }, ready: true },
      "en"
    );
    expect(withSoloInstance.map(group => group.key)).toEqual([
      "user",
      "project:ws-beta",
      "project:ws-alpha",
    ]);
    expect(withSoloInstance[2]?.hasResident).toBe(true);

    const viewGroups = projectGroupsForView(
      groups.filter(group => group.key !== "project:ws-beta"),
      { workspaces, lens: { profile: "default" }, showEmpty: true },
      "en"
    );
    expect(viewGroups.map(group => group.key)).toEqual([
      "user",
      "project:ws-beta",
      "project:ws-alpha",
    ]);

    const togetherSource: ComputerSessionsSource = {
      key: LOCAL_COMPUTER_ID,
      name: "MacBook Pro",
      isLocal: true,
      computer: LOCAL_COMPUTER,
      read: "ok",
      detail: "This computer",
      count: 3,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      canOperate: true,
      canCreate: true,
      workspaces: [{ id: "ws-a", name: "Alpha" } as never],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      profiles: [],
      retry: () => undefined,
      facets: {
        facets: facet(3),
        by_workspace: [
          { workspace_id: "ws-a", facets: facet(2) },
          { workspace_id: "", facets: facet(1) },
        ],
        by_profile: [],
        later: 0,
      },
    };
    const togetherGroups = buildTogetherProjectGroups(
      [togetherSource],
      { profile: "default" },
      "en"
    );
    expect(togetherGroups.map(group => group.scope.kind)).toEqual(["user", "project"]);
  });

  it("UT-027: Should keep a project holding only always-on agents while empty projects are hidden", () => {
    // Strip/Drawer read facets without instance threads: beta lists only for its agent's needs-you.
    const groups = withInstanceProjectGroups(
      projectSessionGroups(
        {
          by_workspace: [
            { workspace_id: "ws-alpha", facets: facet(2) },
            { workspace_id: "ws-beta", facets: { ...facet(0), instances_needing_attention: 1 } },
          ],
        },
        { workspaces, lens: { profile: "default" } },
        "en"
      ),
      ["ws-beta", "ws-beta"],
      { workspaces, lens: { profile: "default" }, ready: true },
      "en"
    );
    const viewGroups = projectGroupsForView(
      groups,
      { workspaces, lens: { profile: "default" }, showEmpty: false },
      "en"
    );

    expect(viewGroups.map(group => [group.key, group.total])).toEqual([
      ["project:ws-beta", 0],
      ["project:ws-alpha", 2],
    ]);
  });
});

describe("Always-on row view model and batch eligibility (UT-010)", () => {
  it("Should derive plain-language status copy and Kanban status pills from instance_summary", () => {
    const proposals = makeAlwaysOnSession(
      { board_column: "needs_you" },
      { pending_proposals_count: 2 }
    );
    expect(alwaysOnRowSummary(proposals, proposals.instance_summary!)).toMatchObject({
      avatarState: "needs-you",
      attentionCount: 2,
      line2Text: "2 need you",
      line2Tone: "warning",
    });
    expect(alwaysOnBoardStatusPill(proposals, proposals.instance_summary!)).toEqual({
      label: "Needs you",
      tone: "attn",
    });

    const budgetPaused = makeAlwaysOnSession(
      { board_column: "needs_you" },
      { state: "paused", daily_budget_exceeded: true, pause_reason: "daily_budget" }
    );
    expect(alwaysOnRowSummary(budgetPaused, budgetPaused.instance_summary!)).toMatchObject({
      avatarState: "needs-you",
      line2Text: "Paused · daily budget",
      line2Tone: "warning",
    });
    expect(alwaysOnBoardStatusPill(budgetPaused, budgetPaused.instance_summary!)).toEqual({
      label: "Budget paused",
      tone: "warning",
    });

    const archived = makeAlwaysOnSession(
      { archived_at: "2026-12-18T01:00:00Z" },
      { state: "archived", pending_proposals_count: 3 }
    );
    expect(alwaysOnRowSummary(archived, archived.instance_summary!)).toMatchObject({
      avatarState: "paused",
      attentionCount: 0,
      line2Text: "Archived · read-only",
      archived: true,
    });
    expect(alwaysOnBoardStatusPill(archived, archived.instance_summary!)).toEqual({
      label: "Archived",
      tone: "neutral",
    });
  });

  it("Should skip raw Later, Stop, and Archive batch verbs on active always-on main sessions", () => {
    const activeAo = makeAlwaysOnSession({ state: "active", archived_at: null });
    expect(batchSkipReason("later", activeAo)).toBe("always-on agent");
    expect(batchSkipReason("stop", activeAo)).toBe("always-on agent");
    expect(batchSkipReason("archive", activeAo)).toBe("always-on agent");

    const archivedAo = makeAlwaysOnSession(
      { state: "stopped", archived_at: "2026-12-18T01:00:00Z" },
      { state: "archived" }
    );
    expect(batchSkipReason("later", archivedAo)).toBe("always-on agent");
  });

  it("Should preserve current_main_session_id on 409 session_superseded errors", () => {
    const response = new Response(null, { status: 409 });
    let caught: unknown;
    try {
      throwSessionRequestError(
        response,
        {
          code: "session_superseded",
          message: "Session has been rotated.",
          details: { current_main_session_id: "sess-rotated-new" },
        },
        "Failed to pin session",
        "sess-old"
      );
    } catch (error) {
      caught = error;
    }
    expect(caught).toBeInstanceOf(SessionApiError);
    expect((caught as SessionApiError).status).toBe(409);
    expect((caught as SessionApiError).code).toBe("session_superseded");
    expect((caught as SessionApiError).currentMainSessionId).toBe("sess-rotated-new");
  });
});
