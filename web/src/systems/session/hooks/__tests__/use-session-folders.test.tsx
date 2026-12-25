// Suite: session folder layout writes
// Invariant: a manual reorder patches the served catalog page at once, sends the
// container's full order to the daemon, and restores the whole envelope when
// the daemon refuses; a bulk move is one atomic write that settles its promise
// with the daemon's answer; a delete clears membership optimistically; a failed folder
// read keeps the list flat and offers a retry that loads the layout. Project folders
// (#1044, useWorkspaceLayout) patch the profile's layout the same way and restore it.
// Owning layer: useSessionFolders / useWorkspaceLayout (query cache + adapter); fetch is the I/O boundary.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { toastError } = vi.hoisted(() => ({ toastError: vi.fn() }));
vi.mock("sonner", () => ({ toast: { error: toastError } }));

import { primarySessionFixture } from "../../testing";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import type { SessionCatalogPageResponse, SessionPayload } from "../../types";
import { useSessionFolders } from "../use-session-folders";
import { useSessionPinnedOrder } from "../use-session-pinned-order";
import { useWorkspaceLayout } from "../use-workspace-layout";
import { createDeferred } from "@/test/event-recorder";

const folder = {
  id: "sfold-a",
  name: "Alpha",
  workspace_id: "ws",
  profile_id: "default",
  position: 0,
  session_count: 1,
  created_at: "2026-10-17T00:00:00Z",
  updated_at: "2026-10-17T00:00:00Z",
};
const session = (id: string, folderId?: string): SessionPayload =>
  ({
    ...primarySessionFixture,
    id,
    archived_at: null,
    ...(folderId ? { folder_id: folderId } : {}),
  }) as SessionPayload;
const pageKey = [...sessionKeys.workspaceLists("ws"), "page", { workspace_id: "ws" }];
const envelope = {
  pageParams: [undefined],
  pages: [
    {
      sessions: [session("a"), session("b"), session("c", "sfold-a")],
      page: { has_more: false, limit: 100 },
    } as unknown as SessionCatalogPageResponse,
  ],
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function setup(writeStatus: number, folderReads: number[] = []) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  queryClient.setQueryData(pageKey, structuredClone(envelope));
  const writes: Request[] = [];
  vi.mocked(globalThis.fetch).mockImplementation(async input => {
    const request = input as Request;
    if (request.method === "GET") {
      const status = folderReads.shift() ?? 200;
      return status === 200 ? json({ folders: [folder] }) : json({ error: "unavailable" }, status);
    }
    writes.push(request);
    return writeStatus === 200
      ? json({ folders: [folder] })
      : json({ error: "layout changed concurrently" }, writeStatus);
  });
  const { result } = renderHook(
    () => useSessionFolders({ workspaceId: "ws", profile: "default", enabled: true }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    }
  );
  const order = () =>
    queryClient
      .getQueryData<typeof envelope>(pageKey)
      ?.pages[0]?.sessions.map(item => [item.id, item.folder_id ?? null]);
  return { queryClient, result, writes, order };
}

