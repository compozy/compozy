import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const useSessions = vi.fn();
const useLoopRunsList = vi.fn();

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>();
  return {
    ...actual,
    useSessions: (...args: unknown[]) => useSessions(...args),
  };
});

vi.mock("@/systems/loops/hooks/use-loops", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/loops/hooks/use-loops")>();
  return {
    ...actual,
    useLoopRunsList: (...args: unknown[]) => useLoopRunsList(...args),
  };
});

import { useHomeWorkingNow } from "../hooks/use-home-working-now";
import type { HomeScope } from "../lib/home-scope";

const allProjectsScope: HomeScope = {
  dataScope: { kind: "all" },
  workspaceParam: "",
  loopTarget: { kind: "aggregate", params: { all_workspaces: true } },
  summaryScope: { all_workspaces: true },
  overview: { allWorkspaces: true },
};

function wrapper() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

function makeLoopRun(overrides: Record<string, unknown> = {}) {
  return {
    id: "lr-1",
    loop_name: "Nightly triage",
    status: "running",
    generation: 2,
    workspace_id: "ws-b",
    started_at: "2026-07-24T00:00:00Z",
    created_at: "2026-07-24T00:00:00Z",
    progress: { round: 2, steps_done: 3, steps_total: 8 },
    ...overrides,
  };
}

