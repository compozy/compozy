// Suite: Shared QueryClient-scoped unlabeled catalog denial store (_spec.md:225, _uiux.md:80)
// Invariant:
//   1. An unlabeled 403 purges cached list queries for that computer immediately, keeping
//      offline fallback empty and staying denied across subsequent 503 polls without Retry.
//   2. Only a genuine post-403 authorized head 200 clears denial; pre-403 in-flight 200s
//      are dropped even if they arrive after recovery.
//   3. Plain 200 -> 503 transient errors keep cached data untouched and never trigger denial.
// Owning layer: lib (systems/session/lib)
import { InfiniteQueryObserver, QueryClient, QueryObserver } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { SessionApiError } from "../../adapters/session-api-errors";
import {
  fetchSessionCatalogPage,
  fetchSessionFacets,
  fetchSessions,
} from "../../adapters/session-catalog-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse } from "../../types";
import { sessionsListOptions } from "../query-options";
import { sessionCatalogPageQueryOptions, sessionFacetsOptions } from "../session-catalog-options";
import { guardDeniedProfileSessionRows } from "../session-denied-list-row-cache";
import { readCachedOfflineThreadsForComputer } from "../session-offline-catalog";
import {
  getUnlabeledCatalogDenialStore,
  isUnlabeledCatalogDenied,
} from "../session-unlabeled-catalog-denial";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
  fetchSessions: vi.fn(),
}));

function makePage(id: string): SessionCatalogPageResponse {
  return {
    sessions: [
      {
        ...primarySessionFixture,
        id,
        created_at: "2026-12-10T12:00:00.000Z",
        updated_at: "2026-12-10T12:00:00.000Z",
      },
    ],
    page: {
      has_more: false,
      next_cursor: "",
      limit: 50,
      total: 1,
      working: 0,
      needs_you: 0,
    },
  };
}

