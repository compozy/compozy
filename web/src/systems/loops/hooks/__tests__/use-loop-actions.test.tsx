import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { createMswFetch } from "@/test/msw-fetch";
import { handlers } from "@/systems/loops/mocks";
import { qualityGateDetail } from "@/systems/loops/mocks/fixtures";
import {
  useAmendLoopNode,
  useApproveLoopRun,
  useCreateLoop,
  useDeleteLoop,
  useForkLoopRun,
  usePatchLoop,
  usePauseLoopRun,
  usePutLoopConfig,
  useRerunLoopRun,
  useRespondLoopRequest,
  useRunLoop,
  useValidateLoop,
} from "@/systems/loops";
import {
  GRAPH_ENG_FORK_RUN_ID,
  GRAPH_ENG_RUN_ID,
} from "@/systems/loops/mocks/fixture-graph-eng-requests";

const selection = vi.hoisted(() => ({ profile: "default" }));
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({
    params: selection.profile === "@all" ? { all_profiles: true } : { profile: selection.profile },
    key: selection.profile,
    aggregate: selection.profile === "@all",
    destination: selection.profile === "@all" ? "engineering" : selection.profile,
  }),
}));

import { loopRunDetailOptions } from "../../lib/query-options";
import { usePutLoopAnnotations } from "../use-loop-actions";

const WS = "ws_1";

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(queryClient, "invalidateQueries");
  const remove = vi.spyOn(queryClient, "removeQueries");
  return { queryClient, invalidate, remove, wrapper: createWrapper(queryClient) };
}

