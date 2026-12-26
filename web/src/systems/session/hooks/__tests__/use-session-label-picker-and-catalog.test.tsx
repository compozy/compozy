// Suite: Single-root picker stale-revision retry (#103) and bulk root cache invalidation (#114 R6).
// Invariant: A 409 session_label_stale after a prior successful edit inside the same open picker
//            clears stale optimistic state and retries against the refreshed server revision while
//            preserving external edits. Bulk apply invalidates each edited/stale root query narrowly
//            and refreshes each affected workspace catalog at most once so a follow-up single picker
//            reads fresh revisions before PATCH.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  computerRegistryKeys,
  openComputersStream,
  useComputers,
  useComputersStream,
} from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { createDeferred } from "@/test/event-recorder";

import { sessionKeys } from "../../lib/query-keys";
import { sessionRootLabelsOptions } from "../../lib/session-labels-query-options";
import type {
  SessionLabelCatalogResponse,
  SessionLabelPayload,
  SessionRootLabelsPatchRequest,
  SessionRootLabelsResponse,
} from "../../lib/session-labels-types";
import { primarySessionFixture } from "../../mocks/fixtures";
import {
  useSessionLabelCatalog,
  useSessionLabelCatalogRecovery,
  useSessionRootLabelsMutation,
} from "../use-session-label-catalog";
import { useSessionLabelPicker } from "../use-session-label-picker";

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

const URGENT: SessionLabelPayload = {
  id: "ll-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-prio",
  position: 0,
  archived: false,
};
const HIGH: SessionLabelPayload = {
  id: "ll-high",
  name: "High",
  name_key: "high",
  color: "#F97316",
  group_id: "lg-prio",
  position: 1,
  archived: false,
};
const WEB: SessionLabelPayload = {
  id: "ll-web",
  name: "Web",
  name_key: "web",
  color: "#10B981",
  group_id: "lg-area",
  position: 0,
  archived: false,
};
const API: SessionLabelPayload = {
  id: "ll-api",
  name: "API",
  name_key: "api",
  color: "#8B5CF6",
  group_id: "lg-area",
  position: 1,
  archived: false,
};

