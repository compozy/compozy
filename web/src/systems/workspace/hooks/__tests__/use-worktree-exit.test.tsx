// Suite: worktree exit reads, actions, and operation reports
// Invariant: a settled exit-plan read rereads the worktree status key once, because the daemon
// persisted a fresh status for that read without announcing it on the stream; the plan read never
// rereads itself, so the strip follows the plan without a read loop. A stored operation that the
// stream replays never reads as one that happens now. Owning layer: workspace exit hooks. Canonical
// suite: this hook test.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { workspaceKeys } from "../../lib/query-keys";
import type { WorktreeExitEventName } from "../../lib/worktree-events";
import {
  currentWorktreeExitProgress,
  WORKTREE_EXIT_OBSERVE_MS,
} from "../../lib/worktree-exit-progress";
import type { WorktreeExitPlanPayload } from "../../types";
import { useRunWorktreeExitAction, useWorktreeExitPlan } from "../use-worktree-exit";
import { useWorktreeExitLadder } from "../use-worktree-exit-ladder";

const mocks = vi.hoisted(() => ({
  fetchWorktreeExitPlan: vi.fn(),
  runWorktreeExitAction: vi.fn(),
}));

vi.mock("../../adapters/worktree-exit-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/worktree-exit-api")>()),
  fetchWorktreeExitPlan: mocks.fetchWorktreeExitPlan,
  runWorktreeExitAction: mocks.runWorktreeExitAction,
}));

const WORKSPACE_ID = "ws-a";
const WORKTREE_ID = "wt-a";
const PLAN = { worktree_id: WORKTREE_ID, actions: [] } as unknown as WorktreeExitPlanPayload;
/** The suite runs under turbo alongside lint and typecheck, so settles wait longer than the default. */
const SETTLE = { timeout: 5_000 };

function setup(cachedPlan?: WorktreeExitPlanPayload) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: cachedPlan ? 60_000 : 0 } },
  });
  if (cachedPlan) {
    queryClient.setQueryData(workspaceKeys.worktreeExit(WORKSPACE_ID, WORKTREE_ID), cachedPlan);
  }
  const invalidate = vi.spyOn(queryClient, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const view = renderHook(() => useWorktreeExitPlan(WORKSPACE_ID, WORKTREE_ID), { wrapper });
  return { invalidate, view };
}

describe("useWorktreeExitPlan", () => {
  it("Should reread the status key once after each settled plan read and never the plan itself", async () => {
    mocks.fetchWorktreeExitPlan.mockResolvedValue(PLAN);
    const { invalidate, view } = setup();

    await waitFor(() => expect(view.result.current.data).toBe(PLAN), SETTLE);
    await act(async () => {});
    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(1), SETTLE);
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: workspaceKeys.worktreeStatus(WORKSPACE_ID, WORKTREE_ID),
      exact: true,
    });
    expect(mocks.fetchWorktreeExitPlan).toHaveBeenCalledTimes(1);

    await act(async () => {
      await view.result.current.refetch();
    });
    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(2), SETTLE);
    expect(mocks.fetchWorktreeExitPlan).toHaveBeenCalledTimes(2);
  });

  it("Should reread the status key after a plan read that fails", async () => {
    mocks.fetchWorktreeExitPlan.mockRejectedValue(new Error("plan read failed"));
    const { invalidate, view } = setup();

    await waitFor(() => expect(view.result.current.isError).toBe(true), SETTLE);
    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(1), SETTLE);
  });

  it("Should not reread the status key for a plan already cached at mount", async () => {
    mocks.fetchWorktreeExitPlan.mockClear();
    const { invalidate, view } = setup(PLAN);

    expect(view.result.current.data).toBe(PLAN);
    await act(async () => {});
    expect(invalidate).not.toHaveBeenCalled();
  });
});

