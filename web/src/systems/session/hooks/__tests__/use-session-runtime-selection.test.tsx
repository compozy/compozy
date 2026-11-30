// Suite: Session runtime selection mutation
// Invariant: the lifecycle-owned abort signal reaches the HTTP adapter unchanged.
// Boundary IN: TanStack mutation hook. Boundary OUT: HTTP behavior, owned by the adapter suite.

import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

const sessionApiMocks = vi.hoisted(() => ({
  setSessionRuntime: vi.fn(),
}));

vi.mock("../../adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-api")>()),
  setSessionRuntime: sessionApiMocks.setSessionRuntime,
}));

import { SessionApiError } from "../../adapters/session-api-errors";
import { sessionKeys } from "../../lib/query-keys";
import { primarySessionFixture } from "../../mocks";
import { useSetSessionRuntime } from "../use-session-runtime-selection";

function createWrapper(
  queryClient = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client: queryClient }, children);
  };
}

describe("useSetSessionRuntime", () => {
  it("Should forward the caller-owned cancellation signal", async () => {
    sessionApiMocks.setSessionRuntime.mockResolvedValueOnce(primarySessionFixture);
    const workspaceId = primarySessionFixture.workspace_id;
    if (!workspaceId) throw new Error("test fixture workspace_id is required");
    const controller = new AbortController();
    const { result } = renderHook(() => useSetSessionRuntime(workspaceId), {
      wrapper: createWrapper(),
    });

    act(() => {
      result.current.mutate({
        id: primarySessionFixture.id,
        request: {
          expected_revision: primarySessionFixture.runtime.selection_revision,
          runtime: { provider: "codex" },
        },
        signal: controller.signal,
      });
    });

    await waitFor(() => expect(sessionApiMocks.setSessionRuntime).toHaveBeenCalledOnce());
    expect(sessionApiMocks.setSessionRuntime).toHaveBeenCalledWith(
      workspaceId,
      primarySessionFixture.id,
      expect.objectContaining({ expected_revision: 0 }),
      controller.signal
    );
  });

  it("Saves and rereads only the remote session when the local session has the same ID", async () => {
    const remote = "cmp_runtime";
    const workspaceId = "ws_shared";
    const id = "sess_shared";
    const localKey = sessionKeys.detail(workspaceId, id);
    const remoteKey = sessionKeys.forComputer(remote).detail(workspaceId, id);
    const local = {
      ...primarySessionFixture,
      workspace_id: workspaceId,
      id,
      name: "Local session",
    };
    const saved = {
      ...local,
      name: "Remote session",
      runtime: {
        ...local.runtime,
        selection_revision: 1,
        selected: { provider: "claude", model: "opus" },
      },
    };
    const current = { ...saved, runtime: { ...saved.runtime, selection_revision: 2 } };
    const queryClient = new QueryClient();
    queryClient.setQueryData(localKey, local);
    queryClient.setQueryData(remoteKey, {
      ...saved,
      runtime: { ...saved.runtime, selection_revision: 0 },
    });
    const readRemote = vi.fn(async () => ({ ...current, computerId: remote }));
    const { result } = renderHook(
      () => {
        useQuery({ queryKey: remoteKey, queryFn: readRemote, staleTime: Infinity });
        return useSetSessionRuntime(workspaceId, remote);
      },
      { wrapper: createWrapper(queryClient) }
    );
    const signal = new AbortController().signal;
    const variables = {
      id,
      request: { expected_revision: 0, runtime: saved.runtime.selected },
      signal,
    };

    sessionApiMocks.setSessionRuntime.mockResolvedValueOnce(saved);
    await act(async () => {
      await result.current.mutateAsync(variables);
    });
    expect(sessionApiMocks.setSessionRuntime).toHaveBeenLastCalledWith(
      workspaceId,
      id,
      variables.request,
      signal,
      remote
    );
    expect(queryClient.getQueryData(remoteKey)).toEqual({ ...saved, computerId: remote });
    expect(queryClient.getQueryData(localKey)).toEqual(local);

    sessionApiMocks.setSessionRuntime.mockRejectedValueOnce(
      new SessionApiError("Runtime changed", 409)
    );
    act(() => result.current.mutate(variables));
    await waitFor(() =>
      expect(queryClient.getQueryData(remoteKey)).toEqual({ ...current, computerId: remote })
    );
    expect(readRemote).toHaveBeenCalledOnce();
    expect(queryClient.getQueryState(localKey)?.isInvalidated).toBe(false);
    expect(queryClient.getQueryData(localKey)).toEqual(local);
  });
});