const CATALOG: SessionLabelCatalogResponse = {
  revision: "c3",
  groups: [
    { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
    { id: "lg-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
  ],
  labels: [URGENT, HIGH, WEB, API],
};

function makeWrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

describe("useSessionLabelPicker stale retry (#103) and bulk root invalidation (#114 R6)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it.each(["both", "archived"])(
    "Should resume paused catalogs (%s) when only the remote version changes",
    async unavailable => {
      const client = new QueryClient();
      const peer = {
        id: "cmp_remote",
        version: "0.8.0",
        status: "connected",
        last_connected_at: null,
        route_in_use: null,
      };
      const other = { ...peer, id: "cmp_other" };
      const reads: string[] = [];
      let upgraded = false;
      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(String(input), "http://localhost");
        const archived = url.searchParams.has("archived");
        const target = url.pathname === "/c/cmp_remote/api/session-labels";
        reads.push(`${target ? "remote" : "other"}-${archived ? "archived" : "active"}`);
        if (!target || (!upgraded && (unavailable === "both" || archived))) {
          return jsonResp({ code: "route_not_found" }, 404);
        }
        return jsonResp(
          archived ? { ...CATALOG, labels: [{ ...URGENT, archived: true }] } : CATALOG
        );
      });
      const { result, rerender } = renderHook(
        ({ version }) => {
          useSessionLabelCatalogRecovery([{ ...peer, version }, other]);
          const remote = useSessionLabelCatalog({ computerId: peer.id, includeArchived: true });
          const second = useSessionLabelCatalog({ computerId: other.id });
          return { remote, second };
        },
        { wrapper: makeWrapper(client), initialProps: { version: peer.version } }
      );
      await waitFor(() => {
        expect(result.current.remote.unsupported).toBe(true);
        expect(result.current.second.unsupported).toBe(true);
        expect(result.current.remote.isFetching).toBe(false);
        expect(result.current.remote.isLoadingArchived).toBe(false);
      });
      const before = reads.length;
      rerender({ version: peer.version });
      expect(reads).toHaveLength(before);
      upgraded = true;
      rerender({ version: "0.9.0" });
      await waitFor(() => {
        expect(result.current.remote.unsupported).toBe(false);
        expect(result.current.remote.catalog?.revision).toBe(CATALOG.revision);
        expect(result.current.remote.archivedLabels).toHaveLength(1);
      });
      expect(result.current.second.unsupported).toBe(true);
      expect(reads.filter(read => read === "other-active")).toHaveLength(1);
      expect(reads.filter(read => read === "remote-active")).toHaveLength(
        unavailable === "both" ? 2 : 1
      );
      expect(reads.filter(read => read === "remote-archived")).toHaveLength(2);
    }
  );

  const recoveryEvents = [
    "computer.changed",
    "stream_reset",
    "reset after disconnect",
    "cursorless reconnect",
    "closed stream",
  ];
  it.each(recoveryEvents)(
    "Should resume a paused archive on %s even if the registry refresh fails",
    async event => {
      const client = new QueryClient();
      const peer = DEFAULT_COMPUTERS_LIST.computers[0]!;
      client.setQueryData(computerRegistryKeys.list(), DEFAULT_COMPUTERS_LIST);
      class SetupStream extends EventTarget {
        static readonly CLOSED = 2;
        readyState = 1;
        constructor(readonly url: string) {
          super();
          setups.push(this);
        }
        close = vi.fn(() => {
          this.readyState = SetupStream.CLOSED;
        });
      }
      class RegistrySocket {
        onopen: ((event: Event) => void) | null = null;
        onmessage: ((event: MessageEvent) => void) | null = null;
        onclose: ((event: CloseEvent) => void) | null = null;
        constructor(readonly url: string) {
          sockets.push(this);
        }
        close = vi.fn();
        frame(type: string, id: string, data: unknown) {
          this.onmessage?.(
            new MessageEvent("message", {
              data: `id: ${id}\nevent: ${type}\ndata: ${JSON.stringify(data)}\n\n`,
            })
          );
        }
      }
      const setups: SetupStream[] = [];
      const sockets: RegistrySocket[] = [];
      vi.stubGlobal("EventSource", SetupStream);
      vi.stubGlobal("WebSocket", RegistrySocket);
      let activeReads = 0;
      let archiveReads = 0;
      let localReads = 0;
      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        if (url.pathname === "/api/computers") return jsonResp({ error: "Unavailable" }, 503);
        if (url.pathname === "/api/session-labels") {
          localReads += 1;
          return jsonResp({ code: "route_not_found" }, 404);
        }
        if (!url.searchParams.has("archived")) {
          activeReads += 1;
          return jsonResp(CATALOG);
        }
        archiveReads += 1;
        if (archiveReads === 1) return jsonResp({ code: "route_not_found" }, 404);
        return jsonResp({ ...CATALOG, labels: [{ ...URGENT, archived: true }] });
      });
      const { result } = renderHook(
        () => {
          const registry = useComputers();
          const recovery = useSessionLabelCatalogRecovery(registry.enabledComputers);
          useComputersStream(registry.canRead, recovery);
          const catalog = useSessionLabelCatalog({ computerId: peer.id, includeArchived: true });
          const local = useSessionLabelCatalog({ computerId: LOCAL_COMPUTER_ID });
          return { registry, catalog, local };
        },
        { wrapper: makeWrapper(client) }
      );
      await waitFor(() => {
        expect(result.current.catalog.unsupported).toBe(true);
        expect(result.current.local.unsupported).toBe(true);
      });
      const changed = (computer: typeof peer) => {
        act(() => {
          sockets.at(-1)!.frame("computer.changed", "1", {
            data: { computer_id: peer.id, computer },
          });
        });
      };
      // The registry stream must not hold one of the browser's HTTP connections.
      expect(setups).toHaveLength(0);
      expect(sockets).toHaveLength(1);
      const reconnect = async () => {
        vi.useFakeTimers();
        try {
          sockets.at(-1)!.onclose?.(new CloseEvent("close", { code: 1006 }));
          await vi.advanceTimersByTimeAsync(500);
        } finally {
          vi.useRealTimers();
        }
        expect(sockets).toHaveLength(2);
        act(() => {
          sockets[1]!.onopen?.(new Event("open"));
        });
      };
      act(() => {
        sockets[0]!.onopen?.(new Event("open"));
      });
      expect(result.current.registry.isRefetchError).toBe(false);
      expect(client.isFetching({ queryKey: computerRegistryKeys.list() })).toBe(0);
      expect(archiveReads).toBe(1);
      if (event === "closed stream") {
        const onSetup = vi.fn(() => undefined);
        const stopSetup = openComputersStream({ onComputerSetup: onSetup });
        const second = vi.fn();
        const release = openComputersStream({ onComputerSetup: second });
        expect(setups).toHaveLength(1);
        release();
        release();
        const setup = setups[0]!;
        const data = { setup_id: "setup-1" };
        try {
          setup.dispatchEvent(
            new MessageEvent("computer.setup", { lastEventId: "7", data: JSON.stringify(data) })
          );
          expect(onSetup).toHaveBeenCalledTimes(1);
          expect(second).not.toHaveBeenCalled();
          setup.dispatchEvent(new Event("error"));
          await reconnect();
          expect(setups).toHaveLength(1);
          const { pathname, search } = new URL(sockets[1]!.url);
          expect(pathname + search).toBe("/api/computers/stream");
          act(() => {
            sockets[1]!.frame("computer.setup", "7", data);
          });
          expect(onSetup).toHaveBeenCalledTimes(1);

          setup.close();
          const stopNew = openComputersStream({ onComputerSetup: second });
          stopSetup();
          const stopShared = openComputersStream({ onComputerSetup: onSetup });
          try {
            expect(setups).toHaveLength(2);
            const replacement = setups[1]!;
            replacement.dispatchEvent(
              new MessageEvent("computer.setup", { data: JSON.stringify({ setup_id: "setup-2" }) })
            );
            expect(second).toHaveBeenCalledWith({ setup_id: "setup-2" });
            expect(onSetup).toHaveBeenCalledTimes(2);
            stopNew();
            expect(replacement.close).not.toHaveBeenCalled();
            stopShared();
            expect(replacement.close).toHaveBeenCalledTimes(1);
          } finally {
            stopNew();
            stopShared();
          }
        } finally {
          stopSetup();
        }
      } else if (event === "cursorless reconnect") {
        await reconnect();
      } else {
        changed(
          event === "reset after disconnect"
            ? { ...peer, status: "offline", route_in_use: null }
            : peer
        );
        await waitFor(() => expect(result.current.registry.isRefetchError).toBe(true));
        await reconnect();
        expect(new URL(sockets[1]!.url).searchParams.get("last_event_id")).toBe("1");
        expect(client.isFetching({ queryKey: computerRegistryKeys.list() })).toBe(0);
        expect(archiveReads).toBe(1);
        if (event === "computer.changed") {
          changed({ ...peer, version: "0.9.0" });
        } else {
          act(() => {
            sockets[1]!.frame("stream_reset", "2", {});
          });
        }
      }
      await waitFor(() => {
        expect(result.current.registry.isRefetchError).toBe(true);
        expect(result.current.catalog.archivedLabels).toHaveLength(1);
      });
      expect(result.current.registry.enabledComputers[0]?.version).toBe(peer.version);
      expect(archiveReads).toBe(2);
      expect(activeReads).toBe(1);
      expect(localReads).toBe(1);
    }
  );

  it.each(["active", "archived"])(
    "Should recover a late %s 404 once when an SSH route returns with a warning",
    async pending => {
      const client = new QueryClient();
      const late = createDeferred<Response>();
      const reads = { active: 0, archived: 0 };
      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const archived = new URL(String(input), "http://localhost").searchParams.has("archived");
        const kind = archived ? "archived" : "active";
        reads[kind] += 1;
        if (kind === pending && reads[kind] === 1) return late.promise;
        return jsonResp(
          archived ? { ...CATALOG, labels: [{ ...URGENT, archived: true }] } : CATALOG
        );
      });
      const peer = {
        id: "cmp_remote",
        status: "needs_attention",
        version: "0.9.0",
        last_connected_at: null,
      };
      const route = { id: "rt_ssh", kind: "ssh", label: "SSH" };
      const { result, rerender } = renderHook(
        ({ connected }) => {
          useSessionLabelCatalogRecovery([{ ...peer, route_in_use: connected ? route : null }]);
          return useSessionLabelCatalog({ computerId: peer.id, includeArchived: true });
        },
        { wrapper: makeWrapper(client), initialProps: { connected: false } }
      );
      await waitFor(() => expect(reads).toEqual({ active: 1, archived: 1 }));
      rerender({ connected: true });
      rerender({ connected: true });
      expect(reads).toEqual({ active: 1, archived: 1 });
      late.resolve(jsonResp({ code: "route_not_found" }, 404));
      await waitFor(() => {
        expect(result.current.catalog?.revision).toBe(CATALOG.revision);
        expect(result.current.archivedLabels).toHaveLength(1);
      });
      expect(reads).toEqual({
        active: pending === "active" ? 2 : 1,
        archived: pending === "archived" ? 2 : 1,
      });
    }
  );

  it("Should clear stale optimistic state after a 409 conflict and retry against fresh server revision preserving external edits (#103)", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const serverState: SessionRootLabelsResponse = {
      root_id: "sess-103",
      revision: "r0",
      catalog_revision: "c3",
      label_ids: [],
    };
    const patchBodies: SessionRootLabelsPatchRequest[] = [];
    let rootGets = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        return jsonResp(CATALOG);
      }
      if (url.pathname === "/api/workspaces/ws-103/sessions/sess-103/labels") {
        if (method === "GET") {
          rootGets += 1;
          return jsonResp({ ...serverState });
        }
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          patchBodies.push(body);
          if (body.expected_revision !== serverState.revision) {
            return jsonResp(
              {
                code: "session_label_stale",
                error: "Labels changed in another window.",
                current_revision: serverState.revision,
              },
              409
            );
          }
          const next = new Set(serverState.label_ids);
          for (const id of body.remove ?? []) next.delete(id);
          for (const id of body.add ?? []) next.add(id);
          serverState.label_ids = [...next];
          serverState.revision = `r${Number(serverState.revision.slice(1)) + 1}`;
          return jsonResp({ ...serverState });
        }
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const target = {
      ...primarySessionFixture,
      id: "sess-103",
      workspace_id: "ws-103",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [],
    };

    const { result } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );

    await waitFor(() => expect(result.current.catalog.labels).toHaveLength(4));
    await waitFor(() => expect(rootGets).toBeGreaterThanOrEqual(1));

    // 1. First edit inside open picker succeeds: r0 -> r1 with Urgent.
    await act(async () => {
      await result.current.applySingleChange([{ label: URGENT, add: true }]);
    });
    expect(patchBodies[0]).toMatchObject({ expected_revision: "r0", add: ["ll-urgent"] });
    expect(result.current.allSelected(URGENT.id)).toBe(true);

    // 2. External window edits the same root: r1 -> r2 adding Web.
    serverState.revision = "r2";
    serverState.label_ids = [URGENT.id, WEB.id];

    // 3. Second edit inside the SAME open picker hits 409 because expected_revision is still r1.
    await act(async () => {
      await result.current.applySingleChange([{ label: API, add: true }]);
    });
    expect(patchBodies[1]).toMatchObject({ expected_revision: "r1", add: ["ll-api"] });
    expect(result.current.applyFailure?.retryPatch).toEqual([{ label: API, add: true }]);

    // After 409 refetch settles, picker shows the external edit (Web) rather than stale optimistic state.
    await waitFor(() => expect(result.current.allSelected(WEB.id)).toBe(true));
    expect(result.current.allSelected(URGENT.id)).toBe(true);

    // 4. Retry inside the same open picker uses refreshed r2 and preserves external Web.
    await act(async () => {
      await result.current.applySingleChange(
        result.current.applyFailure!.retryPatch!,
        result.current.applyFailure!.retryCatalogRevision,
        { refetchBeforeApply: true }
      );
    });
    expect(patchBodies[2]).toMatchObject({ expected_revision: "r2", add: ["ll-api"] });
    expect(patchBodies[2]?.remove ?? []).toEqual([]);
    expect(result.current.applyFailure).toBeNull();
    expect(serverState.revision).toBe("r3");
    expect(serverState.label_ids).toEqual([URGENT.id, WEB.id, API.id]);
    expect(result.current.allSelected(URGENT.id)).toBe(true);
    expect(result.current.allSelected(WEB.id)).toBe(true);
    expect(result.current.allSelected(API.id)).toBe(true);
  });

  it("Should invalidate each edited and stale bulk root narrowly, refresh workspace list once, and trigger a fresh GET before next single PATCH (#114 R6)", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const scopes = {
      a: { workspaceId: "ws-bulk", sessionId: "sess-a", profile: "default" },
      b: { workspaceId: "ws-bulk", sessionId: "sess-b", profile: "default" },
      c: { workspaceId: "ws-bulk", sessionId: "sess-c", profile: "default" },
      other: { workspaceId: "ws-bulk", sessionId: "sess-other", profile: "default" },
    };

    for (const scope of Object.values(scopes)) {
      client.setQueryData(sessionRootLabelsOptions(scope, LOCAL_COMPUTER_ID).queryKey, {
        root_id: scope.sessionId,
        revision: "r1",
        catalog_revision: "c3",
        label_ids: [],
      } satisfies SessionRootLabelsResponse);
    }

    const invalidateSpy = vi.spyOn(client, "invalidateQueries");
    let rootAGets = 0;
    const rootAPatches: SessionRootLabelsPatchRequest[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        return jsonResp(CATALOG);
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-c/labels" && method === "PATCH") {
        return jsonResp({ code: "session_label_stale", error: "Stale root C" }, 409);
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-a/labels") {
        if (method === "GET") {
          rootAGets += 1;
          return jsonResp({
            session_id: "sess-a",
            revision: "r2",
            catalog_revision: "c3",
            label_ids: [URGENT.id],
            labels: [URGENT],
          });
        }
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          rootAPatches.push(body);
          return jsonResp({
            session_id: "sess-a",
            revision: body.expected_revision === "r1" ? "r2" : "r3",
            catalog_revision: "c3",
            label_ids: body.add ?? [],
            labels: [],
          });
        }
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-b/labels" && method === "PATCH") {
        const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
        return jsonResp({
          session_id: "sess-b",
          revision: "r2",
          catalog_revision: "c3",
          label_ids: body.add ?? [],
          labels: [],
        });
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const { result: mutHook } = renderHook(() => useSessionRootLabelsMutation(), {
      wrapper: makeWrapper(client),
    });

    let outcome: Awaited<ReturnType<typeof mutHook.current.patchBulkRoots>> | undefined;
    await act(async () => {
      outcome = await mutHook.current.patchBulkRoots(
        [
          {
            scope: scopes.a,
            title: "Root A",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
          {
            scope: scopes.b,
            title: "Root B",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
          {
            scope: scopes.c,
            title: "Root C",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
        ],
        LOCAL_COMPUTER_ID
      );
    });

    expect(outcome?.succeededIds).toEqual(["sess-a", "sess-b"]);
    expect(outcome?.failures).toHaveLength(1);
    expect(outcome?.failures[0]?.sessionId).toBe("sess-c");

    // Edited roots A & B plus stale root C are invalidated; unrelated root Other stays untouched.
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.a, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.b, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.c, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.other, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(false);

    // Workspace list invalidation ran ONCE for ws-bulk (not repeated per root).
    const keys = sessionKeys.forComputer(LOCAL_COMPUTER_ID);
    const wsListKey = JSON.stringify(keys.workspaceLists("ws-bulk"));
    const wsListInvalidations = invalidateSpy.mock.calls.filter(
      ([filters]) => JSON.stringify(filters?.queryKey) === wsListKey
    );
    expect(wsListInvalidations).toHaveLength(1);

    // Opening a single-root picker on A next triggers a fresh GET (r2) before PATCH sends expected_revision: "r2".
    const staleCardProp = {
      ...primarySessionFixture,
      id: "sess-a",
      workspace_id: "ws-bulk",
      profile_name: "default",
      label_revision: "r1",
      session_labels: [],
    };
    const { result: picker } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [staleCardProp],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );

    await waitFor(() => expect(rootAGets).toBe(1));
    await waitFor(() => expect(picker.current.allSelected(URGENT.id)).toBe(true));

    await act(async () => {
      await picker.current.applySingleChange([{ label: WEB, add: true }]);
    });
    expect(rootAPatches.at(-1)).toMatchObject({ expected_revision: "r2", add: [WEB.id] });
  });

  it("Should reconcile fresh catalog membership on single and bulk retry so moving a label out of a Single group never removes an unrelated group member", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    let currentCatalog: SessionLabelCatalogResponse = CATALOG;
    const rootSingle: SessionRootLabelsResponse = {
      root_id: "sess-move-1",
      revision: "r0",
      catalog_revision: "c3",
      label_ids: [HIGH.id],
    };
    const rootBulk: SessionRootLabelsResponse = {
      root_id: "sess-move-2",
      revision: "r0",
      catalog_revision: "c3",
      label_ids: [HIGH.id],
    };
    const patchBodiesBySession = new Map<string, SessionRootLabelsPatchRequest[]>();

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        return jsonResp(currentCatalog);
      }
      const match = /^\/api\/workspaces\/ws-move\/sessions\/([^/]+)\/labels$/.exec(url.pathname);
      if (match) {
        const sid = match[1]!;
        const state = sid === "sess-move-1" ? rootSingle : rootBulk;
        if (method === "GET") return jsonResp({ ...state });
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          const list = patchBodiesBySession.get(sid) ?? [];
          list.push(body);
          patchBodiesBySession.set(sid, list);
          if (body.catalog_revision !== currentCatalog.revision) {
            return jsonResp(
              {
                code: "session_label_stale",
                error: "Catalog changed",
                current_revision: state.revision,
              },
              409
            );
          }
          const next = new Set(state.label_ids);
          for (const id of body.remove ?? []) next.delete(id);
          for (const id of body.add ?? []) next.add(id);
          state.label_ids = [...next];
          state.revision = `r${Number(state.revision.slice(1)) + 1}`;
          return jsonResp({ ...state });
        }
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const target1 = {
      ...primarySessionFixture,
      id: "sess-move-1",
      workspace_id: "ws-move",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [HIGH],
    };
    const target2 = {
      ...primarySessionFixture,
      id: "sess-move-2",
      workspace_id: "ws-move",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [HIGH],
    };

    const { result: singlePicker } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target1],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );
    await waitFor(() => expect(singlePicker.current.catalog.revision).toBe("c3"));

    // Move Urgent OUT of Single group Priority into Ungrouped on server (c3 -> c4) before first PATCH lands.
    const urgentUngrouped: SessionLabelPayload = { ...URGENT, group_id: null };
    currentCatalog = {
      ...CATALOG,
      revision: "c4",
      labels: [urgentUngrouped, HIGH, WEB, API],
    };
    rootSingle.catalog_revision = "c4";
    rootBulk.catalog_revision = "c4";

    // Initial single PATCH with stale c3 fails 409 (and had attempted remove: [HIGH.id]).
    await act(async () => {
      await singlePicker.current.applySingleChange([{ label: URGENT, add: true }]);
    });
    expect(singlePicker.current.applyFailure?.retryPatch).toEqual([{ label: URGENT, add: true }]);

    // Single Retry fetches fresh c4 + root: adds Urgent WITHOUT removing High!
    await act(async () => {
      await singlePicker.current.applySingleChange(
        singlePicker.current.applyFailure!.retryPatch!,
        singlePicker.current.applyFailure!.retryCatalogRevision,
        { refetchBeforeApply: true }
      );
    });
    const singleRetryPatch = patchBodiesBySession.get("sess-move-1")?.at(-1);
    expect(singleRetryPatch).toMatchObject({
      expected_revision: "r0",
      catalog_revision: "c4",
      add: [URGENT.id],
    });
    expect(singleRetryPatch?.remove ?? []).toEqual([]);
    expect(rootSingle.label_ids).toEqual([HIGH.id, URGENT.id]);

    // Bulk picker rendered with stale c3 catalog -> first bulk apply fails 409 -> bulk retry preserves High!
    const bulkClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    currentCatalog = CATALOG;
    rootBulk.catalog_revision = "c3";
    const { result: bulkPicker } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target1, target2],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(bulkClient) }
    );
    await waitFor(() => expect(bulkPicker.current.catalog.revision).toBe("c3"));

    currentCatalog = { ...CATALOG, revision: "c4", labels: [urgentUngrouped, HIGH, WEB, API] };
    rootBulk.catalog_revision = "c4";

    await act(async () => {
      await bulkPicker.current.handleApplyBulk(undefined, [{ label: URGENT, add: true }]);
    });
    expect(bulkPicker.current.bulkFailures.some(f => f.sessionId === "sess-move-2")).toBe(true);

    await act(async () => {
      await bulkPicker.current.handleApplyBulk(
        ["sess-move-2"],
        bulkPicker.current.bulkRetryChanges
      );
    });
    const bulkRetryPatch = patchBodiesBySession.get("sess-move-2")?.at(-1);
    expect(bulkRetryPatch).toMatchObject({
      expected_revision: "r0",
      catalog_revision: "c4",
      add: [URGENT.id],
    });
    expect(bulkRetryPatch?.remove ?? []).toEqual([]);
    expect(rootBulk.label_ids).toEqual([HIGH.id, URGENT.id]);
  });

  it("Should send zero PATCH and keep recovery visible when retry refresh fails with cached data or when the added label was archived", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    let failRootRefresh = false;
    let failCatalogRefresh = false;
    let currentCatalog: SessionLabelCatalogResponse = CATALOG;
    const serverState: SessionRootLabelsResponse = {
      root_id: "sess-guard",
      revision: "r0",
      catalog_revision: "c3",
      label_ids: [],
    };
    let patchCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        if (failCatalogRefresh) return jsonResp({ error: { message: "catalog offline" } }, 503);
        return jsonResp(currentCatalog);
      }
      if (url.pathname === "/api/workspaces/ws-guard/sessions/sess-guard/labels") {
        if (method === "GET") {
          if (failRootRefresh) return jsonResp({ error: { message: "root offline" } }, 503);
          return jsonResp({ ...serverState });
        }
        if (method === "PATCH") {
          patchCount += 1;
          return jsonResp({ code: "session_label_stale", error: "Stale" }, 409);
        }
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const target = {
      ...primarySessionFixture,
      id: "sess-guard",
      workspace_id: "ws-guard",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [],
    };
    const { result } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );
    await waitFor(() => expect(result.current.catalog.revision).toBe("c3"));

    // Initial PATCH fails 409 (patchCount = 1), priming cached root + catalog data.
    await act(async () => {
      await result.current.applySingleChange([{ label: URGENT, add: true }]);
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure).not.toBeNull();

    // 1. Root refresh fails while cached data exists -> ZERO PATCH sent, recovery stays visible.
    failRootRefresh = true;
    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure).not.toBeNull();

    // 2. Catalog refresh fails while cached data exists -> ZERO PATCH sent, recovery stays visible.
    failRootRefresh = false;
    failCatalogRefresh = true;
    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure).not.toBeNull();

    // 3. Urgent archived/removed in fresh catalog c4 -> ZERO PATCH sent, recovery stays visible.
    failCatalogRefresh = false;
    currentCatalog = { ...CATALOG, revision: "c4", labels: [HIGH, WEB, API] };
    serverState.catalog_revision = "c4";
    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure?.message).toMatch(/no longer available/i);

    // 4. Blank root.catalog_revision -> ZERO PATCH sent, recovery stays visible.
    currentCatalog = CATALOG;
    serverState.catalog_revision = "   ";
    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure?.message).toMatch(/incomplete/i);

    // 5. Wrong root_id returned by fresh root GET -> ZERO PATCH sent, recovery stays visible.
    serverState.catalog_revision = "c3";
    serverState.root_id = "sess-wrong-root";
    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(patchCount).toBe(1);
    expect(result.current.applyFailure?.message).toMatch(/incomplete/i);

    // 6. Bulk retry with wrong root_id or blank catalog_revision -> ZERO PATCH sent, bulk recovery stays visible.
    const bulkTargetA = {
      ...primarySessionFixture,
      id: "sess-guard",
      workspace_id: "ws-guard",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [],
    };
    const bulkTargetB = {
      ...primarySessionFixture,
      id: "sess-guard-b",
      workspace_id: "ws-guard",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [],
    };
    const { result: bulkPicker } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [bulkTargetA, bulkTargetB],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );
    await waitFor(() => expect(bulkPicker.current.catalog.revision).toBe("c3"));
    const patchesBeforeBulkRetry = patchCount;
    await act(async () => {
      await bulkPicker.current.handleApplyBulk(["sess-guard"], [{ label: URGENT, add: true }]);
    });
    expect(patchCount).toBe(patchesBeforeBulkRetry);
    expect(bulkPicker.current.bulkFailures).toHaveLength(1);
    expect(bulkPicker.current.bulkFailures[0]?.sessionId).toBe("sess-guard");
    expect(bulkPicker.current.bulkFailures[0]?.message).toMatch(/incomplete/i);
  });

  it("Should preserve explicit removal of an already-assigned archived label on retry without clear_group", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const archivedLegacy: SessionLabelPayload = {
      id: "ll-legacy",
      name: "Legacy",
      name_key: "legacy",
      color: "#64748B",
      group_id: "lg-prio",
      position: 5,
      archived: true,
    };
    const serverState: SessionRootLabelsResponse = {
      root_id: "sess-arch-rm",
      revision: "r1",
      catalog_revision: "c3",
      label_ids: [archivedLegacy.id],
    };
    const patchBodies: SessionRootLabelsPatchRequest[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        // Active catalog omits archivedLegacy.
        return jsonResp(CATALOG);
      }
      if (url.pathname === "/api/workspaces/ws-arch/sessions/sess-arch-rm/labels") {
        if (method === "GET") return jsonResp({ ...serverState });
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          patchBodies.push(body);
          if (body.expected_revision !== serverState.revision) {
            return jsonResp(
              {
                code: "session_label_stale",
                error: "Stale",
                current_revision: serverState.revision,
              },
              409
            );
          }
          serverState.label_ids = serverState.label_ids.filter(
            id => !(body.remove ?? []).includes(id)
          );
          serverState.revision = "r2";
          return jsonResp({ ...serverState });
        }
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const target = {
      ...primarySessionFixture,
      id: "sess-arch-rm",
      workspace_id: "ws-arch",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [archivedLegacy],
    };
    const { result } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );
    await waitFor(() => expect(result.current.catalog.revision).toBe("c3"));

    // Force an external revision bump so initial remove hits 409, then Retry succeeds with remove: ["ll-legacy"].
    serverState.revision = "r2";
    await act(async () => {
      await result.current.applySingleChange([{ label: archivedLegacy, add: false }]);
    });
    expect(result.current.applyFailure?.retryPatch).toEqual([
      { label: archivedLegacy, add: false },
    ]);

    await act(async () => {
      await result.current.applySingleChange(result.current.applyFailure!.retryPatch!, undefined, {
        refetchBeforeApply: true,
      });
    });
    expect(result.current.applyFailure).toBeNull();
    const retryBody = patchBodies.at(-1);
    expect(retryBody).toEqual({
      expected_revision: "r2",
      catalog_revision: "c3",
      remove: [archivedLegacy.id],
    });
    expect(serverState.label_ids).toEqual([]);
  });
});
