// Suite: SessionListFooter and listComputerCounts label-facet consumer contract
// Invariant: Under active label filters, footer totals and Later count never fall back to
//            unfiltered local counts when zero healthy facet responses exist; scoped peers show
//            exact partial attribution and deduped facet 503/403 notices (Retry only on 503);
//            API-denied profiles evict cached session rows without touching healthy siblings;
//            ordinary non-label browsing stays unchanged.
// Owning layer: component (systems/session/components/session-list)
import {
  QueryClient,
  QueryClientProvider,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLayoutEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { computerRegistryKeys } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { clearActiveWorkspaceSelection } from "@/systems/workspace";

import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
  SessionCatalogFacetsPayload,
} from "../../hooks/use-computer-sessions-sources";
import { useMultiComputerLabelFacets } from "../../hooks/use-multi-computer-label-facets";
import { useMultiComputerPinned } from "../../hooks/use-multi-computer-pinned";
import type { useSessionListBulkSelection } from "../../hooks/use-session-list-bulk-selection";
import {
  applyDeniedLabelFacets,
  type useSessionListComputers,
} from "../../hooks/use-session-list-computers";
import { sessionSidebarStore } from "../../hooks/use-session-sidebar-state";
import { useSessionListTogetherFlatPages } from "../../hooks/use-session-list-together-flat-pages";
import { useSessionListView, type SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionKeys } from "../../lib/query-keys";
import {
  sessionBoardPageOptions,
  sessionCatalogPageQueryOptions,
} from "../../lib/session-catalog-options";
import { getLabelFacetDenialStore } from "../../lib/session-label-facet-denial";
import { summarizeLabelSourceHealth } from "../../lib/session-label-source-health";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import { SessionLabelSourceNotices } from "../session-labels/session-label-source-notices";
import { SessionList } from "../session-list/session-list";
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
  countsRef,
}: {
  baseResult: ComputerSessionsSourcesResult;
  catalogs: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  multiVisible: boolean;
  scopedComputerId: ComputerId | null;
  countsRef?: { current: ReturnType<typeof listComputerCounts> | null };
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

  const counts = listComputerCounts(view, multi, scopedRemoteSource);
  useLayoutEffect(() => {
    if (countsRef) countsRef.current = counts;
  }, [counts, countsRef]);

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
            countsRef={countsBox}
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
            countsRef={countsBox}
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
            countsRef={countsBox}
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
        return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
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

  it("Should gate mounted Together rows and Pinned observers on 403-only facets while row endpoints still serve 200, survive invalidate/refetch without resurrection, preserve healthy sibling and unrelated caches, distinguish 503, and recover on reauthorization", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const studioKeys = sessionKeys.forComputer("cmp_studio");

    // Seed unrelated non-List-row queries for the denied profile: they must survive 403 facets!
    const launchPreviewKey = studioKeys.launchPreview({ profile: "work" });
    const detailKey = studioKeys.detail("ws-1", "sess-work-row");
    qc.setQueryData(launchPreviewKey, { sessions: [{ id: "launch-work" }] });
    qc.setQueryData(detailKey, { id: "sess-work-row", name: "Work Detail" });

    let workFacetsMode: "ok" | "403" | "503" = "ok";
    let workRowFetches = 0;
    let workPinFetches = 0;
    let kanbanStatusVersion = 1;
    let kanbanLabelVersion = 1;

    const makeRow = (id: string, profile: string, pinned = false) => ({
      ...primarySessionFixture,
      id,
      name: id,
      profile_name: profile,
      label_root_id: id,
      ...(pinned ? { pinned_at: "2026-12-15T10:00:00Z" } : {}),
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
        "http://localhost"
      );
      const profile = url.searchParams.get("profile") ?? "default";
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const isFacets = url.pathname.endsWith("/api/sessions/facets");
      const isPinned = url.searchParams.get("pinned") === "only";
      const isBoardColumn = url.searchParams.has("board_column");
      const isSecondWindowLabelCol =
        url.searchParams.get("label_bucket") === "wl-urgent" ||
        url.searchParams.get("label_bucket") === "wl-later";

      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp([]);
      }
      if (isFacets) {
        if (isStudio && profile === "work") {
          if (workFacetsMode === "403") {
            return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
          }
          if (workFacetsMode === "503") {
            return jsonResp({ error: "temporary outage" }, 503);
          }
          return jsonResp(makeFacets(2, { working: 1, idle: 1, later: 1, profileId: "work" }));
        }
        return jsonResp(makeFacets(2, { working: 1, idle: 1, later: 1, profileId: profile }));
      }

      // Independent Kanban Status column & second-window Kanban Label column remain permitted!
      if (isStudio && profile === "work" && isBoardColumn) {
        const id = `kb-status-v${kanbanStatusVersion}`;
        return jsonResp({
          sessions: [makeRow(id, "work")],
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: 1 },
        });
      }
      if (isStudio && profile === "work" && isSecondWindowLabelCol) {
        const bucket = url.searchParams.get("label_bucket") ?? "wl-urgent";
        const id = bucket === "wl-later" ? "kb-late-label-v1" : `kb-label-v${kanbanLabelVersion}`;
        return jsonResp({
          sessions: [makeRow(id, "work")],
          label_catalog_revision: "c2",
          label_buckets: [
            { label_id: bucket, total: 1 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 50, total: 1, unit: "thread" },
        });
      }

      // Row & pinned endpoints ALWAYS continue serving 200 data even while work's /facets is 403!
      if (isStudio && profile === "work") {
        if (isPinned) workPinFetches += 1;
        else workRowFetches += 1;
        const rows = isPinned
          ? [makeRow("pin-work", "work", true)]
          : [makeRow("sess-work-row", "work")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (isStudio && profile === "default") {
        const rows = isPinned
          ? [makeRow("pin-default", "default", true)]
          : [makeRow("sess-default-row", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      const localRows = isPinned
        ? [makeRow("pin-local", "default", true)]
        : [makeRow("sess-local-row", "default")];
      return jsonResp({
        sessions: localRows,
        label_catalog_revision: "c2",
        page: { has_more: false, limit: 50, total: localRows.length, unit: "thread" },
      });
    });

    const local = makeSource(LOCAL_COMPUTER_ID, "This computer", 10);
    const studio = makeSource("cmp_studio", "Studio", 15);
    const baseResult = makeBaseResult([local, studio]);
    const rawCatalogs = [
      makeCatalog(LOCAL_COMPUTER_ID, "This computer", "default"),
      makeCatalog("cmp_studio", "Studio", "default"),
      makeCatalog("cmp_studio", "Studio", "work"),
    ];
    const rawLabelSources = makeLabelLookup(rawCatalogs);

    function LateKanbanLabelColumn() {
      const lateColumn = useQuery(
        sessionCatalogPageQueryOptions(
          {
            workspace_id: "ws-1",
            profile: "work",
            label_group_by: "wg-prio",
            label_bucket: "wl-later",
            label_catalog_revision: "c2",
            label_view: "threads",
            limit: 50,
          },
          undefined,
          "cmp_studio"
        )
      );
      return (
        <div data-testid="mounted-late-kanban-label">
          {(lateColumn.data?.sessions ?? []).map(s => s.id).join(",")}
        </div>
      );
    }

    function MountedListBoundaryHarness({
      labelView,
      mountLateKanbanLabel = false,
    }: {
      labelView: SessionLabelViewState;
      mountLateKanbanLabel?: boolean;
    }) {
      const computerSources = useMultiComputerLabelFacets({
        computerSources: baseResult,
        scope: { kind: "all" },
        localLens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        filterParams: {},
        labelView,
        labelSources: rawLabelSources,
      });
      const multiLabelSources = applyDeniedLabelFacets(
        rawLabelSources,
        computerSources.deniedLabelFacets
      );
      const pinned = useMultiComputerPinned({
        enabled: true,
        sources: computerSources.sources,
        scope: { kind: "all" },
        localLens: { profile: "default" },
        groupFilters: { pinned: "exclude" },
        allProjects: true,
        sort: "last_activity",
        labelView,
        labelSources: multiLabelSources,
      });
      const flat = useSessionListTogetherFlatPages({
        sources: computerSources.sources,
        scope: { kind: "all" },
        view: {
          sort: "last_activity",
          shelf: "active",
          groupFilters: { pinned: "exclude" },
          labelView,
          labelSources: multiLabelSources,
        },
      });
      const labelHealth = summarizeLabelSourceHealth({
        labelSources: multiLabelSources,
        labelView,
        mode: "list",
      });
      const multi = {
        multiComputerVisible: true,
        computerSources,
        multiLabelSources,
      } as unknown as ReturnType<typeof useSessionListComputers>;
      const view = {
        shelf: "active",
        totals: { needsYou: 0, working: 99, idle: 99 },
        laterCount: 99,
        labelView,
        labelSources: multiLabelSources,
      } as unknown as SessionListViewModel;
      const bulk = { active: false } as unknown as ReturnType<typeof useSessionListBulkSelection>;

      // Independent second-window Kanban observers sharing the same QueryClient & profile:
      // 1. Kanban Status column (`sessionCatalogPageQueryOptions` with `board_column` under `"page"`).
      const kanbanStatusColumn = useQuery(
        sessionCatalogPageQueryOptions(
          {
            workspace_id: "ws-1",
            profile: "work",
            board_column: ["needs_you"],
            label_view: "rows",
            limit: 50,
          },
          undefined,
          "cmp_studio"
        )
      );
      // 2. Second-window Kanban Label column (`sessionCatalogPageQueryOptions` with `label_view: "threads"` under `"page"`).
      const kanbanLabelColumn = useQuery(
        sessionCatalogPageQueryOptions(
          {
            workspace_id: "ws-1",
            profile: "work",
            label_group_by: "wg-prio",
            label_bucket: "wl-urgent",
            label_catalog_revision: "c2",
            label_view: "threads",
            limit: 50,
          },
          undefined,
          "cmp_studio"
        )
      );
      // 3. Single-computer Kanban Status board infinite query (`sessionBoardPageOptions` under `"board"`).
      const kanbanBoardInfinite = useInfiniteQuery(
        sessionBoardPageOptions(
          { workspace_id: "ws-1", profile: "work", board_column: ["needs_you"] },
          "cmp_studio"
        )
      );

      return (
        <div>
          <div data-testid="mounted-rows">{flat.rows.map(row => row.session.id).join(",")}</div>
          <div data-testid="mounted-pins">
            {(pinned?.sessions ?? []).map(session => session.id).join(",")}
          </div>
          <div data-testid="mounted-kanban-status">
            {(kanbanStatusColumn.data?.sessions ?? []).map(s => s.id).join(",")}
          </div>
          <div data-testid="mounted-kanban-label">
            {(kanbanLabelColumn.data?.sessions ?? []).map(s => s.id).join(",")}
          </div>
          <div data-testid="mounted-kanban-board">
            {(kanbanBoardInfinite.data?.pages ?? [])
              .flatMap(page => page.sessions)
              .map(s => s.id)
              .join(",")}
          </div>
          {mountLateKanbanLabel ? <LateKanbanLabelColumn /> : null}
          <SessionLabelSourceNotices health={labelHealth} testIdPrefix="list" />
          <SessionListFooter
            bulk={bulk}
            multi={multi}
            scopedRemoteSource={null}
            testIdPrefix="list"
            view={view}
          />
        </div>
      );
    }

    const filteredView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <MountedListBoundaryHarness labelView={filteredView} />
        </UIProvider>
      </QueryClientProvider>
    );

    // 1. Initial healthy state: both Studio default & work List rows/pins AND Kanban observers render.
    await waitFor(() => {
      expect(screen.getByTestId("mounted-rows")).toHaveTextContent("sess-default-row");
      expect(screen.getByTestId("mounted-rows")).toHaveTextContent("sess-work-row");
      expect(screen.getByTestId("mounted-pins")).toHaveTextContent("pin-default");
      expect(screen.getByTestId("mounted-pins")).toHaveTextContent("pin-work");
      expect(screen.getByTestId("mounted-kanban-status")).toHaveTextContent("kb-status-v1");
      expect(screen.getByTestId("mounted-kanban-label")).toHaveTextContent("kb-label-v1");
      expect(screen.getByTestId("mounted-kanban-board")).toHaveTextContent("kb-status-v1");
    });
    expect(screen.queryByTestId("list-label-source-notices")).toBeNull();
    expect(screen.queryByTestId("list-label-facet-notices")).toBeNull();

    // 2. 403 on work /facets ALONE while /api/sessions (rows & pins) still returns 200:
    //    work List rows & pins vanish immediately, healthy default stays, ONE attributable notice w/o Retry,
    //    while ALL independently mounted Kanban observers stay intact!
    workFacetsMode = "403";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(screen.getByTestId("mounted-rows")).not.toHaveTextContent("sess-work-row");
      expect(screen.getByTestId("mounted-pins")).not.toHaveTextContent("pin-work");
      expect(screen.getByTestId("list-label-source-forbidden-cmp_studio-work")).toBeVisible();
    });
    expect(screen.getByTestId("mounted-rows")).toHaveTextContent("sess-default-row");
    expect(screen.getByTestId("mounted-pins")).toHaveTextContent("pin-default");
    // Unobserved List row caches for work were evicted once List observers detached.
    const remainingWorkListRowCaches = qc
      .getQueryCache()
      .getAll()
      .filter(q => {
        const key = q.queryKey;
        const filters = key[key.length - 2] as Record<string, unknown> | undefined;
        return (
          key[1] === "cmp_studio" &&
          key[3] === "list" &&
          key[5] === "page" &&
          filters?.profile === "work" &&
          !filters.board_column &&
          filters.label_bucket !== "wl-urgent"
        );
      });
    expect(remainingWorkListRowCaches).toEqual([]);
    // Exactly ONE attributable denial notice (SessionLabelSourceNotices) and NO duplicate in footer, NO Retry.
    expect(screen.queryByTestId("list-label-facet-notices")).toBeNull();
    expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
    // Independently mounted Kanban observers & unrelated caches survive untouched!
    expect(screen.getByTestId("mounted-kanban-status")).toHaveTextContent("kb-status-v1");
    expect(screen.getByTestId("mounted-kanban-label")).toHaveTextContent("kb-label-v1");
    expect(screen.getByTestId("mounted-kanban-board")).toHaveTextContent("kb-status-v1");
    expect(qc.getQueryData(launchPreviewKey)).toEqual({ sessions: [{ id: "launch-work" }] });
    expect(qc.getQueryData(detailKey)).toEqual({ id: "sess-work-row", name: "Work Detail" });

    // 3. Invalidate/refetch while STILL denied, AND mount a brand-new permitted Kanban Label column
    //    AFTER 403 is already active: ZERO fetches to work's List row or pin endpoints, ZERO
    //    resurrection, existing Kanban observers refresh cleanly, and the newly mounted Kanban
    //    Label column loads without being dropped during QueryCache `"added"`!
    const rowFetchesWhileDenied = workRowFetches;
    const pinFetchesWhileDenied = workPinFetches;
    kanbanStatusVersion = 2;
    kanbanLabelVersion = 2;
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <MountedListBoundaryHarness labelView={filteredView} mountLateKanbanLabel />
        </UIProvider>
      </QueryClientProvider>
    );
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(screen.getByTestId("mounted-kanban-status")).toHaveTextContent("kb-status-v2");
      expect(screen.getByTestId("mounted-kanban-label")).toHaveTextContent("kb-label-v2");
      expect(screen.getByTestId("mounted-kanban-board")).toHaveTextContent("kb-status-v2");
      expect(screen.getByTestId("mounted-late-kanban-label")).toHaveTextContent("kb-late-label-v1");
    });
    expect(workRowFetches).toBe(rowFetchesWhileDenied);
    expect(workPinFetches).toBe(pinFetchesWhileDenied);
    expect(screen.getByTestId("mounted-rows")).not.toHaveTextContent("sess-work-row");
    expect(screen.getByTestId("mounted-pins")).not.toHaveTextContent("pin-work");

    // 4. Reauthorize work on /facets -> cleanly restores work rows, pins, counts, and clears denial notice!
    workFacetsMode = "ok";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(screen.getByTestId("mounted-rows")).toHaveTextContent("sess-work-row");
      expect(screen.getByTestId("mounted-pins")).toHaveTextContent("pin-work");
      expect(screen.queryByTestId("list-label-source-forbidden-cmp_studio-work")).toBeNull();
    });

    // 5. Distinguish 503: 503 on work /facets exposes Retry and does NOT mark work forbidden.
    workFacetsMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(screen.getByTestId("list-label-facet-failed-cmp_studio-work")).toBeVisible();
    });
    expect(screen.getByRole("button", { name: /Retry/i })).toBeVisible();
    expect(screen.queryByTestId("list-label-source-forbidden-cmp_studio-work")).toBeNull();
    expect(screen.getByTestId("mounted-rows")).toHaveTextContent("sess-work-row");

    // 6. Ordinary browsing (no label filters): zero denial/failure facet notices and normal rows render.
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <MountedListBoundaryHarness labelView={DEFAULT_SESSION_LABEL_VIEW_STATE} />
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.queryByTestId("list-label-facet-notices")).toBeNull();
      expect(screen.queryByTestId("list-label-source-notices")).toBeNull();
    });

    qc.clear();
  });

  it("Should attribute whole peer as Not counted and evict default rows when one profile facet returns link-wide remote_scope_denied (#594)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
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

    await waitFor(() => {
      expect(screen.getByTestId("list-not-counted")).toHaveTextContent(/^Not counted: Studio$/);
    });
    expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
    expect(screen.queryByTestId("list-totals")).toBeNull();
    expect(qc.getQueryData(defaultRowsKey)).toBeUndefined();
    expect(qc.getQueryData(workRowsKey)).toBeUndefined();
    expect(qc.getQueryData(allProfilesRowsKey)).toBeUndefined();

    qc.clear();
  });

  it.each(["separate", "scoped"] as const)(
    "Should hide work rows immediately in real SessionList (%s, no grouping, Unlabeled) when only work /facets returns 403 session_label_forbidden, keep default and independent observers intact, and restore work only after 200 (#602)",
    async mode => {
      clearActiveWorkspaceSelection();
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const studioComputerPayload = {
        ...DEFAULT_COMPUTERS_LIST.computers[0]!,
        id: "cmp_studio",
        name: "Studio",
        status: "connected" as const,
        enabled: true,
      };
      const computersListResponse = {
        local: DEFAULT_COMPUTERS_LIST.local,
        computers: [studioComputerPayload],
      };
      qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
      const scopeId = `real-list-602-${mode}`;
      const computerScope = mode === "scoped" ? "cmp_studio" : "all";
      const unlabeledView: SessionLabelViewState = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      };
      sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: sessionLabelViewKey(computerScope, "default"),
        view: unlabeledView,
      });

      let workFacetsMode: "ok" | "403" = "ok";
      let kanbanVersion = 1;
      const makeRow = (id: string, name: string, profile: string) => ({
        ...primarySessionFixture,
        id,
        name,
        profile_name: profile,
        label_root_id: id,
      });

      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        const isStudio = url.pathname.startsWith("/c/cmp_studio/");
        const profile = url.searchParams.get("profile") ?? "default";

        if (url.pathname.endsWith("/api/computers")) {
          return jsonResp(computersListResponse);
        }
        if (url.pathname.endsWith("/api/profiles/selection")) {
          return jsonResp({ active: "default", view: "default" });
        }
        if (url.pathname.endsWith("/api/profiles")) {
          return jsonResp(
            isStudio
              ? [
                  { id: "default", name: "default", default: true },
                  { id: "work", name: "work" },
                ]
              : [{ id: "default", name: "default", default: true }]
          );
        }
        if (url.pathname.endsWith("/api/workspaces")) {
          return jsonResp({ workspaces: [] });
        }
        if (url.pathname.endsWith("/api/session-labels")) {
          return jsonResp({
            revision: "c2",
            groups: [],
            labels: [],
            page: { has_more: false, limit: 100 },
          });
        }
        if (url.pathname.endsWith("/api/sessions/facets")) {
          if (isStudio && profile === "work" && workFacetsMode === "403") {
            return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
          }
          return jsonResp(makeFacets(1, { working: 1, idle: 0, later: 0, profileId: profile }));
        }
        if (url.pathname.endsWith("/api/sessions")) {
          if (url.searchParams.get("pinned") === "only") {
            return jsonResp({
              sessions: [],
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 50, total: 0, unit: "thread" },
            });
          }
          if (
            isStudio &&
            profile === "work" &&
            url.searchParams.get("label_bucket") === "wl-urgent"
          ) {
            return jsonResp({
              sessions: [
                makeRow(`kb-work-v${kanbanVersion}`, `Kanban Work v${kanbanVersion}`, "work"),
              ],
              label_catalog_revision: "c2",
              label_buckets: [
                { label_id: "wl-urgent", total: 1 },
                { label_id: null, total: 0 },
              ],
              page: { has_more: false, limit: 50, total: 1, unit: "thread" },
            });
          }
          // Page endpoints ALWAYS serve 200 even while work /facets returns 403!
          const rows = isStudio
            ? profile === "work"
              ? [makeRow("sess-studio-work", "Studio Work Secret", "work")]
              : [makeRow("sess-studio-default", "Studio Default Visible", "default")]
            : [makeRow("sess-local-1", "Local Visible", "default")];
          return jsonResp({
            sessions: rows,
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
          });
        }
        if (url.pathname.endsWith("/api/settings/shell")) {
          return jsonResp({ config: { sessions: {} } });
        }
        if (url.pathname.endsWith("/api/sessions/folders")) {
          return jsonResp({ folders: [] });
        }
        return jsonResp({});
      });

      const emptyIds: readonly string[] = [];

      function RealSessionListHarness() {
        const view = useSessionListView({ scope: { kind: "all" } });
        // Independent authorized Kanban label observer on cmp_studio/work must stay untouched.
        const kanbanWork = useQuery(
          sessionCatalogPageQueryOptions(
            {
              all_workspaces: true,
              profile: "work",
              label_bucket: "wl-urgent",
              label_catalog_revision: "c2",
              label_view: "rows",
            },
            undefined,
            "cmp_studio"
          )
        );
        return (
          <div>
            <div data-testid="independent-kanban-work">
              {(kanbanWork.data?.sessions ?? []).map(s => s.id).join(",")}
            </div>
            <SessionList
              collapsedThreadIds={emptyIds}
              disconnected={false}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              sessions={view.catalog?.sessions ?? []}
              subagentThreadIds={emptyIds}
              testIdPrefix="real-list"
              view={view}
            />
          </div>
        );
      }

      try {
        render(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <RealSessionListHarness />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );

        // 1. Both default and work rows are mounted and visible in the real SessionList body.
        await waitFor(() => {
          expect(screen.getByText("Studio Default Visible")).toBeVisible();
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v1");
        });

        // 2. Flip ONLY /sessions/facets?profile=work to 403 session_label_forbidden while pages
        //    and label catalogs stay 200: work vanishes at once, default and independent observer stay.
        workFacetsMode = "403";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.queryByText("Studio Work Secret")).toBeNull();
          expect(screen.getByTestId("real-list-not-counted")).toHaveTextContent(
            "Not counted: Studio (work)"
          );
        });
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v1");
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

        // 3. Re-invalidating while still 403 does not resurrect work; independent observer refreshes.
        kanbanVersion = 2;
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v2");
        });
        expect(screen.queryByText("Studio Work Secret")).toBeNull();
        expect(screen.getByText("Studio Default Visible")).toBeVisible();

        // 4. Work returns ONLY after an authorized 200 on /sessions/facets?profile=work.
        workFacetsMode = "ok";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.queryByTestId("real-list-not-counted")).toBeNull();
        });
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
      } finally {
        qc.clear();
      }
    }
  );

  it.each(["separate", "scoped"] as const)(
    "Should keep work hidden in real SessionList (%s, no grouping, Unlabeled) across 200 -> 403 -> 503 -> 200 on work /facets without affecting independent observers or post-recovery 503 Retry (#634)",
    async mode => {
      clearActiveWorkspaceSelection();
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const studioComputerPayload = {
        ...DEFAULT_COMPUTERS_LIST.computers[0]!,
        id: "cmp_studio",
        name: "Studio",
        status: "connected" as const,
        enabled: true,
      };
      const computersListResponse = {
        local: DEFAULT_COMPUTERS_LIST.local,
        computers: [studioComputerPayload],
      };
      qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
      const scopeId = `real-list-634-${mode}`;
      const computerScope = mode === "scoped" ? "cmp_studio" : "all";
      const unlabeledView: SessionLabelViewState = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      };
      sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: sessionLabelViewKey(computerScope, "default"),
        view: unlabeledView,
      });

      let workFacetsMode: "ok" | "403" | "503" = "ok";
      let workFacet503Hits = 0;
      let kanbanVersion = 1;
      const makeRow = (id: string, name: string, profile: string) => ({
        ...primarySessionFixture,
        id,
        name,
        profile_name: profile,
        label_root_id: id,
      });

      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        const isStudio = url.pathname.startsWith("/c/cmp_studio/");
        const profile = url.searchParams.get("profile") ?? "default";

        if (url.pathname.endsWith("/api/computers")) {
          return jsonResp(computersListResponse);
        }
        if (url.pathname.endsWith("/api/profiles/selection")) {
          return jsonResp({ active: "default", view: "default" });
        }
        if (url.pathname.endsWith("/api/profiles")) {
          return jsonResp(
            isStudio
              ? [
                  { id: "default", name: "default", default: true },
                  { id: "work", name: "work" },
                ]
              : [{ id: "default", name: "default", default: true }]
          );
        }
        if (url.pathname.endsWith("/api/workspaces")) {
          return jsonResp({ workspaces: [] });
        }
        if (url.pathname.endsWith("/api/session-labels")) {
          return jsonResp({
            revision: "c2",
            groups: [],
            labels: [],
            page: { has_more: false, limit: 100 },
          });
        }
        if (url.pathname.endsWith("/api/sessions/facets")) {
          if (isStudio && profile === "work") {
            if (workFacetsMode === "403") {
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (workFacetsMode === "503") {
              workFacet503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
          }
          return jsonResp(makeFacets(1, { working: 1, idle: 0, later: 0, profileId: profile }));
        }
        if (url.pathname.endsWith("/api/sessions")) {
          if (url.searchParams.get("pinned") === "only") {
            return jsonResp({
              sessions: [],
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 50, total: 0, unit: "thread" },
            });
          }
          if (
            isStudio &&
            profile === "work" &&
            url.searchParams.get("label_bucket") === "wl-urgent"
          ) {
            return jsonResp({
              sessions: [
                makeRow(`kb-work-v${kanbanVersion}`, `Kanban Work v${kanbanVersion}`, "work"),
              ],
              label_catalog_revision: "c2",
              label_buckets: [
                { label_id: "wl-urgent", total: 1 },
                { label_id: null, total: 0 },
              ],
              page: { has_more: false, limit: 50, total: 1, unit: "thread" },
            });
          }
          const rows = isStudio
            ? profile === "work"
              ? [makeRow("sess-studio-work", "Studio Work Secret", "work")]
              : [makeRow("sess-studio-default", "Studio Default Visible", "default")]
            : [makeRow("sess-local-1", "Local Visible", "default")];
          return jsonResp({
            sessions: rows,
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
          });
        }
        if (url.pathname.endsWith("/api/settings/shell")) {
          return jsonResp({ config: { sessions: {} } });
        }
        if (url.pathname.endsWith("/api/sessions/folders")) {
          return jsonResp({ folders: [] });
        }
        return jsonResp({});
      });

      const emptyIds: readonly string[] = [];

      function RealSessionListStickyHarness() {
        const view = useSessionListView({ scope: { kind: "all" } });
        const kanbanWork = useQuery(
          sessionCatalogPageQueryOptions(
            {
              all_workspaces: true,
              profile: "work",
              label_bucket: "wl-urgent",
              label_catalog_revision: "c2",
              label_view: "rows",
            },
            undefined,
            "cmp_studio"
          )
        );
        return (
          <div>
            <div data-testid="independent-kanban-work">
              {(kanbanWork.data?.sessions ?? []).map(s => s.id).join(",")}
            </div>
            <SessionList
              collapsedThreadIds={emptyIds}
              disconnected={false}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              sessions={view.catalog?.sessions ?? []}
              subagentThreadIds={emptyIds}
              testIdPrefix="real-list-634"
              view={view}
            />
          </div>
        );
      }

      try {
        render(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <RealSessionListStickyHarness />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );

        // 1. 200: both default and work rows + independent Kanban observer visible.
        await waitFor(() => {
          expect(screen.getByText("Studio Default Visible")).toBeVisible();
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v1");
        });

        // 2. 403 session_label_forbidden on work /facets: work disappears at once with no Retry.
        workFacetsMode = "403";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.queryByText("Studio Work Secret")).toBeNull();
          expect(screen.getByTestId("real-list-634-not-counted")).toHaveTextContent(
            "Not counted: Studio (work)"
          );
        });
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

        // 3. 503 after 403 while pages & catalogs still return 200: work MUST STAY HIDDEN with
        //    no Retry (503 cannot clear a prior 403), while independent Kanban observer refreshes.
        workFacetsMode = "503";
        kanbanVersion = 2;
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(workFacet503Hits).toBeGreaterThanOrEqual(1);
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v2");
        });
        expect(screen.queryByText("Studio Work Secret")).toBeNull();
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.getByTestId("real-list-634-not-counted")).toHaveTextContent(
          "Not counted: Studio (work)"
        );
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

        // 4. 200 recovery: work returns only after an authorized 200 on work /facets.
        workFacetsMode = "ok";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.queryByTestId("real-list-634-not-counted")).toBeNull();
        });
        expect(screen.getByText("Studio Default Visible")).toBeVisible();

        // 5. Fresh 503 after recovery (no prior active 403): normal retryable failure with Retry.
        workFacetsMode = "503";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(
            screen.getByTestId("real-list-634-label-facet-failed-cmp_studio-work")
          ).toBeVisible();
          expect(screen.getByRole("button", { name: /Retry/i })).toBeVisible();
        });
      } finally {
        qc.clear();
      }
    }
  );

  it.each(["separate", "scoped"] as const)(
    "Should keep work denied across catalog revision changes (c2 403 -> c3 503/403 -> c3 200) in real SessionList (%s) without leaking store entries or affecting independent Kanban observers (#662)",
    async mode => {
      clearActiveWorkspaceSelection();
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const studioComputerPayload = {
        ...DEFAULT_COMPUTERS_LIST.computers[0]!,
        id: "cmp_studio",
        name: "Studio",
        status: "connected" as const,
        enabled: true,
      };
      const computersListResponse = {
        local: DEFAULT_COMPUTERS_LIST.local,
        computers: [studioComputerPayload],
      };
      qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
      const scopeId = `real-list-662-${mode}`;
      const computerScope = mode === "scoped" ? "cmp_studio" : "all";
      const unlabeledView: SessionLabelViewState = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      };
      sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: sessionLabelViewKey(computerScope, "default"),
        view: unlabeledView,
      });

      let catalogRevision = "c2";
      let workFacetsMode: "ok" | "403" | "503" = "ok";
      let workFacetsC3503Hits = 0;
      let workFacetsC4403Hits = 0;
      let kanbanVersion = 1;
      const makeRow = (id: string, name: string, profile: string) => ({
        ...primarySessionFixture,
        id,
        name,
        profile_name: profile,
        label_root_id: id,
      });

      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        const isStudio = url.pathname.startsWith("/c/cmp_studio/");
        const profile = url.searchParams.get("profile") ?? "default";
        const reqRev = url.searchParams.get("label_catalog_revision") ?? catalogRevision;

        if (url.pathname.endsWith("/api/computers")) {
          return jsonResp(computersListResponse);
        }
        if (url.pathname.endsWith("/api/profiles/selection")) {
          return jsonResp({ active: "default", view: "default" });
        }
        if (url.pathname.endsWith("/api/profiles")) {
          return jsonResp(
            isStudio
              ? [
                  { id: "default", name: "default", default: true },
                  { id: "work", name: "work" },
                ]
              : [{ id: "default", name: "default", default: true }]
          );
        }
        if (url.pathname.endsWith("/api/workspaces")) {
          return jsonResp({ workspaces: [] });
        }
        if (url.pathname.endsWith("/api/session-labels")) {
          return jsonResp({
            revision: isStudio ? catalogRevision : "c2",
            groups: [],
            labels: [],
            page: { has_more: false, limit: 100 },
          });
        }
        if (url.pathname.endsWith("/api/sessions/facets")) {
          if (isStudio && profile === "work") {
            if (workFacetsMode === "403") {
              if (reqRev === "c4") workFacetsC4403Hits += 1;
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (workFacetsMode === "503") {
              if (reqRev === "c3") workFacetsC3503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
          }
          const facets = makeFacets(1, { working: 1, idle: 0, later: 0, profileId: profile });
          return jsonResp({
            ...facets,
            label_catalog_revision: isStudio ? catalogRevision : "c2",
          });
        }
        if (url.pathname.endsWith("/api/sessions")) {
          if (url.searchParams.get("pinned") === "only") {
            return jsonResp({
              sessions: [],
              label_catalog_revision: isStudio ? catalogRevision : "c2",
              page: { has_more: false, limit: 50, total: 0, unit: "thread" },
            });
          }
          if (
            isStudio &&
            profile === "work" &&
            url.searchParams.get("label_bucket") === "wl-urgent"
          ) {
            return jsonResp({
              sessions: [
                makeRow(`kb-work-v${kanbanVersion}`, `Kanban Work v${kanbanVersion}`, "work"),
              ],
              label_catalog_revision: "c2",
              label_buckets: [
                { label_id: "wl-urgent", total: 1 },
                { label_id: null, total: 0 },
              ],
              page: { has_more: false, limit: 50, total: 1, unit: "thread" },
            });
          }
          // Page endpoints ALWAYS serve 200 for the current revision (including c3/c4)!
          const rows = isStudio
            ? profile === "work"
              ? [makeRow("sess-studio-work", "Studio Work Secret", "work")]
              : [makeRow("sess-studio-default", "Studio Default Visible", "default")]
            : [makeRow("sess-local-1", "Local Visible", "default")];
          return jsonResp({
            sessions: rows,
            label_catalog_revision: isStudio ? catalogRevision : "c2",
            page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
          });
        }
        if (url.pathname.endsWith("/api/settings/shell")) {
          return jsonResp({ config: { sessions: {} } });
        }
        if (url.pathname.endsWith("/api/sessions/folders")) {
          return jsonResp({ folders: [] });
        }
        return jsonResp({});
      });

      const emptyIds: readonly string[] = [];

      function RealSessionListRevisionHarness() {
        const view = useSessionListView({ scope: { kind: "all" } });
        const kanbanWork = useQuery(
          sessionCatalogPageQueryOptions(
            {
              all_workspaces: true,
              profile: "work",
              label_bucket: "wl-urgent",
              label_catalog_revision: "c2",
              label_view: "rows",
            },
            undefined,
            "cmp_studio"
          )
        );
        return (
          <div>
            <div data-testid="independent-kanban-work">
              {(kanbanWork.data?.sessions ?? []).map(s => s.id).join(",")}
            </div>
            <SessionList
              collapsedThreadIds={emptyIds}
              disconnected={false}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              sessions={view.catalog?.sessions ?? []}
              subagentThreadIds={emptyIds}
              testIdPrefix="real-list-662"
              view={view}
            />
          </div>
        );
      }

      try {
        render(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <RealSessionListRevisionHarness />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );
        const facetDenialStore = getLabelFacetDenialStore(qc)!;

        // 1. 200 at c2: default + work + independent Kanban observer visible.
        await waitFor(() => {
          expect(screen.getByText("Studio Default Visible")).toBeVisible();
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v1");
        });
        expect(facetDenialStore.getDeniedCount()).toBe(0);

        // 2. 403 at c2 on work /facets -> work vanishes and store holds 1 stable identity.
        workFacetsMode = "403";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.queryByText("Studio Work Secret")).toBeNull();
          expect(screen.getByTestId("real-list-662-not-counted")).toHaveTextContent(
            "Not counted: Studio (work)"
          );
        });
        expect(facetDenialStore.getDeniedCount()).toBe(1);
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

        // 3. Peer renames another label -> /session-labels returns c3, pages return 200 at c3,
        //    and /facets at c3 returns 503. work MUST STAY HIDDEN with zero Retry and 1 store entry.
        catalogRevision = "c3";
        workFacetsMode = "503";
        kanbanVersion = 2;
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(workFacetsC3503Hits).toBeGreaterThanOrEqual(1);
          expect(screen.getByTestId("independent-kanban-work")).toHaveTextContent("kb-work-v2");
        });
        expect(screen.queryByText("Studio Work Secret")).toBeNull();
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
        expect(facetDenialStore.getDeniedCount()).toBe(1);

        // 4. Another revision bump (c4) with 403 does NOT grow store entries past 1.
        catalogRevision = "c4";
        workFacetsMode = "403";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(workFacetsC4403Hits).toBeGreaterThanOrEqual(1);
        });
        expect(facetDenialStore.getDeniedCount()).toBe(1);
        expect(screen.queryByText("Studio Work Secret")).toBeNull();

        // 5. Current facets 200 at c4 releases the single store entry and restores work.
        workFacetsMode = "ok";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.getByText("Studio Work Secret")).toBeVisible();
          expect(screen.queryByTestId("real-list-662-not-counted")).toBeNull();
        });
        expect(facetDenialStore.getDeniedCount()).toBe(0);
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
      } finally {
        qc.clear();
      }
    }
  );

  it("Should keep work hidden across disconnect/offline reopen and offline search with a real active-List all_profiles Window 2 observer while preserving Window 2, after proving the mixed cache alone restores work without a veto (#664/#684/#685)", async () => {
    const user = userEvent.setup();
    clearActiveWorkspaceSelection();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const makeStudioComputer = (status: "connected" | "disconnected") => ({
      ...DEFAULT_COMPUTERS_LIST.computers[0]!,
      id: "cmp_studio",
      name: "Studio",
      status,
      enabled: true,
    });
    let computersStatus: "connected" | "disconnected" = "connected";
    const computersListResponse = () => ({
      local: DEFAULT_COMPUTERS_LIST.local,
      computers: [makeStudioComputer(computersStatus)],
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse());
    const scopeId = "real-list-664-separate";
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: sessionLabelViewKey("all", "default"),
      view: unlabeledView,
    });

    let workFacetsMode: "ok" | "403" | "503" = "ok";
    const makeRow = (id: string, name: string, profile: string) => ({
      ...primarySessionFixture,
      id,
      name,
      profile_name: profile,
      label_root_id: id,
      session_labels: [],
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input),
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile");
      const allProfiles = url.searchParams.get("all_profiles") === "true";

      if (url.pathname.endsWith("/api/computers")) {
        return jsonResp(computersListResponse());
      }
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({ workspaces: [] });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        if (isStudio && profile === "work") {
          if (workFacetsMode === "403") {
            return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
          }
          if (workFacetsMode === "503") {
            return jsonResp({ error: "temporary outage" }, 503);
          }
        }
        return jsonResp(
          makeFacets(1, { working: 1, idle: 0, later: 0, profileId: profile ?? "default" })
        );
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        if (isStudio && allProfiles && !url.searchParams.has("unlabeled")) {
          // Second unfiltered List window holding BOTH default and work roots active in cache
          // using the exact active-shelf population (`exclude_instance_main`, `exclude_automation`, `pinned=exclude`, `subagents=exclude`).
          const mixedRows = [
            makeRow("sess-studio-default", "Studio Default Visible", "default"),
            makeRow("sess-studio-work", "Studio Work Secret ABC", "work"),
          ];
          return jsonResp({
            sessions: mixedRows,
            page: { has_more: false, limit: 50, total: mixedRows.length },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-studio-work", "Studio Work Secret ABC", "work")]
            : [makeRow("sess-studio-default", "Studio Default Visible", "default")]
          : [makeRow("sess-local-1", "Local Visible", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/api/sessions/folders")) {
        return jsonResp({ folders: [] });
      }
      return jsonResp({});
    });

    const emptyIds: readonly string[] = [];

    function RealSessionListOfflineHarness({ search }: { search: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      // Second unfiltered List window observer with the exact real active-List population (#685).
      const unfilteredOtherWindow = useQuery(
        sessionCatalogPageQueryOptions(
          {
            all_workspaces: true,
            all_profiles: true,
            exclude_instance_main: true,
            exclude_automation: true,
            pinned: "exclude",
            subagents: "exclude",
          },
          undefined,
          "cmp_studio"
        )
      );
      return (
        <div>
          <div data-testid="other-window-unfiltered-rows">
            {(unfilteredOtherWindow.data?.sessions ?? []).map(s => s.id).join(",")}
          </div>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix="real-list-664"
            view={view}
          />
        </div>
      );
    }

    const renderHarness = (search: string) => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <WindowScopeContext value={scopeId}>
            <RealSessionListOfflineHarness search={search} />
          </WindowScopeContext>
        </UIProvider>
      </QueryClientProvider>
    );

    try {
      const rendered = render(renderHarness(""));

      // 1. Online 200: both rows visible in Window 1 and in Window 2's unfiltered observer.
      await waitFor(() => {
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.getByText("Studio Work Secret ABC")).toBeVisible();
        expect(screen.getByTestId("other-window-unfiltered-rows")).toHaveTextContent(
          "sess-studio-default,sess-studio-work"
        );
      });

      // 2. Control phase (#685): drop per-profile work pages so ONLY Window 2's mixed all_profiles
      //    page holds `Studio Work Secret ABC`, then disconnect with NO veto -> Window 2's mixed
      //    cache alone MUST restore `Studio Work Secret ABC` in Window 1 (proving population compatibility).
      await act(async () => {
        qc.removeQueries({
          predicate: query => {
            const filters = query.queryKey[6];
            return (
              query.queryKey[1] === "cmp_studio" &&
              query.queryKey[5] === "page" &&
              typeof filters === "object" &&
              filters !== null &&
              Reflect.get(filters, "profile") === "work"
            );
          },
        });
      });
      computersStatus = "disconnected";
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersListResponse());
      });
      await waitFor(() => {
        expect(screen.getByTestId("real-list-664-computer-cmp_studio")).toHaveAttribute(
          "data-collapsed",
          "true"
        );
      });
      await user.click(screen.getByTestId("real-list-664-computer-cmp_studio-toggle"));
      await waitFor(() => {
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.getByText("Studio Work Secret ABC")).toBeVisible();
      });

      // Reconnect before the 403 denial phase.
      computersStatus = "connected";
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersListResponse());
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
        expect(screen.getByText("Studio Work Secret ABC")).toBeVisible();
      });

      // 3. 403 session_label_forbidden on work /facets: work disappears in Window 1 while
      //    default stays and Window 2's unfiltered observer remains untouched.
      workFacetsMode = "403";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.queryByText("Studio Work Secret ABC")).toBeNull();
        expect(screen.getByTestId("real-list-664-not-counted")).toHaveTextContent(
          "Not counted: Studio (work)"
        );
      });
      expect(screen.getByText("Studio Default Visible")).toBeVisible();
      expect(screen.getByTestId("other-window-unfiltered-rows")).toHaveTextContent(
        "sess-studio-default,sess-studio-work"
      );

      // 4. Disconnect peer with NO facet 200, then view the offline Studio section:
      //    default stays visible offline, work MUST STAY HIDDEN offline, Window 2 stays intact!
      computersStatus = "disconnected";
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersListResponse());
      });
      await waitFor(() => {
        expect(screen.getByTestId("real-list-664-computer-cmp_studio-toggle")).toHaveTextContent(
          /Offline/
        );
      });
      if (
        screen.getByTestId("real-list-664-computer-cmp_studio").getAttribute("data-collapsed") ===
        "true"
      ) {
        await user.click(screen.getByTestId("real-list-664-computer-cmp_studio-toggle"));
      }
      await waitFor(() => {
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
      });
      expect(screen.queryByText("Studio Work Secret ABC")).toBeNull();
      expect(screen.getByTestId("other-window-unfiltered-rows")).toHaveTextContent(
        "sess-studio-default,sess-studio-work"
      );

      // 5. Offline search "ABC" (#684): only default is allowed and default has no "ABC" match,
      //    while Window 2's mixed all_profiles cache holds "Studio Work Secret ABC".
      //    Studio MUST NOT show header count 1 or reveal work's match; Window 2 stays intact.
      rendered.rerender(renderHarness("ABC"));
      await waitFor(() => {
        expect(screen.queryByTestId("real-list-664-computer-cmp_studio")).toBeNull();
      });
      expect(screen.queryByText("Studio Work Secret ABC")).toBeNull();
      expect(screen.getByTestId("other-window-unfiltered-rows")).toHaveTextContent(
        "sess-studio-default,sess-studio-work"
      );

      // Clear search before reconnecting.
      rendered.rerender(renderHarness(""));
      await waitFor(() => {
        expect(screen.getByText("Studio Default Visible")).toBeVisible();
      });
      expect(screen.queryByText("Studio Work Secret ABC")).toBeNull();

      // 6. Reconnect peer while work /facets returns 503 (no facet 200 yet):
      //    default stays visible and work stays hidden with no Retry.
      workFacetsMode = "503";
      computersStatus = "connected";
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersListResponse());
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.getByTestId("real-list-664-not-counted")).toHaveTextContent(
          "Not counted: Studio (work)"
        );
      });
      expect(screen.getByText("Studio Default Visible")).toBeVisible();
      expect(screen.queryByText("Studio Work Secret ABC")).toBeNull();
      expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

      // 7. Authorized facet 200 restores work cleanly.
      workFacetsMode = "ok";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.getByText("Studio Work Secret ABC")).toBeVisible();
        expect(screen.queryByTestId("real-list-664-not-counted")).toBeNull();
      });
      expect(screen.getByText("Studio Default Visible")).toBeVisible();
    } finally {
      qc.clear();
    }
  });
});
