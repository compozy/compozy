// Suite: Remote folder error re-read / read-only cache (T-F11), multi-computer Pinned (T-F12),
//        structural-sharing computer ownership survival (Opus 1 / Astra 2), and same-ID cross-computer
//        batch execution/retry (Astra 6).
// Invariant: Remote folder creation re-reads layout on conflict/limit error; offline/read-only
//            folders render from cache with no network requests or verbs; multi-computer Pinned
//            merges pins across answered computers, labels remote pins, and omits reorder (O6);
//            TanStack structural sharing preserves `session.computerId` across refetches; batches
//            over identical session IDs on two computers execute and retry independently.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider, useInfiniteQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/session-folders-api", () => ({
  fetchSessionFolders: vi.fn(),
  createSessionFolder: vi.fn(),
  renameSessionFolder: vi.fn(),
  deleteSessionFolder: vi.fn(),
  moveSessionToFolder: vi.fn(),
  reorderSessionFolders: vi.fn(),
  reorderSessions: vi.fn(),
}));
vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { computerRegistryKeys } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { SessionApiError } from "../../adapters/session-api-errors";
import { createSessionFolder, fetchSessionFolders } from "../../adapters/session-folders-api";
import { sessionKeys } from "../../lib/query-keys";
import { runSessionBatch } from "../../lib/session-batch";
import { sessionCatalogOptions } from "../../lib/session-catalog-options";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import type { LabelSourcesLookup } from "../../lib/session-labels-query-model";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import {
  parseSessionRowKey,
  sessionComputerOf,
  sessionRowKey,
  withSessionComputer,
} from "../../lib/session-row-ref";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useAllComputersSessionAsks } from "../use-all-computers-session-asks";
import { useArchiveSession } from "../use-session-actions";
import { useSessionPinActions } from "../use-session-pin-actions";
import { useMultiComputerPinned } from "../use-multi-computer-pinned";
import { useRemoteSessionsFanout } from "../use-remote-sessions-fanout";
import { useSessionFolders } from "../use-session-folders";
import { useRemoteSessionEviction } from "../use-unlabeled-catalog-denial";

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

