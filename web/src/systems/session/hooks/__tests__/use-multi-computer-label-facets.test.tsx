// Suite: Multi-computer label facets aggregation and failure isolation (UT-008)
// Invariant: Active label filters sum only exact successful eligible per-(computer, profile)
//            facets, never fall back to unfiltered counts or stale cached data on error/403/
//            disabled specs, flag partial/uncounted sources, disallow retry on denied reads,
//            preserve healthy profiles/computers, and keep true zero distinct from partial zero.
// Owning layer: hook (systems/session/hooks/use-multi-computer-label-facets)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";
import type { ComputerFixture } from "@/systems/computers/types";
import { computerWorkspacesOptions, workspacesListOptions } from "@/systems/workspace";

import {
  filterMatchesNothing,
  listComputerCounts,
} from "../../components/session-list/session-list-computer-counts";
import { evictDeniedProfileSessionRows } from "../../lib/computer-sessions-source-helpers";
import { sessionKeys } from "../../lib/query-keys";
import {
  sessionBoardPageOptions,
  sessionCatalogPageQueryOptions,
  sessionFacetsOptions,
} from "../../lib/session-catalog-options";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { readCachedOfflineThreadsForComputer } from "../../lib/session-offline-catalog";
import { isUnlabeledCatalogDenied } from "../../lib/session-unlabeled-catalog-denial";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse } from "../../types";
import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
  type ComputerSessionsSourcesResult,
  type SessionCatalogFacetsPayload,
} from "../use-computer-sessions-sources";
import { useMultiComputerLabelFacets } from "../use-multi-computer-label-facets";
import { useSessionLabelSources } from "../use-session-label-sources";
import {
  applyDeniedLabelFacets,
  type useSessionListComputers,
} from "../use-session-list-computers";
import type { SessionListViewModel } from "../use-session-list-view";

const LOCAL_HOST = { ...LOCAL_COMPUTER, name: "This computer" };

function makeRemoteComputer(
  id: string,
  name: string,
  overrides: Partial<ComputerFixture> = {}
): ComputerFixture {
  return {
    id,
    name,
    platform: "darwin_arm64",
    iconKind: "desktop",
    status: "connected",
    scopes: ["sessions:operate", "settings:write"],
    diagnosis: null,
    enabled: true,
    ...overrides,
  } as ComputerFixture;
}

function makeFacetsPayload(
  all: number,
  options: {
    working?: number;
    needs_you?: number;
    idle?: number;
    later?: number;
    profileId?: string;
    workspaceId?: string;
  } = {}
): SessionCatalogFacetsPayload {
  const working = options.working ?? 0;
  const needsYou = options.needs_you ?? 0;
  const idle = options.idle ?? Math.max(0, all - working - needsYou);
  const counts = {
    all,
    working,
    needs_you: needsYou,
    idle,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: needsYou, working, waiting: 0, in_review: 0, done: 0 },
  };
  return {
    facets: counts,
    by_workspace: options.workspaceId
      ? [{ workspace_id: options.workspaceId, facets: counts }]
      : [],
    by_profile: options.profileId ? [{ profile_id: options.profileId, facets: counts }] : [],
    later: options.later ?? 0,
    label_catalog_revision: "c2",
  };
}

function makeSource(
  key: ComputerId,
  name: string,
  unfilteredAll: number,
  overrides: Partial<ComputerSessionsSource> = {}
): ComputerSessionsSource {
  const isLocal = key === LOCAL_COMPUTER_ID;
  const rawFacets = makeFacetsPayload(unfilteredAll, { working: Math.min(1, unfilteredAll) });
  return {
    key,
    isLocal,
    name,
    computer: isLocal ? LOCAL_HOST : makeRemoteComputer(key, name),
    read: "ok",
    detail: "",
    canOperate: true,
    canCreate: true,
    facets: rawFacets,
    count: unfilteredAll,
    needsYou: rawFacets.facets.needs_you,
    working: rawFacets.facets.working,
    laterCount: 2,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    ...overrides,
  };
}

function makeCatalog(
  computerId: ComputerId,
  computerName: string,
  profileId: string,
  overrides: Partial<SessionLabelSourceCatalog> = {}
): SessionLabelSourceCatalog {
  const groupId = `grp-${computerId}-${profileId}`;
  const labelId = `lbl-${computerId}-${profileId}-urgent`;
  return {
    computerId,
    computerName,
    profileId,
    profileName: profileId,
    revision: "c2",
    groups: [
      {
        id: groupId,
        name: "Priority",
        name_key: "priority",
        mode: "single",
        position: 0,
      },
    ],
    labels: [
      {
        id: labelId,
        group_id: groupId,
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        position: 0,
        archived: false,
      },
    ],
    status: "ok",
    canManage: true,
    ...overrides,
  };
}

function makeLookup(
  sources: readonly SessionLabelSourceCatalog[],
  retrySource?: (sourceKey: string) => void
) {
  const bySourceKey = new Map(
    sources.map(item => [sourceCatalogKey(item.computerId, item.profileId), item])
  );
  return {
    sources,
    bySourceKey,
    facets: buildSharedLabelFacets(sources),
    hasAnySupportedSource: sources.some(item => item.status === "ok"),
    retrySource,
  };
}

function makeUnlabeledFilterView(): SessionLabelViewState {
  return {
    ...DEFAULT_SESSION_LABEL_VIEW_STATE,
    unlabeled: true,
  };
}

function makeUrgentFilterView(
  catalogs: readonly SessionLabelSourceCatalog[]
): SessionLabelViewState {
  const facets = buildSharedLabelFacets(catalogs);
  const urgentOption = facets[0]?.options[0];
  if (!urgentOption) throw new Error("Expected Urgent facet option");
  return {
    ...DEFAULT_SESSION_LABEL_VIEW_STATE,
    include: [urgentOption.anchor],
  };
}

function makeComputerSourcesResult(
  sources: readonly ComputerSessionsSource[],
  uncountedNames: readonly string[] = []
): ComputerSessionsSourcesResult {
  return {
    hasRemoteComputers: true,
    local: LOCAL_HOST,
    sources,
    remoteComputers: sources
      .filter(source => !source.isLocal)
      .map(source => source.computer as ComputerFixture),
    uncountedNames,
  };
}