describe("useRunWorktreeExitAction", () => {
  it("Should reread the exit scope when the daemon refuses the action", async () => {
    mocks.runWorktreeExitAction.mockRejectedValue(new Error("action refused"));
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    const view = renderHook(() => useRunWorktreeExitAction(WORKSPACE_ID, WORKTREE_ID), {
      wrapper,
    });

    await act(async () => {
      await view.result.current.mutateAsync({} as never).catch(() => undefined);
    });
    await waitFor(
      () =>
        expect(invalidate).toHaveBeenCalledWith({
          queryKey: workspaceKeys.worktreeExit(WORKSPACE_ID, WORKTREE_ID),
          exact: true,
        }),
      SETTLE
    );
  });

  it("Should forget the started operation when the surface moves to another worktree", async () => {
    mocks.runWorktreeExitAction.mockResolvedValue("op-1");
    const queryClient = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    const view = renderHook(
      ({ worktreeID }) => useRunWorktreeExitAction(WORKSPACE_ID, worktreeID),
      {
        wrapper,
        initialProps: { worktreeID: WORKTREE_ID },
      }
    );
    await act(async () => {
      await view.result.current.mutateAsync({ action: "push" });
    });
    await waitFor(() => expect(view.result.current.data).toBe("op-1"), SETTLE);

    view.rerender({ worktreeID: "wt-b" });
    await waitFor(() => expect(view.result.current.data).toBeUndefined(), SETTLE);
  });
});

describe("useWorktreeExitLadder", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    mocks.fetchWorktreeExitPlan.mockReturnValue(new Promise(() => {}));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  function followStream() {
    const stream = Object.assign(new EventTarget(), { close: () => undefined });
    const eventSourceFactory = () => stream;
    const queryClient = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    const view = renderHook(
      ({ worktreeID }) => useWorktreeExitLadder(WORKSPACE_ID, worktreeID, { eventSourceFactory }),
      { wrapper, initialProps: { worktreeID: WORKTREE_ID } }
    );
    const emit = (name: WorktreeExitEventName, operationID = "op-1") => {
      const data = JSON.stringify({ op_id: operationID, action: "push", phases: ["push"] });
      stream.dispatchEvent(new MessageEvent(name, { data }));
    };
    const report = (startedOperationID?: string) =>
      currentWorktreeExitProgress(view.result.current.progress, startedOperationID)?.status;
    return { emit, report, view };
  }

  it("Should report a finished operation from the history only to the window that started it", () => {
    const { emit, report } = followStream();
    act(() => emit("worktree.exit_action_started"));
    act(() => emit("worktree.exit_action_completed"));
    act(() => {
      vi.advanceTimersByTime(WORKTREE_EXIT_OBSERVE_MS);
    });

    expect(report()).toBeUndefined();
    expect(report("op-1")).toBe("completed");
  });

  it("Should report an operation that still runs after a reload, and then its result", () => {
    const { emit, report } = followStream();
    act(() => emit("worktree.exit_action_started"));
    expect(report()).toBeUndefined();

    act(() => {
      vi.advanceTimersByTime(WORKTREE_EXIT_OBSERVE_MS);
    });
    expect(report()).toBe("running");

    act(() => emit("worktree.exit_action_failed"));
    expect(report()).toBe("failed");
  });

  it("Should remember an announced operation after a short one of another client replaces it", () => {
    const { emit, report, view } = followStream();
    act(() => emit("worktree.exit_action_started"));
    act(() => emit("worktree.exit_action_completed"));
    act(() => emit("worktree.exit_action_started", "op-2"));
    act(() => emit("worktree.exit_action_completed", "op-2"));

    expect(report("op-1")).toBeUndefined();
    expect(view.result.current.announcedOperationIDs).toEqual(["op-1", "op-2"]);

    act(() => view.result.current.dismissProgress());
    expect(view.result.current.announcedOperationIDs).toEqual([]);
  });

  it("Should not carry the operation of one worktree to the details of another one", () => {
    const { emit, report, view } = followStream();
    act(() => emit("worktree.exit_action_started"));
    act(() => {
      vi.advanceTimersByTime(WORKTREE_EXIT_OBSERVE_MS);
    });
    expect(report()).toBe("running");

    view.rerender({ worktreeID: "wt-b" });
    expect(view.result.current.progress).toBeUndefined();
    expect(view.result.current.announcedOperationIDs).toEqual([]);
  });
});