describe("Remote folders (T-F11), multi-computer Pinned (T-F12), ownership and cross-computer batches", () => {
  beforeEach(() => vi.clearAllMocks());
  afterEach(() => vi.unstubAllGlobals());

  it("Should evict the same denied peer from each QueryClient when the provider changes", () => {
    const first = new QueryClient();
    const second = new QueryClient();
    const denied = { id: "cmp_studio", status: "connected", scopes: ["files:read"] } as const;
    const key = sessionKeys.forComputer(denied.id).lists();
    first.setQueryData(key, [primarySessionFixture]);
    second.setQueryData(key, [primarySessionFixture]);
    let client = first;
    const { rerender, unmount } = renderHook(() => useRemoteSessionEviction([denied], null), {
      wrapper: ({ children }) => createElement(QueryClientProvider, { client }, children),
    });
    expect(first.getQueryData(key)).toBeUndefined();
    expect(second.getQueryData(key)).toEqual([primarySessionFixture]);
    client = second;
    rerender();
    expect(second.getQueryData(key)).toBeUndefined();
    unmount();
    first.clear();
    second.clear();
  });

  it.each(["scope removed", "device revoked"])(
    "Should evict palette pages without a List or board when a peer loses access (%s)",
    async cause => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const peer = (id: string) =>
        makeComputerFixture({
          id,
          name: id,
          enabled: true,
          status: "connected",
          scopes: ["sessions:operate"],
          diagnosis: null,
        });
      const studio = peer("cmp_studio");
      const other = peer("cmp_office");
      const setPeers = (first: object, second: object) =>
        client.setQueryData(computerRegistryKeys.list(), {
          ...DEFAULT_COMPUTERS_LIST,
          computers: [first, second],
        });
      setPeers(studio, other);
      const read = vi
        .mocked(fetchSessionCatalogPage)
        .mockImplementation(async (_filters, _signal, computerId) => ({
          sessions: [{ ...primarySessionFixture, id: "shared", name: computerId ?? "local" }],
          page: { has_more: false, limit: 50, total: 1 },
        }));
      const { result, unmount } = renderHook(() => useRemoteSessionsFanout({}), {
        wrapper: wrap(client),
      });
      await waitFor(() => expect(result.current.remoteSessions).toHaveLength(2));
      const denied =
        cause === "device revoked"
          ? { ...studio, status: "needs_attention", diagnosis: { code: "device_revoked" } }
          : { ...studio, scopes: ["files:read"] };
      act(() => {
        setPeers(denied, other);
      });
      await waitFor(() =>
        expect(result.current.remoteSessions.map(row => row.computerId)).toEqual([other.id])
      );
      const prefix = sessionKeys.forComputer(studio.id).all;
      expect(client.getQueriesData({ queryKey: prefix })).toHaveLength(0);
      expect([...result.current.computerBySessionId.values()].map(c => c.id)).toEqual([other.id]);
      await act(async () => {
        await client.invalidateQueries({ queryKey: prefix });
      });
      expect(read.mock.calls.filter(([, , id]) => id === studio.id)).toHaveLength(1);
      act(() => {
        setPeers({ ...studio, status: "offline" }, { ...other, status: "offline" });
      });
      await waitFor(() => expect(result.current.remoteSessions[0]?.stale).toBe(true));
      expect(result.current.remoteSessions.map(row => row.computerId)).toEqual([other.id]);
      act(() => {
        setPeers(studio, other);
      });
      await waitFor(() => expect(result.current.remoteSessions).toHaveLength(2));
      expect(read.mock.calls.filter(([, , id]) => id === studio.id)).toHaveLength(2);
      unmount();
      client.clear();
    }
  );

  // UT-019: the map reads the asks of each computer, and each ask names the computer that takes its
  // answer. A computer without a link keeps its last asks, without an answer control (EC-2).
  it("Should read the asks of every computer and drop the choices of an offline one", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Mac Studio",
      enabled: true,
      status: "connected",
      scopes: ["sessions:operate"],
      diagnosis: null,
    });
    const setStudio = (computer: object) =>
      client.setQueryData(computerRegistryKeys.list(), {
        ...DEFAULT_COMPUTERS_LIST,
        computers: [computer],
      });
    setStudio(studio);
    const read = vi
      .mocked(fetchSessionCatalogPage)
      .mockImplementation(async (_filters, _signal, computerId) => ({
        sessions: [
          {
            ...primarySessionFixture,
            id: "shared",
            pending_interactions: [
              {
                interaction_id: "int-1",
                session_id: "shared",
                kind: "permission",
                provider_request_id: "req-1",
                title: `Ask of ${computerId ?? "local"}`,
                decisions: ["allow-once", "reject-once"],
                action_complete: true,
                status: "pending",
                created_at: "2026-11-18T22:00:00Z",
              },
            ],
          },
        ],
        page: { has_more: false, limit: 100, total: 1 },
      }));
    const { result, unmount } = renderHook(() => useAllComputersSessionAsks(), {
      wrapper: wrap(client),
    });

    await waitFor(() => expect(result.current.asks).toHaveLength(2));
    expect(result.current.asks.map(ask => [ask.computerId, ask.title])).toEqual([
      ["local", "Ask of local"],
      ["cmp_studio", "Ask of cmp_studio"],
    ]);
    expect(result.current.asks.every(ask => ask.choices?.length === 2)).toBe(true);
    expect(result.current.capped).toBe(false);
    const remoteFilters = read.mock.calls.find(([, , id]) => id === "cmp_studio")?.[0];
    expect(remoteFilters).toMatchObject({ all_profiles: true, board_column: ["needs_you"] });

    act(() => {
      setStudio({ ...studio, status: "offline" });
    });
    await waitFor(() => expect(result.current.asks[1]?.choices).toBeUndefined());
    expect(result.current.asks[1]?.computerId).toBe("cmp_studio");
    expect(result.current.asks[0]?.choices).toHaveLength(2);
    unmount();
    client.clear();
  });

  it("Should return cached folders without issuing network requests when readOnly is true (F10/F11)", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const folder = { id: "fld_1", name: "Backend", position: 0 };
    client.setQueryData(sessionKeys.forComputer("cmp_devbox").folders("ws_r1", "default"), [
      folder,
    ]);

    const { result } = renderHook(
      () =>
        useSessionFolders({
          workspaceId: "ws_r1",
          profile: "default",
          enabled: true,
          computerId: "cmp_devbox",
          readOnly: true,
        }),
      { wrapper: wrap(client) }
    );

    expect(result.current.layout).toBeUndefined();
    expect(result.current.cachedFolders).toEqual([folder]);
    expect(fetchSessionFolders).not.toHaveBeenCalled();
  });

  it("Should invalidate remote folders query when createFolder fails with conflict or limit (F12)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidateSpy = vi.spyOn(client, "invalidateQueries");
    vi.mocked(fetchSessionFolders).mockResolvedValue([]);
    vi.mocked(createSessionFolder).mockRejectedValue(new Error("Folder limit reached (200)."));

    const { result } = renderHook(
      () =>
        useSessionFolders({
          workspaceId: "ws_r1",
          profile: "default",
          enabled: true,
          computerId: "cmp_devbox",
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => expect(result.current.layout).toBeDefined());
    await expect(result.current.layout!.createFolder("Overflow")).rejects.toThrow(
      "Folder limit reached (200)."
    );
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.forComputer("cmp_devbox").folders("ws_r1", "default"),
    });
  });

  it("Should combine pins across computers, label remote pins and disable reorder (T-F12 / Q8 / O6)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_query, _signal, computerId) => ({
      sessions: [
        computerId === "cmp_devbox"
          ? ({
              id: "pin_shared",
              name: "Remote pin",
              agent_name: "claude",
              workspace_id: "ws_r1",
              pinned_at: "2026-04-10T10:00:00.000Z",
              state: "active",
              badge: "idle",
              updated_at: "2026-04-10T10:00:00.000Z",
              created_at: "2026-04-10T10:00:00.000Z",
              pending_interactions: [],
              runtime: {},
            } as never)
          : ({
              id: "pin_shared",
              name: "Local pin",
              agent_name: "claude",
              workspace_id: "ws_l1",
              pinned_at: "2026-04-10T11:00:00.000Z",
              state: "active",
              badge: "idle",
              updated_at: "2026-04-10T11:00:00.000Z",
              created_at: "2026-04-10T11:00:00.000Z",
              pending_interactions: [],
              runtime: {},
            } as never),
      ],
      page: { has_more: false, next_cursor: "", limit: 50 },
    }));

    const localSource: ComputerSessionsSource = {
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "MacBook Pro",
      computer: LOCAL_COMPUTER,
      read: "ok",
      detail: "This computer",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 1,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [{ id: "ws_l1", name: "compozy" } as never],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const devboxSource: ComputerSessionsSource = {
      ...localSource,
      key: "cmp_devbox",
      isLocal: false,
      name: "devbox",
      computer: makeComputerFixture({ id: "cmp_devbox", name: "devbox", status: "connected" }),
      workspaces: [{ id: "ws_r1", name: "compozy" } as never],
    };

    const { result } = renderHook(
      () =>
        useMultiComputerPinned({
          enabled: true,
          sources: [localSource, devboxSource],
          scope: { kind: "all" },
          localLens: { profile: "default" },
          groupFilters: { include_health: true, subagents: "exclude" },
          allProjects: true,
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => expect(result.current?.sessions).toHaveLength(2));
    expect(result.current?.reorder).toBeUndefined();
    expect(
      result.current?.computerBySessionId?.get(
        sessionRowKey({ computerId: "cmp_devbox", sessionId: "pin_shared" })
      )?.name
    ).toBe("devbox");
    expect(
      result.current?.computerBySessionId?.has(
        sessionRowKey({ computerId: LOCAL_COMPUTER_ID, sessionId: "pin_shared" })
      )
    ).toBe(false);
  });

  it("Should drop remote pins across 200 -> 403 -> offline without Retry even when Pinned is the only mounted surface, and recover on authorized 200 (#544)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let peerMode: "ok" | "403" | "recovered" = "ok";
    let peerCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_query, _signal, computerId) => {
      if (computerId === "cmp_devbox") {
        peerCalls += 1;
        if (peerMode === "403") {
          throw new SessionApiError("Scope denied", 403, undefined, {
            code: "remote_scope_denied",
          });
        }
        return {
          sessions: [
            {
              ...primarySessionFixture,
              id: peerMode === "recovered" ? "pin_remote_recovered" : "pin_remote",
              name: peerMode === "recovered" ? "Remote pin recovered" : "Remote pin",
              workspace_id: "ws_r1",
              pinned_at: "2026-04-10T10:00:00.000Z",
              updated_at: "2026-04-10T10:00:00.000Z",
              created_at: "2026-04-10T10:00:00.000Z",
              lineage: undefined,
            },
          ],
          page: { has_more: false, next_cursor: "", limit: 50 },
        };
      }
      return {
        sessions: [
          {
            ...primarySessionFixture,
            id: "pin_local",
            name: "Local pin",
            workspace_id: "ws_l1",
            pinned_at: "2026-04-10T11:00:00.000Z",
            updated_at: "2026-04-10T11:00:00.000Z",
            created_at: "2026-04-10T11:00:00.000Z",
            lineage: undefined,
          },
        ],
        page: { has_more: false, next_cursor: "", limit: 50 },
      };
    });

    const localSource: ComputerSessionsSource = {
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "MacBook Pro",
      computer: LOCAL_COMPUTER,
      read: "ok",
      detail: "This computer",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 1,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [{ id: "ws_l1", name: "compozy" } as never],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const makeDevboxSource = (read: "ok" | "offline"): ComputerSessionsSource => ({
      ...localSource,
      key: "cmp_devbox",
      isLocal: false,
      name: "devbox",
      read,
      computer: makeComputerFixture({
        id: "cmp_devbox",
        name: "devbox",
        status: read === "ok" ? "connected" : "offline",
      }),
      workspaces: [{ id: "ws_r1", name: "compozy" } as never],
    });

    // Mount ONLY useMultiComputerPinned on a brand-new QueryClient (no flat List or Kanban mounted).
    const { result, rerender } = renderHook(
      ({ devboxRead }: { devboxRead: "ok" | "offline" }) =>
        useMultiComputerPinned({
          enabled: true,
          sources: [localSource, makeDevboxSource(devboxRead)],
          scope: { kind: "all" },
          localLens: { profile: "default" },
          groupFilters: { include_health: true, subagents: "exclude" },
          allProjects: true,
        }),
      { initialProps: { devboxRead: "ok" as "ok" | "offline" }, wrapper: wrap(client) }
    );

    // 1. Initial 200: both local and remote pins render.
    await waitFor(() =>
      expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_local", "pin_remote"])
    );

    // 2. Peer pinned=only poll returns 403 remote_scope_denied -> remote pin drops immediately,
    //    only local pin remains, and no Retry is offered for the denied peer.
    peerMode = "403";
    await client.refetchQueries({ queryKey: sessionKeys.forComputer("cmp_devbox").lists() });
    await waitFor(() => expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_local"]));
    expect(result.current?.failed).toBe(false);
    expect(result.current?.catalog?.failed).toBe(false);

    const callsBeforeRetry = peerCalls;
    result.current?.retry();
    expect(peerCalls).toBe(callsBeforeRetry);

    // 3. Peer transitions to offline -> offline cache MUST NOT resurrect the denied remote pin.
    rerender({ devboxRead: "offline" });
    expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_local"]);
    expect(result.current?.failed).toBe(false);
    expect(result.current?.catalog?.failed).toBe(false);

    // 4. Peer comes back online with an authorized post-403 200 -> remote pin recovers cleanly.
    peerMode = "recovered";
    rerender({ devboxRead: "ok" });
    await client.refetchQueries({ queryKey: sessionKeys.forComputer("cmp_devbox").lists() });
    await waitFor(() =>
      expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_local", "pin_remote_recovered"])
    );
  });

  it("Should key Pinned cursors by specKey across peer profiles, clear cursors on 403 recovery, and invalidate cursors on revision change (#566)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const requests: Array<{
      computerId: string;
      profile: string | undefined;
      cursor: string | undefined;
      revision: string | undefined;
    }> = [];
    let peerMode: "ok" | "403" | "recovered_single_page" | "rev_c7_paged" | "rev_c8_single" = "ok";

    const makePin = (id: string, profile: string, updatedAt: string) => ({
      ...primarySessionFixture,
      id,
      name: id,
      workspace_id: "ws_r1",
      profile_id: profile,
      profile_name: profile,
      pinned_at: updatedAt,
      updated_at: updatedAt,
      created_at: updatedAt,
      lineage: undefined,
      label_root_id: id,
      session_labels: [],
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const profile = query?.profile;
      const cursor = query?.cursor;
      const revision = query?.label_catalog_revision;
      requests.push({ computerId: cid, profile, cursor, revision });

      if (cid !== "cmp_devbox") {
        return {
          sessions: [],
          label_catalog_revision: revision ?? "c1",
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (peerMode === "403") {
        throw new SessionApiError("Scope denied", 403, undefined, {
          code: "remote_scope_denied",
        });
      }
      if (profile === "profile-b") {
        // B has only 1 pin and must never receive a cursor belonging to profile-a.
        return {
          sessions: [makePin("pin_b_1", "profile-b", "2026-04-10T11:00:00.000Z")],
          label_catalog_revision: revision ?? "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      // profile-a
      if (peerMode === "ok") {
        if (!cursor) {
          return {
            sessions: [
              makePin("pin_a_1", "profile-a", "2026-04-10T12:00:00.000Z"),
              makePin("pin_a_50", "profile-a", "2026-04-10T10:30:00.000Z"),
            ],
            label_catalog_revision: revision ?? "c7",
            page: { has_more: true, next_cursor: "cur-a-2", limit: 50, total: 101 },
          };
        }
        return {
          sessions: [makePin("pin_a_101", "profile-a", "2026-04-10T09:00:00.000Z")],
          label_catalog_revision: revision ?? "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 101 },
        };
      }
      if (peerMode === "recovered_single_page") {
        return {
          sessions: [makePin("pin_a_recovered", "profile-a", "2026-04-10T13:00:00.000Z")],
          label_catalog_revision: revision ?? "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      if (peerMode === "rev_c7_paged") {
        if (!cursor) {
          return {
            sessions: [makePin("pin_a_c7_1", "profile-a", "2026-04-10T12:00:00.000Z")],
            label_catalog_revision: "c7",
            page: { has_more: true, next_cursor: "cur-a-c7-2", limit: 50, total: 101 },
          };
        }
        return {
          sessions: [makePin("pin_a_c7_2", "profile-a", "2026-04-10T08:00:00.000Z")],
          label_catalog_revision: "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 101 },
        };
      }
      return {
        sessions: [makePin("pin_a_c8_1", "profile-a", "2026-04-10T14:00:00.000Z")],
        label_catalog_revision: "c8",
        page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
      };
    });

    const devboxSource: ComputerSessionsSource = {
      key: "cmp_devbox",
      isLocal: false,
      name: "devbox",
      computer: makeComputerFixture({ id: "cmp_devbox", name: "devbox", status: "connected" }),
      read: "ok",
      detail: "Connected",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 102,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [{ id: "ws_r1", name: "compozy" } as never],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const makeLabelSources = (revision: string): LabelSourcesLookup => {
      const labelSourcesList = [
        {
          computerId: "cmp_devbox" as const,
          computerName: "devbox",
          profileId: "profile-a",
          profileName: "profile-a",
          revision,
          status: "ok" as const,
          canManage: false,
          groups: [],
          labels: [],
          archivedLabels: [],
          archivedLabelsStatus: "verified" as const,
          archivedLabelsRevision: revision,
        },
        {
          computerId: "cmp_devbox" as const,
          computerName: "devbox",
          profileId: "profile-b",
          profileName: "profile-b",
          revision,
          status: "ok" as const,
          canManage: false,
          groups: [],
          labels: [],
          archivedLabels: [],
          archivedLabelsStatus: "verified" as const,
          archivedLabelsRevision: revision,
        },
      ];
      return {
        hasAnySupportedSource: true,
        facets: [],
        sources: labelSourcesList,
        bySourceKey: new Map(
          labelSourcesList.map(source => [
            sourceCatalogKey(source.computerId, source.profileId),
            source,
          ])
        ),
      };
    };
    const labelView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: true };

    const { result, rerender } = renderHook(
      ({ revision }: { revision: string }) =>
        useMultiComputerPinned({
          enabled: true,
          sources: [devboxSource],
          scope: { kind: "all" },
          localLens: { profile: "default" },
          groupFilters: { include_health: true, subagents: "exclude" },
          allProjects: true,
          labelView,
          labelSources: makeLabelSources(revision),
        }),
      { initialProps: { revision: "c7" }, wrapper: wrap(client) }
    );

    // 1. Initial page load for both profiles; A has more (101 pins), B is exhausted (1 pin).
    await waitFor(() =>
      expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_a_1", "pin_b_1", "pin_a_50"])
    );
    expect(result.current?.more).toBe(true);

    // 2. Load more sends cur-a-2 ONLY to profile-a; profile-b NEVER receives any cursor.
    act(() => result.current?.catalog?.loadMore());
    await waitFor(() => expect(result.current?.sessions.map(s => s.id)).toContain("pin_a_101"));
    expect(requests.filter(r => r.profile === "profile-b").every(r => r.cursor === undefined)).toBe(
      true
    );
    expect(requests.some(r => r.profile === "profile-a" && r.cursor === "cur-a-2")).toBe(true);

    // 3. Peer hits 403 remote_scope_denied -> drops rows AND clears saved cursors.
    peerMode = "403";
    await client.refetchQueries({
      queryKey: sessionKeys.forComputer("cmp_devbox").lists(),
      type: "active",
    });
    await waitFor(() => expect(result.current?.sessions).toEqual([]));
    const activeAfterDenial = client
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.forComputer("cmp_devbox").lists(), type: "active" });
    expect(activeAfterDenial.some(q => q.queryKey[7] !== "first-page")).toBe(false);

    // 4. Peer recovers with 200 single first page (no continuation) -> old cursor MUST NOT replay!
    const requestCountBeforeRecovery = requests.length;
    peerMode = "recovered_single_page";
    await client.refetchQueries({
      queryKey: sessionKeys.forComputer("cmp_devbox").lists(),
      type: "active",
    });
    await waitFor(() =>
      expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_a_recovered", "pin_b_1"])
    );
    const postRecoveryRequests = requests.slice(requestCountBeforeRecovery);
    expect(postRecoveryRequests.some(r => r.cursor !== undefined)).toBe(false);
    expect(result.current?.more).toBe(false);

    // 5. Revision change (c7 -> c8) invalidates saved continuation cursors too.
    peerMode = "rev_c7_paged";
    await client.refetchQueries({
      queryKey: sessionKeys.forComputer("cmp_devbox").lists(),
      type: "active",
    });
    await waitFor(() => expect(result.current?.more).toBe(true));
    act(() => result.current?.catalog?.loadMore());
    await waitFor(() => expect(result.current?.sessions.map(s => s.id)).toContain("pin_a_c7_2"));

    const requestCountBeforeRevisionBump = requests.length;
    peerMode = "rev_c8_single";
    rerender({ revision: "c8" });
    await waitFor(() =>
      expect(result.current?.sessions.map(s => s.id)).toEqual(["pin_a_c8_1", "pin_b_1"])
    );
    const postRevisionRequests = requests.slice(requestCountBeforeRevisionBump);
    expect(postRevisionRequests.some(r => r.cursor !== undefined)).toBe(false);
    expect(requests.filter(r => r.profile === "profile-b").every(r => r.cursor === undefined)).toBe(
      true
    );
  });

  it("Should rebuild shifted labeled Pinned continuation cursors on same-revision refresh so all 102 IDs appear once with accurate has_more (#605)", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: 0 } },
    });
    const baseMs = Date.parse("2026-04-10T12:00:00.000Z");
    const makeOrderedPin = (id: string, profile: string, offsetMinutes: number) => {
      const ts = new Date(baseMs - offsetMinutes * 60_000).toISOString();
      return {
        ...primarySessionFixture,
        id,
        name: id,
        profile_id: profile,
        profile_name: profile,
        pinned_at: ts,
        created_at: ts,
        updated_at: ts,
        lineage: undefined,
        label_root_id: id,
        session_labels: [],
      };
    };

    const PAGE_SIZE = 100;
    const localPins = [makeOrderedPin("local_pin_1", "default", -10)];
    let remotePins = Array.from({ length: 101 }, (_, idx) =>
      makeOrderedPin(`pin_${idx + 1}`, "profile-a", idx + 1)
    );
    const seenCursors: Array<string | undefined> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const cursor = filters?.cursor;
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: localPins,
          label_catalog_revision: "c7",
          page: { has_more: false, next_cursor: "", limit: PAGE_SIZE, total: localPins.length },
        };
      }
      seenCursors.push(cursor);
      // Anchor-excluding cursor pagination matching internal/store/globaldb/session_label_cursor.go:91-109.
      const startIndex = cursor ? remotePins.findIndex(item => item.id === cursor) + 1 : 0;
      const slice =
        startIndex > 0 || !cursor ? remotePins.slice(startIndex, startIndex + PAGE_SIZE) : [];
      const hasMore = startIndex + PAGE_SIZE < remotePins.length;
      const nextCursor = hasMore ? (slice.at(-1)?.id ?? "") : "";
      return {
        sessions: slice,
        label_catalog_revision: "c7",
        page: {
          has_more: hasMore,
          next_cursor: nextCursor,
          limit: PAGE_SIZE,
          total: remotePins.length,
        },
      };
    });

    const localSource: ComputerSessionsSource = {
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "This computer",
      computer: LOCAL_COMPUTER,
      read: "ok",
      detail: "This computer",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 1,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const devboxSource: ComputerSessionsSource = {
      key: "cmp_devbox",
      isLocal: false,
      name: "devbox",
      computer: makeComputerFixture({ id: "cmp_devbox", name: "devbox", status: "connected" }),
      read: "ok",
      detail: "Connected",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 101,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [{ id: "ws_r1", name: "compozy" } as never],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const labelSourcesList = [
      {
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        profileName: "Default",
        revision: "c7",
        status: "ok" as const,
        canManage: true,
        groups: [],
        labels: [],
        archivedLabels: [],
        archivedLabelsStatus: "verified" as const,
        archivedLabelsRevision: "c7",
      },
      {
        computerId: "cmp_devbox" as const,
        computerName: "devbox",
        profileId: "profile-a",
        profileName: "profile-a",
        revision: "c7",
        status: "ok" as const,
        canManage: false,
        groups: [],
        labels: [],
        archivedLabels: [],
        archivedLabelsStatus: "verified" as const,
        archivedLabelsRevision: "c7",
      },
    ];
    const labelSources: LabelSourcesLookup = {
      hasAnySupportedSource: true,
      facets: [],
      sources: labelSourcesList,
      bySourceKey: new Map(
        labelSourcesList.map(source => [
          sourceCatalogKey(source.computerId, source.profileId),
          source,
        ])
      ),
    };
    const labelView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: true };

    const { result, unmount } = renderHook(
      () =>
        useMultiComputerPinned({
          enabled: true,
          sources: [localSource, devboxSource],
          scope: { kind: "all" },
          localLens: { profile: "default" },
          groupFilters: { include_health: true, subagents: "exclude" },
          allProjects: true,
          sort: "created",
          labelView,
          labelSources,
        }),
      { wrapper: wrap(client) }
    );

    // 1. Initial load: page 1 has 100 remote pins + 1 local pin; has_more is true.
    await waitFor(() => {
      expect(result.current?.sessions).toHaveLength(101);
      expect(result.current?.more).toBe(true);
    });

    // 2. Load more fetches page 2 (cursor="pin_100") -> all 101 remote + 1 local = 102 rows, more=false.
    act(() => result.current?.catalog?.loadMore());
    await waitFor(() => {
      const remoteIds = (result.current?.sessions ?? [])
        .map(s => s.id)
        .filter(id => id.startsWith("pin_"));
      expect(remoteIds).toHaveLength(101);
      expect(result.current?.more).toBe(false);
    });
    expect(seenCursors).toContain("pin_100");

    // 3. Pin a newer session pin_0 at the head (same revision "c7"!) and trigger poll refetch:
    //    Page 1 now ends at pin_99 (next_cursor="pin_99"), shifting the boundary.
    //    Cursor chain MUST drop stale cursor="pin_100", refetch cursor="pin_99", and show all 102 IDs once!
    remotePins = [makeOrderedPin("pin_0", "profile-a", 0), ...remotePins];
    await act(async () => {
      await client.refetchQueries({
        queryKey: sessionKeys.forComputer("cmp_devbox").lists(),
        type: "active",
      });
    });

    const expectedRemoteIds = Array.from({ length: 102 }, (_, idx) => `pin_${idx}`);
    await waitFor(() => {
      const remoteIds = (result.current?.sessions ?? [])
        .map(s => s.id)
        .filter(id => id.startsWith("pin_"));
      expect(remoteIds).toEqual(expectedRemoteIds);
      expect(new Set(remoteIds).size).toBe(102);
      expect(result.current?.more).toBe(false);
    });
    expect(seenCursors).toContain("pin_99");
    expect(result.current?.sessions.map(s => s.id)).toContain("local_pin_1");
    expect(result.current?.sessions.map(s => s.id)).toContain("pin_100");

    // 4. Add 100 more newer pins so rebuilt page 2 still has_more=true -> verify accurate has_more!
    const extraNewPins = Array.from({ length: 100 }, (_, idx) =>
      makeOrderedPin(`pin_new_${idx}`, "profile-a", -1 - idx)
    );
    remotePins = [...extraNewPins, ...remotePins];
    await act(async () => {
      await client.refetchQueries({
        queryKey: sessionKeys.forComputer("cmp_devbox").lists(),
        type: "active",
      });
    });
    await waitFor(() => {
      expect(result.current?.more).toBe(true);
      expect(result.current?.sessions.map(s => s.id)).toContain("pin_0");
      expect(result.current?.sessions.map(s => s.id)).toContain("pin_99");
    });

    unmount();
    client.clear();
  });

  it("Should pin and archive a refetched remote row through its computer", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: 0 } },
    });
    let call = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => {
      call += 1;
      return {
        sessions: [
          {
            ...primarySessionFixture,
            id: "sess_remote_1",
            name: call === 1 ? "Before refetch" : "After refetch",
            updated_at: call === 1 ? "2026-04-10T10:00:00.000Z" : "2026-04-10T10:05:00.000Z",
          },
        ],
        page: { has_more: false, next_cursor: "", limit: 50 },
      };
    });

    const writes: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const path = new URL(request.url).pathname;
        if (request.method === "POST") writes.push(path);
        return Response.json({ session: primarySessionFixture });
      })
    );
    const { result } = renderHook(
      () => ({
        catalog: useInfiniteQuery(sessionCatalogOptions({ all_workspaces: true }, "cmp_devbox")),
        pin: useSessionPinActions(vi.fn()),
        archive: useArchiveSession(),
      }),
      { wrapper: wrap(client) }
    );

    await waitFor(() =>
      expect(result.current.catalog.data?.pages[0]?.sessions[0]?.name).toBe("Before refetch")
    );
    const firstRow = result.current.catalog.data!.pages[0]!.sessions[0]!;
    expect(firstRow.computerId).toBe("cmp_devbox");
    expect(sessionComputerOf(firstRow)).toBe("cmp_devbox");

    await result.current.catalog.refetch();
    await waitFor(() =>
      expect(result.current.catalog.data?.pages[0]?.sessions[0]?.name).toBe("After refetch")
    );
    const refetchedRow = result.current.catalog.data!.pages[0]!.sessions[0]!;
    expect(refetchedRow.computerId).toBe("cmp_devbox");
    expect(sessionComputerOf(refetchedRow)).toBe("cmp_devbox");
    act(() => result.current.pin.onPin(refetchedRow));
    await waitFor(() => expect(result.current.pin.announcement).toContain("Pinned"));
    await act(async () => {
      await result.current.archive.mutateAsync(refetchedRow);
    });
    expect(writes).toEqual([
      expect.stringMatching(/^\/c\/cmp_devbox\/api\/.*\/sess_remote_1\/pin$/),
      expect.stringMatching(/^\/c\/cmp_devbox\/api\/.*\/sess_remote_1\/archive$/),
    ]);
  });

  it("Should execute, track progress, and retry two same-ID sessions on different computers independently (Astra 6)", async () => {
    const localSession = { ...primarySessionFixture, id: "same_id", name: "Local copy" };
    const remoteSession = withSessionComputer(
      { ...primarySessionFixture, id: "same_id", name: "Remote copy" },
      "cmp_devbox"
    );
    const localKey = sessionRowKey({ computerId: LOCAL_COMPUTER_ID, sessionId: "same_id" });
    const remoteKey = sessionRowKey({ computerId: "cmp_devbox", sessionId: "same_id" });
    expect(localKey).not.toBe(remoteKey);

    const attempts: Array<{ computerId: string; sessionId: string }> = [];
    let failRemote = true;
    const execute = async (rowKey: string) => {
      const ref = parseSessionRowKey(rowKey);
      attempts.push(ref);
      if (ref.computerId === "cmp_devbox" && failRemote) {
        throw new Error("Remote daemon busy");
      }
    };

    const first = await runSessionBatch({
      action: "archive",
      ids: [localKey, remoteKey],
      previous: [],
      sessions: [localSession, remoteSession],
      execute,
      onProgress: () => undefined,
    });

    expect(first).toEqual([
      { id: localKey, status: "done" },
      {
        id: remoteKey,
        status: "failed",
        error: "Remote daemon busy",
        computerId: "cmp_devbox",
      },
    ]);
    expect(attempts).toEqual([
      { computerId: LOCAL_COMPUTER_ID, sessionId: "same_id" },
      { computerId: "cmp_devbox", sessionId: "same_id" },
    ]);

    failRemote = false;
    const retried = await runSessionBatch({
      action: "archive",
      ids: [remoteKey],
      previous: first,
      sessions: [localSession, remoteSession],
      execute,
      onProgress: () => undefined,
    });
    expect(retried).toEqual([
      { id: localKey, status: "done" },
      { id: remoteKey, status: "done", computerId: "cmp_devbox" },
    ]);
    expect(attempts).toHaveLength(3);
  });
});
