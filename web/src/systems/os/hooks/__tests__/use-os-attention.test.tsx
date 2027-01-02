// Suite: OS attention data readiness
// Invariant: ledger notifications remain independent of the scoped modal page;
// exact session/terminal counters come from authoritative projections rather
// than hydrated history or page lengths, and keep their workspace/profile scope.
// Each bell item kind maps to the row that names what it opens.
// Owning layer: OS attention query adapter. Canonical suite: this hook test.
import { LocaleProvider } from "@compozy/i18n/react";
import { act, renderHook as renderReactHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DataScope } from "@/systems/workspace";

vi.mock("@tanstack/react-query", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-query")>();
  const queryMock = vi.fn();
  return {
    ...actual,
    useQuery: Object.assign(
      vi.fn((options: { queryKey: readonly unknown[] }) => {
        if (options.queryKey.includes("attention-summary")) {
          if (realSummaryQueries) return actual.useQuery(options);
          return { data: terminalMetadata, isError: terminalMetadataError, isLoading: false };
        }
        if (options.queryKey[2] === "notifications")
          return { data: notificationResponse, isError: notificationStale, isLoading: false };
        return queryMock(options);
      }),
      { mockReturnValue: queryMock.mockReturnValue.bind(queryMock) }
    ),
  };
});
vi.mock("@/systems/session/adapters/session-attention-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-attention-api")>()),
  fetchSessionAttentionSummary: vi.fn(),
}));

// The module itself, not the barrel: the barrel imports this hook's own module in a cycle, and a
// mock that loads the original barrel would hand the real scope to the hook under test.
vi.mock("@/systems/profiles/hooks/use-profile-read-scope", () => ({
  useProfileReadScope: vi.fn(),
}));
vi.mock("@/systems/session/hooks/use-session-catalog", () => ({ useSessionCatalog: vi.fn() }));
// The daemon seed decides the order the modal query asks for while the followed window has
// no choice of its own; the per-window state is covered where it lives.
vi.mock("@/systems/session/hooks/use-session-list-preferences", () => ({
  useSessionListPreferences: vi.fn(() => ({
    sort: "last_activity",
    groupBy: "none",
    loading: false,
  })),
}));
vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: vi.fn(),
}));
vi.mock("@/systems/workspace/hooks/use-active-worktree", () => ({
  useScopedWorktreeFilter: vi.fn(),
}));
vi.mock("../use-worktree-scope", () => ({
  useFocusedWorktreeReadScopeId: vi.fn(() => "window:one"),
}));
vi.mock("@/systems/loops", () => ({
  useLoopNodeExists: vi.fn(() => false),
  useLoopRequestAttention: vi.fn(() => ({
    pendingCount: 0,
    items: [],
    disconnected: false,
    loading: false,
  })),
}));
// The summary and policy hooks own their own suites; this one is about how the
// shell composes them against the scoped modal queries.
vi.mock("../use-attention-summary", () => ({ useAttentionSummary: vi.fn() }));
vi.mock("../use-attention-policy", () => ({
  useAttentionPolicy: vi.fn(() => ({
    toasts: true,
    sound: true,
    system: false,
    mutedWorkspaceIds: new Set<string>(),
  })),
}));

import { useLoopNodeExists, useLoopRequestAttention } from "@/systems/loops";
import { useQuery, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement, type ReactNode } from "react";
import type { AttentionNotifications } from "@/systems/notifications";

let notificationResponse: AttentionNotifications;
let notificationStale = false;
let terminalMetadata: { facets: { terminal_approvals: number } } | undefined;
let terminalMetadataError = false;
let realSummaryQueries = false;
function renderHook<T>(callback: () => T, client = new QueryClient()) {
  return renderReactHook(callback, {
    wrapper: ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client }, children),
  });
}