describe("loop mutation hooks", () => {
  beforeEach(() => {
    selection.profile = "default";
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it.each(["engineering", "@all"])(
    "Should author definitions in the concrete profile from %s",
    async profile => {
      selection.profile = profile;
      const requests: Request[] = [];
      const fetch = createMswFetch(() => handlers);
      vi.stubGlobal("fetch", (input: Request) => {
        requests.push(input);
        return fetch(input);
      });
      const { wrapper, queryClient } = setup();
      const { result, unmount } = renderHook(
        () => ({
          create: useCreateLoop(),
          patch: usePatchLoop(),
          validate: useValidateLoop(),
          config: usePutLoopConfig(),
          annotations: usePutLoopAnnotations(),
          delete: useDeleteLoop(),
        }),
        { wrapper }
      );
      try {
        await result.current.create.mutateAsync({
          workspaceId: WS,
          data: { fork_from_name: "implement-tasks" },
        });
        await result.current.patch.mutateAsync({
          workspaceId: WS,
          name: "quality-gate-demo",
          data: { expected_version: 4, definition: qualityGateDetail.definition },
        });
        await result.current.validate.mutateAsync({
          workspaceId: WS,
          name: "quality-gate-demo",
          data: { definition: qualityGateDetail.definition },
        });
        await result.current.config.mutateAsync({
          workspaceId: WS,
          name: "implement-tasks",
          data: { config: { iteration_cap: 3 } },
        });
        await result.current.annotations.mutateAsync({
          workspaceId: WS,
          name: "implement-tasks",
          data: { annotations: [] },
        });
        await result.current.delete.mutateAsync({ workspaceId: WS, name: "implement-tasks" });
        expect(requests).toHaveLength(6);
        for (const request of requests) {
          const query = new URL(request.url).searchParams;
          expect(query.get("profile")).toBe("engineering");
          expect(query.has("all_profiles")).toBe(false);
        }
      } finally {
        unmount();
        queryClient.clear();
      }
    }
  );

  it.each(["engineering", "@all"])("Should target the run owner from %s", async profile => {
    selection.profile = profile;
    const controls: URL[] = [];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/api/workspaces/ws_1/loop-runs/owned", ({ request }) => {
          const query = new URL(request.url).searchParams;
          expect(query.get(profile === "@all" ? "all_profiles" : "profile")).toBe(
            profile === "@all" ? "true" : "engineering"
          );
          return HttpResponse.json({ run: { profile_name: "engineering" } });
        }),
        http.post("*/api/workspaces/ws_1/loop-runs/owned/pause", ({ request }) => {
          controls.push(new URL(request.url));
          return HttpResponse.json({ ok: true, run_id: "owned" });
        }),
      ])
    );
    const { wrapper } = setup();
    const { result } = renderHook(() => usePauseLoopRun(), { wrapper });
    await result.current.mutateAsync({ workspaceId: WS, runId: "owned" });
    expect(controls).toHaveLength(1);
    expect(controls[0]?.searchParams.get("profile")).toBe("engineering");
    expect(controls[0]?.searchParams.has("all_profiles")).toBe(false);
  });

  it("Should refresh a cached owner before controlling a renamed Profile run", async () => {
    selection.profile = "@all";
    let owner = "engineering";
    const controls: string[] = [];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/api/workspaces/ws_1/loop-runs/owned", () =>
          HttpResponse.json({ run: { profile_name: owner } })
        ),
        http.post("*/api/workspaces/ws_1/loop-runs/owned/pause", ({ request }) => {
          controls.push(new URL(request.url).searchParams.get("profile") ?? "");
          return HttpResponse.json({ ok: true });
        }),
      ])
    );
    const { queryClient, wrapper } = setup();
    await queryClient.fetchQuery(loopRunDetailOptions(WS, "owned", true, { all_profiles: true }));
    owner = "renamed-engineering";
    const { result } = renderHook(() => usePauseLoopRun(), { wrapper });
    await result.current.mutateAsync({ workspaceId: WS, runId: "owned" });
    expect(controls).toEqual(["renamed-engineering"]);
  });

  it("Should refuse a control when the run is outside the selected Profile", async () => {
    const control = vi.fn(() => HttpResponse.json({ ok: true }));
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/api/workspaces/ws_1/loop-runs/foreign", () =>
          HttpResponse.json({ error: "Loop run not found" }, { status: 404 })
        ),
        http.post("*/api/workspaces/ws_1/loop-runs/foreign/pause", control),
      ])
    );
    const { wrapper } = setup();
    const { result } = renderHook(() => usePauseLoopRun(), { wrapper });
    await expect(
      result.current.mutateAsync({ workspaceId: WS, runId: "foreign" })
    ).rejects.toMatchObject({ status: 404 });
    expect(control).not.toHaveBeenCalled();
  });

  it("Should invalidate the catalog + created loop after useCreateLoop", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useCreateLoop(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      data: { fork_from_name: "implement-tasks" },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "catalog", WS],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "detail", WS, "implement-tasks"],
    });
  });

  it("Should invalidate the fork target when useCreateLoop returns a conflict", async () => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        compozyApiMock.post("/api/workspaces/{workspace_id}/loops", () =>
          HttpResponse.json({ error: "Workspace copy already exists" }, { status: 409 })
        ),
        ...handlers,
      ])
    );
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useCreateLoop(), { wrapper });

    await expect(
      result.current.mutateAsync({
        workspaceId: WS,
        data: { fork_from_name: "implement-tasks" },
      })
    ).rejects.toMatchObject({ status: 409 });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "detail", WS, "implement-tasks"],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "config", WS, "implement-tasks"],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "annotations", WS, "implement-tasks"],
    });
  });

  it("Should invalidate definition + config + annotations after usePatchLoop", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => usePatchLoop(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      name: "implement-tasks",
      data: { definition: {} } as never,
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "detail", WS, "implement-tasks"],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "config", WS, "implement-tasks"],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "annotations", WS, "implement-tasks"],
    });
  });

  it("Should evict exact Loop projections then invalidate the catalog after useDeleteLoop", async () => {
    const { invalidate, remove, wrapper } = setup();
    const { result } = renderHook(() => useDeleteLoop(), { wrapper });

    await result.current.mutateAsync({ workspaceId: WS, name: "implement-tasks" });

    await waitFor(() => {
      expect(remove).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "detail", WS, "implement-tasks"],
      });
    });
    expect(remove).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "config", WS, "implement-tasks"],
    });
    expect(remove).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "annotations", WS, "implement-tasks"],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "catalog", WS],
    });
  });

  it("Should preserve cached Loop projections when useDeleteLoop fails", async () => {
    const { invalidate, remove, wrapper } = setup();
    const { result } = renderHook(() => useDeleteLoop(), { wrapper });

    await expect(
      result.current.mutateAsync({ workspaceId: WS, name: "missing-loop" })
    ).rejects.toThrow("Loop not found: missing-loop");

    expect(remove).not.toHaveBeenCalled();
    expect(invalidate).not.toHaveBeenCalled();
  });

  it("Should invalidate runs on a real run but never on a dry run", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useRunLoop(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      name: "implement-tasks",
      data: { inputs: { slug: "hook-run" } },
      profile: "default",
    });
    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "runs", WS],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "catalog", WS],
    });

    invalidate.mockClear();
    await result.current.mutateAsync({
      workspaceId: WS,
      name: "implement-tasks",
      data: { inputs: { slug: "hook-run" } },
      dry: true,
      profile: "default",
    });
    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect(invalidate).not.toHaveBeenCalled();
  });

  it("Should invalidate the run detail + runs list after a run control", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => usePauseLoopRun(), { wrapper });

    await result.current.mutateAsync({ workspaceId: WS, runId: "looprun_running" });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "run-detail", WS, "looprun_running"],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "runs", WS],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "catalog", WS],
    });
  });

  it("Should invalidate the run after an approval decision", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useApproveLoopRun(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      runId: "looprun_running",
      data: { decision: "approve", gate_id: "gate_1" },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "run-detail", WS, "looprun_running"],
      });
    });
  });

  it("Should return the validate verdict without invalidating any cache", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useValidateLoop(), { wrapper });

    const verdict = await result.current.mutateAsync({
      workspaceId: WS,
      name: "implement-tasks",
      data: { definition: {} } as never,
    });

    expect(verdict.valid).toBe(true);
    expect(invalidate).not.toHaveBeenCalled();
  });

  it("Should invalidate only the config after usePutLoopConfig", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => usePutLoopConfig(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      name: "implement-tasks",
      data: { config: { iteration_cap: 8 } },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "config", WS, "implement-tasks"],
      });
    });
    expect(invalidate).not.toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "runs", WS],
    });
  });
});

