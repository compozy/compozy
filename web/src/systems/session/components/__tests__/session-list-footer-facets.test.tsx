// Suite: SessionListFooter and listComputerCounts label-facet consumer contract
// Invariant: Under active label filters, footer totals and Later count never fall back to
//            unfiltered local counts when zero healthy facet responses exist; scoped peers show
//            exact partial attribution and deduped facet 503/403 notices (Retry only on 503);
//            API-denied profiles evict cached session rows without touching healthy siblings;
//            ordinary non-label browsing stays unchanged.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
  SessionCatalogFacetsPayload,
} from "../../hooks/use-computer-sessions-sources";
import { useMultiComputerLabelFacets } from "../../hooks/use-multi-computer-label-facets";
import type { useSessionListBulkSelection } from "../../hooks/use-session-list-bulk-selection";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionKeys } from "../../lib/query-keys";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import {
  listComputerCounts,
  selectFacetStatusNotices,
} from "../session-list/session-list-computer-counts";
import { SessionListFooter } from "../session-list/session-list-main";

const LOCAL_HOST = { ...LOCAL_COMPUTER, name: "This computer" };

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function makeFacets(
  all: number,
  opts: {
    working?: number;
    needs_you?: number;
    idle?: number;
    later?: number;
    profileId?: string;
  } = {}
): SessionCatalogFacetsPayload {
  const working = opts.working ?? 0;
  const needsYou = opts.needs_you ?? 0;
  const idle = opts.idle ?? Math.max(0, all - working - needsYou);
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
    by_workspace: [],
    by_profile: opts.profileId ? [{ profile_id: opts.profileId, facets: counts }] : [],
    later: opts.later ?? 0,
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
  const raw = makeFacets(unfilteredAll, { working: Math.min(1, unfilteredAll), later: 3 });
  return {
    key,
    isLocal,
    name,
    computer: isLocal ? LOCAL_HOST : makeComputerFixture({ id: key, name, status: "connected" }),
    read: "ok",
    detail: "",
    canOperate: true,
    canCreate: true,
    facets: raw,
    count: unfilteredAll,
    needsYou: raw.facets.needs_you,
    working: raw.facets.working,
    laterCount: 3,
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
  status: SessionLabelSourceCatalog["status"] = "ok"
): SessionLabelSourceCatalog {
  return {
    computerId,
    computerName,
    profileId,
    profileName: profileId,
    revision: status === "ok" ? "c2" : "",
    groups: [],
    labels: [],
    status,
    canManage: status === "ok",
  };
}

function makeLabelLookup(sources: readonly SessionLabelSourceCatalog[]) {
  return {
    sources,
    bySourceKey: new Map(
      sources.map(item => [sourceCatalogKey(item.computerId, item.profileId), item])
    ),
    facets: buildSharedLabelFacets(sources),
    hasAnySupportedSource: sources.some(item => item.status === "ok"),
    isLoading: false,
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

function makeBaseResult(sources: readonly ComputerSessionsSource[]): ComputerSessionsSourcesResult {
  return {
    hasRemoteComputers: true,
    local: LOCAL_HOST,
    sources,
    remoteComputers: sources
      .filter(s => !s.isLocal)
      .map(s => s.computer as ReturnType<typeof makeComputerFixture>),
    uncountedNames: [],
  };
}

function makeView(
  labelView: SessionLabelViewState,
  overrides: Partial<SessionListViewModel> = {}
): SessionListViewModel {
  return {
    shelf: "active",
    filtering: true,
    totals: { needsYou: 2, working: 5, idle: 3 },
    laterCount: 4,
    groupBy: "none",
    groups: [],
    groupsLoading: false,
    groupsError: false,
    labelView,
    ...overrides,
  } as unknown as SessionListViewModel;
}

const EMPTY_BULK = { folderMove: null, active: false } as unknown as ReturnType<
  typeof useSessionListBulkSelection
>;

function FooterHarness({
  baseResult,
  catalogs,
  labelView,
  multiVisible,
  scopedComputerId,
  onCounts,
}: {
  baseResult: ComputerSessionsSourcesResult;
  catalogs: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  multiVisible: boolean;
  scopedComputerId: ComputerId | null;
  onCounts?: (counts: ReturnType<typeof listComputerCounts>) => void;
}) {
  const labelSources = makeLabelLookup(catalogs);
  const computerSources = useMultiComputerLabelFacets({
    computerSources: baseResult,
    scope: { kind: "all" },
    localLens: { all_profiles: true },
    shelf: "active",
    showAutomation: false,
    filterParams: {},
    labelView,
    labelSources,
  });
  const view = makeView(labelView);
  const scopedRemoteSource = scopedComputerId
    ? (computerSources.sources.find(s => s.key === scopedComputerId) ?? null)
    : null;
  const multi = {
    multiComputerVisible: multiVisible,
    computerSources,
    multiLabelSources: labelSources,
  } as unknown as ReturnType<typeof useSessionListComputers>;

  onCounts?.(listComputerCounts(view, multi, scopedRemoteSource));

  return (
    <SessionListFooter
      bulk={EMPTY_BULK}
      multi={multi}
      scopedRemoteSource={scopedRemoteSource}
      testIdPrefix="list"
      view={view}
    />
  );
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("SessionListFooter and listComputerCounts label-facet consumer", () => {
  it("Should suppress unfiltered local totals and Later fallback when all filtered sources fail, while preserving ordinary browsing", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.spyOn(globalThis, "fetch").mockImplementation(async () =>
      jsonResp({ error: "outage" }, 503)
    );

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 10);
    const studio = makeSource("cmp_studio", "Studio", 8);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
    ];
    const countsBox: { current: ReturnType<typeof listComputerCounts> | null } = { current: null };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <FooterHarness
            baseResult={makeBaseResult([local, studio])}
            catalogs={catalogs}
            labelView={unlabeledView}
            multiVisible
            scopedComputerId={null}
            onCounts={c => {
              countsBox.current = c;
            }}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // Wait for both 503 facet failures to settle.
    await waitFor(() => {
      expect(screen.getByTestId("list-label-facet-failed-local-default")).toBeVisible();
      expect(screen.getByTestId("list-label-facet-failed-cmp_studio-default")).toBeVisible();
    });

    // Must NOT fall back to local view.totals ({ needsYou: 2, working: 5, idle: 3 }) or view.laterCount (4).
    expect(screen.queryByTestId("list-totals")).toBeNull();
    expect(screen.getByTestId("list-not-counted")).toHaveTextContent(
      "Not counted: This computer, Studio"
    );
    expect(countsBox.current?.effectiveTotals).toBeUndefined();
    expect(countsBox.current?.effectiveLaterCount).toBe(0);

    // Clearing the label filter restores ordinary browsing totals and Later count.
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <FooterHarness
            baseResult={makeBaseResult([local, studio])}
            catalogs={catalogs}
            labelView={DEFAULT_SESSION_LABEL_VIEW_STATE}
            multiVisible
            scopedComputerId={null}
            onCounts={c => {
              countsBox.current = c;
            }}
          />
        </UIProvider>
      </QueryClientProvider>
    );
    expect(screen.getByTestId("list-totals")).toBeVisible();
    expect(countsBox.current?.effectiveLaterCount).toBe(6);

    qc.clear();
  });

  it("Should show scoped peer partial totals, Not counted attribution, and exact facet Retry on 503 while catalogs succeed, plus clean healthy zero", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let workMode: "503" | "ok-4" | "zero" = "503";
    let defaultMode: "ok-3" | "zero" = "ok-3";
    const hits = { default: 0, work: 0 };

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
        "http://localhost"
      );
      const profile = url.searchParams.get("profile");
      if (url.pathname.startsWith("/c/cmp_studio/")) {
        if (profile === "default") {
          hits.default += 1;
          return jsonResp(
            defaultMode === "zero"
              ? makeFacets(0, { profileId: "default" })
              : makeFacets(3, { working: 1, needs_you: 1, idle: 1, later: 2, profileId: "default" })
          );
        }
        if (profile === "work") {
          hits.work += 1;
          if (workMode === "503") return jsonResp({ error: "outage" }, 503);
          return jsonResp(
            workMode === "zero"
              ? makeFacets(0, { profileId: "work" })
              : makeFacets(4, { working: 2, needs_you: 0, idle: 2, later: 1, profileId: "work" })
          );
        }
      }
      return jsonResp(makeFacets(0));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 12);
    const studio = makeSource("cmp_studio", "Studio", 15);
    const catalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const countsBox: { current: ReturnType<typeof listComputerCounts> | null } = { current: null };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <FooterHarness
            baseResult={makeBaseResult([local, studio])}
            catalogs={catalogs}
            labelView={unlabeledView}
            multiVisible={false}
            scopedComputerId="cmp_studio"
            onCounts={c => {
              countsBox.current = c;
            }}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // 1. Scoped peer with 2 profiles (default=3, work=503): shows healthy default totals, Not counted: Studio (work), and Retry for work.
    await waitFor(() => {
      expect(screen.getByTestId("list-label-facet-failed-cmp_studio-work")).toBeVisible();
    });
    expect(screen.getByTestId("list-totals-needsYou")).toHaveTextContent("1 needs you");
    expect(screen.getByTestId("list-totals-working")).toHaveTextContent("1 working");
    expect(screen.getByTestId("list-totals-idle")).toHaveTextContent("1 idle");
    expect(screen.getByTestId("list-not-counted")).toHaveTextContent("Not counted: Studio (work)");
    expect(countsBox.current?.effectiveLaterCount).toBe(2);

    // 2. Retry retries ONLY Studio (work) and recovers exact 3 + 4 = 7 with zero notices/uncounted.
    const defaultHitsBefore = hits.default;
    workMode = "ok-4";
    await user.click(screen.getByRole("button", { name: /Retry/i }));
    await waitFor(() => {
      expect(screen.queryByTestId("list-label-facet-notices")).toBeNull();
      expect(screen.getByTestId("list-totals-working")).toHaveTextContent("3 working");
    });
    expect(hits.default).toBe(defaultHitsBefore);
    expect(screen.queryByTestId("list-not-counted")).toBeNull();
    expect(countsBox.current?.effectiveLaterCount).toBe(3);

    // 3. Healthy zero: both profiles return 0 -> zero notices, zero Not counted, effectiveTotals all 0.
    defaultMode = "zero";
    workMode = "zero";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(countsBox.current?.effectiveTotals).toEqual({ needsYou: 0, working: 0, idle: 0 });
    });
    expect(countsBox.current?.effectiveLaterCount).toBe(0);
    expect(screen.queryByTestId("list-not-counted")).toBeNull();
    expect(screen.queryByTestId("list-label-facet-notices")).toBeNull();

    qc.clear();
  });

  it("Should render 403 facet denial without Retry while catalogs succeed, evict denied profile cached rows, and suppress duplicate notices when catalog already failed", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    // Seed cached session rows for healthy default, denied work, and all_profiles on cmp_studio.
    const defaultRowsKey = [
      ...sessionKeys.forComputer("cmp_studio").catalogPage({ profile: "default" }),
      "first-page",
    ];
    const workRowsKey = [
      ...sessionKeys.forComputer("cmp_studio").catalogPage({ profile: "work" }),
      "first-page",
    ];
    const allProfilesRowsKey = [
      ...sessionKeys.forComputer("cmp_studio").catalogPage({ all_profiles: true }),
      "first-page",
    ];
    qc.setQueryData(defaultRowsKey, { sessions: [{ id: "sess-default-1" }] });
    qc.setQueryData(workRowsKey, { sessions: [{ id: "sess-work-secret" }] });
    qc.setQueryData(allProfilesRowsKey, { sessions: [{ id: "sess-mixed" }] });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
        "http://localhost"
      );
      if (url.pathname.startsWith("/c/cmp_studio/") && url.searchParams.get("profile") === "work") {
        return jsonResp({ code: "remote_scope_denied", error: "forbidden" }, 403);
      }
      return jsonResp(makeFacets(2, { working: 1, idle: 1, later: 1, profileId: "default" }));
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 10);
    const studio = makeSource("cmp_studio", "Studio", 15);
    const okCatalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <FooterHarness
            baseResult={makeBaseResult([local, studio])}
            catalogs={okCatalogs}
            labelView={unlabeledView}
            multiVisible={false}
            scopedComputerId="cmp_studio"
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // 1. 403-only on facets while catalogs succeed: shows denial notice with NO Retry button + Not counted.
    await waitFor(() => {
      expect(screen.getByTestId("list-label-facet-denied-cmp_studio-work")).toBeVisible();
    });
    expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
    expect(screen.getByTestId("list-not-counted")).toHaveTextContent("Not counted: Studio (work)");
    expect(screen.getByTestId("list-totals-working")).toHaveTextContent("1 working");

    // 2. Denied work & all_profiles cached rows are evicted; healthy default cached rows remain intact.
    expect(qc.getQueryData(workRowsKey)).toBeUndefined();
    expect(qc.getQueryData(allProfilesRowsKey)).toBeUndefined();
    expect(qc.getQueryData(defaultRowsKey)).toEqual({ sessions: [{ id: "sess-default-1" }] });

    // 3. Deduplication: when the catalog itself is already non-ok ("forbidden" / "error"),
    //    selectFacetStatusNotices returns empty so SessionListFooter does not duplicate SessionLabelSourceNotices.
    const deduped = selectFacetStatusNotices(
      {
        multiComputerVisible: true,
        computerSources: {
          ...makeBaseResult([local, studio]),
          hasPartialCounts: true,
          failedLabelFacets: [
            {
              id: sourceCatalogKey("cmp_studio", "work"),
              sourceKey: sourceCatalogKey("cmp_studio", "work"),
              computerId: "cmp_studio",
              computerName: "Studio",
              profileId: "work",
              profileName: "work",
              name: "Studio (work)",
              retry: vi.fn(),
            },
          ],
          deniedLabelFacets: [],
          unavailableLabelFacetKeys: new Set([sourceCatalogKey("cmp_studio", "work")]),
        },
        multiLabelSources: makeLabelLookup([
          makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default", "ok"),
          makeCatalog("cmp_studio", "Studio", "work", "error"),
        ]),
      } as unknown as ReturnType<typeof useSessionListComputers>,
      null
    );
    expect(deduped.failed).toEqual([]);
    expect(deduped.denied).toEqual([]);

    qc.clear();
  });
});