import { useProfileReadScope } from "@/systems/profiles";
import { pendingAskRequest } from "@/systems/loops/mocks/fixture-graph-eng-requests";
import { useAttentionSummary } from "../use-attention-summary";
import { fetchSessionAttentionSummary } from "@/systems/session/adapters/session-attention-api";
import { useOsAttention } from "../use-os-attention";
import {
  sessionAttentionSummaryOptions,
  sessionScopedDetailOptions,
  useSessionCatalog,
  type SessionCatalogStreamStatus,
  type SessionPayload,
} from "@/systems/session";
import {
  useActiveWorkspace,
  useScopedWorktreeFilter,
  type WorkspacePayload,
} from "@/systems/workspace";
import { primarySessionFixture, sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";
import { sessionTerminalInputWaitingStore } from "@/systems/session/lib/session-terminal-input-waiting";
import { terminalInputRequestsQuery, terminalScope } from "@/systems/terminal";
import { DETECTED_PASSWORD_REQUEST } from "@/systems/terminal/mocks/terminal-fixtures";

const workspace: WorkspacePayload = {
  id: "ws_alpha",
  name: "alpha",
  root_dir: "/workspace/alpha",
  add_dirs: [],
  created_at: "2026-08-04T12:00:00Z",
  updated_at: "2026-08-04T12:00:00Z",
};

function sessionsQuery({
  data = [],
  isError = false,
  isLoading = false,
}: {
  data?: ReturnType<typeof useOsAttention>["sessions"] | undefined;
  isError?: boolean;
  isLoading?: boolean;
}) {
  return {
    facets: undefined,
    total: undefined,
    working: undefined,
    needsYou: undefined,
    sessions: data ?? [],
    failed: isError || data === undefined,
    loadMoreFailed: false,
    loading: isLoading,
    placeholder: false,
    loadingMore: false,
    hasMore: false,
    paging: false,
    loadMore: vi.fn(),
    retry: vi.fn(),
  } as ReturnType<typeof useSessionCatalog>;
}

/** `badge` is what puts a session in the needs-you class (see session-badge.ts). */
function waitingSession(id: string): SessionPayload {
  return {
    board_column: "done",
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    id,
    agent_name: "atlas",
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider: "claude" },
      selection_revision: 0,
    },
    badge: "waiting-for-auth",
    workspace_id: workspace.id,
    workspace_path: workspace.root_dir,
    state: "active",
    attachable: true,
    available_commands: [],
    pending_interactions: [],
    archived_at: null,
    created_at: "2026-08-04T12:00:00Z",
    updated_at: "2026-08-04T12:00:00Z",
  };
}

/** Call order in the hook: needs-you rows, finished rows, modal (scoped). */
const MODAL_CALL = 0;

function filtersForCall(call: number): Record<string, unknown> {
  const options = vi.mocked(useSessionCatalog).mock.calls[call]?.[1];
  return (options ?? {}) as Record<string, unknown>;
}

function workspaceForCall(call: number): DataScope | null | undefined {
  return vi.mocked(useSessionCatalog).mock.calls[call]?.[0];
}

