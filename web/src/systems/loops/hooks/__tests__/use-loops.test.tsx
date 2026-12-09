import { http, HttpResponse } from "msw";
import { loopRunDetailByRunId } from "../../mocks/fixtures";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createMswFetch } from "@/test/msw-fetch";
import { handlers } from "@/systems/loops/mocks";
import {
  useGoalTurns,
  useLoop,
  useLoopNodeInventory,
  useLoopAnnotations,
  useLoopConfig,
  useLoopRun,
  useLoopRuns,
  useLoops,
} from "@/systems/loops";

const WS = "ws_1";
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

function createWrapper() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

describe("loop read hooks", () => {
  beforeEach(() => {
    selection.profile = "default";
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should report Goal history loading only while an enabled initial read is fetching", async () => {
    let finishRead!: (response: Response) => void;
    const fetch = vi.fn(
      () =>
        new Promise<Response>(resolve => {
          finishRead = resolve;
        })
    );
    vi.stubGlobal("fetch", fetch);
    const { result, rerender } = renderHook(
      ({ enabled }) => useGoalTurns(WS, "looprun_running", enabled, false),
      { initialProps: { enabled: false }, wrapper: createWrapper() }
    );
    expect(result.current.isLoading).toBe(false);
    expect(result.current.turns).toEqual([]);
    expect(fetch).not.toHaveBeenCalled();
    rerender({ enabled: true });
    await waitFor(() => expect(result.current.isLoading).toBe(true));
    finishRead(Response.json({ turns: [], next_after_seq: null }));
    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(result.current.isError).toBe(false);
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("Should fetch the catalog through useLoops", async () => {
    // Invariant: the hook returns every catalog row and derives totals/facets from the server page.
    // The read-hook suite owns this boundary; adapter fixture shape stays covered in loops-api.test.
    const { result } = renderHook(() => useLoops(WS), { wrapper: createWrapper() });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.loops.map(loop => loop.name)).toEqual([
      "implement-tasks",
      "review-and-fix",
    ]);
    expect(result.current.total).toBe(2);
    expect(result.current.facets).toEqual({
      categories: { Engineering: 2 },
      kinds: { read_only: 2 },
      statuses: { running: 2 },
    });
  });

  it.each(["default", "engineering", "@all"])(
    "Should fetch definition overlays in the concrete profile from %s",
    async profile => {
      selection.profile = profile;
      const requests: Request[] = [];
      const fetch = createMswFetch(() => handlers);
      vi.stubGlobal("fetch", (input: Request) => {
        requests.push(input);
        return fetch(input);
      });
      const wrapper = createWrapper();
      const detail = renderHook(() => useLoop(WS, "implement-tasks"), { wrapper });
      await waitFor(() => expect(detail.result.current.isSuccess).toBe(true));
      expect(detail.result.current.data?.definition.meta.name).toBe("implement-tasks");

      const config = renderHook(() => useLoopConfig(WS, "implement-tasks"), { wrapper });
      await waitFor(() => expect(config.result.current.isSuccess).toBe(true));
      expect(config.result.current.data?.iteration_cap).toBe(16);

      const annotations = renderHook(() => useLoopAnnotations(WS, "implement-tasks"), { wrapper });
      await waitFor(() => expect(annotations.result.current.isSuccess).toBe(true));
      expect(annotations.result.current.data).toHaveLength(2);
      expect(requests).toHaveLength(3);
      for (const request of requests) {
        const query = new URL(request.url).searchParams;
        expect(query.get("profile")).toBe(profile === "@all" ? "engineering" : profile);
        expect(query.has("all_profiles")).toBe(false);
      }
    }
  );

  it("Should allow useLoop to target an explicit owner profile scope", async () => {
    selection.profile = "@all";
    const requests: Request[] = [];
    const fetch = createMswFetch(() => handlers);
    vi.stubGlobal("fetch", (input: Request) => {
      requests.push(input);
      return fetch(input);
    });
    const wrapper = createWrapper();
    const detail = renderHook(() => useLoop(WS, "implement-tasks", true, { profile: "studio" }), {
      wrapper,
    });
    await waitFor(() => expect(detail.result.current.isSuccess).toBe(true));
    expect(requests).toHaveLength(1);
    expect(new URL(requests[0]!.url).searchParams.get("profile")).toBe("studio");
  });

  it("Should fetch the workspace runs list and a single run detail", async () => {
    const wrapper = createWrapper();
    const runs = renderHook(() => useLoopRuns(WS, { loop: "implement-tasks" }), { wrapper });
    await waitFor(() => expect(runs.result.current.isSuccess).toBe(true));
    expect(runs.result.current.data?.runs.every(run => run.loop_name === "implement-tasks")).toBe(
      true
    );

    const run = renderHook(() => useLoopRun(WS, "looprun_running"), { wrapper });
    await waitFor(() => expect(run.result.current.isSuccess).toBe(true));
    expect(run.result.current.data?.run.status).toBe("running");
    expect(run.result.current.data?.executed_definition?.contract.goal).toContain(
      "{{ .inputs.slug }}"
    );
    expect(run.result.current.data?.materialized_contract.goal).toContain("loops-catalog-api");
    expect(run.result.current.data?.materialized_contract.goal).not.toContain("{{");
  });

  it("Should stay idle when the workspace is not resolved yet", () => {
    const { result } = renderHook(() => useLoops(""), { wrapper: createWrapper() });
    expect(result.current.fetchStatus).toBe("idle");
    expect(result.current.data).toBeUndefined();
  });

  it("Should not report loading while the node inventory query is disabled", () => {
    const { result } = renderHook(() => useLoopNodeInventory(WS, { state: "waiting" }, false), {
      wrapper: createWrapper(),
    });
    expect(result.current.isLoading).toBe(false);
    // Waiting is still waiting: nothing has been read, so the view shows its skeleton, not "empty".
    expect(result.current.isPending).toBe(true);
  });

  describe("node inventory filter changes", () => {
    const inventoryPage = (nodes: string[], nextCursor: string) =>
      HttpResponse.json({
        items: nodes.map(node_id => ({ node_id, run_id: "run_1", state: "waiting" })),
        next_cursor: nextCursor,
      });

    function stubInventory(release: Promise<void>) {
      vi.stubGlobal(
        "fetch",
        createMswFetch(() => [
          http.get("*/api/workspaces/:workspace/loop-nodes", async ({ request }) => {
            const params = new URL(request.url).searchParams;
            if (params.get("loop") === "delivery" || params.get("state") === "attention") {
              await release;
              return inventoryPage(["narrowed"], "");
            }
            return inventoryPage(["all-a", "all-b"], "cursor-2");
          }),
          ...handlers,
        ])
      );
    }

    // Invariant: narrowing a loaded inventory keeps its rows on screen until the narrowed ones
    // land, and the cursor behind those rows is the old filter's, so paging waits.
    it("Should keep the previous rows, and hold paging, while a narrower filter loads", async () => {
      let release!: () => void;
      stubInventory(new Promise<void>(resolve => (release = resolve)));
      const { result, rerender } = renderHook(
        ({ loop }: { loop?: string }) => useLoopNodeInventory(WS, { state: "waiting", loop }),
        { initialProps: {}, wrapper: createWrapper() }
      );
      await waitFor(() => expect(result.current.items).toHaveLength(2));
      expect(result.current.hasMore).toBe(true);

      rerender({ loop: "delivery" });

      expect(result.current.isPending).toBe(false);
      expect(result.current.items.map(item => item.node_id)).toEqual(["all-a", "all-b"]);
      expect(result.current.hasMore).toBe(false);

      release();
      await waitFor(() =>
        expect(result.current.items.map(item => item.node_id)).toEqual(["narrowed"])
      );
    });

    it("Should not carry one state's rows into another state's list", async () => {
      let release!: () => void;
      stubInventory(new Promise<void>(resolve => (release = resolve)));
      const { result, rerender } = renderHook(
        ({ state }: { state: "waiting" | "attention" }) => useLoopNodeInventory(WS, { state }),
        { initialProps: { state: "waiting" as "waiting" | "attention" }, wrapper: createWrapper() }
      );
      await waitFor(() => expect(result.current.items).toHaveLength(2));

      rerender({ state: "attention" });

      expect(result.current.isPending).toBe(true);
      expect(result.current.items).toEqual([]);
      release();
      await waitFor(() => expect(result.current.items).toHaveLength(1));
    });
  });
  it("Should read a completed run only in its selected Profile and isolate cached results on switch", async () => {
    const fixture = loopRunDetailByRunId.get("looprun_running");
    if (!fixture) throw new Error("run fixture missing");
    selection.profile = "engineering";
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/api/workspaces/:workspace/loop-runs/:run", ({ request }) => {
          if (new URL(request.url).searchParams.get("profile") !== "engineering") {
            return new HttpResponse(null, { status: 404 });
          }
          return HttpResponse.json({
            ...fixture,
            run: {
              ...fixture.run,
              status: "done",
              profile_id: "profile-engineering",
              profile_name: "engineering",
            },
          });
        }),
        ...handlers,
      ])
    );
    const { result, rerender } = renderHook(() => useLoopRun(WS, "looprun_running"), {
      wrapper: createWrapper(),
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.run.status).toBe("done");
    selection.profile = "default";
    rerender();
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.data).toBeUndefined();
    selection.profile = "engineering";
    rerender();
    await waitFor(() => expect(result.current.data?.run.profile_name).toBe("engineering"));
  });
});