describe("useSessionFolders", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    toastError.mockClear();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should expose no layout until the folder list loads", async () => {
    const { result } = setup(200);
    expect(result.current.layout).toBeUndefined();
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));
  });

  it("Should report a failed folder read and load the layout on retry", async () => {
    const { result } = setup(200, [503]);
    await waitFor(() => expect(result.current.loadError).toBeDefined());
    expect(result.current.layout).toBeUndefined();

    act(() => result.current.loadError?.retry());
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));
    expect(result.current.loadError).toBeUndefined();
  });

  it("Should reorder optimistically and restore the full envelope when the daemon refuses", async () => {
    const { result, writes, order } = setup(409);
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    act(() => result.current.layout?.reorderSessions(null, ["b", "a"]));
    await waitFor(() => expect(writes).toHaveLength(1));
    const request = writes[0]!;
    expect(new URL(request.url).pathname).toBe("/api/workspaces/ws/session-order/sessions");
    expect(request.method).toBe("PUT");
    expect(await request.clone().json()).toEqual({ session_ids: ["b", "a"] });

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith("Couldn't reorder the sessions.", expect.anything())
    );
    expect(order()).toEqual([
      ["a", null],
      ["b", null],
      ["c", "sfold-a"],
    ]);
  });

  it("Should keep the optimistic order and folder once the daemon accepts", async () => {
    const { result, writes, order } = setup(200);
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    act(() => result.current.layout?.reorderSessions("sfold-a", ["a", "c"]));
    await waitFor(() =>
      expect(order()).toEqual([
        ["a", "sfold-a"],
        ["b", null],
        ["c", "sfold-a"],
      ])
    );
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(await writes[0]!.clone().json()).toEqual({
      folder_id: "sfold-a",
      session_ids: ["a", "c"],
    });
    expect(toastError).not.toHaveBeenCalled();
  });

  it.each([
    [
      200,
      [
        ["b", "sfold-a"],
        ["a", "sfold-a"],
        ["c", "sfold-a"],
      ],
    ],
    [
      409,
      [
        ["a", null],
        ["b", null],
        ["c", "sfold-a"],
      ],
    ],
  ])("Should move several sessions in one write (daemon answers %i)", async (status, settled) => {
    const { result, writes, order } = setup(status);
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    let outcome: Promise<void> | undefined;
    act(() => {
      outcome = result.current.layout?.moveSessions(["b", "a"], "sfold-a");
    });
    if (status === 200) await act(async () => outcome);
    else await act(async () => expect(outcome).rejects.toThrow("layout changed concurrently"));

    expect(writes).toHaveLength(1);
    expect(new URL(writes[0]!.url).pathname).toBe("/api/workspaces/ws/session-order/sessions");
    expect(await writes[0]!.clone().json()).toEqual({
      folder_id: "sfold-a",
      session_ids: ["b", "a"],
    });
    expect(order()).toEqual(settled);
    if (status === 200) expect(toastError).not.toHaveBeenCalled();
    else expect(toastError).toHaveBeenCalledWith("Couldn't move the sessions.", expect.anything());
  });

  it("Should show moved sessions first in the folder on a Manual-sorted page", async () => {
    const { queryClient, result } = setup(200);
    const manualKey = [
      ...sessionKeys.workspaceLists("ws"),
      "page",
      { workspace_id: "ws", sort: "manual" },
    ];
    queryClient.setQueryData(manualKey, structuredClone(envelope));
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    let release: () => void = () => undefined;
    const fetchMock = vi.mocked(globalThis.fetch);
    const settled = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async input => {
      if ((input as Request).method === "GET") return settled(input);
      await new Promise<void>(resolve => {
        release = resolve;
      });
      return json({ folders: [folder] });
    });
    let outcome: Promise<void> | undefined;
    act(() => {
      outcome = result.current.layout?.moveSessions(["a"], "sfold-a");
    });
    const ids = (key: unknown[]) =>
      queryClient.getQueryData<typeof envelope>(key)?.pages[0]?.sessions.map(item => item.id);
    await waitFor(() => expect(ids(manualKey)).toEqual(["b", "a", "c"]));
    expect(ids(pageKey)).toEqual(["a", "b", "c"]);
    await act(async () => {
      release();
      await outcome;
    });
  });

  it("Should send rapid layout writes one at a time in action order", async () => {
    const { result, writes } = setup(200);
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));
    const firstResponse = createDeferred<Response>();
    const firstStarted = createDeferred<void>();
    const secondStarted = createDeferred<void>();
    const fetchMock = vi.mocked(globalThis.fetch);
    const settled = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async input => {
      const request = input as Request;
      if (request.method !== "GET" && writes.length === 0) {
        writes.push(request);
        firstStarted.resolve();
        return firstResponse.promise;
      }
      const response = settled(input);
      if (request.method !== "GET") secondStarted.resolve();
      return response;
    });

    act(() => {
      result.current.layout?.reorderFolders(["sfold-a"]);
      result.current.layout?.reorderSessions(null, ["b", "a"]);
    });
    await firstStarted.promise;
    expect(writes).toHaveLength(1);
    await act(async () => {});
    expect(writes).toHaveLength(1);

    await act(async () => {
      firstResponse.resolve(json({ folders: [folder] }));
      await secondStarted.promise;
    });
    expect(writes).toHaveLength(2);
    expect(new URL(writes[0]!.url).pathname).toBe("/api/workspaces/ws/session-order/folders");
    expect(new URL(writes[1]!.url).pathname).toBe("/api/workspaces/ws/session-order/sessions");
  });

  it("Should clear membership at once when a folder is deleted", async () => {
    const { result, writes, order } = setup(200);
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    let pending: Promise<void> | undefined;
    act(() => {
      pending = result.current.layout?.deleteFolder("sfold-a");
    });
    await waitFor(() =>
      expect(order()).toEqual([
        ["a", null],
        ["b", null],
        ["c", null],
      ])
    );
    await act(async () => pending);
    expect(writes[0]!.method).toBe("DELETE");
    expect(new URL(writes[0]!.url).pathname).toBe("/api/workspaces/ws/session-folders/sfold-a");
  });

  it("Should ignore single-page catalog entries during optimistic folder patches and rollback", async () => {
    const { queryClient, result, writes, order } = setup(409);
    const singlePageHeadKey = sessionCatalogPageQueryOptions(
      {
        workspace_id: "ws",
        profile: "prof-b",
        sort: "label",
        label_sort_group: "g-prio",
        label_catalog_revision: "c2",
      },
      undefined
    ).queryKey;
    const singlePageNextKey = sessionCatalogPageQueryOptions(
      {
        workspace_id: "ws",
        profile: "prof-b",
        sort: "label",
        label_sort_group: "g-prio",
        label_catalog_revision: "c2",
      },
      "cur-2"
    ).queryKey;
    const headPage: SessionCatalogPageResponse = {
      sessions: [session("other-1")],
      label_catalog_revision: "c2",
      page: { has_more: true, next_cursor: "cur-2", limit: 50 },
    };
    const nextPage: SessionCatalogPageResponse = {
      sessions: [session("other-2")],
      label_catalog_revision: "c2",
      page: { has_more: false, next_cursor: "", limit: 50 },
    };
    queryClient.setQueryData(singlePageHeadKey, headPage);
    queryClient.setQueryData(singlePageNextKey, nextPage);

    const headQuery = queryClient
      .getQueryCache()
      .find({ queryKey: singlePageHeadKey, exact: true });
    const nextQuery = queryClient
      .getQueryCache()
      .find({ queryKey: singlePageNextKey, exact: true });
    expect(headQuery).toBeDefined();
    expect(nextQuery).toBeDefined();
    const headUpdatesBefore = headQuery!.state.dataUpdateCount;
    const nextUpdatesBefore = nextQuery!.state.dataUpdateCount;

    const singlePageEvents: string[] = [];
    const unsubscribe = queryClient.getQueryCache().subscribe(event => {
      if (event.type !== "updated" || event.action.type !== "success") return;
      if (event.query === headQuery || event.query === nextQuery) {
        singlePageEvents.push(`${event.query.queryHash}:${String(Boolean(event.action.manual))}`);
      }
    });

    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    let outcome: Promise<void> | undefined;
    act(() => {
      outcome = result.current.layout?.moveSessions(["b", "a"], "sfold-a");
    });
    await act(async () => {
      await expect(outcome).rejects.toThrow("layout changed concurrently");
    });
    unsubscribe();

    expect(writes).toHaveLength(1);
    expect(order()).toEqual([
      ["a", null],
      ["b", null],
      ["c", "sfold-a"],
    ]);
    // Single-page Together entries under the same workspace prefix were never patched or rolled back.
    expect(queryClient.getQueryData(singlePageHeadKey)).toBe(headPage);
    expect(queryClient.getQueryData(singlePageNextKey)).toBe(nextPage);
    expect(headQuery!.state.dataUpdateCount).toBe(headUpdatesBefore);
    expect(nextQuery!.state.dataUpdateCount).toBe(nextUpdatesBefore);
    expect(singlePageEvents).toEqual([]);
  });

  it("Should keep single-page entries untouched on accepted folder move and skip rollback on newer infinite reads", async () => {
    const { queryClient, result, writes, order } = setup(200);
    const singlePageKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws", profile: "prof-b", unlabeled: true },
      undefined
    ).queryKey;
    const singlePage: SessionCatalogPageResponse = {
      sessions: [session("other-1")],
      page: { has_more: false, next_cursor: "", limit: 50 },
    };
    queryClient.setQueryData(singlePageKey, singlePage);
    const singlePageQuery = queryClient
      .getQueryCache()
      .find({ queryKey: singlePageKey, exact: true });
    const updatesBefore = singlePageQuery!.state.dataUpdateCount;

    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));

    act(() => result.current.layout?.moveSession("a", "sfold-a"));
    await waitFor(() => expect(writes).toHaveLength(1));
    await waitFor(() =>
      expect(order()).toEqual([
        ["b", null],
        ["c", "sfold-a"],
        ["a", "sfold-a"],
      ])
    );
    expect(queryClient.getQueryData(singlePageKey)).toBe(singlePage);
    expect(singlePageQuery!.state.dataUpdateCount).toBe(updatesBefore);

    // If a refused write races a newer infinite read on pageKey, rollback preserves the newer read.
    const writeGate = createDeferred<Response>();
    const fetchMock = vi.mocked(globalThis.fetch);
    const settled = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async input => {
      if ((input as Request).method === "GET") return settled(input);
      writes.push(input as Request);
      return writeGate.promise;
    });

    let refused: Promise<void> | undefined;
    act(() => {
      refused = result.current.layout?.moveSessions(["b"], "sfold-a");
    });
    await waitFor(() => expect(writes).toHaveLength(2));

    const fresherEnvelope = {
      pageParams: [undefined],
      pages: [
        {
          sessions: [session("fresh-1"), session("c", "sfold-a")],
          page: { has_more: false, limit: 100 },
        } as unknown as SessionCatalogPageResponse,
      ],
    };
    const heldFresher = queryClient.setQueryData(pageKey, fresherEnvelope);

    await act(async () => {
      writeGate.resolve(json({ error: "layout changed concurrently" }, 409));
      await expect(refused).rejects.toThrow("layout changed concurrently");
    });
    expect(queryClient.getQueryData(pageKey)).toBe(heldFresher);
    expect(order()).toEqual([
      ["fresh-1", null],
      ["c", "sfold-a"],
    ]);
    expect(queryClient.getQueryData(singlePageKey)).toBe(singlePage);
    expect(singlePageQuery!.state.dataUpdateCount).toBe(updatesBefore);
  });
});

