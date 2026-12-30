import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

interface Deferred {
  promise: Promise<void>;
  resolve: () => void;
  reject: (error: Error) => void;
}

const deferreds = new Map<string, Deferred>();
const mutationCalls = new Map<string, number>();
const requeueExecutorVersions: number[] = [];
let latestRequeueExecutorVersion = 0;

function makeDeferred(id: string): Promise<void> {
  let resolve!: () => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  deferreds.set(id, { promise, resolve, reject });
  return promise;
}

function requeueMutationStub() {
  const version = latestRequeueExecutorVersion + 1;
  latestRequeueExecutorVersion = version;
  const execute = (vars: { workspaceId: string; runId: string; nodeId: string }) => {
    requeueExecutorVersions.push(version);
    const key = `${vars.runId}:${vars.nodeId}`;
    mutationCalls.set(key, (mutationCalls.get(key) ?? 0) + 1);
    return makeDeferred(key);
  };
  return { mutateAsync: execute };
}

vi.mock("@/systems/loops/hooks/use-loop-node-actions", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/loops/hooks/use-loop-node-actions")>();
  return {
    ...actual,
    useRequeueLoopNode: () => requeueMutationStub(),
  };
});

vi.mock("@/systems/notifications/adapters/attention-api", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/notifications/adapters/attention-api")>();
  return {
    ...actual,
    acknowledgeAttentionNotifications: vi.fn(() => makeDeferred("acknowledgement")),
  };
});
import { acknowledgeAttentionNotifications } from "@/systems/notifications/adapters/attention-api";
import { sessionKeys } from "@/systems/session";
import { toast } from "@compozy/ui";

import { createHomeAttentionActionsLogic } from "../hooks/home-attention-actions-store";
import { useHomeAttentionActions } from "../hooks/use-home-attention-actions";

beforeEach(() => {
  vi.spyOn(toast, "error").mockReturnValue("toast");
});

function wrapper() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

