// Suite: home needs-you projection, hook, and attention zone
// Invariant: Needs you merges sessions, Loop requests, deduplicated Loop attention/quarantined
// nodes, and retired safety hooks using exact server totals; quarantined nodes use "Needs a
// decision" warning copy and gate watch-amend retries; Clear all skips safety hooks and hides
// when nothing clearable remains.
// Boundary IN: projectHomeNeedsYouItems, useHomeNeedsYou, and HomeAttentionZone.
// Boundary OUT: mutation store lifecycle (use-home-attention-actions.test.tsx).
import { QueryClient, QueryClientProvider, queryOptions } from "@tanstack/react-query";
import { fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LoopRequest, LoopRequestListResult } from "@/systems/loops";
import type { AttentionNotification, AttentionNotifications } from "@/systems/notifications";
import type { SessionPayload } from "@/systems/session";

import type { HomeAttentionActions } from "../hooks/use-home-attention-actions";
import type { HomeScope } from "../lib/home-scope";
import type {
  HomeLoopAttentionNode,
  HomeLoopAttentionNodesResponse,
  HomeNeedsYouModel,
} from "../types";

const useSessions = vi.fn();
const fetchLoopRequests = vi.fn<() => Promise<LoopRequestListResult>>();
const listHomeAttentionLoopNodes = vi.fn<() => Promise<HomeLoopAttentionNodesResponse>>();
const fetchBellNotifications = vi.fn<() => Promise<AttentionNotifications>>();

vi.mock("@tanstack/react-router", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...actual,
    Link: ({ to, params, search, children, ...props }: Record<string, unknown>) => {
      let href = typeof to === "string" ? to : "#";
      if (params && typeof params === "object") {
        for (const [key, value] of Object.entries(params as Record<string, string>)) {
          href = href.replace(`$${key}`, value);
        }
      }
      if (search && typeof search === "object" && "workspace" in search) {
        const ws = (search as { workspace?: string }).workspace;
        if (ws) href = `${href}?workspace=${encodeURIComponent(ws)}`;
      }
      return (
        <a href={href} {...(props as Record<string, unknown>)}>
          {children as React.ReactNode}
        </a>
      );
    },
  };
});

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      aggregate: false,
      destination: "default",
      params: { profile: "default" } as const,
    }),
  };
});

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>();
  return {
    ...actual,
    useSessions: (...args: unknown[]) => useSessions(...args),
  };
});

vi.mock("@/systems/loops/lib/query-options", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/loops/lib/query-options")>();
  return {
    ...actual,
    loopRequestAttentionOptions: (_target: unknown, _scope: unknown, enabled = true) =>
      queryOptions({
        queryKey: ["test", "loop-requests-attention"],
        queryFn: () => fetchLoopRequests(),
        enabled,
      }),
  };
});

vi.mock("@/systems/notifications/lib/query-options", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/notifications/lib/query-options")>();
  return {
    ...actual,
    attentionNotificationsOptions: (profile: string) =>
      queryOptions({
        queryKey: ["test", "bell-notifications", profile],
        queryFn: () => fetchBellNotifications(),
      }),
  };
});

vi.mock("../adapters/home-summary-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../adapters/home-summary-api")>();
  return {
    ...actual,
    listHomeAttentionLoopNodes: (...args: unknown[]) => {
      void args;
      return listHomeAttentionLoopNodes();
    },
  };
});

import { HomeAttentionZone } from "../components/home-attention-zone";
import { useHomeNeedsYou } from "../hooks/use-home-needs-you";
import { hasClearableNeedsYouItems, projectHomeNeedsYouItems } from "../lib/home-needs-you";

const allProjectsScope: HomeScope = {
  dataScope: { kind: "all" },
  workspaceParam: "",
  loopTarget: { kind: "aggregate", params: { all_workspaces: true } },
  summaryScope: { all_workspaces: true },
  overview: { allWorkspaces: true },
};

const workspaceNames = new Map([
  ["ws-a", "compozy"],
  ["ws-b", "docs"],
]);

function wrapper() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

function makeSession(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    id: "sess-1",
    agent_name: "coder",
    name: "Refactor API",
    badge: "waiting-for-input",
    workspace_id: "ws-a",
    pending_interactions: [],
    updated_at: "2026-07-24T10:00:00Z",
    attention_changed_at: "2026-07-24T10:05:00Z",
    ...overrides,
  } as SessionPayload;
}