describe("graph-completion mutation hooks", () => {
  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  const REQUEST_KEYS = [
    ["computer", "local", "loops", "run-detail", WS, GRAPH_ENG_RUN_ID],
    ["computer", "local", "loops", "runs", WS],
    ["computer", "local", "loops", "node-inventory", WS],
    ["computer", "local", "loops", "requests", WS],
  ];

  it("Should reconcile an answered request through every owner key without an optimistic paint", async () => {
    const { queryClient, invalidate, wrapper } = setup();
    const setData = vi.spyOn(queryClient, "setQueryData");
    const { result } = renderHook(() => useRespondLoopRequest(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      runId: GRAPH_ENG_RUN_ID,
      nodeId: "confirm-rollout",
      data: { generation: 3, payload: { regions: ["eu"], canary: true } },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({ queryKey: REQUEST_KEYS[0] });
    });
    for (const queryKey of REQUEST_KEYS) {
      expect(invalidate).toHaveBeenCalledWith({ queryKey });
    }

    expect(setData).not.toHaveBeenCalled();
  });

  it("Should still reconcile after the daemon refuses the answer", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useRespondLoopRequest(), { wrapper });

    await expect(
      result.current.mutateAsync({
        workspaceId: WS,
        runId: GRAPH_ENG_RUN_ID,
        nodeId: "confirm-rollout",
        data: { generation: 3, payload: { regions: [] } },
      })
    ).rejects.toMatchObject({ code: "request_validation_failed" });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "requests", WS],
      });
    });
  });

  it("Should reconcile an amendment through the request lifecycle key set", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useAmendLoopNode(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      runId: GRAPH_ENG_RUN_ID,
      nodeId: "render-notes",
      data: { payload: { risk: "medium" }, reason: "over-rated" },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({ queryKey: REQUEST_KEYS[0] });
    });
    for (const queryKey of REQUEST_KEYS) {
      expect(invalidate).toHaveBeenCalledWith({ queryKey });
    }
  });

  it("Should invalidate the run and every cached comparison after a rerun", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useRerunLoopRun(), { wrapper });

    await result.current.mutateAsync({
      workspaceId: WS,
      runId: GRAPH_ENG_RUN_ID,
      data: { from_node: "render-notes" },
    });

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "run-detail", WS, GRAPH_ENG_RUN_ID],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "run-diff"],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "runs", WS],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "catalog", WS],
    });
  });

  it("Should invalidate both sides of the lineage after a fork", async () => {
    const { invalidate, wrapper } = setup();
    const { result } = renderHook(() => useForkLoopRun(), { wrapper });

    const created = await result.current.mutateAsync({
      workspaceId: WS,
      runId: GRAPH_ENG_RUN_ID,
      data: { generation: 2, inputs: { severity: "p0" } },
    });
    expect(created.run.id).toBe(GRAPH_ENG_FORK_RUN_ID);

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "loops", "run-detail", WS, GRAPH_ENG_RUN_ID],
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "loops", "run-detail", WS, GRAPH_ENG_FORK_RUN_ID],
    });
  });
});