describe("UnlabeledCatalogDenialStore", () => {
  beforeEach(() => {
    vi.mocked(fetchSessionCatalogPage).mockReset();
    vi.mocked(fetchSessionFacets).mockReset();
    vi.mocked(fetchSessions).mockReset();
  });

  it("Should preserve cached data on plain 200 -> 503, purge and stay denied on 200 -> 403 -> 503 and offline, and drop late pre-403 200s", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const headOpts = {
      ...sessionCatalogPageQueryOptions(
        { archive: "exclude", later: "exclude", pinned: "exclude", sort: "created" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const otherSortOpts = {
      ...sessionCatalogPageQueryOptions(
        { archive: "exclude", later: "exclude", pinned: "exclude", sort: "last_activity" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };

    // 1. Plain 200 -> 503 keeps cached data and never denies.
    vi.mocked(fetchSessionCatalogPage).mockResolvedValueOnce(makePage("peer-1"));
    await client.fetchQuery(headOpts);
    expect(isUnlabeledCatalogDenied(client, "cmp_peer")).toBe(false);

    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(new Error("503 transient"));
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("503 transient");
    expect(isUnlabeledCatalogDenied(client, "cmp_peer")).toBe(false);
    expect(client.getQueryData(headOpts.queryKey)).toBeDefined();

    // 2. Start a pre-403 request on another sort, then get 403 on headOpts.
    let resolvePre403: ((page: SessionCatalogPageResponse) => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementationOnce(
      () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          resolvePre403 = resolve;
        })
    );
    const pre403Promise = client.fetchQuery(otherSortOpts);
    await Promise.resolve();

    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(
      new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
    );
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("Forbidden");
    expect(store.isDenied("cmp_peer")).toBe(true);
    expect(client.getQueryData(headOpts.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(client, "cmp_peer", {
        archive: "exclude",
        later: "exclude",
        pinned: "exclude",
        sort: "created",
      }).sessions
    ).toEqual([]);

    // 3. Subsequent 503 poll keeps denial sticky and cache purged.
    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(new Error("503 after 403"));
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("503 after 403");
    expect(store.isDenied("cmp_peer")).toBe(true);
    expect(client.getQueryData(headOpts.queryKey)).toBeUndefined();

    // 4. Genuine post-403 authorized head 200 clears denial.
    vi.mocked(fetchSessionCatalogPage).mockResolvedValueOnce(makePage("peer-fresh"));
    await client.fetchQuery(headOpts);
    expect(store.isDenied("cmp_peer")).toBe(false);
    expect(
      (client.getQueryData(headOpts.queryKey) as SessionCatalogPageResponse).sessions[0]?.id
    ).toBe("peer-fresh");

    // 5. Late pre-403 200 arriving AFTER recovery is still dropped and purged from cache.
    resolvePre403!(makePage("peer-stale-pre403"));
    await pre403Promise;
    expect(client.getQueryData(otherSortOpts.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(client, "cmp_peer", {
        archive: "exclude",
        later: "exclude",
        pinned: "exclude",
        sort: "created",
      }).sessions.map(s => s.id)
    ).toEqual(["peer-fresh"]);
  });

  it("Should record computer-wide denial from link-wide facets 403 and purge sibling facets/pages while keeping session_label_forbidden isolated (#574)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const defaultFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "default", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const workFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "work", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const pageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "created" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const facetPayload = (all: number) => ({
      facets: { all, working: 0, needs_you: 0, idle: all, total: all, waiting: 0, done: all },
      later: 0,
    });

    vi.mocked(fetchSessionFacets).mockResolvedValueOnce(facetPayload(3) as never);
    await client.fetchQuery(defaultFacetOpts);
    vi.mocked(fetchSessionCatalogPage).mockResolvedValueOnce(makePage("peer-default-1"));
    await client.fetchQuery(pageOpts);

    // 1. Label-specific session_label_forbidden on labeled work facet stays isolated (no computer denial).
    vi.mocked(fetchSessionFacets).mockRejectedValueOnce(
      new SessionApiError("Label forbidden", 403, undefined, { code: "session_label_forbidden" })
    );
    await expect(client.fetchQuery(workFacetOpts)).rejects.toThrow("Label forbidden");
    expect(store.isDenied("cmp_peer")).toBe(false);
    expect(client.getQueryData(defaultFacetOpts.queryKey)).toBeDefined();
    expect(client.getQueryData(pageOpts.queryKey)).toBeDefined();

    // 2. Start a pre-denial in-flight page read, then return link-wide remote_scope_denied on work
    //    facet -> records computer denial, purges sibling facets + cached pages, and drops late pre-denial 200.
    const latePageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "last_activity" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    let resolveLatePage: ((page: SessionCatalogPageResponse) => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementationOnce(
      () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          resolveLatePage = resolve;
        })
    );
    const latePagePromise = client.fetchQuery(latePageOpts);
    await Promise.resolve();

    vi.mocked(fetchSessionFacets).mockRejectedValueOnce(
      new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
    );
    await expect(client.fetchQuery(workFacetOpts)).rejects.toThrow("Scope denied");
    expect(store.isDenied("cmp_peer")).toBe(true);
    expect(client.getQueryData(defaultFacetOpts.queryKey)).toBeUndefined();
    expect(client.getQueryData(pageOpts.queryKey)).toBeUndefined();

    // 3. Post-denial authorized 200 on facets clears computer denial; late pre-denial 200 stays dropped.
    vi.mocked(fetchSessionFacets).mockResolvedValueOnce(facetPayload(5) as never);
    await client.fetchQuery(workFacetOpts);
    expect(store.isDenied("cmp_peer")).toBe(false);

    resolveLatePage!(makePage("peer-late-pre-403"));
    await latePagePromise;
    expect(client.getQueryData(latePageOpts.queryKey)).toBeUndefined();
  });

  it("Should not re-invalidate a persistently 403 facet query when a sibling query settles 200 (#592)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const defaultFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "default", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };
    const workFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "work", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };
    const siblingPageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "created" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const facetPayload = (all: number) => ({
      facets: { all, working: 0, needs_you: 0, idle: all, total: all, waiting: 0, done: all },
      later: 0,
    });

    let workFacetFetches = 0;
    let defaultFacetFetches = 0;
    let siblingPageFetches = 0;
    vi.mocked(fetchSessionFacets).mockImplementation(async filters => {
      if (filters?.profile === "work") {
        workFacetFetches += 1;
        throw new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" });
      }
      defaultFacetFetches += 1;
      return facetPayload(3) as never;
    });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => {
      siblingPageFetches += 1;
      return makePage(`peer-sibling-${siblingPageFetches}`);
    });

    const unsubDefault = new QueryObserver(client, defaultFacetOpts).subscribe(() => undefined);
    const unsubWork = new QueryObserver(client, workFacetOpts).subscribe(() => undefined);
    const unsubPage = new QueryObserver(client, siblingPageOpts).subscribe(() => undefined);

    await vi.waitFor(() => {
      expect(workFacetFetches).toBe(1);
      expect(defaultFacetFetches).toBe(1);
      expect(siblingPageFetches).toBe(1);
      expect(store.isDenied("cmp_peer")).toBe(true);
    });

    // Post-denial 200 on the sibling page releases the synthetically purged default facet once,
    // but MUST NOT re-invalidate the persistently failing work facet query into a refetch loop.
    await client.fetchQuery(siblingPageOpts);
    await vi.waitFor(() => {
      expect(store.isDenied("cmp_peer")).toBe(false);
      expect(defaultFacetFetches).toBe(2);
    });
    for (let i = 0; i < 10; i++) {
      await Promise.resolve();
    }

    expect(workFacetFetches).toBe(1);
    expect(defaultFacetFetches).toBe(2);
    expect(siblingPageFetches).toBe(2);

    unsubDefault();
    unsubWork();
    unsubPage();
    client.clear();
  });

  it("Should purge an active remote sessionsListOptions list() query in place on computer-wide denial with zero fetch loop (#596)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const remoteListOpts = {
      ...sessionsListOptions(
        { workspace_id: "ws-remote", worktree: "wt-1", all_profiles: true },
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const workFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "work", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };

    let listFetches = 0;
    let workFacetFetches = 0;
    vi.mocked(fetchSessions).mockImplementation(async () => {
      listFetches += 1;
      const page = makePage(`peer-worktree-${listFetches}`);
      return { ...page, page: { ...page.page, total: 1 } };
    });
    vi.mocked(fetchSessionFacets).mockImplementation(async () => {
      workFacetFetches += 1;
      throw new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" });
    });

    const listObserver = new InfiniteQueryObserver(client, remoteListOpts);
    const unsubList = listObserver.subscribe(() => undefined);

    await vi.waitFor(() => {
      expect(listFetches).toBe(1);
      expect(listObserver.getCurrentResult().data?.pages[0]?.sessions.map(s => s.id)).toEqual([
        "peer-worktree-1",
      ]);
    });

    const stopGuard = guardDeniedProfileSessionRows(client, "cmp_peer\u0000default\u0000computer");
    const unsubWork = new QueryObserver(client, workFacetOpts).subscribe(() => undefined);

    await vi.waitFor(() => {
      expect(workFacetFetches).toBe(1);
      expect(store.isDenied("cmp_peer")).toBe(true);
      expect(listObserver.getCurrentResult().data).toBeUndefined();
      expect(listObserver.getCurrentResult().status).toBe("error");
    });

    for (let i = 0; i < 10; i++) {
      await Promise.resolve();
    }

    // Active remote list() stays purged in place with zero cached rows and zero refetch loop.
    expect(listFetches).toBe(1);
    expect(workFacetFetches).toBe(1);
    expect(listObserver.getCurrentResult().data).toBeUndefined();

    // Post-denial authorized 200 on the active remote list() clears computer denial cleanly.
    await listObserver.refetch();
    await vi.waitFor(() => {
      expect(store.isDenied("cmp_peer")).toBe(false);
      expect(listObserver.getCurrentResult().data?.pages[0]?.sessions.map(s => s.id)).toEqual([
        "peer-worktree-2",
      ]);
    });
    expect(listFetches).toBe(2);
    expect(workFacetFetches).toBe(1);

    stopGuard();
    unsubWork();
    unsubList();
    client.clear();
  });

  it("Should exclude every previously denied facet hash when two 403s occur in a row so recovery refetches only the healthy sibling facet (#610)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const defaultFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "default", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };
    const workFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "work", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };
    const personalFacetOpts = {
      ...sessionFacetsOptions(
        { all_workspaces: true, profile: "personal", unlabeled: true, label_view: "threads" },
        "cmp_peer"
      ),
      staleTime: 0,
      refetchInterval: false as const,
    };
    const siblingPageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "created" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const facetPayload = (all: number) => ({
      facets: { all, working: 0, needs_you: 0, idle: all, total: all, waiting: 0, done: all },
      later: 0,
    });

    let defaultFetches = 0;
    let workFetches = 0;
    let personalFetches = 0;
    let pageFetches = 0;
    vi.mocked(fetchSessionFacets).mockImplementation(async filters => {
      if (filters?.profile === "work") {
        workFetches += 1;
        throw new SessionApiError("Work denied", 403, undefined, { code: "remote_scope_denied" });
      }
      if (filters?.profile === "personal") {
        personalFetches += 1;
        throw new SessionApiError("Personal denied", 403, undefined, {
          code: "remote_scope_denied",
        });
      }
      defaultFetches += 1;
      return facetPayload(3) as never;
    });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => {
      pageFetches += 1;
      return makePage(`peer-page-${pageFetches}`);
    });

    // 1. Mount healthy default facet first, then sequentially deny work and personal facets.
    const unsubDefault = new QueryObserver(client, defaultFacetOpts).subscribe(() => undefined);
    await vi.waitFor(() => {
      expect(defaultFetches).toBe(1);
      expect(client.getQueryState(defaultFacetOpts.queryKey)?.status).toBe("success");
    });

    const unsubWork = new QueryObserver(client, workFacetOpts).subscribe(() => undefined);
    await vi.waitFor(() => {
      expect(workFetches).toBe(1);
      expect(client.getQueryState(workFacetOpts.queryKey)?.status).toBe("error");
      expect(store.isDenied("cmp_peer")).toBe(true);
    });

    const unsubPersonal = new QueryObserver(client, personalFacetOpts).subscribe(() => undefined);
    await vi.waitFor(() => {
      expect(personalFetches).toBe(1);
      expect(client.getQueryState(personalFacetOpts.queryKey)?.status).toBe("error");
    });

    // 2. Post-denial 200 from a sibling page releases ONLY the synthetically purged default facet.
    //    Neither work nor personal (both real 403 sources) may be re-invalidated or refetched.
    await client.fetchQuery(siblingPageOpts);
    await vi.waitFor(() => {
      expect(store.isDenied("cmp_peer")).toBe(false);
      expect(defaultFetches).toBe(2);
    });
    for (let i = 0; i < 10; i++) {
      await Promise.resolve();
    }

    expect(store.isDenied("cmp_peer")).toBe(false);
    expect(defaultFetches).toBe(2);
    expect(workFetches).toBe(1);
    expect(personalFetches).toBe(1);
    expect(pageFetches).toBe(1);

    unsubDefault();
    unsubWork();
    unsubPersonal();
    client.clear();
  });

  it("keeps denied source hashes across query eviction so probe 200 still arms 15s cooldown on both cycle orders (#627/#628)", async () => {
    vi.useFakeTimers();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const workingOpts = sessionCatalogPageQueryOptions(
      { all_workspaces: true, all_profiles: true, board_column: ["working"], limit: 50 },
      undefined,
      "cmp_peer"
    );
    const probeOpts = sessionCatalogPageQueryOptions(
      { all_workspaces: true, all_profiles: true, limit: 1 },
      undefined,
      "cmp_peer"
    );

    let workingMode: "403" | "ok" = "403";
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (filters?.board_column?.includes("working")) {
        if (workingMode === "403") {
          throw new SessionApiError("Scope denied", 403, undefined, {
            code: "remote_scope_denied",
          });
        }
        return makePage("working-recovered");
      }
      return makePage("probe-head");
    });

    try {
      // Order 1 (#627): Working 403 -> cache removes inactive Working -> probe 200 -> Working re-403s -> 15s cooldown armed.
      await expect(client.fetchQuery(workingOpts)).rejects.toThrow(/Scope denied/);
      expect(store.isDenied("cmp_peer")).toBe(true);
      client.removeQueries({ queryKey: workingOpts.queryKey });
      expect(client.getQueryCache().find({ queryKey: workingOpts.queryKey })).toBeUndefined();

      await client.fetchQuery(probeOpts);
      expect(store.isDenied("cmp_peer")).toBe(false);

      await expect(client.fetchQuery(workingOpts)).rejects.toThrow(/Scope denied/);
      expect(store.isDenied("cmp_peer")).toBe(true);
      expect(store.canProbeRecovery("cmp_peer")).toBe(false);

      await vi.advanceTimersByTimeAsync(14_999);
      expect(store.canProbeRecovery("cmp_peer")).toBe(false);

      // Order 2 (#628): second-cycle eviction after epoch advances -> cooldown still arms on re-403.
      await vi.advanceTimersByTimeAsync(1);
      expect(store.canProbeRecovery("cmp_peer")).toBe(true);
      client.removeQueries({ queryKey: workingOpts.queryKey });

      await client.fetchQuery(probeOpts);
      expect(store.isDenied("cmp_peer")).toBe(false);

      await expect(client.fetchQuery(workingOpts)).rejects.toThrow(/Scope denied/);
      expect(store.isDenied("cmp_peer")).toBe(true);
      expect(store.canProbeRecovery("cmp_peer")).toBe(false);

      // After cooldown expires and Working itself returns 200, denial and cooldown clear cleanly.
      await vi.advanceTimersByTimeAsync(15_000);
      expect(store.canProbeRecovery("cmp_peer")).toBe(true);
      workingMode = "ok";
      await client.fetchQuery(probeOpts);
      await client.fetchQuery(workingOpts);
      expect(store.isDenied("cmp_peer")).toBe(false);
      expect(store.canProbeRecovery("cmp_peer")).toBe(true);
    } finally {
      vi.useRealTimers();
      client.clear();
    }
  });
});