describe("useWorkspaceLayout", () => {
  const projectFolder = {
    id: "wfold-a",
    name: "Clients",
    profile_id: "default",
    position: 0,
    workspace_count: 1,
    created_at: "2026-10-29T00:00:00Z",
    updated_at: "2026-10-29T00:00:00Z",
  };
  const served = {
    folders: [projectFolder],
    placements: [{ workspace_id: "ws-a", folder_id: "wfold-a", position: 0 }],
  };
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    toastError.mockClear();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should move a project optimistically and restore the layout when the daemon refuses", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const writes: Request[] = [];
    let refuse: () => void = () => undefined;
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "GET") return json(served);
      writes.push(request);
      // Hold the write so the optimistic placement is observable before the refusal.
      await new Promise<void>(resolve => (refuse = resolve));
      return json({ error: "workspace not found" }, 404);
    });
    const { result } = renderHook(() => useWorkspaceLayout({ profile: "work", enabled: true }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    await waitFor(() => expect(result.current.layout?.folders).toHaveLength(1));
    const placements = () =>
      queryClient.getQueryData<typeof served>(sessionKeys.workspaceLayout("work"))?.placements;

    act(() => result.current.layout?.moveWorkspace("ws-b", "wfold-a"));
    await waitFor(() => expect(writes).toHaveLength(1));
    const request = writes[0]!;
    expect(new URL(request.url).pathname).toBe("/api/workspace-order/move");
    expect(new URL(request.url).searchParams.get("profile")).toBe("work");
    expect(await request.clone().json()).toEqual({ workspace_id: "ws-b", folder_id: "wfold-a" });
    expect(placements()).toContainEqual(
      expect.objectContaining({ workspace_id: "ws-b", folder_id: "wfold-a" })
    );
    act(() => refuse());
    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith("Couldn't move the project.", expect.anything())
    );
    expect(placements()).toEqual(served.placements);
  });
});