function createWrapper(qc: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useMultiComputerLabelFacets (UT-008)", () => {
  it("Should preserve ordinary browsing untouched and clear only offline counts under label sort/group", () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fetchSpy = vi.spyOn(globalThis, "fetch");

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 12);
    const offline = makeSource("cmp_off", "Offline box", 9, {
      read: "offline",
      computer: makeRemoteComputer("cmp_off", "Offline box", { status: "offline" }),
    });
    const baseResult = makeComputerSourcesResult([local, offline]);
    const localCat = makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default");
    const offlineCat = makeCatalog("cmp_off", "Offline box", "default", {
      status: "offline",
    });
    const lookup = makeLookup([localCat, offlineCat]);

    const { result, rerender } = renderHook(
      ({ labelView }: { labelView: SessionLabelViewState }) =>
        useMultiComputerLabelFacets({
          computerSources: baseResult,
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      {
        initialProps: { labelView: DEFAULT_SESSION_LABEL_VIEW_STATE },
        wrapper: createWrapper(qc),
      }
    );

    // Ordinary browsing keeps base counts verbatim and emits zero label facet fetches.
    expect(result.current.sources).toBe(baseResult.sources);
    expect(result.current.uncountedNames).toEqual([]);
    expect(result.current.hasPartialCounts).toBe(false);
    expect(fetchSpy).not.toHaveBeenCalled();

    // Label sort without active filters clears offline counts and marks Offline box uncounted.
    const priorityGroupRef = lookup.facets[0]!.anchor;
    rerender({
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: priorityGroupRef },
    });
    expect(result.current.sources[0]?.count).toBe(12);
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.sources[1]?.laterCount).toBe(0);
    expect(result.current.uncountedNames).toEqual(["Offline box"]);
    expect(result.current.hasPartialCounts).toBe(true);
    expect(fetchSpy).not.toHaveBeenCalled();

    qc.clear();
  });

  it("Should never fall back to unfiltered counts when catalogs are missing, while returning true zero for noRepoMatch", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fetchedUrls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      fetchedUrls.push(url);
      return jsonResponse(makeFacetsPayload(2, { working: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 15, {
      matchedWorkspaceIds: ["ws_local"],
    });
    const studioNoCatalog = makeSource("cmp_studio", "Studio", 20, {
      matchedWorkspaceIds: ["ws_studio"],
    });
    const localCat = makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default");
    const labelView = makeUrgentFilterView([localCat]);

    const { result, rerender } = renderHook(
      ({ studio }: { studio: ComputerSessionsSource }) =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio]),
          scope: { kind: "project", workspaceId: "ws_local" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: makeLookup([localCat]),
        }),
      {
        initialProps: { studio: studioNoCatalog },
        wrapper: createWrapper(qc),
      }
    );

    await waitFor(() => expect(result.current.sources[0]?.count).toBe(2));

    // Missing catalog on Studio MUST NOT fall back to unfiltered count 20.
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.uncountedNames).toEqual(["Studio"]);
    expect(result.current.hasPartialCounts).toBe(true);

    // Focused project with no matching repository on Studio resolves cleanly to true zero (0 fetches).
    const studioNoRepo = makeSource("cmp_studio", "Studio", 20, { matchedWorkspaceIds: [] });
    rerender({ studio: studioNoRepo });
    expect(result.current.sources[1]?.count).toBe(0);
    expect(result.current.sources[1]?.facets?.facets.all).toBe(0);
    expect(result.current.uncountedNames).toEqual([]);
    expect(result.current.hasPartialCounts).toBe(false);
    expect(fetchedUrls.some(url => url.includes("/c/cmp_studio/"))).toBe(false);

    qc.clear();
  });

  it("Should isolate first-fetch 503 and failed background refresh with stale cache on a 2-profile computer, preserve healthy profiles and unrelated computer, and recover on retry", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let workMode: "503" | "ok-5" | "ok-7" = "503";
    const callCounts = { localDefault: 0, studioDefault: 0, studioWork: 0 };

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const profile = url.searchParams.get("profile");
      if (url.pathname.startsWith("/c/cmp_studio/")) {
        if (profile === "default") {
          callCounts.studioDefault += 1;
          return jsonResponse(
            makeFacetsPayload(3, {
              working: 1,
              needs_you: 1,
              idle: 1,
              later: 1,
              profileId: "default",
            })
          );
        }
        if (profile === "work") {
          callCounts.studioWork += 1;
          if (workMode === "503") {
            return jsonResponse({ error: "upstream unavailable" }, 503);
          }
          const n = workMode === "ok-5" ? 5 : 7;
          return jsonResponse(
            makeFacetsPayload(n, {
              working: 2,
              needs_you: 0,
              idle: n - 2,
              later: 2,
              profileId: "work",
            })
          );
        }
      }
      callCounts.localDefault += 1;
      return jsonResponse(
        makeFacetsPayload(4, { working: 2, needs_you: 0, idle: 2, later: 0, profileId: "default" })
      );
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 30);
    const studio = makeSource("cmp_studio", "Studio", 25);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const lookup = makeLookup(catalogs);
    const labelView = makeUnlabeledFilterView();

    const { result } = renderHook(
      () =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio]),
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      { wrapper: createWrapper(qc) }
    );

    // 1. First-fetch 503 on Studio (work): Studio preserves healthy default (3), never leaks unfiltered 25.
    await waitFor(() => expect(result.current.failedLabelFacets).toHaveLength(1));
    expect(result.current.sources[0]?.count).toBe(4);
    expect(result.current.sources[1]?.count).toBe(3);
    expect(result.current.sources[1]?.needsYou).toBe(1);
    expect(result.current.sources[1]?.working).toBe(1);
    expect(result.current.sources[1]?.laterCount).toBe(1);
    expect(result.current.sources[1]?.facets?.by_profile?.map(p => p.profile_id)).toEqual([
      "default",
    ]);
    expect(result.current.uncountedNames).toEqual(["Studio (work)"]);
    expect(result.current.hasPartialCounts).toBe(true);
    expect(result.current.deniedLabelFacets).toEqual([]);
    expect(
      result.current.unavailableLabelFacetKeys.has(sourceCatalogKey("cmp_studio", "work"))
    ).toBe(true);

    // 2. Retry retries ONLY failed Studio (work) and sums exact 3 + 5 = 8.
    const countsBeforeRetry = { ...callCounts };
    workMode = "ok-5";
    act(() => {
      result.current.failedLabelFacets[0]?.retry();
    });
    await waitFor(() => expect(result.current.sources[1]?.count).toBe(8));
    expect(callCounts.studioWork).toBe(countsBeforeRetry.studioWork + 1);
    expect(callCounts.studioDefault).toBe(countsBeforeRetry.studioDefault);
    expect(callCounts.localDefault).toBe(countsBeforeRetry.localDefault);
    expect(result.current.uncountedNames).toEqual([]);
    expect(result.current.hasPartialCounts).toBe(false);
    expect(result.current.failedLabelFacets).toEqual([]);

    // 3. Background refresh fails with 503 while stale cached data (5) remains in QueryClient:
    //    stale 5 MUST be discarded so Studio drops back to healthy default (3).
    workMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => expect(result.current.failedLabelFacets).toHaveLength(1));
    expect(result.current.sources[1]?.count).toBe(3);
    expect(result.current.sources[1]?.facets?.by_profile?.map(p => p.profile_id)).toEqual([
      "default",
    ]);
    expect(result.current.uncountedNames).toEqual(["Studio (work)"]);
    expect(result.current.hasPartialCounts).toBe(true);

    // 4. Fresh recovery via source.retry() brings Studio cleanly to 3 + 7 = 10.
    workMode = "ok-7";
    act(() => {
      result.current.sources[1]?.retry();
    });
    await waitFor(() => expect(result.current.sources[1]?.count).toBe(10));
    expect(result.current.uncountedNames).toEqual([]);
    expect(result.current.hasPartialCounts).toBe(false);
    expect(result.current.sources[0]?.count).toBe(4);

    qc.clear();
  });

  it("Should discard stale cache on 403 denied reads, disallow retry for denied reads, and ignore stale cache on disabled specs", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let workStatus: 200 | 403 = 200;
    let workCalls = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const profile = url.searchParams.get("profile");
      if (url.pathname.startsWith("/c/cmp_studio/")) {
        if (profile === "work") {
          workCalls += 1;
          if (workStatus === 403) {
            return jsonResponse({ code: "remote_scope_denied", error: "forbidden" }, 403);
          }
          return jsonResponse(makeFacetsPayload(5, { working: 1, profileId: "work" }));
        }
        return jsonResponse(makeFacetsPayload(3, { working: 1, profileId: "default" }));
      }
      return jsonResponse(makeFacetsPayload(4, { working: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 14);
    const studio = makeSource("cmp_studio", "Studio", 19);
    const retryCatalog = vi.fn();
    const baseCatalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const labelView = makeUnlabeledFilterView();

    const { result, rerender } = renderHook(
      ({ catalogs }: { catalogs: readonly SessionLabelSourceCatalog[] }) =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio]),
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: makeLookup(catalogs, retryCatalog),
        }),
      {
        initialProps: { catalogs: baseCatalogs },
        wrapper: createWrapper(qc),
      }
    );

    // Seed successful cached facets for both profiles (3 + 5 = 8).
    await waitFor(() => expect(result.current.sources[1]?.count).toBe(8));

    // 1. Disabled spec (work catalog transitions to error while cached facet 5 still sits in QueryClient):
    //    must ignore stale 5 and route retry to exact failed catalog key.
    rerender({
      catalogs: [
        baseCatalogs[0]!,
        baseCatalogs[1]!,
        makeCatalog("cmp_studio", "Studio", "work", { status: "error", groups: [], labels: [] }),
      ],
    });
    expect(result.current.sources[1]?.count).toBe(3);
    expect(result.current.uncountedNames).toEqual(["Studio (work)"]);
    expect(result.current.failedLabelFacets).toHaveLength(1);
    expect(result.current.deniedLabelFacets).toEqual([]);
    act(() => {
      result.current.failedLabelFacets[0]?.retry();
    });
    expect(retryCatalog).toHaveBeenCalledTimes(1);
    expect(retryCatalog).toHaveBeenCalledWith(sourceCatalogKey("cmp_studio", "work"));

    // 2. Restore catalog ok, then background refresh on work returns link-wide 403 remote_scope_denied:
    //    must revoke the whole Studio peer (discarding default's cached 3 too), record computer-wide
    //    denial in the shared store, disallow retry, and keep This computer intact.
    rerender({ catalogs: baseCatalogs });
    await waitFor(() => expect(result.current.sources[1]?.count).toBe(8));
    workStatus = 403;
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => expect(result.current.deniedLabelFacets).toHaveLength(2));
    expect(isUnlabeledCatalogDenied(qc, "cmp_studio")).toBe(true);
    expect(result.current.sources[1]?.read).toBe("denied");
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.sources[1]?.canOperate).toBe(false);
    expect(result.current.sources[1]?.canCreate).toBe(false);
    expect(result.current.uncountedNames).toEqual(["Studio"]);
    expect(result.current.failedLabelFacets).toEqual([]);
    expect(result.current.deniedLabelFacets.every(entry => entry.computerWide)).toBe(true);
    expect(result.current.deniedLabelFacets.map(entry => entry.sourceKey).sort()).toEqual(
      [sourceCatalogKey("cmp_studio", "default"), sourceCatalogKey("cmp_studio", "work")].sort()
    );
    expect("retry" in (result.current.deniedLabelFacets[0] ?? {})).toBe(false);
    expect(result.current.sources[0]?.count).toBe(4);

    const callsAfter403 = workCalls;
    act(() => {
      result.current.sources[1]?.retry();
    });
    expect(workCalls).toBe(callsAfter403);

    // 3. All profiles on Studio become forbidden: zero stale counts, canOperate=false, zero retry calls.
    rerender({
      catalogs: [
        baseCatalogs[0]!,
        makeCatalog("cmp_studio", "Studio", "default", {
          status: "forbidden",
          groups: [],
          labels: [],
        }),
        makeCatalog("cmp_studio", "Studio", "work", {
          status: "forbidden",
          groups: [],
          labels: [],
        }),
      ],
    });
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.sources[1]?.canOperate).toBe(false);
    expect(result.current.sources[1]?.canCreate).toBe(false);
    expect(result.current.uncountedNames).toEqual(["Studio"]);
    expect(result.current.failedLabelFacets).toEqual([]);
    expect(result.current.deniedLabelFacets).toHaveLength(2);
    expect(result.current.sources[0]?.count).toBe(4);
    act(() => {
      result.current.sources[1]?.retry();
    });
    expect(workCalls).toBe(callsAfter403);

    qc.clear();
  });

  it("Should keep true zero distinct from partial zero across listComputerCounts and filterMatchesNothing", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let workFails = false;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      if (url.pathname.startsWith("/c/cmp_studio/") && url.searchParams.get("profile") === "work") {
        if (workFails) return jsonResponse({ error: "unavailable" }, 503);
      }
      return jsonResponse(makeFacetsPayload(0));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 8);
    const studio = makeSource("cmp_studio", "Studio", 11);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const lookup = makeLookup(catalogs);
    const labelView = makeUnlabeledFilterView();

    const { result } = renderHook(
      () =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio]),
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      { wrapper: createWrapper(qc) }
    );

    const fakeView = {
      shelf: "active",
      filtering: true,
      totals: undefined,
      laterCount: 0,
      groupBy: "none",
      groups: [],
      groupsLoading: false,
      groupsError: false,
    } as unknown as SessionListViewModel;

    // 1. True zero: every eligible profile returned 200 with all=0 -> filterMatchesNothing is true.
    await waitFor(() => {
      expect(result.current.sources[0]?.count).toBe(0);
      expect(result.current.sources[1]?.count).toBe(0);
    });
    const trueZeroMulti = {
      multiComputerVisible: true,
      computerSources: result.current,
    } as unknown as ReturnType<typeof useSessionListComputers>;
    expect(result.current.uncountedNames).toEqual([]);
    expect(result.current.hasPartialCounts).toBe(false);
    expect(filterMatchesNothing(fakeView, undefined, trueZeroMulti, null)).toBe(true);
    expect(listComputerCounts(fakeView, trueZeroMulti, null).effectiveTotals).toEqual({
      needsYou: 0,
      working: 0,
      idle: 0,
    });

    // 2. Partial zero: Studio (default) is 0 while Studio (work) fails 503 -> Studio count MUST be null
    //    and filterMatchesNothing MUST be false (never claim zero matches when a profile failed).
    workFails = true;
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => expect(result.current.failedLabelFacets).toHaveLength(1));
    const partialZeroMulti = {
      multiComputerVisible: true,
      computerSources: result.current,
    } as unknown as ReturnType<typeof useSessionListComputers>;
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.uncountedNames).toEqual(["Studio (work)"]);
    expect(result.current.hasPartialCounts).toBe(true);
    expect(filterMatchesNothing(fakeView, undefined, partialZeroMulti, null)).toBe(false);

    qc.clear();
  });

  it("Should exclude offline computers under active label filters while preserving healthy computers and blocking retry on computer-level denial", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fetchedPaths: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      fetchedPaths.push(url.pathname);
      return jsonResponse(makeFacetsPayload(2, { working: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 10);
    const offline = makeSource("cmp_off", "Offline box", 9, {
      read: "offline",
      computer: makeRemoteComputer("cmp_off", "Offline box", { status: "offline" }),
    });
    const revokedRetry = vi.fn();
    const revoked = makeSource("cmp_revoked", "Revoked box", 7, {
      read: "failed",
      retry: revokedRetry,
      computer: makeRemoteComputer("cmp_revoked", "Revoked box", {
        status: "needs_attention",
        scopes: [],
        diagnosis: {
          failingStep: "computer",
          code: "device_revoked",
          message: "Revoked",
          at: "2026-12-15T00:00:00Z",
          steps: [],
        },
      }),
    });
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_off", "Offline box", "default", { status: "offline" }),
      makeCatalog("cmp_revoked", "Revoked box", "default", {
        status: "forbidden",
        groups: [],
        labels: [],
      }),
    ];
    const lookup = makeLookup(catalogs);
    const labelView: SessionLabelViewState = {
      ...makeUrgentFilterView(catalogs),
      groupBy: lookup.facets[0]!.anchor,
      sortGroup: lookup.facets[0]!.anchor,
    };

    const { result } = renderHook(
      () =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, offline, revoked], ["Revoked box"]),
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      { wrapper: createWrapper(qc) }
    );

    await waitFor(() => expect(result.current.sources[0]?.count).toBe(2));
    // Facet aggregation never requests grouped label_buckets or label_sort_group on /api/sessions/facets.
    expect(
      fetchedPaths.some(p => p.includes("label_group_by=") || p.includes("label_sort_group="))
    ).toBe(false);

    // Offline box clears stale counts and sends zero facet requests.
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.sources[1]?.laterCount).toBe(0);
    // Revoked box clears stale counts, disables operate/create, exposes deniedLabelFacets, and disallows retry.
    expect(result.current.sources[2]?.count).toBeNull();
    expect(result.current.sources[2]?.facets).toBeUndefined();
    expect(result.current.sources[2]?.canOperate).toBe(false);
    expect(result.current.deniedLabelFacets).toHaveLength(1);
    expect(result.current.deniedLabelFacets[0]?.computerId).toBe("cmp_revoked");
    expect(result.current.failedLabelFacets).toEqual([]);
    expect(result.current.uncountedNames).toEqual(
      expect.arrayContaining(["Offline box", "Revoked box"])
    );
    expect(result.current.hasPartialCounts).toBe(true);

    act(() => {
      result.current.sources[2]?.retry();
    });
    expect(revokedRetry).not.toHaveBeenCalled();
    expect(fetchedPaths.some(p => p.includes("cmp_off") || p.includes("cmp_revoked"))).toBe(false);

    qc.clear();
  });

  it("Should scope denied-profile cache cleanup strictly to List row queries, guard late writes while denied, survive unrelated caches, and distinguish 503", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const keys = sessionKeys.forComputer("cmp_studio");

    // Seed List row queries for denied work, all_profiles, and healthy default.
    const workInfiniteKey = keys.catalogPage({ workspace_id: "ws-1", profile: "work" });
    const workFirstPageKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws-1", profile: "work" },
      undefined,
      "cmp_studio"
    ).queryKey;
    const workCursorKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws-1", profile: "work" },
      "cur-2",
      "cmp_studio"
    ).queryKey;
    const workPlainListKey = keys.list({ workspace_id: "ws-1", profile: "work" });
    const allProfilesPageKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws-1", all_profiles: true },
      undefined,
      "cmp_studio"
    ).queryKey;
    const defaultPageKey = sessionCatalogPageQueryOptions(
      { workspace_id: "ws-1", profile: "default" },
      undefined,
      "cmp_studio"
    ).queryKey;
    // A label-grouped Pinned List head pages rows on the wire (`pinned=only` refuses threads), and
    // stays a List row query.
    const workPinnedGroupedKey = sessionCatalogPageQueryOptions(
      {
        workspace_id: "ws-1",
        profile: "work",
        pinned: "only",
        label_group_by: "wg-prio",
        label_view: "threads",
        limit: 1,
      },
      undefined,
      "cmp_studio"
    ).queryKey;

    // Seed genuine production Kanban queries (both `"board"` and `"page"` with `board_column` / `label_view: "rows"`)
    // plus unrelated non-List-row queries for the SAME computer and profile: ALL MUST SURVIVE List-specific 403!
    const launchPreviewKey = keys.launchPreview({ profile: "work" });
    const detailKey = keys.detail("ws-1", "sess-work-1");
    const byIdKey = keys.byId("sess-work-1", "work");
    const labelCatalogKey = keys.labelCatalog("work", false);
    const foldersKey = keys.folders("ws-1", "work");
    const boardInfiniteKey = sessionBoardPageOptions(
      { workspace_id: "ws-1", profile: "work", board_column: ["needs_you"] },
      "cmp_studio"
    ).queryKey;
    const kanbanStatusPageKey = sessionCatalogPageQueryOptions(
      {
        workspace_id: "ws-1",
        profile: "work",
        board_column: ["needs_you"],
        label_view: "rows",
        limit: 50,
      },
      undefined,
      "cmp_studio"
    ).queryKey;
    const kanbanStatusLaneHeadKey = sessionCatalogPageQueryOptions(
      {
        workspace_id: "ws-1",
        profile: "work",
        label_group_by: "wg-prio",
        label_view: "rows",
        limit: 1,
      },
      undefined,
      "cmp_studio"
    ).queryKey;
    const workFacetsKey = sessionFacetsOptions({ profile: "work" }, "cmp_studio").queryKey;

    const seedAll = () => {
      qc.setQueryData<unknown>(workInfiniteKey, {
        pages: [{ sessions: [{ id: "w-inf" }] }],
        pageParams: [undefined],
      });
      qc.setQueryData<unknown>(workFirstPageKey, { sessions: [{ id: "w-1" }] });
      qc.setQueryData<unknown>(workCursorKey, { sessions: [{ id: "w-2" }] });
      qc.setQueryData<unknown>(workPlainListKey, [{ id: "w-list" }]);
      qc.setQueryData<unknown>(allProfilesPageKey, { sessions: [{ id: "mixed" }] });
      qc.setQueryData<unknown>(workPinnedGroupedKey, { sessions: [{ id: "w-pinned" }] });
      qc.setQueryData<unknown>(defaultPageKey, { sessions: [{ id: "d-1" }] });
      qc.setQueryData<unknown>(launchPreviewKey, { sessions: [{ id: "launch-1" }] });
      qc.setQueryData<unknown>(detailKey, { id: "sess-work-1" });
      qc.setQueryData<unknown>(byIdKey, { id: "sess-work-1" });
      qc.setQueryData<unknown>(labelCatalogKey, { revision: "c1", groups: [], labels: [] });
      qc.setQueryData<unknown>(foldersKey, [{ id: "f-1" }]);
      qc.setQueryData<unknown>(boardInfiniteKey, {
        pages: [{ sessions: [{ id: "b-1" }] }],
        pageParams: [undefined],
      });
      qc.setQueryData<unknown>(kanbanStatusPageKey, { sessions: [{ id: "kb-status-1" }] });
      qc.setQueryData<unknown>(kanbanStatusLaneHeadKey, { sessions: [{ id: "kb-lane-head" }] });
      qc.setQueryData<unknown>(workFacetsKey, makeFacetsPayload(1, { profileId: "work" }));
    };

    // 1. Computer-wide loss of access (`cmp_studio\u0000` / `computerWide`) evicts catalog page/list
    //    caches on that revoked computer (including `board_column` pages), while unrelated caches survive.
    seedAll();
    evictDeniedProfileSessionRows(qc, "cmp_studio\u0000");
    expect(qc.getQueryData(workInfiniteKey)).toBeUndefined();
    expect(qc.getQueryData(workFirstPageKey)).toBeUndefined();
    expect(qc.getQueryData(workCursorKey)).toBeUndefined();
    expect(qc.getQueryData(workPlainListKey)).toBeUndefined();
    expect(qc.getQueryData(allProfilesPageKey)).toBeUndefined();
    expect(qc.getQueryData(workPinnedGroupedKey)).toBeUndefined();
    expect(qc.getQueryData(defaultPageKey)).toBeUndefined();
    expect(qc.getQueryData(kanbanStatusPageKey)).toBeUndefined();
    expect(qc.getQueryData(kanbanStatusLaneHeadKey)).toBeUndefined();
    expect(qc.getQueryData(launchPreviewKey)).toEqual({ sessions: [{ id: "launch-1" }] });
    expect(qc.getQueryData(detailKey)).toEqual({ id: "sess-work-1" });
    expect(qc.getQueryData(byIdKey)).toEqual({ id: "sess-work-1" });
    expect(qc.getQueryData(labelCatalogKey)).toEqual({ revision: "c1", groups: [], labels: [] });
    expect(qc.getQueryData(foldersKey)).toEqual([{ id: "f-1" }]);
    expect(qc.getQueryData(boardInfiniteKey)).toBeDefined();
    expect(qc.getQueryData(workFacetsKey)).toBeDefined();

    // 2. Live hook: List-specific 403 on work facets evicts ONLY unobserved work + all_profiles List rows,
    //    never evicts Kanban Status (`board_column` / `label_view: "rows"`) or `boardInfiniteKey`,
    //    preserves healthy default + all unrelated caches, guards late List writes, and releases on reauth.
    seedAll();
    let workMode: "403" | "503" | "ok" = "403";
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      if (url.pathname.startsWith("/c/cmp_studio/") && url.searchParams.get("profile") === "work") {
        if (workMode === "403") {
          return jsonResponse({ code: "session_label_forbidden", error: "forbidden" }, 403);
        }
        if (workMode === "503") {
          return jsonResponse({ error: "transient outage" }, 503);
        }
        return jsonResponse(makeFacetsPayload(3, { working: 1, profileId: "work" }));
      }
      return jsonResponse(makeFacetsPayload(2, { working: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 10);
    const studio = makeSource("cmp_studio", "Studio", 15);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const lookup = makeLookup(catalogs);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const { result } = renderHook(
      () =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio]),
          scope: { kind: "all" },
          localLens: { profile: "default" },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      { wrapper: createWrapper(qc) }
    );

    await waitFor(() => expect(result.current.deniedLabelFacets).toHaveLength(1));
    expect(qc.getQueryData(workInfiniteKey)).toBeUndefined();
    expect(qc.getQueryData(workFirstPageKey)).toBeUndefined();
    expect(qc.getQueryData(workCursorKey)).toBeUndefined();
    expect(qc.getQueryData(workPlainListKey)).toBeUndefined();
    expect(qc.getQueryData(allProfilesPageKey)).toBeUndefined();
    expect(qc.getQueryData(workPinnedGroupedKey)).toBeUndefined();
    // Healthy sibling, genuine Kanban queries under "page" & "board", and unrelated caches survive untouched.
    expect(qc.getQueryData(defaultPageKey)).toEqual({ sessions: [{ id: "d-1" }] });
    expect(qc.getQueryData(kanbanStatusPageKey)).toEqual({ sessions: [{ id: "kb-status-1" }] });
    expect(qc.getQueryData(kanbanStatusLaneHeadKey)).toEqual({
      sessions: [{ id: "kb-lane-head" }],
    });
    expect(qc.getQueryData(boardInfiniteKey)).toBeDefined();
    expect(qc.getQueryData(launchPreviewKey)).toEqual({ sessions: [{ id: "launch-1" }] });
    expect(qc.getQueryData(detailKey)).toEqual({ id: "sess-work-1" });
    expect(qc.getQueryData(byIdKey)).toEqual({ id: "sess-work-1" });
    expect(qc.getQueryData(labelCatalogKey)).toEqual({ revision: "c1", groups: [], labels: [] });
    expect(qc.getQueryData(foldersKey)).toEqual([{ id: "f-1" }]);

    // Late write to denied profile List rows while still denied is immediately evicted!
    act(() => {
      qc.setQueryData<unknown>(workFirstPageKey, { sessions: [{ id: "late-resurrection" }] });
    });
    expect(qc.getQueryData(workFirstPageKey)).toBeUndefined();
    expect(qc.getQueryData(defaultPageKey)).toEqual({ sessions: [{ id: "d-1" }] });

    // Reauthorize work (200): guard unsubscribes and List rows can populate normally again.
    workMode = "ok";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => expect(result.current.deniedLabelFacets).toEqual([]));
    expect(result.current.sources[1]?.count).toBe(5);
    act(() => {
      qc.setQueryData<unknown>(workFirstPageKey, { sessions: [{ id: "w-restored" }] });
    });
    expect(qc.getQueryData(workFirstPageKey)).toEqual({ sessions: [{ id: "w-restored" }] });

    // 503 on work facets is distinct from 403: exposes failedLabelFacets with Retry and does NOT evict work rows.
    workMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => expect(result.current.failedLabelFacets).toHaveLength(1));
    expect(result.current.deniedLabelFacets).toEqual([]);
    expect(qc.getQueryData(workFirstPageKey)).toEqual({ sessions: [{ id: "w-restored" }] });

    qc.clear();
  });

  it("Should revoke the whole peer across cached default facets and session pages on work remote_scope_denied while keeping healthy peers and session_label_forbidden isolated (#574)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let workMode: "ok" | "remote_scope_denied" | "session_label_forbidden" = "ok";
    let resolvePreDenialPage: ((resp: Response) => void) | null = null;

    const studioPagePayload = (id: string): SessionCatalogPageResponse => ({
      sessions: [
        {
          ...primarySessionFixture,
          id,
          created_at: "2026-12-10T12:00:00.000Z",
          updated_at: "2026-12-10T12:00:00.000Z",
        },
      ],
      page: { has_more: false, next_cursor: "", limit: 50, total: 1, working: 0, needs_you: 0 },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const profile = url.searchParams.get("profile");
      if (url.pathname === "/c/cmp_studio/api/sessions") {
        if (url.searchParams.get("sort") === "last_activity") {
          return new Promise<Response>(resolve => {
            resolvePreDenialPage = resolve;
          });
        }
        return jsonResponse(studioPagePayload("studio-default-cached"));
      }
      if (url.pathname.startsWith("/c/cmp_studio/")) {
        if (profile === "work") {
          if (workMode === "remote_scope_denied") {
            return jsonResponse({ code: "remote_scope_denied", error: "link scope revoked" }, 403);
          }
          if (workMode === "session_label_forbidden") {
            return jsonResponse({ code: "session_label_forbidden", error: "label denied" }, 403);
          }
          return jsonResponse(makeFacetsPayload(5, { working: 1, profileId: "work" }));
        }
        return jsonResponse(makeFacetsPayload(3, { working: 1, profileId: "default" }));
      }
      if (url.pathname.startsWith("/c/cmp_mini/")) {
        return jsonResponse(makeFacetsPayload(6, { working: 2, profileId: "default" }));
      }
      return jsonResponse(makeFacetsPayload(4, { working: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 14);
    const studio = makeSource("cmp_studio", "Studio", 19);
    const mini = makeSource("cmp_mini", "MacMini", 12);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
      makeCatalog("cmp_mini", "MacMini", "default"),
    ];
    const lookup = makeLookup(catalogs);
    const labelView = makeUnlabeledFilterView();

    const { result } = renderHook(
      () =>
        useMultiComputerLabelFacets({
          computerSources: makeComputerSourcesResult([local, studio, mini]),
          scope: { kind: "all" },
          localLens: { all_profiles: true },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView,
          labelSources: lookup,
        }),
      { wrapper: createWrapper(qc) }
    );

    // 1. Both Studio profiles (3 + 5 = 8), local (4), and healthy peer MacMini (6) load cleanly.
    await waitFor(() => {
      expect(result.current.sources[0]?.count).toBe(4);
      expect(result.current.sources[1]?.count).toBe(8);
      expect(result.current.sources[2]?.count).toBe(6);
    });

    // Seed a cached Studio session page AND start a pre-denial in-flight Studio page read.
    const studioCachedPageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "created" },
        undefined,
        "cmp_studio"
      ),
      staleTime: 60_000,
    };
    const studioPreDenialPageOpts = {
      ...sessionCatalogPageQueryOptions(
        { all_workspaces: true, profile: "default", sort: "last_activity" },
        undefined,
        "cmp_studio"
      ),
      staleTime: 0,
    };
    await qc.fetchQuery(studioCachedPageOpts);
    expect(qc.getQueryData(studioCachedPageOpts.queryKey)).toBeDefined();
    const preDenialPromise = qc.fetchQuery(studioPreDenialPageOpts).catch(() => undefined);
    await Promise.resolve();

    // 2. Refresh ONLY Studio (work) facet with link-wide 403 remote_scope_denied while keeping
    //    Studio (default) facet, Studio page, and MacMini cached (no other query invalidated).
    const workFacetQuery = qc
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.forComputer("cmp_studio").lists() })
      .find(
        q =>
          q.queryKey[5] === "facets" &&
          (q.queryKey[6] as { profile?: string } | undefined)?.profile === "work"
      );
    expect(workFacetQuery).toBeDefined();

    workMode = "remote_scope_denied";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: workFacetQuery!.queryKey, exact: true });
    });

    await waitFor(() => expect(isUnlabeledCatalogDenied(qc, "cmp_studio")).toBe(true));
    expect(result.current.sources[1]?.read).toBe("denied");
    expect(result.current.sources[1]?.count).toBeNull();
    expect(result.current.sources[1]?.facets).toBeUndefined();
    expect(result.current.sources[1]?.canOperate).toBe(false);
    expect(result.current.uncountedNames).toEqual(["Studio"]);
    expect(result.current.deniedLabelFacets).toHaveLength(2);
    expect(result.current.deniedLabelFacets.every(entry => entry.computerWide)).toBe(true);
    // Applying denied label facets removes Studio (default) from available label sources too.
    const appliedAfterLinkDenial = applyDeniedLabelFacets(
      {
        ...lookup,
        isLoading: false,
        hasAnySupportedSource: true,
        allUnsupported: false,
        confirmedGroupInvalidation: () => ({ invalid: false }),
      },
      result.current.deniedLabelFacets
    );
    expect(
      appliedAfterLinkDenial.bySourceKey.get(sourceCatalogKey("cmp_studio", "default"))?.status
    ).toBe("forbidden");
    expect(
      appliedAfterLinkDenial.bySourceKey.get(sourceCatalogKey("cmp_studio", "work"))?.status
    ).toBe("forbidden");
    // Cached Studio session pages & offline fallback are purged immediately.
    expect(qc.getQueryData(studioCachedPageOpts.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(qc, "cmp_studio", {
        all_workspaces: true,
        profile: "default",
        sort: "created",
      }).sessions
    ).toEqual([]);
    // Healthy local computer and second peer MacMini remain fully visible & counted.
    expect(result.current.sources[0]?.count).toBe(4);
    expect(result.current.sources[2]?.count).toBe(6);
    expect(isUnlabeledCatalogDenied(qc, "cmp_mini")).toBe(false);

    // Late pre-denial 200 page arriving after work's 403 is dropped and does not clear denial.
    await act(async () => {
      resolvePreDenialPage!(jsonResponse(studioPagePayload("studio-pre-denial-stale")));
      await preDenialPromise;
    });
    expect(isUnlabeledCatalogDenied(qc, "cmp_studio")).toBe(true);
    expect(qc.getQueryData(studioPreDenialPageOpts.queryKey)).toBeUndefined();

    // 3. Post-denial authorized 200 on Studio (work) clears link denial and recovers Studio (3+5=8).
    workMode = "ok";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: workFacetQuery!.queryKey, exact: true });
    });
    await waitFor(() => {
      expect(isUnlabeledCatalogDenied(qc, "cmp_studio")).toBe(false);
      expect(result.current.sources[1]?.count).toBe(8);
    });
    expect(result.current.deniedLabelFacets).toEqual([]);
    expect(result.current.sources[2]?.count).toBe(6);

    // 4. Label-specific 403 session_label_forbidden on work stays profile-isolated: Studio keeps
    //    default's 3 sessions and default remains ok in applyDeniedLabelFacets.
    workMode = "session_label_forbidden";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: workFacetQuery!.queryKey, exact: true });
    });
    await waitFor(() => expect(result.current.deniedLabelFacets).toHaveLength(1));
    expect(isUnlabeledCatalogDenied(qc, "cmp_studio")).toBe(false);
    expect(result.current.sources[1]?.count).toBe(3);
    expect(result.current.uncountedNames).toEqual(["Studio (work)"]);
    expect(result.current.deniedLabelFacets[0]?.computerWide).toBeUndefined();
    const appliedAfterLabelDenial = applyDeniedLabelFacets(
      {
        ...lookup,
        isLoading: false,
        hasAnySupportedSource: true,
        allUnsupported: false,
        confirmedGroupInvalidation: () => ({ invalid: false }),
      },
      result.current.deniedLabelFacets
    );
    expect(
      appliedAfterLabelDenial.bySourceKey.get(sourceCatalogKey("cmp_studio", "default"))?.status
    ).toBe("ok");
    expect(
      appliedAfterLabelDenial.bySourceKey.get(sourceCatalogKey("cmp_studio", "work"))?.status
    ).toBe("forbidden");
    expect(result.current.sources[2]?.count).toBe(6);

    qc.clear();
  });

  it("Should never issue an all-workspaces label facets read or leak counts from other projects when a no-match peer's workspaces background refetch fails with 503 (#654)", async () => {
    const peerId = "cmp_peer_654";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const registry = {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Peer654",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    };
    qc.setQueryData(computersListOptions(true).queryKey, registry);
    qc.setQueryData(workspacesListOptions().queryKey, [
      {
        id: "ws_focus",
        name: "Focus",
        repository_key: "repo:focus",
        root_dir: "/tmp/focus",
        add_dirs: [],
        created_at: "2026-12-15T00:00:00Z",
        updated_at: "2026-12-15T00:00:00Z",
      },
    ]);

    let peerWorkspacesMode: "match" | "no-match" | "503" = "match";
    let peerWorkspacesCalls = 0;
    const peerFacetUrls: string[] = [];

    const makeUrgentCatalogResp = (prefix: string) => ({
      revision: "c2",
      groups: [
        {
          id: `${prefix}-grp-prio`,
          name: "Priority",
          name_key: "priority",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: `${prefix}-lbl-urgent`,
          group_id: `${prefix}-grp-prio`,
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
      ],
    });

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/computers") {
        return jsonResponse(registry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResponse({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        peerWorkspacesCalls += 1;
        if (peerWorkspacesMode === "503") {
          return jsonResponse({ error: "workspaces unavailable" }, 503);
        }
        if (peerWorkspacesMode === "match") {
          return jsonResponse({
            workspaces: [{ id: "ws_peer_match", name: "Focus", repository_key: "repo:focus" }],
          });
        }
        return jsonResponse({
          workspaces: [{ id: "ws_other", name: "Other", repository_key: "repo:other" }],
        });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResponse([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResponse([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
          {
            id: "work",
            name: "work",
            is_default: false,
            color: "#22C55E",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResponse(makeUrgentCatalogResp("loc"));
      }
      if (url.pathname === `/c/${peerId}/api/session-labels`) {
        const profile = url.searchParams.get("profile") ?? "default";
        // Only `work` defines Priority/Urgent on the peer so the local Urgent filter translates
        // unambiguously to `peer-work-lbl-urgent` on `work` (and `default` is impossible).
        if (profile === "work") {
          return jsonResponse(makeUrgentCatalogResp("peer-work"));
        }
        return jsonResponse({ revision: "c2", groups: [], labels: [] });
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResponse(makeFacetsPayload(2, { working: 1, profileId: "default" }));
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        peerFacetUrls.push(`${url.pathname}${url.search}`);
        // Returns 9 Urgent sessions (would leak from other projects if queried without workspace_ids).
        return jsonResponse(
          makeFacetsPayload(9, {
            working: 4,
            profileId: url.searchParams.get("profile") ?? "default",
          })
        );
      }
      return jsonResponse({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const urgentView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          id: "loc-lbl-urgent",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
          fallbackColor: "#EF4444",
          fallbackGroupMode: "single",
        },
      ],
    };
    const projectScope = { kind: "project", workspaceId: "ws_focus" } as const;

    const { result, unmount } = renderHook(
      () => {
        const rawSources = useComputerSessionsSources({
          scope: projectScope,
          lens: { profile: "default" },
          shelf: "active",
          showAutomation: false,
          includeProfiles: true,
        });
        const labelSources = useSessionLabelSources({
          multiSources: rawSources.sources,
          enabled: rawSources.hasRemoteComputers,
          labelView: {
            include: urgentView.include,
            exclude: urgentView.exclude,
            columnGroup: null,
          },
        });
        return useMultiComputerLabelFacets({
          computerSources: rawSources,
          scope: projectScope,
          localLens: { profile: "default" },
          shelf: "active",
          showAutomation: false,
          filterParams: {},
          labelView: urgentView,
          labelSources,
        });
      },
      { wrapper: createWrapper(qc) }
    );

    try {
      // 0. Control phase with a matching repo: proves the Urgent filter translates to peer/work
      //    and issues a scoped /sessions/facets request carrying workspace_ids=ws_peer_match.
      await waitFor(() => {
        const local = result.current.sources.find(s => s.isLocal);
        const peer = result.current.sources.find(s => s.key === peerId);
        expect(local?.count).toBe(2);
        expect(peer?.read).toBe("ok");
        expect(peer?.count).toBe(9);
        expect(peer?.workspacesError).toBe(false);
        expect(result.current.hasPartialCounts).toBe(false);
      });
      expect(
        peerFacetUrls.some(raw => {
          const parsed = new URL(raw, "http://localhost");
          return (
            parsed.searchParams.get("profile") === "work" &&
            parsed.searchParams.get("workspace_ids") === "ws_peer_match" &&
            parsed.searchParams.get("label") === "peer-work-lbl-urgent"
          );
        })
      ).toBe(true);

      // 1. Peer workspaces resolve to 200 with no matching repo: confirmed count 0, zero new facets reads.
      peerWorkspacesMode = "no-match";
      const callsBeforeNoMatch = peerFacetUrls.length;
      await act(async () => {
        await qc.refetchQueries({
          queryKey: computerWorkspacesOptions(peerId, true).queryKey,
          exact: true,
        });
      });
      await waitFor(() => {
        const peer = result.current.sources.find(s => s.key === peerId);
        expect(peer?.read).toBe("ok");
        expect(peer?.count).toBe(0);
        expect(peer?.workspacesError).toBe(false);
        expect(result.current.hasPartialCounts).toBe(false);
      });
      expect(peerFacetUrls.slice(callsBeforeNoMatch)).toEqual([]);

      // 2. Background workspaces refetch fails with 503 while cached no-match workspaces stay present:
      //    must NEVER send /sessions/facets without workspace_ids or show count 9 from other projects.
      peerWorkspacesMode = "503";
      const callsBeforeFail = peerWorkspacesCalls;
      await act(async () => {
        await qc.refetchQueries({
          queryKey: computerWorkspacesOptions(peerId, true).queryKey,
          exact: true,
        });
      });

      await waitFor(() => {
        const peer = result.current.sources.find(s => s.key === peerId);
        expect(peerWorkspacesCalls).toBeGreaterThan(callsBeforeFail);
        expect(peer?.workspacesError).toBe(true);
      });
      await act(async () => {
        await Promise.resolve();
      });
      expect(peerFacetUrls.slice(callsBeforeNoMatch)).toEqual([]);
      const peerDuring503 = result.current.sources.find(s => s.key === peerId);
      expect(peerDuring503?.count).toBeNull();
      expect(peerDuring503?.facets).toBeUndefined();
      expect(result.current.uncountedNames).toContain("Peer654");
      expect(result.current.hasPartialCounts).toBe(true);

      // 3. Workspaces refetch recovers to 200: returns cleanly to confirmed count 0, still zero new reads.
      peerWorkspacesMode = "no-match";
      await act(async () => {
        await qc.refetchQueries({
          queryKey: computerWorkspacesOptions(peerId, true).queryKey,
          exact: true,
        });
      });

      await waitFor(() => {
        const peer = result.current.sources.find(s => s.key === peerId);
        expect(peer?.workspacesError).toBe(false);
        expect(peer?.count).toBe(0);
        expect(result.current.hasPartialCounts).toBe(false);
      });
      expect(peerFacetUrls.slice(callsBeforeNoMatch)).toEqual([]);
    } finally {
      unmount();
      fetchSpy.mockRestore();
      qc.clear();
    }
  });
});