describe("useHomeWorkingNow", () => {
  beforeEach(() => {
    useSessions.mockReset();
    useLoopRunsList.mockReset();
  });

  it("Should read exact server totals from sessions and live Loop runs, never page lengths", () => {
    useSessions.mockReturnValue({
      data: [
        {
          id: "sess-1",
          agent_name: "coder",
          name: "Coder",
          created_at: "2026-07-24T00:00:00Z",
          activity: undefined,
        },
      ],
      total: 14,
      dataUpdatedAt: Date.parse("2026-07-24T00:05:00Z"),
      isLoading: false,
      isError: false,
    });
    useLoopRunsList.mockReturnValue({
      data: {
        runs: [
          makeLoopRun({ id: "lr-1", loop_name: "Nightly triage", status: "running" }),
          makeLoopRun({
            id: "lr-2",
            loop_name: "Release checks",
            status: "needs-approval",
            progress: { round: 1, steps_done: 2, steps_total: 6 },
          }),
        ],
        aggregates: { live: 9, total: 20, failed: 1, succeeded: 10, terminal: 11, historical: 0 },
      },
      dataUpdatedAt: Date.parse("2026-07-24T00:05:00Z"),
      isLoading: false,
      isError: false,
    });

    const { result } = renderHook(() => useHomeWorkingNow(allProjectsScope, true), {
      wrapper: wrapper(),
    });
    const model = result.current;

    expect(model.sessions.map(card => card.key)).toEqual(["session:sess-1"]);
    expect(model.loops.map(card => card.key)).toEqual(["loop:lr-1", "loop:lr-2"]);
    expect(model.cards.map(card => card.key)).toEqual(["session:sess-1", "loop:lr-1", "loop:lr-2"]);
    expect(model.sessionCount).toBe(14);
    expect(model.loopCount).toBe(9);
    expect(model.total).toBe(23);
    expect(model.loops[0]).toMatchObject({
      kind: "loop_run",
      title: "Nightly triage",
      subtitle: "Round 2 · 3 of 8 steps",
      loopStatus: "running",
      stepsDone: 3,
      stepsTotal: 8,
    });
    expect(model.loops[1]).toMatchObject({
      kind: "loop_run",
      title: "Release checks",
      subtitle: "Waiting on you · 2 of 6 steps",
      loopStatus: "waiting",
    });
    expect(model).toMatchObject({ sessionsKnown: true, loopsKnown: true });
    expect(model.status).toBe("ready");
    expect(model.errorMessage).toBeNull();
  });

  it("Should badge each session and Loop card with its project under All projects", () => {
    useSessions.mockReturnValue({
      data: [
        {
          id: "sess-1",
          agent_name: "coder",
          name: "Coder",
          workspace_id: "ws-b",
          created_at: "2026-07-24T00:00:00Z",
          activity: undefined,
        },
      ],
      total: 1,
      dataUpdatedAt: Date.parse("2026-07-24T00:05:00Z"),
      isLoading: false,
      isError: false,
    });
    useLoopRunsList.mockReturnValue({
      data: {
        runs: [makeLoopRun({ id: "lr-user", loop_name: "User loop", workspace_id: "" })],
        aggregates: { live: 1, total: 1, failed: 0, succeeded: 0, terminal: 0, historical: 0 },
      },
      dataUpdatedAt: Date.parse("2026-07-24T00:05:00Z"),
      isLoading: false,
      isError: false,
    });

    const names = new Map([["ws-b", "Beta"]]);
    const { result } = renderHook(() => useHomeWorkingNow(allProjectsScope, true, names), {
      wrapper: wrapper(),
    });

    expect(useLoopRunsList).toHaveBeenLastCalledWith(
      { kind: "aggregate", params: { all_workspaces: true } },
      { live: true, limit: 6 },
      true
    );
    expect(result.current.cards.map(card => card.project)).toEqual([
      { badge: expect.objectContaining({ kind: "project", name: "Beta" }), binding: "ws-b" },
      { badge: { kind: "user", name: "User" }, binding: "@user" },
    ]);

    const { result: focused } = renderHook(
      () =>
        useHomeWorkingNow(
          {
            dataScope: { kind: "project", workspaceId: "ws-b" },
            workspaceParam: "ws-b",
            loopTarget: { kind: "workspace", workspaceId: "ws-b" },
            summaryScope: { workspace_id: ["ws-b"] },
            overview: { workspace: "ws-b" },
          },
          true,
          names
        ),
      { wrapper: wrapper() }
    );
    expect(focused.current.cards.every(card => card.project === undefined)).toBe(true);
  });

  it("Should surface an error when one source fails and no cards loaded, and retry both reads", () => {
    const refetchSessions = vi.fn();
    const refetchLoopRuns = vi.fn();
    useSessions.mockReturnValue({
      data: undefined,
      total: 0,
      isLoading: false,
      isError: true,
      error: new Error("sessions endpoint unreachable"),
      refetch: refetchSessions,
    });
    useLoopRunsList.mockReturnValue({
      data: {
        runs: [],
        aggregates: { live: 0, total: 0, failed: 0, succeeded: 0, terminal: 0, historical: 0 },
      },
      isLoading: false,
      isError: false,
      error: null,
      refetch: refetchLoopRuns,
    });

    const { result } = renderHook(() => useHomeWorkingNow(allProjectsScope, true), {
      wrapper: wrapper(),
    });

    expect(result.current.cards).toHaveLength(0);
    expect(result.current.status).toBe("error");
    expect(result.current.errorMessage).toBe("sessions endpoint unreachable");
    expect(result.current).toMatchObject({ sessionsKnown: false, loopsKnown: true });

    result.current.retry();
    expect(refetchSessions).toHaveBeenCalledTimes(1);
    expect(refetchLoopRuns).toHaveBeenCalledTimes(1);
  });

  it("Should stay partial when Loops fail while live sessions loaded", () => {
    useSessions.mockReturnValue({
      data: [
        {
          id: "sess-1",
          agent_name: "coder",
          name: "Coder",
          created_at: "2026-07-24T00:00:00Z",
          activity: undefined,
        },
      ],
      total: 1,
      isLoading: false,
      isError: false,
      error: null,
    });
    useLoopRunsList.mockReturnValue({
      data: undefined,
      isLoading: false,
      isError: true,
      error: new Error("loop runs unavailable"),
    });

    const { result } = renderHook(() => useHomeWorkingNow(allProjectsScope, true), {
      wrapper: wrapper(),
    });

    expect(result.current.cards.map(card => card.key)).toEqual(["session:sess-1"]);
    expect(result.current.loopCount).toBe(0);
    expect(result.current).toMatchObject({ sessionsKnown: true, loopsKnown: false });
    expect(result.current.status).toBe("partial");
    expect(result.current.errorMessage).toBe("loop runs unavailable");
  });

  it("Should stay loading while a source is in flight with nothing loaded yet", () => {
    useSessions.mockReturnValue({
      data: undefined,
      total: 0,
      isLoading: true,
      isError: false,
      error: null,
    });
    useLoopRunsList.mockReturnValue({
      data: undefined,
      isLoading: false,
      isError: false,
      error: null,
    });

    const { result } = renderHook(() => useHomeWorkingNow(allProjectsScope, true), {
      wrapper: wrapper(),
    });

    expect(result.current.cards).toHaveLength(0);
    expect(result.current.status).toBe("loading");
    expect(result.current.errorMessage).toBeNull();
  });

  it("Should keep both sources disabled until the scope is settled", () => {
    useSessions.mockReturnValue({
      data: [],
      total: 0,
      isLoading: false,
      isError: false,
      error: null,
    });
    useLoopRunsList.mockReturnValue({
      data: undefined,
      isLoading: false,
      isError: false,
      error: null,
    });

    renderHook(() => useHomeWorkingNow(allProjectsScope, false), { wrapper: wrapper() });

    expect(useSessions).toHaveBeenCalledWith(null, expect.objectContaining({ enabled: false }));
    expect(useLoopRunsList).toHaveBeenCalledWith(
      allProjectsScope.loopTarget,
      { live: true, limit: 6 },
      false
    );
  });
});