describe("useSessionPinnedOrder", () => {
  const pinnedKey = [
    ...sessionKeys.workspaceLists("ws"),
    "page",
    { workspace_id: "ws", sort: "pinned" },
  ];
  const makePin = (id: string): SessionPayload =>
    ({
      ...primarySessionFixture,
      id,
      archived_at: null,
      pinned_at: "2026-10-17T00:00:00Z",
    }) as SessionPayload;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    toastError.mockClear();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should reorder pins optimistically across accumulated page boundaries and keep order if refetch fails", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const page0 = Array.from({ length: 100 }, (_, index) => makePin(`p-${index + 1}`));
    const page1 = [makePin("p-101"), makePin("p-102")];
    queryClient.setQueryData(pinnedKey, {
      pageParams: [undefined, "cursor-2"],
      pages: [
        { sessions: page0, page: { has_more: true, next_cursor: "cursor-2", limit: 100 } },
        { sessions: page1, page: { has_more: false, limit: 100 } },
      ] as unknown as SessionCatalogPageResponse[],
    });

    const writes: Array<{ path: string; body: { pinned?: boolean; session_ids: string[] } }> = [];
    const writeGate = createDeferred<Response>();
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "PUT") {
        writes.push({
          path: new URL(request.url).pathname,
          body: (await request.clone().json()) as { pinned?: boolean; session_ids: string[] },
        });
        return writeGate.promise;
      }
      // Simulate a failed background refresh after the save succeeds.
      return json({ error: "temporary refresh outage" }, 503);
    });

    const { result } = renderHook(
      () => useSessionPinnedOrder({ computerId: "local", workspaceId: "ws", profile: "default" }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );

    act(() => result.current?.(["p-101", "p-100"]));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]).toEqual({
      path: "/api/workspaces/ws/session-order/sessions",
      body: { pinned: true, session_ids: ["p-101", "p-100"] },
    });

    const readBoundary = () => {
      const data = queryClient.getQueryData<typeof envelope>(pinnedKey);
      return {
        page0Last: data?.pages[0]?.sessions.at(-1)?.id,
        page1First: data?.pages[1]?.sessions[0]?.id,
      };
    };
    expect(readBoundary()).toEqual({ page0Last: "p-101", page1First: "p-100" });

    await act(async () => {
      writeGate.resolve(json({ folders: [] }));
    });
    expect(toastError).not.toHaveBeenCalled();
    expect(readBoundary()).toEqual({ page0Last: "p-101", page1First: "p-100" });
  });

  it("Should keep every pinned reorder request within 500 IDs when more than 500 pins are loaded", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const allPins = Array.from({ length: 550 }, (_, index) => makePin(`p-${index}`));
    const pages = Array.from({ length: 6 }, (_, pageIndex) => ({
      sessions: allPins.slice(pageIndex * 100, (pageIndex + 1) * 100),
      page: { has_more: pageIndex < 5, limit: 100 },
    })) as unknown as SessionCatalogPageResponse[];
    queryClient.setQueryData(pinnedKey, {
      pageParams: [undefined, "c2", "c3", "c4", "c5", "c6"],
      pages,
    });

    const sentBatches: string[][] = [];
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "PUT") {
        const body = (await request.clone().json()) as { session_ids: string[] };
        sentBatches.push(body.session_ids);
      }
      return json({ folders: [] });
    });

    const { result } = renderHook(
      () =>
        useSessionPinnedOrder(
          { computerId: "local", workspaceId: "ws", profile: "default" },
          allPins
        ),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );

    // Dragging the last pin (index 549) before the first pin (index 0) spans 550 slots (> 500).
    const fullNext = ["p-549", ...allPins.slice(0, 549).map(item => item.id)];
    act(() => result.current?.(fullNext));

    await waitFor(() => expect(sentBatches).toHaveLength(2));
    expect(sentBatches.every(batch => batch.length <= 500)).toBe(true);
    expect(sentBatches[0]).toHaveLength(500);
    expect(sentBatches[1]).toHaveLength(51);

    const updatedIds = queryClient
      .getQueryData<typeof envelope>(pinnedKey)
      ?.pages.flatMap(page => page.sessions.map(item => item.id));
    expect(updatedIds?.slice(0, 3)).toEqual(["p-549", "p-0", "p-1"]);
    expect(updatedIds?.at(-1)).toBe("p-548");
    expect(toastError).not.toHaveBeenCalled();
  });

  it("Should not skip a pin reorder when an inactive cached query holds a stale opposite order", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const staleWorktreeKey = [
      ...sessionKeys.workspaceLists("ws"),
      "page",
      { workspace_id: "ws", sort: "pinned", worktree: "wt-old" },
    ];
    // Stale inactive query already lists [p-b, p-a], while the current visible list shows [p-a, p-b].
    queryClient.setQueryData(staleWorktreeKey, {
      pageParams: [undefined],
      pages: [
        {
          sessions: [makePin("p-b"), makePin("p-a")],
          page: { has_more: false, limit: 100 },
        },
      ] as unknown as SessionCatalogPageResponse[],
    });
    const currentSessions = [makePin("p-a"), makePin("p-b")];
    queryClient.setQueryData(pinnedKey, {
      pageParams: [undefined],
      pages: [
        {
          sessions: currentSessions,
          page: { has_more: false, limit: 100 },
        },
      ] as unknown as SessionCatalogPageResponse[],
    });

    const sent: string[][] = [];
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "PUT") {
        const body = (await request.clone().json()) as { session_ids: string[] };
        sent.push(body.session_ids);
      }
      return json({ folders: [] });
    });

    const { result } = renderHook(
      () =>
        useSessionPinnedOrder(
          { computerId: "local", workspaceId: "ws", profile: "default" },
          currentSessions
        ),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );

    act(() => result.current?.(["p-b", "p-a"]));
    await waitFor(() => expect(sent).toEqual([["p-b", "p-a"]]));
  });

  it("Should ignore single-page pinned catalog entries during optimistic reorder and rollback", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const initialPins = [makePin("p-a"), makePin("p-b")];
    queryClient.setQueryData(pinnedKey, {
      pageParams: [undefined],
      pages: [
        {
          sessions: initialPins,
          page: { has_more: false, limit: 100 },
        },
      ] as unknown as SessionCatalogPageResponse[],
    });
    const singlePagePinnedKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws", sort: "pinned", profile: "prof-b" },
      undefined
    ).queryKey;
    const singlePagePinned: SessionCatalogPageResponse = {
      sessions: [makePin("p-other")],
      page: { has_more: false, next_cursor: "", limit: 50 },
    };
    queryClient.setQueryData(singlePagePinnedKey, singlePagePinned);
    const singlePageQuery = queryClient
      .getQueryCache()
      .find({ queryKey: singlePagePinnedKey, exact: true });
    const updatesBefore = singlePageQuery!.state.dataUpdateCount;

    vi.mocked(globalThis.fetch).mockImplementation(async () =>
      json({ error: "layout changed concurrently" }, 409)
    );

    const { result } = renderHook(
      () => useSessionPinnedOrder({ computerId: "local", workspaceId: "ws", profile: "default" }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );

    act(() => result.current?.(["p-b", "p-a"]));
    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith(
        "Couldn't reorder the pinned sessions.",
        expect.anything()
      )
    );

    const settledIds = queryClient
      .getQueryData<typeof envelope>(pinnedKey)
      ?.pages[0]?.sessions.map(item => item.id);
    expect(settledIds).toEqual(["p-a", "p-b"]);
    expect(queryClient.getQueryData(singlePagePinnedKey)).toBe(singlePagePinned);
    expect(singlePageQuery!.state.dataUpdateCount).toBe(updatesBefore);
  });
});