function makeLoopRequest(overrides: Partial<LoopRequest> = {}): LoopRequest {
  return {
    agents: "reviewer",
    context: {},
    decisions: ["approve", "reject"],
    generation: 1,
    item_index: 0,
    kind: "review",
    loop_name: "Release readiness",
    loop_run_id: "lr-10",
    node_id: "approve_release",
    opened_at: "2026-07-24T10:10:00Z",
    profile_id: "default",
    prompt: "Approve release v1.8.0?",
    state: "pending",
    workspace_id: "ws-a",
    ...overrides,
  };
}

function makeLoopNode(overrides: Partial<HomeLoopAttentionNode> = {}): HomeLoopAttentionNode {
  return {
    generation: 1,
    item_index: 0,
    loop_name: "Nightly triage",
    loop_run_id: "lr-20",
    node_id: "triage_watch",
    state: "quarantined",
    state_at: "2026-07-24T10:15:00Z",
    workspace_id: "ws-b",
    control: {
      death_resume_streak: 0,
      loop_run_id: "lr-20",
      node_id: "triage_watch",
      paused: false,
      quarantined: true,
      quarantined_at: "2026-07-24T10:15:00Z",
      quarantine_entry: { reason: "retired_task_gate", episodes: [] },
      revision: 1,
      updated_at: "2026-07-24T10:15:00Z",
    },
    ...overrides,
  };
}

function makeBellNotification(
  overrides: Partial<AttentionNotification> = {}
): AttentionNotification {
  return {
    detail: "Waiting for your answer",
    finished: false,
    generation: 0,
    id: "occ-sess-1",
    item_index: 0,
    kind: "session",
    occurred_at: "2026-07-24T10:05:00Z",
    redacted: false,
    source_id: "sess-1",
    title: "Refactor API",
    workspace_id: "ws-a",
    workspace_label: "compozy",
    ...overrides,
  };
}

function makeActions(overrides: Partial<HomeAttentionActions> = {}): HomeAttentionActions {
  return {
    resolvedById: {},
    acknowledgementPending: false,
    acknowledgementError: null,
    onAcknowledge: vi.fn(),
    pendingIds: new Set(),
    onRetryNode: vi.fn(),
    ...overrides,
  };
}