describe("useOsAttention", () => {
  afterEach(() => {
    realSummaryQueries = false;
    vi.useRealTimers();
  });
  beforeEach(() => {
    vi.clearAllMocks();
    notificationResponse = { snapshot: "snapshot", total: 0, needs_you: 0, finished: 0, items: [] };
    notificationStale = false;
    terminalMetadata = { facets: { terminal_approvals: 0 } };
    terminalMetadataError = false;
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));
    vi.mocked(useActiveWorkspace).mockReturnValue({
      dataScope: { kind: "project", workspaceId: "ws_alpha" },
      activeWorkspaceId: "ws_alpha",
      workspaces: [workspace],
    } as never);
    vi.mocked(useScopedWorktreeFilter).mockReturnValue({ worktreeId: undefined, resolved: true });
    vi.mocked(useProfileReadScope).mockReturnValue({
      destination: "work",
      destinationOwner: { id: "profile-work" },
    } as never);
    vi.mocked(useQuery).mockReturnValue({
      data: { pending: [], resolved: [] },
      isError: false,
      isLoading: false,
    } as never);
    vi.mocked(useAttentionSummary).mockImplementation(() => ({
      terminalApprovals:
        terminalMetadataError || !terminalMetadata
          ? undefined
          : [
              {
                workspace_id: workspace.id,
                profile_id: "profile-work",
                count: terminalMetadata.facets.terminal_approvals,
              },
            ],
      summary: { needsYou: 0, finished: 0 },
      stale: false,
      loading: false,
    }));
    vi.mocked(useLoopRequestAttention).mockReturnValue({
      pendingCount: 0,
      items: [],
      disconnected: false,
      loading: false,
    });
    vi.mocked(useLoopNodeExists).mockImplementation(() => false);
  });

  it("Should read the archive only through the modal catalog leg", () => {
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));

    renderHook(() => useOsAttention(workspace, "live", true));

    expect(filtersForCall(MODAL_CALL).archive).toBe("only");
    // The archive is a window's content, never an attention signal.
    expect(vi.mocked(useSessionCatalog)).toHaveBeenCalledTimes(1);
  });

  // Invariant: the catalog stream carries no loop-request, terminal-input or
  // cross-profile notification change, so those reads keep their poll while it is live.
  it("Should keep polling the sources the catalog stream does not cover while it is live", () => {
    renderHook(() => useOsAttention(workspace, "live", false));

    expect(vi.mocked(useLoopRequestAttention)).toHaveBeenCalledWith(expect.anything(), true, true);
    const calls = vi.mocked(useQuery).mock.calls.map(([options]) => options);
    const terminal = calls.find(options => options.queryKey[2] === "terminal");
    expect(terminal?.refetchInterval).toBe(5_000);
    const bell = calls.find(options => options.queryKey[2] === "notifications");
    const interval = bell?.refetchInterval as (query: unknown) => number | false;
    expect(interval({ state: { status: "success" } })).toBe(5_000);
  });

  it("Should leave the modal catalog on active sessions when the archive is off", () => {
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));

    renderHook(() => useOsAttention(workspace, "live", false));

    expect(filtersForCall(MODAL_CALL).archive).toBeUndefined();
  });

  it("Should keep session navigation loading separate from loss of updates", () => {
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));
    let status: SessionCatalogStreamStatus = "live";
    const { result, rerender } = renderHook(() => useOsAttention(workspace, status, false));
    expect(result.current.sessionsDisconnected).toBe(false);

    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ isLoading: true }));
    status = "live";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(false);
    status = "disabled";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(false);
    status = "connecting";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(false);
    status = "stale";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(true);
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));
    status = "live";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(false);
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ isError: true }));
    status = "live";
    rerender();
    expect(result.current.sessionsDisconnected).toBe(true);
  });

  it("Should isolate notification failures from the sessions modal catalog", () => {
    notificationStale = true;
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.attentionSessionsDisconnected).toBe(true);
    expect(result.current.sessionsDisconnected).toBe(false);
  });

  it("Should keep ledger attention independent while modal follows the selected worktree", () => {
    vi.mocked(useScopedWorktreeFilter).mockReturnValue({
      worktreeId: "wt_payments",
      resolved: true,
    });
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    expect(workspaceForCall(MODAL_CALL)).toEqual({ kind: "project", workspaceId: workspace.id });
    expect(filtersForCall(MODAL_CALL).worktree).toBe("wt_payments");
    expect(vi.mocked(useSessionCatalog)).toHaveBeenCalledTimes(1);
    expect(result.current.sections.needsYou).toEqual([]);
  });

  it("Should enable All projects session and attention catalogs without a project workspace", () => {
    vi.mocked(useActiveWorkspace).mockReturnValue({
      dataScope: { kind: "all" },
      activeWorkspaceId: null,
      workspaces: [workspace],
    } as never);
    vi.mocked(useSessionCatalog).mockReturnValue(
      sessionsQuery({ data: [waitingSession("sess_global")] })
    );

    terminalMetadata = { facets: { terminal_approvals: 237 } };
    const { result } = renderHook(() => useOsAttention(null, "live", false));

    for (const call of [MODAL_CALL]) {
      expect(workspaceForCall(call)).toEqual({ kind: "all" });
      expect(vi.mocked(useSessionCatalog).mock.calls[call]?.[2]).toBe(true);
      expect(filtersForCall(call).worktree).toBeUndefined();
    }
    expect(result.current.sessions).toHaveLength(1);
    expect(result.current.sessionsDisconnected).toBe(false);
    expect(result.current.badges.terminal).toBeUndefined();
  });

  // Invariant (W-06): under User the modal and Loop attention read User only — never the
  // aggregate — and no worktree filter applies.
  it("Should read User sessions and Loop attention under User focus with no worktree filter", () => {
    vi.mocked(useActiveWorkspace).mockReturnValue({
      dataScope: { kind: "user" },
      activeWorkspaceId: null,
      workspaces: [workspace],
    } as never);
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({}));

    renderHook(() => useOsAttention(null, "live", false));

    expect(workspaceForCall(MODAL_CALL)).toEqual({ kind: "user" });
    expect(vi.mocked(useScopedWorktreeFilter).mock.calls.at(-1)?.[2]).toEqual({ enabled: false });
    expect(vi.mocked(useLoopRequestAttention)).toHaveBeenLastCalledWith(
      { kind: "user" },
      true,
      true
    );
  });

  it("Should drop the worktree filter entirely when the scope falls back to the workspace", () => {
    vi.mocked(useScopedWorktreeFilter).mockReturnValue({ worktreeId: undefined, resolved: true });
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));

    renderHook(() => useOsAttention(workspace, "live", false));

    // A missing or unavailable selection sends no filter at all rather than an
    // empty one, so the list matches the fallback notice.
    expect(filtersForCall(MODAL_CALL)).not.toHaveProperty("worktree", expect.anything());
    expect(filtersForCall(MODAL_CALL).worktree).toBeUndefined();
  });

  it("Should count sessions from the summary, not from the rows that happened to load", () => {
    vi.mocked(useAttentionSummary).mockReturnValue({
      terminalApprovals: [],
      summary: { needsYou: 137, finished: 4 },
      stale: false,
      loading: false,
    });
    vi.mocked(useSessionCatalog).mockReturnValue(
      sessionsQuery({ data: [waitingSession("sess_page_1")] })
    );

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.badges.sessions).toBe(137);
  });

  it("Should hide the count when the summary is stale rather than report a page total", () => {
    vi.mocked(useAttentionSummary).mockReturnValue({
      terminalApprovals: [],
      summary: { needsYou: 3, finished: 0 },
      stale: true,
      loading: false,
    });
    vi.mocked(useSessionCatalog).mockReturnValue(
      sessionsQuery({ data: [waitingSession("sess_stale")] })
    );

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.badges.sessions).toBeUndefined();
  });

  it("Should use unread notification counts independently of source attention", () => {
    vi.mocked(useLoopNodeExists).mockImplementation(() => true);
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));
    notificationResponse = {
      snapshot: "snapshot",
      total: 230,
      needs_you: 230,
      finished: 0,
      items: [
        {
          id: "occurrence",
          kind: "loop-node",
          source_id: "node",
          workspace_id: "ws-other",
          workspace_label: "other",
          title: "Waiting node",
          detail: "waiting",
          occurred_at: "2026-09-10T12:00:00Z",
          run_id: "run",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
      ],
    };
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "loop-node",
        notificationId: "occurrence",
        workspaceId: "ws-other",
      }),
    ]);
    expect(result.current.notificationCount).toBe(230);
  });

  it("Should surface retired safety hooks and quarantined loop nodes while hiding retired task kinds", () => {
    notificationResponse = {
      snapshot: "snapshot",
      total: 3,
      needs_you: 3,
      finished: 0,
      items: [
        {
          id: "retired-task-occ",
          kind: "task",
          source_id: "task-7",
          workspace_id: "ws-other",
          workspace_label: "other",
          title: "Stale task approval",
          detail: "task approval",
          occurred_at: "2026-11-18T11:32:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
        {
          id: "safety-hook-occ",
          kind: "retired-hook",
          source_id: "retired_task_pre_claim_hook",
          workspace_id: "",
          workspace_label: "User",
          title: "Safety hook retired: task.run.pre_claim",
          detail: "1 retired task.run.pre_claim safety hook no longer runs.",
          occurred_at: "2026-11-18T11:31:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
        {
          id: "quarantine-occ",
          kind: "loop-node",
          source_id: "ws-other:run-9:deploy:1:0",
          workspace_id: "ws-other",
          workspace_label: "other",
          title: "release — deploy",
          detail: "quarantined",
          run_id: "run-9",
          occurred_at: "2026-11-18T11:30:00Z",
          item_index: 0,
          generation: 1,
          redacted: false,
          finished: false,
        },
      ],
    };

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "retired-hook",
        notificationId: "safety-hook-occ",
        title: "Safety hook retired: task.run.pre_claim",
      }),
      expect.objectContaining({
        kind: "loop-node",
        notificationId: "quarantine-occ",
        state: "quarantined",
        reason: "Needs a decision",
      }),
    ]);
  });

  it("Should show a failed trigger as an unread automation occurrence", () => {
    notificationResponse = {
      snapshot: "snapshot",
      total: 1,
      needs_you: 1,
      finished: 0,
      items: [
        {
          id: "failure-occurrence",
          kind: "automation-trigger-failure",
          source_id: "event-briefing",
          run_id: "run-42",
          workspace_id: "ws-other",
          workspace_label: "Other",
          title: "Event briefing",
          detail: "Run failed",
          occurred_at: "2026-11-18T11:30:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
      ],
    };

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.notificationCount).toBe(1);
    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "automation-failure",
        id: "run-42",
        automationKind: "trigger",
        automationId: "event-briefing",
        notificationId: "failure-occurrence",
        workspaceId: "ws-other",
        reason: "Run failed",
      }),
    ]);
  });

  it.each([
    { unread_failures: 3, reason: "3 unread failures" },
    { unread_failures: 1, reason: "Run failed" },
    {
      unread_failures: 8,
      failure_streak: 5,
      paused_job: true,
      reason: "Paused after 5 failed runs",
    },
    { failure_streak: 5, paused_job: true, reason: "Paused after 5 failed runs" },
    { failure_streak: 1, paused_job: true, reason: "Paused after 1 failed run" },
    { failure_streak: 5, reason: "5 runs failed in a row" },
  ])("Should say that a schedule keeps failing: $reason", ({ reason, ...streak }) => {
    notificationResponse = {
      snapshot: "snapshot",
      total: 1,
      needs_you: 1,
      finished: 0,
      items: [
        {
          id: "failure-occurrence",
          kind: "automation-job-failure",
          source_id: "briefing",
          run_id: "run-5",
          workspace_id: "ws-other",
          workspace_label: "Other",
          title: "Briefing",
          detail: "daemon text",
          occurred_at: "2026-11-18T11:30:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
          ...streak,
        },
      ],
    };

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({ kind: "automation-failure", automationKind: "job", reason }),
    ]);
  });

  it("Should show an ended MCP sign-in as an occurrence that names its server target", () => {
    notificationResponse = {
      snapshot: "snapshot",
      total: 1,
      needs_you: 1,
      finished: 0,
      items: [
        {
          id: "mcp-occurrence",
          kind: "mcp-auth-grant-rejected",
          source_id: "mcp-occurrence",
          workspace_id: "",
          workspace_label: "",
          title: "linear sign-in ended",
          detail:
            "The provider ended this sign-in for manual (HTTP 400 invalid_grant). Sign in again.",
          occurred_at: "2026-12-09T12:00:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
          mcp_auth: {
            target: { server_name: "linear", owner: "manual", scope: "user" },
            http_status: 400,
            oauth_error: "invalid_grant",
          },
        },
      ],
    };

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.notificationCount).toBe(1);
    expect(result.current.sections.finished).toEqual([]);
    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "mcp-auth",
        id: "mcp-occurrence",
        notificationId: "mcp-occurrence",
        title: "linear sign-in ended",
        reason: "Sign in again · HTTP 400 invalid_grant",
        target: { server_name: "linear", owner: "manual", scope: "user" },
      }),
    ]);
  });

  it.each([
    ["import", "Browser logins imported"],
    ["source_change", "Logins imported from a different source"],
    ["later_action", "Title of the daemon"],
  ])("Should name the notice of a browser login import by its action %s", (action, title) => {
    const known = action !== "later_action";
    notificationResponse = {
      snapshot: "snapshot",
      total: 1,
      needs_you: 1,
      finished: 0,
      items: [
        {
          id: "notice",
          kind: "operator-notice",
          source_id: "",
          resource: "browser_logins",
          action,
          workspace_id: "",
          workspace_label: "",
          title: "Title of the daemon",
          detail: "Text of the daemon",
          occurred_at: "2026-12-09T12:00:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
      ],
    };

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "operator-notice",
        sessionId: "",
        resource: "browser_logins",
        title,
        reason: known
          ? "Agents can use these accounts. To remove them, open Settings, Browser."
          : "Text of the daemon",
      }),
    ]);
  });

  it("Should translate daemon notices and leave identical interaction and agent text intact on a locale switch", () => {
    const item = {
      kind: "session",
      source_id: "issue-test",
      workspace_id: "ws-other",
      workspace_label: "other",
      title: "Plan",
      occurred_at: "2026-09-10T12:00:00Z",
      item_index: 0,
      generation: 0,
      redacted: false,
      finished: false,
    };
    notificationResponse = {
      snapshot: "snapshot",
      total: 16,
      needs_you: 14,
      finished: 2,
      items: [
        { ...item, id: "needs", detail: "needs-attention", badge: "needs-attention" },
        {
          ...item,
          id: "quoted",
          detail: "needs-attention",
          badge: "needs-attention",
          detail_source: "interaction",
        },
        {
          ...item,
          id: "later",
          kind: "operator-notice",
          title: "Back from Later",
          detail: "Plan — Review draft",
          detail_source: "later_return",
        },
        {
          ...item,
          id: "held",
          kind: "operator-notice",
          title: "Title of the daemon",
          detail: "Text of the daemon",
          detail_source: "suspicious_content",
        },
        {
          ...item,
          id: "agent",
          kind: "operator-notice",
          title: "Back from Later",
          detail: "Review draft",
        },
        {
          ...item,
          id: "hook",
          kind: "retired-hook",
          source_id: "retired_task_pre_claim_hook",
          retired_hook_count: 2,
          detail: "old hook",
        },
        {
          ...item,
          id: "legacy-failure",
          source_id: "old-job",
          kind: "automation-job-failure",
          detail: "Run failed",
        },
        {
          ...item,
          id: "failures",
          source_id: "new-job",
          kind: "automation-job-failure",
          detail: "Run failed",
          unread_failures: 3,
        },
        {
          ...item,
          id: "restart",
          kind: "operator-notice",
          action: "restart_limit_reached",
          resource: "weather",
          detail: "Extension stopped",
        },
        {
          ...item,
          id: "pause",
          kind: "operator-notice",
          action: "restart_paused",
          resource: "daemon",
          detail_source: "warning",
          detail: "Text of the daemon",
        },
        {
          ...item,
          id: "report-pause",
          kind: "operator-notice",
          action: "restart_paused",
          resource: "rst-7d0e55",
          detail_source: "warning",
          detail: "Needs you: 2. Ended: 1.",
        },
        {
          ...item,
          id: "report",
          kind: "operator-notice",
          action: "restart_report",
          resource: "rst-9f2c10",
          detail_source: "warning",
          detail: "Needs you: 1. Continued: 2. Ended: 3.",
        },
        {
          ...item,
          id: "report-newer",
          kind: "operator-notice",
          action: "restart_report",
          resource: "rst-9f2c11",
          detail_source: "warning",
          detail: "Text of a newer daemon",
        },
        {
          ...item,
          id: "redacted",
          kind: "operator-notice",
          action: "restart_limit_reached",
          resource: "hidden",
          redacted: true,
          detail: "Private notice",
        },
        {
          ...item,
          id: "done",
          detail: "done",
          badge: "done",
          finished: true,
          detail_source: "badge",
        },
        {
          ...item,
          id: "layout",
          kind: "layout-upgrade",
          detail: "layout",
          finished: true,
          floating_to_tabs: 3,
          minimized_to_tabs: 2,
          pins_dropped: 1,
        },
      ],
    };
    let locale: "en" | "pt-BR" = "en";
    const client = new QueryClient();
    const { result, rerender } = renderReactHook(() => useOsAttention(workspace, "live", false), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>
          <LocaleProvider locale={locale}>{children}</LocaleProvider>
        </QueryClientProvider>
      ),
    });
    expect(result.current.sections.needsYou[0]).toMatchObject({ reason: "Needs attention" });
    expect(result.current.sections.needsYou[3]).toMatchObject({
      title: "Check-in item needs review",
      reason: "Review the held item in Needs you before you give it to the agent.",
    });
    expect(result.current.sections.needsYou[9]).toMatchObject({
      title: "Automatic continuation paused",
      reason: expect.stringContaining("CompozyOS exited unexpectedly"),
    });
    expect(result.current.sections.needsYou[10]).toMatchObject({
      reason: expect.stringMatching(/^2 need you, 1 ended\. CompozyOS exited unexpectedly/u),
    });
    expect(result.current.sections.needsYou[11]).toMatchObject({
      title: "Last restart",
      reason: "1 needs you, 2 continued, 3 ended.",
      action: "restart_report",
      resource: "rst-9f2c10",
    });
    expect(result.current.sections.finished[0]).toMatchObject({ reason: "Done" });
    locale = "pt-BR";
    rerender();
    expect(result.current.sections.needsYou).toMatchObject([
      { reason: "Requer atenção" },
      { reason: "needs-attention" },
      { title: "De volta de Mais tarde", reason: "Plan — Review draft" },
      {
        title: "Um item do check-in precisa de revisão",
        reason: "Revise o item retido em Precisa de você antes de entregá-lo ao agente.",
      },
      { title: "Back from Later", reason: "Review draft" },
      { reason: expect.stringContaining("Hooks desativados · 2") },
      { reason: "Falha na execução" },
      { reason: "3 falhas não lidas" },
      {
        title: "weather parou após várias falhas",
        reason: "Consulte os logs da extensão e ative-a no Marketplace.",
      },
      { title: "Continuação automática pausada", reason: expect.stringContaining("três vezes") },
      { title: "Continuação automática pausada", reason: expect.stringContaining("três vezes") },
      { title: "Última reinicialização", reason: expect.stringMatching(/3 .+\.$/u) },
      { title: "Última reinicialização", reason: "Text of a newer daemon" },
      { title: "Plan", reason: "Private notice" },
    ]);
    expect(result.current.sections.finished).toMatchObject([
      { reason: "Concluído" },
      {
        title: "Suas janelas agora são abas",
        reason: expect.stringContaining("3 flutuantes, 2 minimizadas"),
      },
    ]);
  });

  it("Should title a session occurrence as its window does, never by its raw id or a hidden origin", () => {
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));
    notificationResponse = {
      snapshot: "snapshot",
      total: 2,
      needs_you: 2,
      finished: 0,
      items: [
        {
          id: "occurrence",
          kind: "session",
          source_id: "sess-fc79f940924ca862",
          workspace_id: "ws-other",
          workspace_label: "other",
          title: "sess-fc79f940924ca862",
          detail: "Edit rollout plan",
          badge: "waiting-for-permission",
          agent_name: "walk-agent",
          occurred_at: "2026-09-10T12:00:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
        {
          id: "automation-occurrence",
          kind: "session",
          source_id: "sess-triage-run",
          workspace_id: "ws-other",
          workspace_label: "other",
          title: "issue-triage",
          detail: "failed",
          badge: "failed",
          agent_name: "issue-triage",
          session_type: "system",
          occurred_at: "2026-09-10T11:00:00Z",
          item_index: 0,
          generation: 0,
          redacted: false,
          finished: false,
        },
      ],
    };
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    // An automation run is named by its job even when the job and its agent share a name (#1388).
    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({ kind: "session", title: "New session" }),
      expect.objectContaining({ kind: "session", title: "issue-triage" }),
    ]);
  });

  function terminalInputResponse(): AttentionNotifications {
    return {
      snapshot: "snapshot",
      total: 1,
      needs_you: 1,
      finished: 0,
      items: [
        {
          id: "terminal-occurrence",
          kind: "terminal-input",
          source_id: DETECTED_PASSWORD_REQUEST.id,
          terminal_id: DETECTED_PASSWORD_REQUEST.terminal_id,
          workspace_id: "ws-atlas",
          workspace_label: "atlas",
          title: "Private terminal input requested",
          detail: "",
          agent_name: "terminal-watch",
          occurred_at: "2026-11-18T11:30:00Z",
          item_index: 0,
          generation: 0,
          redacted: true,
          finished: false,
        },
      ],
    };
  }

  // Invariant: a terminal request leads to the conversation that shows it. The bell item carries
  // no session, so the request projection of its workspace, across every profile, supplies it.
  it("Should name the conversation behind a terminal request and mark its sessions", () => {
    notificationResponse = terminalInputResponse();
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    const homeId = DETECTED_PASSWORD_REQUEST.home_session_id ?? "";
    client.setQueryData(
      terminalInputRequestsQuery(terminalScope("ws-atlas", "work", true)).queryKey,
      { pending: [DETECTED_PASSWORD_REQUEST], resolved: [] }
    );
    client.setQueryData(sessionScopedDetailOptions(homeId, { all_profiles: true }).queryKey, {
      ...primarySessionFixture,
      id: homeId,
      name: "Atlas migration",
      agent_name: "claude",
    });

    const { result, unmount } = renderHook(() => useOsAttention(workspace, "live", false), client);

    expect(result.current.sections.needsYou).toEqual([
      expect.objectContaining({
        kind: "terminal-input",
        sessionId: homeId,
        title: "Atlas migration",
        agentName: "claude",
        reason: "Password requested: [sudo] password for pedro:",
      }),
    ]);
    expect(result.current.sections.needsYou[0]).not.toHaveProperty("ownerPending");
    const marked = () => [...sessionTerminalInputWaitingStore.getSnapshot().context.sessionIds];
    expect(marked()).toEqual([homeId, DETECTED_PASSWORD_REQUEST.session_id]);
    unmount();
    expect(marked()).toEqual([]);
  });

  it("Should keep a terminal request without a session as a row for its terminal", () => {
    notificationResponse = terminalInputResponse();
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    client.setQueryData(
      terminalInputRequestsQuery(terminalScope("ws-atlas", "work", true)).queryKey,
      {
        pending: [
          { ...DETECTED_PASSWORD_REQUEST, session_id: undefined, home_session_id: undefined },
        ],
        resolved: [],
      }
    );

    const { result } = renderHook(() => useOsAttention(workspace, "live", false), client);

    const [row] = result.current.sections.needsYou;
    expect(row).toMatchObject({
      kind: "terminal-input",
      title: "Password requested",
      agentName: "",
      reason: "[sudo] password for pedro:",
      terminalId: DETECTED_PASSWORD_REQUEST.terminal_id,
    });
    expect(row).not.toHaveProperty("sessionId");
  });

  it("Should compose exact healthy loop totals and rows without changing session counts", () => {
    vi.mocked(useAttentionSummary).mockReturnValue({
      terminalApprovals: [],
      summary: { needsYou: 2, finished: 0 },
      stale: false,
      loading: false,
    });
    vi.mocked(useLoopRequestAttention).mockReturnValue({
      pendingCount: 4,
      items: [
        {
          request: pendingAskRequest,
          workspaceId: "ws_alpha",
          workspaceLabel: "alpha",
          stale: false,
        },
      ],
      disconnected: true,
      loading: false,
    });
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.badges).toMatchObject({ sessions: 2, loops: 4 });
    expect(result.current.notificationCount).toBe(0);
    expect(result.current.loopRequestsDisconnected).toBe(false);
    expect(result.current.sections.needsYou).toEqual([]);
  });

  it("Should preserve an exact terminal approval total beyond any rich session page", () => {
    terminalMetadata = { facets: { terminal_approvals: 237 } };
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    expect(result.current.badges.terminal).toBe(237);
    expect(vi.mocked(useSessionCatalog)).toHaveBeenCalledTimes(1);
    expect(filtersForCall(MODAL_CALL).attention).toBeUndefined();
    expect(filtersForCall(MODAL_CALL).badge).toBeUndefined();
  });

  // Invariant: live catalog wakes are the sole shared attention-summary refresh owner;
  // disconnected polling still refreshes the exact projection and backs off errors.
  // Layer: OS attention/query integration. Canonical suite: this existing hook suite.
  it("Should refresh the shared summary on live wakes without a second poll and retain fallback", async () => {
    vi.useFakeTimers();
    realSummaryQueries = true;
    const actual = await vi.importActual<typeof import("../use-attention-summary")>(
      "../use-attention-summary"
    );
    vi.mocked(useAttentionSummary).mockImplementation(actual.useAttentionSummary);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.mocked(fetchSessionAttentionSummary).mockResolvedValue({
      needs_you: 0,
      finished: 0,
      by_workspace: [],
      working_profile_ids: ["profile-work"],
      terminal_approvals: [{ workspace_id: workspace.id, profile_id: "profile-work", count: 1 }],
    });
    let status: SessionCatalogStreamStatus = "live";
    const { result, rerender, unmount } = renderHook(
      () => useOsAttention(workspace, status, false),
      client
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(1);
    expect(result.current.badges.terminal).toBe(1);
    expect(result.current.workingProfileIds).toEqual(["profile-work"]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(1);
    vi.mocked(fetchSessionAttentionSummary).mockResolvedValue({
      needs_you: 0,
      finished: 0,
      by_workspace: [],
      working_profile_ids: [],
      terminal_approvals: [{ workspace_id: workspace.id, profile_id: "profile-work", count: 2 }],
    });
    await act(async () => {
      await client.invalidateQueries({
        queryKey: sessionAttentionSummaryOptions().queryKey,
        exact: true,
      });
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(2);
    expect(result.current.badges.terminal).toBe(2);
    expect(result.current.workingProfileIds).toEqual([]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(2);
    status = "stale";
    rerender();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_001);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(3);
    vi.mocked(fetchSessionAttentionSummary).mockRejectedValue(new Error("summary unavailable"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_001);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(4);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(29_000);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(4);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_001);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(5);
    unmount();
    client.clear();
  });

  // Invariant: a failed summary read recovers in a quiet live workspace
  // without polling healthy siblings or requiring another lifecycle event.
  // Layer: OS attention/query integration; canonical suite: this hook suite.
  it("Should recover a failed summary read after quiet live-stream backoff", async () => {
    vi.useFakeTimers();
    realSummaryQueries = true;
    const actual = await vi.importActual<typeof import("../use-attention-summary")>(
      "../use-attention-summary"
    );
    vi.mocked(useAttentionSummary).mockImplementation(actual.useAttentionSummary);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.mocked(fetchSessionAttentionSummary).mockRejectedValue(new Error("summary unavailable"));
    const { result, unmount } = renderHook(() => useOsAttention(workspace, "live", false), client);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(1);
    expect(result.current.badges.terminal).toBeUndefined();
    vi.mocked(fetchSessionAttentionSummary).mockResolvedValue({
      needs_you: 0,
      finished: 0,
      by_workspace: [],
      terminal_approvals: [{ workspace_id: workspace.id, profile_id: "profile-work", count: 3 }],
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(29_000);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_001);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(2);
    expect(result.current.badges.terminal).toBe(3);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_000);
    });
    expect(fetchSessionAttentionSummary).toHaveBeenCalledTimes(2);
    unmount();
    client.clear();
  });

  it("Should scope terminal approval metadata to the destination profile even in aggregate view", () => {
    vi.mocked(useProfileReadScope).mockReturnValue({
      destination: "work",
      destinationOwner: { id: "profile-work" },
      aggregate: true,
      params: { all_profiles: true },
    } as never);
    vi.mocked(useAttentionSummary).mockReturnValue({
      summary: { needsYou: 300, finished: 0 },
      stale: false,
      loading: false,
      terminalApprovals: [
        { workspace_id: workspace.id, profile_id: "profile-work", count: 7 },
        { workspace_id: workspace.id, profile_id: "profile-other", count: 100 },
        { workspace_id: "ws-other", profile_id: "profile-work", count: 200 },
      ],
    });
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    expect(result.current.badges.terminal).toBe(7);
    expect(
      vi.mocked(useQuery).mock.calls.some(([options]) => options.queryKey?.includes("facets"))
    ).toBe(false);
  });

  it("Should hide a stale terminal projection without borrowing a rich page count", () => {
    terminalMetadata = undefined;
    terminalMetadataError = true;
    vi.mocked(useSessionCatalog).mockReturnValue(
      sessionsQuery({ data: [waitingSession("unrelated")] })
    );
    const { result } = renderHook(() => useOsAttention(workspace, "live", false));
    expect(result.current.badges.terminal).toBeUndefined();
  });

  it("Should select User approvals without including project approvals", () => {
    vi.mocked(useActiveWorkspace).mockReturnValue({
      dataScope: { kind: "user" },
      activeWorkspaceId: null,
      workspaces: [workspace],
    } as never);
    vi.mocked(useAttentionSummary).mockReturnValue({
      summary: { needsYou: 104, finished: 0 },
      stale: false,
      loading: false,
      terminalApprovals: [
        { workspace_id: "", profile_id: "profile-work", count: 4 },
        { workspace_id: workspace.id, profile_id: "profile-work", count: 100 },
      ],
    });
    const { result } = renderHook(() => useOsAttention(null, "live", false));
    expect(result.current.badges.terminal).toBe(4);
  });

  it("Should preserve terminal source badges after all notifications are acknowledged", () => {
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));
    vi.mocked(useQuery).mockReturnValue({
      data: {
        pending: [
          {
            id: "req-3f8a",
            terminal_id: "term-9cd7e14b2a66",
            profile_id: "profile-work",
            profile_name: "work",
            reason: "I need the staging database password",
            prompt_excerpt: "Password for user atlas:",
            redacted: true,
            requested_at: "2026-08-25T12:44:00Z",
            requester: { kind: "agent", id: "claude-code" },
          },
        ],
        resolved: [],
      },
      isError: false,
      isLoading: false,
    } as never);

    const { result } = renderHook(() => useOsAttention(workspace, "live", false));

    expect(result.current.badges.terminal).toBe(1);
    expect(result.current.notificationCount).toBe(0);
    expect(result.current.sections.needsYou).toEqual([]);
  });

  it("Should keep a healthy terminal count when the session stream is stale", () => {
    vi.mocked(useAttentionSummary).mockReturnValue({
      terminalApprovals: [],
      summary: { needsYou: 3, finished: 0 },
      stale: true,
      loading: false,
    });
    vi.mocked(useSessionCatalog).mockReturnValue(sessionsQuery({ data: [] }));
    vi.mocked(useQuery).mockReturnValue({
      data: {
        pending: [
          {
            id: "req-3f8a",
            terminal_id: "term-9cd7e14b2a66",
            profile_id: "profile-work",
            profile_name: "work",
            reason: "I need the staging database password",
            prompt_excerpt: "Password for user atlas:",
            redacted: true,
            requested_at: "2026-08-25T12:44:00Z",
            requester: { kind: "agent", id: "claude-code" },
          },
        ],
        resolved: [],
      },
      isError: false,
      isLoading: false,
    } as never);

    const { result } = renderHook(() => useOsAttention(workspace, "stale", false));

    expect(result.current.badges.sessions).toBeUndefined();
    expect(result.current.badges.terminal).toBe(1);
    expect(result.current.notificationCount).toBe(0);
  });
});