describe("useHomeAttentionActions", () => {
  beforeEach(() => {
    deferreds.clear();
    mutationCalls.clear();
    requeueExecutorVersions.length = 0;
    latestRequeueExecutorVersion = 0;
    vi.mocked(toast.error).mockClear();
    vi.mocked(acknowledgeAttentionNotifications).mockClear();
  });

  it("Should keep each concurrent Loop retry pending until its own request settles, in reverse order", async () => {
    const { result } = renderHook(() => useHomeAttentionActions(), { wrapper: wrapper() });

    act(() => {
      result.current.onRetryNode("node-a", {
        workspaceId: "ws-a",
        runId: "lr-1",
        nodeId: "build",
        itemIndex: 0,
      });
      result.current.onRetryNode("node-b", {
        workspaceId: "ws-a",
        runId: "lr-2",
        nodeId: "deploy",
        itemIndex: 0,
      });
    });
    await waitFor(() => {
      expect(result.current.pendingIds.has("node-a")).toBe(true);
      expect(result.current.pendingIds.has("node-b")).toBe(true);
    });

    deferreds.get("lr-2:deploy")?.resolve();
    await waitFor(() => {
      expect(result.current.pendingIds.has("node-b")).toBe(false);
    });
    expect(result.current.pendingIds.has("node-a")).toBe(true);
    expect(result.current.resolvedById).toEqual({ "node-b": "requeued" });

    deferreds.get("lr-1:build")?.resolve();
    await waitFor(() => {
      expect(result.current.pendingIds.has("node-a")).toBe(false);
    });
    expect(result.current.pendingIds.size).toBe(0);
    expect(result.current.resolvedById).toEqual({
      "node-a": "requeued",
      "node-b": "requeued",
    });
  });

  it("Should reject stale settlements and execute one same-tick request per row", () => {
    const retry = vi.fn(() => new Promise<never>(() => undefined));
    const store = createHomeAttentionActionsLogic().createStore();
    const refresh = vi.fn().mockResolvedValue(undefined);
    store.trigger.retryRequested({
      id: "node-a",
      execute: retry,
      refresh,
    });
    const firstRequest = store.getSnapshot().context.operations["node-a"];
    if (!firstRequest) throw new Error("expected first request");
    store.trigger.retryRequested({
      id: "node-a",
      execute: retry,
      refresh,
    });

    expect(retry).toHaveBeenCalledOnce();
    expect(store.getSnapshot().context.nextRequestId).toBe(1);

    const [snapshot] = store.transition(store.getSnapshot(), {
      type: "rowResolved",
      id: "node-a",
      kind: "requeued",
      refresh,
      requestId: firstRequest.requestId - 1,
    });

    expect(snapshot.context.operations["node-a"]).toMatchObject({
      requestId: 1,
      status: "pending",
    });
  });

  it("Should execute the mutation callback from the render that issues the intent", () => {
    const { result, rerender } = renderHook(() => useHomeAttentionActions(), {
      wrapper: wrapper(),
    });
    rerender();
    act(() =>
      result.current.onRetryNode("node-current", {
        workspaceId: "ws-a",
        runId: "lr-1",
        nodeId: "build",
        itemIndex: 0,
      })
    );

    expect(requeueExecutorVersions).toEqual([2]);
  });

  it("Should execute one mutation for duplicate same-tick hook intents", () => {
    const { result } = renderHook(() => useHomeAttentionActions(), { wrapper: wrapper() });
    const target = { workspaceId: "ws-a", runId: "lr-1", nodeId: "build", itemIndex: 0 };

    act(() => {
      result.current.onRetryNode("node-a", target);
      result.current.onRetryNode("node-a", target);
    });

    expect(mutationCalls.get("lr-1:build")).toBe(1);
  });

  it("Should report a retry failure without resolving the row and clear only its pending id", async () => {
    const { result } = renderHook(() => useHomeAttentionActions(), { wrapper: wrapper() });

    act(() => {
      result.current.onRetryNode("node-a", {
        workspaceId: "ws-a",
        runId: "lr-1",
        nodeId: "build",
        itemIndex: 0,
      });
    });
    await waitFor(() => {
      expect(result.current.pendingIds.has("node-a")).toBe(true);
    });

    const deferred = deferreds.get("lr-1:build");
    if (!deferred) throw new Error("expected the retry mutation to be pending");
    deferred.reject(new Error("Amend watch event before retrying"));

    await waitFor(() => {
      expect(toast.error).toHaveBeenCalledWith("Amend watch event before retrying");
      expect(result.current.pendingIds.has("node-a")).toBe(false);
    });
    expect(result.current.resolvedById).toEqual({});
  });

  it("Should report an accepted retry failure after the owning component unmounts", async () => {
    const { result, unmount } = renderHook(() => useHomeAttentionActions(), { wrapper: wrapper() });

    act(() =>
      result.current.onRetryNode("node-unmounted", {
        workspaceId: "ws-a",
        runId: "lr-1",
        nodeId: "build",
        itemIndex: 0,
      })
    );
    const deferred = deferreds.get("lr-1:build");
    if (!deferred) throw new Error("expected the retry mutation to be pending");

    unmount();
    deferred.reject(new Error("Retry failed after leaving Home"));

    await waitFor(() => {
      expect(toast.error).toHaveBeenCalledWith("Retry failed after leaving Home");
    });
  });

  it("Should end an acknowledgement while the session lists are read again", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const observer = new QueryObserver(queryClient, {
      queryKey: [...sessionKeys.lists(), "slow"],
      queryFn: () => new Promise<never>(() => undefined),
    });
    onTestFinished(observer.subscribe(() => undefined));
    const scope = { profile: "default", receipt_profile: "default", surface: "bell" as const };
    const { result } = renderHook(
      () => useHomeAttentionActions({ snapshot: "snapshot-a", scope }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );
    act(() => result.current.onAcknowledge("occurrence-a"));
    await waitFor(() => expect(result.current.acknowledgementPending).toBe(true));
    deferreds.get("acknowledgement")?.resolve();
    await waitFor(() => expect(result.current.acknowledgementPending).toBe(false));
    expect(result.current.acknowledgementError).toBeNull();
  });

  it("Should preserve the clicked snapshot and scope through a switch and report failure", async () => {
    const scope = {
      profile: "default",
      receipt_profile: "default",
      surface: "bell" as const,
    };
    const { result, rerender } = renderHook(
      ({ snapshot, scope: currentScope }) =>
        useHomeAttentionActions({ snapshot, scope: currentScope }),
      {
        wrapper: wrapper(),
        initialProps: { snapshot: "snapshot-a", scope },
      }
    );
    act(() => result.current.onAcknowledge("occurrence-a"));
    await waitFor(() => expect(result.current.acknowledgementPending).toBe(true));
    rerender({ snapshot: "snapshot-b", scope: { ...scope, profile: "work" } });
    expect(acknowledgeAttentionNotifications).toHaveBeenCalledWith(scope, {
      snapshot: "snapshot-a",
      id: "occurrence-a",
    });
    deferreds.get("acknowledgement")?.reject(new Error("Storage unavailable"));
    await waitFor(() => expect(result.current.acknowledgementError).toBe("Storage unavailable"));
    expect(result.current.resolvedById).toEqual({});
    expect(mutationCalls.size).toBe(0);
  });
});