describe("projectHomeNeedsYouItems", () => {
  it("Should deduplicate Loop nodes covered by pending requests and gate watch-amend retries", () => {
    const request = makeLoopRequest({
      loop_run_id: "lr-10",
      node_id: "approve_release",
      item_index: 0,
      workspace_id: "ws-a",
    });
    const duplicateNode = makeLoopNode({
      loop_run_id: "lr-10",
      node_id: "approve_release",
      item_index: 0,
      workspace_id: "ws-a",
      state: "waiting",
      control: {
        death_resume_streak: 0,
        loop_run_id: "lr-10",
        node_id: "approve_release",
        paused: false,
        quarantined: false,
        revision: 1,
        updated_at: "2026-07-24T10:10:00Z",
      },
    });
    const watchUnamended = makeLoopNode({
      loop_run_id: "lr-21",
      node_id: "watch_task_done",
      workspace_id: "",
      control: {
        death_resume_streak: 0,
        loop_run_id: "lr-21",
        node_id: "watch_task_done",
        paused: false,
        quarantined: true,
        quarantined_at: "2026-07-24T10:20:00Z",
        quarantine_entry: { reason: "retired_watch_event", episodes: [] },
        revision: 1,
        updated_at: "2026-07-24T10:20:00Z",
      },
    });
    const watchAmended = makeLoopNode({
      loop_run_id: "lr-22",
      node_id: "watch_filter",
      workspace_id: "",
      control: {
        death_resume_streak: 0,
        loop_run_id: "lr-22",
        node_id: "watch_filter",
        paused: false,
        quarantined: true,
        quarantined_at: "2026-07-24T10:22:00Z",
        quarantine_entry: {
          reason: "retired_watch_field",
          episodes: [],
          watch_amendment: { events: [{ event: "loop.execution.finished" }] },
        },
        revision: 2,
        updated_at: "2026-07-24T10:22:00Z",
      },
    });
    const safetyHook = makeBellNotification({
      id: "occ-safety-1",
      kind: "retired-hook",
      source_id: "retired_pre_claim_hook",
      title: "Safety hook retired: task.run.pre_claim",
      detail: "1 retired task.run.pre_claim safety hook no longer runs.",
      workspace_id: "",
      workspace_label: "User",
      occurred_at: "2026-07-24T10:25:00Z",
    });

    const result = projectHomeNeedsYouItems({
      sessions: [makeSession()],
      loopRequests: [request],
      loopNodes: [duplicateNode, watchUnamended, watchAmended],
      bellItems: [makeBellNotification(), safetyHook],
      allProjects: true,
      fallbackWorkspaceId: "",
      workspaceNames,
    });

    expect(result.uniqueLoopNodeCount).toBe(2);
    expect(result.safetyHookCount).toBe(1);
    expect(result.items.map(item => item.kind)).toEqual([
      "safety_hook",
      "loop_quarantined",
      "loop_quarantined",
      "loop_review",
      "session_question",
    ]);

    const unamendedItem = result.items.find(item => item.id.includes("lr-21"));
    expect(unamendedItem?.actionLabel).toBe("Open");
    expect(unamendedItem?.retryTarget).toBeUndefined();
    expect(unamendedItem?.sentence).toContain("change its retired watch event first");

    const amendedItem = result.items.find(item => item.id.includes("lr-22"));
    expect(amendedItem?.actionLabel).toBe("Retry");
    // User-scope Loop nodes resolve to "@user" so requeue always gets a valid path segment.
    expect(amendedItem?.retryTarget).toEqual({
      workspaceId: "@user",
      runId: "lr-22",
      nodeId: "watch_filter",
      itemIndex: 0,
    });

    const safetyItem = result.items.find(item => item.kind === "safety_hook");
    expect(safetyItem?.canMarkRead).toBe(true);
    expect(safetyItem?.skipsClearAll).toBe(true);
  });

  it("Should report non-clearable when only safety hooks and Loop items remain", () => {
    const projected = projectHomeNeedsYouItems({
      sessions: [],
      loopRequests: [makeLoopRequest()],
      loopNodes: [makeLoopNode()],
      bellItems: [
        makeBellNotification({
          id: "occ-safety-1",
          kind: "retired-hook",
          source_id: "retired_pre_claim_hook",
          title: "Safety hook retired: task.run.pre_claim",
        }),
      ],
      allProjects: true,
      fallbackWorkspaceId: "",
      workspaceNames,
    });

    expect(hasClearableNeedsYouItems(projected.items)).toBe(false);
  });
});

describe("useHomeNeedsYou", () => {
  beforeEach(() => {
    useSessions.mockReset();
    fetchLoopRequests.mockReset();
    listHomeAttentionLoopNodes.mockReset();
    fetchBellNotifications.mockReset();

    useSessions.mockReturnValue({
      data: [makeSession()],
      total: 4,
      isLoading: false,
      isError: false,
    });
    fetchLoopRequests.mockResolvedValue({
      items: [makeLoopRequest()],
      aggregates: { pending: 3 },
      next_cursor: "",
    });
    listHomeAttentionLoopNodes.mockResolvedValue({
      items: [makeLoopNode()],
      next_cursor: "cursor-next",
    });
    fetchBellNotifications.mockResolvedValue({
      items: [
        makeBellNotification(),
        makeBellNotification({
          id: "occ-safety-1",
          kind: "retired-hook",
          source_id: "retired_pre_claim_hook",
          title: "Safety hook retired: task.run.pre_claim",
          workspace_id: "",
        }),
      ],
      snapshot: "bell-snap-42",
      total: 2,
      needs_you: 2,
      finished: 0,
    });
  });

  it("Should sum exact server totals (sessions + pending requests + unique nodes + safety hooks) and flag next_cursor", async () => {
    const { result } = renderHook(() => useHomeNeedsYou(allProjectsScope, true, workspaceNames), {
      wrapper: wrapper(),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("ready");
      expect(result.current.snapshot).toBe("bell-snap-42");
    });

    // 4 sessions (server total) + 3 pending requests (aggregates.pending) + 1 unique node + 1 safety hook = 9
    expect(result.current.total).toBe(9);
    expect(result.current.hasMoreTotal).toBe(true);
    expect(result.current.items).toHaveLength(4);
  });

  it("Should return partial when one source fails while another still provides items", async () => {
    listHomeAttentionLoopNodes.mockRejectedValue(new Error("loop nodes offline"));

    const { result } = renderHook(() => useHomeNeedsYou(allProjectsScope, true, workspaceNames), {
      wrapper: wrapper(),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("partial");
    });

    expect(result.current.errorMessage).toBe("loop nodes offline");
    expect(result.current.items.length).toBeGreaterThan(0);
    expect(result.current.hasMoreTotal).toBe(false);
  });
});

describe("HomeAttentionZone", () => {
  it("Should render Needs a decision amber pill and inline Retry for retryable quarantined nodes, and hide Clear all when only safety hook and Loop items remain", () => {
    const projected = projectHomeNeedsYouItems({
      sessions: [],
      loopRequests: [makeLoopRequest()],
      loopNodes: [makeLoopNode()],
      bellItems: [
        makeBellNotification({
          id: "occ-safety-1",
          kind: "retired-hook",
          source_id: "retired_pre_claim_hook",
          title: "Safety hook retired: task.run.pre_claim",
        }),
      ],
      allProjects: true,
      fallbackWorkspaceId: "",
      workspaceNames,
    });
    const actions = makeActions();
    const needsYou: HomeNeedsYouModel = {
      items: projected.items,
      total: 3,
      hasMoreTotal: true,
      snapshot: "bell-snap-1",
      status: "ready",
      errorMessage: null,
    };

    render(
      <HomeAttentionZone
        actions={actions}
        bindItemsToOwner
        needsYou={needsYou}
        notificationScope={{ profile: "default", receipt_profile: "default", surface: "bell" }}
        scopeLabel="All projects"
      />
    );

    expect(screen.getByText("3+")).toBeInTheDocument();
    expect(screen.getByText("Needs a decision")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Clear all/i })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open" })).toHaveAttribute(
      "href",
      "/loop-runs/lr-20?workspace=ws-b"
    );

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(actions.onRetryNode).toHaveBeenCalledWith(
      expect.stringContaining("lr-20"),
      expect.objectContaining({ workspaceId: "ws-b", runId: "lr-20", nodeId: "triage_watch" })
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Mark Safety hook retired: task.run.pre_claim as read" })
    );
    expect(actions.onAcknowledge).toHaveBeenCalledWith("occ-safety-1");
  });

  it("Should show Clear all when a clearable session notification exists", () => {
    const projected = projectHomeNeedsYouItems({
      sessions: [makeSession()],
      loopRequests: [],
      loopNodes: [],
      bellItems: [makeBellNotification()],
      allProjects: false,
      fallbackWorkspaceId: "ws-a",
      workspaceNames,
    });
    const actions = makeActions();

    render(
      <HomeAttentionZone
        actions={actions}
        needsYou={{
          items: projected.items,
          total: 1,
          hasMoreTotal: false,
          snapshot: "bell-snap-1",
          status: "ready",
          errorMessage: null,
        }}
        notificationScope={{ profile: "default", receipt_profile: "default", surface: "bell" }}
        scopeLabel="compozy"
      />
    );

    const clearAll = screen.getByRole("button", { name: "Clear all notifications in compozy" });
    fireEvent.click(clearAll);
    expect(actions.onAcknowledge).toHaveBeenCalledWith();
  });

  it("Should return nothing when empty and ready, and show an error panel when empty and failed", () => {
    const actions = makeActions();
    const { container, rerender } = render(
      <HomeAttentionZone
        actions={actions}
        needsYou={{
          items: [],
          total: 0,
          hasMoreTotal: false,
          status: "ready",
          errorMessage: null,
        }}
      />
    );
    expect(container.firstChild).toBeNull();

    rerender(
      <HomeAttentionZone
        actions={actions}
        needsYou={{
          items: [],
          total: 0,
          hasMoreTotal: false,
          status: "error",
          errorMessage: "Loop requests unavailable",
        }}
      />
    );
    expect(screen.getByText("Couldn't load items needing you")).toBeInTheDocument();
    expect(screen.getByText("Loop requests unavailable")).toBeInTheDocument();
  });
});
