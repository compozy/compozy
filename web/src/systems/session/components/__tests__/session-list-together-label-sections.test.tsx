// Suite: Together List label grouping sections, scoped head reads, and source-health notices (UT-009)
// Invariant: Together mode with a Single `labelView.groupBy` renders shared label sections in
//            local-first + remote-registry order, hides empty sections, appends used archived
//            buckets with source identity before `No {group}`, sums exact per-profile head counts
//            including sources lacking the axis without sending `all_profiles`, preserves Pinned
//            above and per-section folds, and surfaces non-ok label catalog states once per surface
//            with exact per-source Retry. A Multiple group renders a root once per assigned
//            label, and each copy selects on its own.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useSessionListSelection } from "../../hooks/use-session-list-selection";
import type { LabelSourcesWithRetry } from "../../lib/session-label-source-health";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelFoldKey,
} from "../../lib/session-labels-view-state";
import { normalizeSessionListFilters } from "../../lib/session-list-query";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionListFilters, SessionsQuery } from "../../types";
import { SessionListMultiComputerBody } from "../session-list/session-list-body";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      params: { profile: "default" },
      key: "profile:default",
      aggregate: false,
      destination: "default",
      scopeLabel: "default",
    }),
  };
});

const EMPTY_SET = new Set<string>();
const GROUP_REF = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single" as const,
};

function makeComputerSource(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  const isLocal = overrides.key === LOCAL_COMPUTER_ID;
  return {
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({ id: overrides.key, name: overrides.name, status: "connected" }),
    read: "ok",
    detail: isLocal ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [{ id: "ws_1", name: "compozy" } as never],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: ["ws_remote_1"],
    retry: vi.fn(),
    ...overrides,
  };
}

function makeLabelSources(
  catalogs: SessionLabelSourceCatalog[],
  options: {
    retrySource?: (sourceKey: string) => void;
    invalidReason?: string;
  } = {}
): LabelSourcesWithRetry {
  const facets = buildSharedLabelFacets(catalogs);
  const bySourceKey = new Map(
    catalogs.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
  );
  const base: SessionLabelSourcesModel = {
    sources: catalogs,
    facets,
    bySourceKey,
    isLoading: catalogs.some(catalog => catalog.status === "loading"),
    hasAnySupportedSource: catalogs.some(
      catalog => catalog.status === "ok" || catalog.status === "offline"
    ),
    allUnsupported: catalogs.length > 0 && catalogs.every(c => c.status === "unsupported"),
    confirmedGroupInvalidation: () =>
      options.invalidReason ? { invalid: true, reason: options.invalidReason } : { invalid: false },
  };
  return { ...base, retrySource: options.retrySource };
}

const LOCAL_CATALOG: SessionLabelSourceCatalog = {
  computerId: LOCAL_COMPUTER_ID,
  computerName: "This computer",
  profileId: "default",
  profileName: "default",
  revision: "c3",
  status: "ok",
  canManage: true,
  groups: [{ id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
    {
      id: "ll-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      group_id: "lg-prio",
      position: 0,
      archived: false,
    },
    {
      id: "ll-high",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "lg-prio",
      position: 1,
      archived: false,
    },
    {
      id: "ll-normal",
      name: "Normal",
      name_key: "normal",
      color: "#3B82F6",
      group_id: "lg-prio",
      position: 2,
      archived: false,
    },
  ],
};

const OMARCHY_CATALOG: SessionLabelSourceCatalog = {
  computerId: "cmp_omarchy",
  computerName: "omarchy",
  profileId: "default",
  profileName: "default",
  revision: "c7",
  status: "ok",
  canManage: true,
  groups: [{ id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
    {
      id: "ol-high",
      name: "High",
      name_key: "high",
      color: "#F59E0B",
      group_id: "og-prio",
      position: 0,
      archived: false,
    },
    {
      id: "ol-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EC4899",
      group_id: "og-prio",
      position: 1,
      archived: false,
    },
    {
      id: "ol-low",
      name: "Low",
      name_key: "low",
      color: "#64748B",
      group_id: "og-prio",
      position: 2,
      archived: false,
    },
  ],
};

function localBuckets(counts: { urgent?: number; high?: number; normal?: number; none?: number }) {
  return [
    { label_id: "ll-urgent", total: counts.urgent ?? 0 },
    { label_id: "ll-high", total: counts.high ?? 0 },
    { label_id: "ll-normal", total: counts.normal ?? 0 },
    { label_id: null, total: counts.none ?? 0 },
  ];
}

function omarchyBuckets(counts: { high?: number; urgent?: number; low?: number; none?: number }) {
  return [
    { label_id: "ol-high", total: counts.high ?? 0 },
    { label_id: "ol-urgent", total: counts.urgent ?? 0 },
    { label_id: "ol-low", total: counts.low ?? 0 },
    { label_id: null, total: counts.none ?? 0 },
  ];
}

function makePage(
  sessions: SessionCatalogPageResponse["sessions"],
  overrides: Partial<SessionCatalogPageResponse> = {}
): SessionCatalogPageResponse {
  const { page: pageOverrides, ...rest } = overrides;
  return {
    sessions,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: 0,
      needs_you: 0,
      unit: "thread",
      ...pageOverrides,
    },
    ...rest,
  };
}

function makeSession(id: string, name: string) {
  return { ...primarySessionFixture, id, name, label_root_id: id };
}

function renderMultiBody(options: {
  sources: ComputerSessionsSource[];
  labelSources: LabelSourcesWithRetry;
  folds?: Record<string, boolean>;
  statefulFolds?: boolean;
  sort?: "created" | "last_activity";
  groupBy?: "none" | "project" | "profile";
  labelGroupBy?: SessionLabelRef | null;
  sortGroup?: typeof GROUP_REF | null;
  computersLayout?: "together" | "separate";
  pinnedSection?: React.ReactNode;
  setLabelView?: (next: SessionLabelViewState) => void;
  toggleLabelFold?: (foldKey: string, defaultCollapsed?: boolean) => void;
  shelf?: "active" | "pinned";
}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const setLabelView = options.setLabelView ?? vi.fn<(next: SessionLabelViewState) => void>();
  const toggleLabelFold =
    options.toggleLabelFold ?? vi.fn<(foldKey: string, defaultCollapsed?: boolean) => void>();
  const sessionActions = sessionLifecycleActionsFixture();

  function Harness(props: {
    sort: "created" | "last_activity";
    sources: ComputerSessionsSource[];
    labelSources: LabelSourcesWithRetry;
  }) {
    const [folds, setFolds] = useState<Record<string, boolean>>(options.folds ?? {});
    const handleToggleFold = (foldKey: string, defaultCollapsed = false) => {
      toggleLabelFold(foldKey, defaultCollapsed);
      if (options.statefulFolds) {
        setFolds(prev => ({ ...prev, [foldKey]: !(prev[foldKey] ?? defaultCollapsed) }));
      }
    };
    const view = sessionListViewFixture({
      sort: props.sort,
      groupBy: options.groupBy ?? "project",
      allProjects: true,
      shelf: options.shelf ?? "active",
      groupFilters: { pinned: options.shelf === "pinned" ? "only" : "exclude" },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: options.labelGroupBy === undefined ? GROUP_REF : options.labelGroupBy,
        sortGroup: options.sortGroup ?? null,
        folds: options.statefulFolds ? folds : (options.folds ?? {}),
      },
      labelSources: props.labelSources,
      setLabelView,
      toggleLabelFold: handleToggleFold,
    });
    const { bulk, groupSelection } = useSessionListSelection({
      grouped: true,
      selectionKey: "together-labels-test",
      shelf: options.shelf ?? "active",
      sessions: [],
      visibleThreads: [],
      collapsedThreads: EMPTY_SET,
      sessionActions,
    });
    return (
      <SessionListMultiComputerBody
        bulk={bulk}
        collapsedThreads={EMPTY_SET}
        computersLayout={options.computersLayout ?? "together"}
        filtering={false}
        groupSelection={groupSelection}
        localLens={{ profile: "default" }}
        onNewSession={vi.fn()}
        onProjectFolderDialog={vi.fn()}
        onSelectSession={vi.fn()}
        onThreadBranchChange={vi.fn()}
        pinnedSection={options.pinnedSection ?? null}
        scope={{ kind: "all" }}
        scopedSource={null}
        search=""
        sessionActions={sessionActions}
        sources={props.sources}
        subagentThreads={{ has: () => false }}
        testIdPrefix="session-sidebar"
        view={view}
      />
    );
  }

  const initialSort = options.sort ?? "created";
  const rendered = render(
    <QueryClientProvider client={client}>
      <Harness labelSources={options.labelSources} sort={initialSort} sources={options.sources} />
    </QueryClientProvider>
  );
  const rerenderWith = (next: {
    sort?: "created" | "last_activity";
    sources?: ComputerSessionsSource[];
    labelSources?: LabelSourcesWithRetry;
  }) => {
    rendered.rerender(
      <QueryClientProvider client={client}>
        <Harness
          labelSources={next.labelSources ?? options.labelSources}
          sort={next.sort ?? initialSort}
          sources={next.sources ?? options.sources}
        />
      </QueryClientProvider>
    );
  };
  return { ...rendered, client, setLabelView, toggleLabelFold, rerenderWith };
}

describe("SessionListTogetherLabelSectionsBody & SessionListMultiComputerBody (UT-009)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should render shared Together Priority sections with opposing orders, exact summed counts, used archived bucket, hidden empty bucket, preserved Pinned, and per-profile head reads without all_profiles", async () => {
    const user = userEvent.setup();
    const headRequests: Array<{ computerId: string; filters: SessionListFilters }> = [];
    const localUrgent = makeSession("s-lu-1", "Local Urgent");
    const remoteUrgent = makeSession("s-ru-1", "Remote Urgent");

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (req.limit === 1 && !req.label_bucket) {
        headRequests.push({ computerId: cid, filters: req });
        if (cid === LOCAL_COMPUTER_ID) {
          return makePage([localUrgent], {
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 2 },
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-normal", total: 1 },
              { label_id: null, total: 1 },
            ],
            page: { has_more: true, limit: 1, total: 4, working: 0, needs_you: 0 },
          });
        }
        return makePage([remoteUrgent], {
          label_catalog_revision: "c7",
          label_buckets: [
            { label_id: "ol-urgent", total: 1 },
            { label_id: "ol-high", total: 0 },
            { label_id: "ol-low", total: 2 },
            {
              label_id: "ol-legacy",
              total: 1,
              archived_label: {
                id: "ol-legacy",
                name: "Old Sev0",
                name_key: "old sev0",
                color: "#991B1B",
                group_id: "og-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 1 },
          ],
          page: { has_more: true, limit: 1, total: 5, working: 0, needs_you: 0 },
        });
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([localUrgent], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, normal: 1, none: 1 }),
        });
      }
      return makePage([remoteUrgent], {
        label_catalog_revision: "c7",
        label_buckets: omarchyBuckets({ urgent: 1, low: 2, none: 1 }),
      });
    });

    // Fold Normal, Low, Old Sev0, and No Priority so we verify folded headers keep exact server counts.
    const toggleLabelFold = vi.fn();
    const normalKey = `${LOCAL_COMPUTER_ID}:default:ll-normal`;
    const lowKey = `cmp_omarchy:default:ol-low`;
    const legacyKey = `cmp_omarchy:default:ol-legacy`;

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      pinnedSection: <div data-testid="pinned-marker">Pinned Root</div>,
      toggleLabelFold,
      folds: {
        [sessionLabelFoldKey("list", GROUP_REF, normalKey)]: true,
        [sessionLabelFoldKey("list", GROUP_REF, lowKey)]: true,
        [sessionLabelFoldKey("list", GROUP_REF, legacyKey)]: true,
        [sessionLabelFoldKey("list", GROUP_REF, null)]: true,
      },
    });

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-together-label-sections")).toBeInTheDocument()
    );
    expect(screen.getByTestId("pinned-marker")).toBeInTheDocument();

    // Shared sections appear in Together order: Urgent -> Normal -> Low -> Old Sev0 (Archived) -> No Priority.
    const sectionNodes = screen
      .getByTestId("session-sidebar-together-label-sections")
      .querySelectorAll("section[data-label-bucket-name]");
    expect([...sectionNodes].map(node => node.getAttribute("data-label-bucket-name"))).toEqual([
      "Urgent",
      "Normal",
      "Low",
      "Old Sev0",
      "No Priority",
    ]);

    // Empty High section is hidden.
    expect(screen.queryByTestId("session-sidebar-label-section-ll-high")).not.toBeInTheDocument();

    // Exact summed totals on expanded AND folded sections.
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "3"
    );
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-normal")).toHaveTextContent(
      "1"
    );
    expect(screen.getByTestId("session-sidebar-label-section-count-ol-low")).toHaveTextContent("2");
    expect(screen.getByTestId("session-sidebar-label-section-count-ol-legacy")).toHaveTextContent(
      "1"
    );
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");

    // Verify per-profile head requests carried each computer's own group ID & revision and zero all_profiles.
    expect(headRequests).toHaveLength(2);
    const localHead = headRequests.find(r => r.computerId === LOCAL_COMPUTER_ID)!;
    const remoteHead = headRequests.find(r => r.computerId === "cmp_omarchy")!;
    expect(localHead.filters.profile).toBe("default");
    expect(localHead.filters.all_profiles).toBeUndefined();
    expect(localHead.filters.label_group_by).toBe("lg-prio");
    expect(localHead.filters.label_catalog_revision).toBe("c3");
    expect(localHead.filters.pinned).toBe("exclude");
    expect(localHead.filters.skip_total).toBe(false);

    expect(remoteHead.filters.profile).toBe("default");
    expect(remoteHead.filters.all_profiles).toBeUndefined();
    expect(remoteHead.filters.label_group_by).toBe("og-prio");
    expect(remoteHead.filters.label_catalog_revision).toBe("c7");
    expect(remoteHead.filters.pinned).toBe("exclude");
    expect(remoteHead.filters.skip_total).toBe(false);

    // Clicking Normal header toggles its independent fold key.
    await user.click(
      within(screen.getByTestId("session-sidebar-label-section-ll-normal")).getByRole("button")
    );
    expect(toggleLabelFold).toHaveBeenCalledWith(
      sessionLabelFoldKey("list", GROUP_REF, normalKey),
      false
    );
  });

  it("Should sum a remote source lacking the Priority group solely into No Priority using skip_total=false", async () => {
    const remoteWithoutPriority: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };
    const remoteHeads: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.label_bucket) {
        if (computerId === "cmp_plain") {
          remoteHeads.push(req);
          return makePage([makeSession("s-p1", "Plain 1")], {
            label_catalog_revision: "c1",
            page: { has_more: true, limit: 1, total: 2, working: 0, needs_you: 0 },
          });
        }
        return makePage([makeSession("s-u1", "Local Urgent")], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 1, none: 1 }),
          page: { has_more: true, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      return makePage([]);
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_plain", name: "plain-box" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, remoteWithoutPriority]),
      folds: {
        [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-urgent`)]: true,
        [sessionLabelFoldKey("list", GROUP_REF, null)]: true,
      },
    });

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("3")
    );
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "1"
    );

    // Remote head query omitted label_group_by and kept skip_total=false & profile="default".
    expect(remoteHeads).toHaveLength(1);
    expect(remoteHeads[0]!.label_group_by).toBeUndefined();
    expect(remoteHeads[0]!.all_profiles).toBeUndefined();
    expect(remoteHeads[0]!.profile).toBe("default");
    expect(remoteHeads[0]!.skip_total).toBe(false);
  });

  it("Should render one surface-level label catalog failure notice with exact Retry and keep healthy sibling profiles visible", async () => {
    const user = userEvent.setup();
    const retrySource = vi.fn();

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      if (computerId === "cmp_omarchy") {
        return makePage([], {
          label_catalog_revision: "c7",
          label_buckets: [
            { label_id: "ol-high", total: 0 },
            { label_id: "ol-urgent", total: 0 },
            { label_id: "ol-low", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c3",
        label_buckets: localBuckets({ urgent: 1, normal: 1 }),
        page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
      });
    });

    const failedRemote: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "work",
      profileName: "work",
      revision: "",
      groups: [],
      labels: [],
      status: "error",
      error: "503 Service Unavailable",
      canManage: false,
    };

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG, failedRemote], {
        retrySource,
      }),
      folds: {
        [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-urgent`)]: true,
        [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-normal`)]: true,
      },
    });

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-together-label-sections")).toBeInTheDocument()
    );

    // Exactly ONE surface-level notice container (never duplicated across Urgent and Normal sections).
    expect(screen.getAllByTestId("session-sidebar-label-source-notices")).toHaveLength(1);
    const failedNotice = screen.getByTestId("session-sidebar-label-source-failed-cmp_omarchy-work");
    expect(failedNotice).toHaveTextContent(/omarchy · work/i);
    expect(screen.getByTestId("session-sidebar-label-sources-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: omarchy · work"
    );

    await user.click(within(failedNotice).getByRole("button", { name: "Retry" }));
    expect(retrySource).toHaveBeenCalledTimes(1);
    expect(retrySource).toHaveBeenCalledWith(sourceCatalogKey("cmp_omarchy", "work"));
  });

  it("Should preserve ordinary Together project grouping when labelView.groupBy is null", () => {
    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      groupBy: "project",
      labelGroupBy: null,
    });

    expect(screen.getByTestId("session-sidebar-together-groups")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-together-label-sections")).not.toBeInTheDocument();
  });

  it("Should render confirmed invalidation banner and restore grouping when the anchor group is deleted", async () => {
    const user = userEvent.setup();
    const setLabelView = vi.fn();

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG], {
        invalidReason: "“Priority” was deleted. Restored the default view.",
      }),
      setLabelView,
    });

    const banner = screen.getByTestId("session-sidebar-label-group-invalid");
    expect(banner).toHaveTextContent(/Priority/i);
    await user.click(within(banner).getByRole("button", { name: "Restore grouping" }));
    expect(setLabelView).toHaveBeenCalledWith(expect.objectContaining({ groupBy: null }));
  });

  it("Should render distinguishable rows in Urgent and No Priority with limit=1 and advance independent per-section continuations with each profile's own IDs", async () => {
    const user = userEvent.setup();
    const plainCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };

    const localUrgent1 = {
      ...makeSession("s-lu-1", "Local Urgent 1"),
      updated_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "s-lu-1",
    };
    const localUrgent2 = {
      ...makeSession("s-lu-2", "Local Urgent 2"),
      updated_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "s-lu-2",
    };
    const remoteUrgent1 = {
      ...makeSession("s-ru-1", "Remote Urgent 1"),
      computerId: "cmp_omarchy",
      updated_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "s-ru-1",
    };
    const localNone1 = {
      ...makeSession("s-ln-1", "Local Unlabeled 1"),
      updated_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "s-ln-1",
    };
    const plainNone1 = {
      ...makeSession("s-pn-1", "Plain Box Root 1"),
      computerId: "cmp_plain",
      updated_at: "2026-12-10T13:00:00.000Z",
      label_root_id: "s-pn-1",
    };
    const plainNone2 = {
      ...makeSession("s-pn-2", "Plain Box Root 2"),
      computerId: "cmp_plain",
      updated_at: "2026-12-10T08:00:00.000Z",
      label_root_id: "s-pn-2",
    };

    const pageRequests: Array<{
      computerId: string;
      filters: SessionListFilters & { cursor?: string };
    }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      const cid = computerId ?? LOCAL_COMPUTER_ID;

      // Head bucket reads (limit=1, no label_bucket).
      if (req.limit === 1 && !req.label_bucket && !req.cursor) {
        if (cid === LOCAL_COMPUTER_ID) {
          return makePage([localUrgent1], {
            label_catalog_revision: "c3",
            label_buckets: localBuckets({ urgent: 2, none: 1 }),
            page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
          });
        }
        if (cid === "cmp_omarchy") {
          return makePage([remoteUrgent1], {
            label_catalog_revision: "c7",
            label_buckets: omarchyBuckets({ urgent: 1 }),
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        return makePage([plainNone1], {
          label_catalog_revision: "c1",
          page: { has_more: true, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }

      pageRequests.push({ computerId: cid, filters: req });

      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-urgent") {
        if (!req.cursor) {
          return makePage([localUrgent1], {
            label_catalog_revision: "c3",
            label_buckets: localBuckets({ urgent: 2, none: 1 }),
            page: {
              has_more: true,
              next_cursor: "cur-lu-2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          });
        }
        return makePage([localUrgent2], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, none: 1 }),
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (cid === "cmp_omarchy" && req.label_bucket === "ol-urgent") {
        return makePage([remoteUrgent1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 1 }),
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "none") {
        return makePage([localNone1], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, none: 1 }),
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      if (cid === "cmp_plain" && !req.label_group_by && !req.label_bucket) {
        if (!req.cursor) {
          return makePage([plainNone1], {
            label_catalog_revision: "c1",
            page: {
              has_more: true,
              next_cursor: "cur-pn-2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          });
        }
        return makePage([plainNone2], {
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      return makePage([]);
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
        makeComputerSource({ key: "cmp_plain", name: "plain-box" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG, plainCatalog]),
      // Both Urgent and No Priority start expanded.
      folds: {},
    });

    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");

    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "3"
    );
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("3");

    // Page 1 rows stay strictly partitioned by section (bounded by each section's own frontier).
    await waitFor(() => {
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-lu-1")
      ).toBeInTheDocument();
      expect(within(noneSection).getByTestId("session-sidebar-session-s-pn-1")).toBeInTheDocument();
    });
    expect(
      within(urgentSection).queryByTestId("session-sidebar-session-s-pn-1")
    ).not.toBeInTheDocument();
    expect(
      within(noneSection).queryByTestId("session-sidebar-session-s-lu-1")
    ).not.toBeInTheDocument();

    // Advance Urgent's independent Load more: reveals remoteUrgent1 + localUrgent2 without fetching No Priority.
    const noneCallsBefore = pageRequests.filter(
      r => r.filters.label_bucket === "none" || r.computerId === "cmp_plain"
    ).length;
    await user.click(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-remote-load-more")
    );
    await waitFor(() => {
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-ru-1")
      ).toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-lu-2")
      ).toBeInTheDocument();
    });
    expect(
      pageRequests.filter(r => r.filters.label_bucket === "none" || r.computerId === "cmp_plain")
    ).toHaveLength(noneCallsBefore);

    // Advance No Priority's independent Load more: reveals localNone1 + plainNone2.
    await user.click(
      within(noneSection).getByTestId("session-sidebar-label-section-none-remote-load-more")
    );
    await waitFor(() => {
      expect(within(noneSection).getByTestId("session-sidebar-session-s-ln-1")).toBeInTheDocument();
      expect(within(noneSection).getByTestId("session-sidebar-session-s-pn-2")).toBeInTheDocument();
    });

    // Every bucket page request used exact per-profile scoping and zero all_profiles.
    for (const req of pageRequests) {
      expect(req.filters.all_profiles).toBeUndefined();
      expect(req.filters.profile).toBe("default");
    }
    expect(
      pageRequests.some(r => r.computerId === "cmp_plain" && r.filters.label_bucket === "ll-urgent")
    ).toBe(false);
  });

  it("Should stop counting and reading a profile whose head refetch fails or is denied despite cached data, keep healthy siblings visible, and recover on head Retry", async () => {
    const user = userEvent.setup();
    const devboxCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_devbox",
      computerName: "devbox",
      profileId: "default",
      profileName: "default",
      revision: "c5",
      status: "ok",
      canManage: true,
      groups: [
        { id: "db-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "db-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "db-prio",
          position: 0,
          archived: false,
        },
      ],
    };
    const omarchyWorkCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "work",
      profileName: "work",
      revision: "c9",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };

    const localUrgent = {
      ...makeSession("s-lu-1", "Local Urgent"),
      label_root_id: "s-lu-1",
    };
    const devboxUrgent = {
      ...makeSession("s-du-1", "Devbox Urgent"),
      computerId: "cmp_devbox",
      profile_name: "default",
      label_root_id: "s-du-1",
    };
    const omarchyDefaultUrgent = {
      ...makeSession("s-od-1", "Omarchy Default Urgent"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "s-od-1",
    };
    const omarchyWorkPlain = {
      ...makeSession("s-ow-1", "Omarchy Work Plain"),
      computerId: "cmp_omarchy",
      profile_name: "work",
      label_root_id: "s-ow-1",
    };

    let omarchyDefaultHeadMode: "ok" | "error" | "denied" = "ok";
    const sectionReadsAfterFailure: Array<{ computerId: string; profile?: string }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;

      if (req.limit === 1 && !req.label_bucket && req.skip_total === false) {
        if (cid === LOCAL_COMPUTER_ID) {
          return makePage([localUrgent], {
            label_catalog_revision: "c3",
            label_buckets: localBuckets({ urgent: 1 }),
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (cid === "cmp_devbox") {
          return makePage([devboxUrgent], {
            label_catalog_revision: "c5",
            label_buckets: [
              { label_id: "db-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (cid === "cmp_omarchy" && req.profile === "work") {
          return makePage([omarchyWorkPlain], {
            label_catalog_revision: "c9",
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (omarchyDefaultHeadMode === "error") {
          throw new Error("503 temporary head outage");
        }
        if (omarchyDefaultHeadMode === "denied") {
          throw Object.assign(new Error("403 label forbidden"), {
            status: 403,
            code: "session_label_forbidden",
          });
        }
        return makePage([omarchyDefaultUrgent], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2 }),
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }

      if (omarchyDefaultHeadMode !== "ok") {
        sectionReadsAfterFailure.push({ computerId: cid, profile: req.profile });
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([localUrgent], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 1 }),
        });
      }
      if (cid === "cmp_devbox") {
        return makePage([devboxUrgent], {
          label_catalog_revision: "c5",
          label_buckets: [
            { label_id: "db-urgent", total: 1 },
            { label_id: null, total: 0 },
          ],
        });
      }
      if (req.profile === "work") {
        return makePage([omarchyWorkPlain], { label_catalog_revision: "c9" });
      }
      return makePage([omarchyDefaultUrgent], {
        label_catalog_revision: "c7",
        label_buckets: omarchyBuckets({ urgent: 2 }),
      });
    });

    const { client } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
        makeComputerSource({ key: "cmp_devbox", name: "devbox" }),
      ],
      labelSources: makeLabelSources([
        LOCAL_CATALOG,
        OMARCHY_CATALOG,
        omarchyWorkCatalog,
        devboxCatalog,
      ]),
      folds: {},
    });

    // Initial load: all 4 profiles succeed -> Urgent total = 1 + 2 + 1 = 4, No Priority = 1.
    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "4"
      );
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("1");
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-od-1")
      ).toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-du-1")
      ).toBeInTheDocument();
      expect(within(noneSection).getByTestId("session-sidebar-session-s-ow-1")).toBeInTheDocument();
    });

    const isHeadQuery = (query: { queryKey: readonly unknown[] }) =>
      query.queryKey.some(part => {
        if (!part || typeof part !== "object") return false;
        const filters = part as SessionListFilters;
        return filters.limit === 1 && filters.skip_total === false && !filters.label_bucket;
      });

    // Refetch failure on omarchy/default head (with cached data still present in QueryClient):
    // must immediately drop omarchy/default from Urgent (4 -> 2) and from section reads,
    // keep healthy devbox/default in Urgent and healthy omarchy/work in No Priority,
    // and show partial counts + Retry.
    omarchyDefaultHeadMode = "error";
    await client.refetchQueries({
      queryKey: sessionKeys.forComputer("cmp_omarchy").lists(),
      predicate: isHeadQuery,
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "2"
      );
      expect(
        within(urgentSection).queryByTestId("session-sidebar-session-s-od-1")
      ).not.toBeInTheDocument();
    });
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-du-1")).toBeInTheDocument();
    expect(within(noneSection).getByTestId("session-sidebar-session-s-ow-1")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-head-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: omarchy · default"
    );
    expect(
      sectionReadsAfterFailure.some(r => r.computerId === "cmp_omarchy" && r.profile === "default")
    ).toBe(false);

    // Retry from the head recovers omarchy/default back to total=4 and restores its row.
    omarchyDefaultHeadMode = "ok";
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "4"
      );
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-od-1")
      ).toBeInTheDocument();
    });
    expect(screen.queryByTestId("session-sidebar-label-head-uncounted")).not.toBeInTheDocument();

    // 403 denial on omarchy/default head refetch hides its count and rows and renders distinct denied notice.
    sectionReadsAfterFailure.length = 0;
    omarchyDefaultHeadMode = "denied";
    await client.refetchQueries({
      queryKey: sessionKeys.forComputer("cmp_omarchy").lists(),
      predicate: isHeadQuery,
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "2"
      );
      expect(
        within(urgentSection).queryByTestId("session-sidebar-session-s-od-1")
      ).not.toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-label-head-denied")).toHaveTextContent(
        /Access to sessions on omarchy · default was denied/i
      );
    });
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-du-1")).toBeInTheDocument();
    expect(within(noneSection).getByTestId("session-sidebar-session-s-ow-1")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      sectionReadsAfterFailure.some(r => r.computerId === "cmp_omarchy" && r.profile === "default")
    ).toBe(false);
  });

  it("Should ignore offline owners with unknown session_labels when Priority exists, keep known-empty and proven-absent-axis offline rows visible with live total 0", async () => {
    const offlineWithPriority: SessionLabelSourceCatalog = {
      ...OMARCHY_CATALOG,
      status: "offline",
      canManage: false,
    };
    const offlineNoAxis: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "offline",
      canManage: false,
      groups: [],
      labels: [],
    };

    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(
      makePage([], {
        label_catalog_revision: "c3",
        label_buckets: localBuckets({ urgent: 1 }),
        page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
      })
    );

    const unknownMembershipRoot = {
      ...makeSession("off-unknown", "Offline Unknown Labels"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "off-unknown",
      session_labels: undefined,
    };
    const orphanChild = {
      ...makeSession("off-orphan", "Offline Unpermitted Child"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      tree_parent_session_id: "missing-root",
      label_root_id: "missing-root",
      session_labels: [],
    };

    // Case 1: Offline source WITH Priority has only an unknown-membership root + orphan child.
    // Must NOT create a phantom No Priority section!
    const client1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const offlinePageFilters: SessionListFilters = {
      all_workspaces: true,
      profile: "default",
      pinned: "exclude",
    };
    client1.setQueryData(
      sessionCatalogPageQueryOptions(offlinePageFilters, undefined, "cmp_omarchy").queryKey,
      makePage([unknownMembershipRoot, orphanChild])
    );

    const view1 = sessionListViewFixture({
      sort: "created",
      groupBy: "project",
      allProjects: true,
      groupFilters: { pinned: "exclude" },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: GROUP_REF,
        folds: {
          [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-urgent`)]: true,
        },
      },
      labelSources: makeLabelSources([LOCAL_CATALOG, offlineWithPriority]),
    });
    const sessionActions = sessionLifecycleActionsFixture();

    function CaseHarness({
      sources,
      view,
    }: {
      sources: ComputerSessionsSource[];
      view: typeof view1;
    }) {
      const { bulk, groupSelection } = useSessionListSelection({
        grouped: true,
        selectionKey: "offline-test",
        shelf: "active",
        sessions: [],
        visibleThreads: [],
        collapsedThreads: EMPTY_SET,
        sessionActions,
      });
      return (
        <SessionListMultiComputerBody
          bulk={bulk}
          collapsedThreads={EMPTY_SET}
          computersLayout="together"
          filtering={false}
          groupSelection={groupSelection}
          localLens={{ profile: "default" }}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          pinnedSection={null}
          scope={{ kind: "all" }}
          scopedSource={null}
          search=""
          sessionActions={sessionActions}
          sources={sources}
          subagentThreads={{ has: () => false }}
          testIdPrefix="session-sidebar"
          view={view}
        />
      );
    }

    const { unmount } = render(
      <QueryClientProvider client={client1}>
        <CaseHarness
          sources={[
            makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
            makeComputerSource({
              key: "cmp_omarchy",
              name: "omarchy",
              read: "offline",
              canOperate: false,
            }),
          ]}
          view={view1}
        />
      </QueryClientProvider>
    );

    await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
    unmount();

    // Case 1b: Offline source WITH Priority and known-empty session_labels: [] DOES surface No Priority
    // while keeping live total 0.
    const client1b = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const knownEmptyRoot = {
      ...makeSession("off-empty", "Offline Known Empty"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "off-empty",
      session_labels: [],
    };
    client1b.setQueryData(
      sessionCatalogPageQueryOptions(offlinePageFilters, undefined, "cmp_omarchy").queryKey,
      makePage([knownEmptyRoot])
    );

    const view1b = sessionListViewFixture({
      sort: "created",
      groupBy: "project",
      allProjects: true,
      groupFilters: { pinned: "exclude" },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: GROUP_REF,
        folds: {
          [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-urgent`)]: true,
          [sessionLabelFoldKey("list", GROUP_REF, null)]: true,
        },
      },
      labelSources: makeLabelSources([LOCAL_CATALOG, offlineWithPriority]),
    });

    const { unmount: unmount1b } = render(
      <QueryClientProvider client={client1b}>
        <CaseHarness
          sources={[
            makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
            makeComputerSource({
              key: "cmp_omarchy",
              name: "omarchy",
              read: "offline",
              canOperate: false,
            }),
          ]}
          view={view1b}
        />
      </QueryClientProvider>
    );

    await screen.findByTestId("session-sidebar-label-section-none");
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("0");
    unmount1b();

    // Case 2: Proven absent axis on offline plain-box DOES surface No Priority while keeping live total 0.
    const client2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const plainOfflineRoot = {
      ...makeSession("off-plain", "Offline NoAxis Root"),
      computerId: "cmp_plain",
      profile_name: "default",
      label_root_id: "off-plain",
      session_labels: undefined,
    };
    client2.setQueryData(
      sessionCatalogPageQueryOptions(offlinePageFilters, undefined, "cmp_plain").queryKey,
      makePage([plainOfflineRoot])
    );

    const view2 = sessionListViewFixture({
      sort: "created",
      groupBy: "project",
      allProjects: true,
      groupFilters: { pinned: "exclude" },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: GROUP_REF,
        folds: {
          [sessionLabelFoldKey("list", GROUP_REF, `${LOCAL_COMPUTER_ID}:default:ll-urgent`)]: true,
          [sessionLabelFoldKey("list", GROUP_REF, null)]: true,
        },
      },
      labelSources: makeLabelSources([LOCAL_CATALOG, offlineNoAxis]),
    });

    render(
      <QueryClientProvider client={client2}>
        <CaseHarness
          sources={[
            makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
            makeComputerSource({
              key: "cmp_plain",
              name: "plain-box",
              read: "offline",
              canOperate: false,
            }),
          ]}
          view={view2}
        />
      </QueryClientProvider>
    );

    await screen.findByTestId("session-sidebar-label-section-none");
    // Offline cached match keeps No Priority visible, while live total stays strictly 0.
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("0");
  });

  it("Should wait for the last grouped head before showing an empty Together list", async () => {
    let finishRemote!: () => void;
    const remote = new Promise<void>(resolve => {
      finishRemote = resolve;
    });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      if (computerId === "cmp_omarchy") {
        await remote;
        return makePage([], { label_catalog_revision: "c7", label_buckets: omarchyBuckets({}) });
      }
      return makePage([], { label_catalog_revision: "c3", label_buckets: localBuckets({}) });
    });
    const { client } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
    });
    await waitFor(() => expect(client.isFetching()).toBe(1));
    expect(screen.getByTestId("session-list-skeleton")).toBeVisible();
    expect(screen.queryByText(/No matching sessions/i)).toBeNull();

    await act(async () => finishRemote());
    expect(await screen.findByText(/No matching sessions in Priority/i)).toBeVisible();
    expect(screen.queryByTestId("session-list-skeleton")).toBeNull();
  });

  it("Should preserve explicit 403 denial alongside 503 failure with zero healthy responses, show no empty state, and retry only the retryable source", async () => {
    const user = userEvent.setup();
    const localUrgent = { ...makeSession("s-lu-1", "Local Urgent"), label_root_id: "s-lu-1" };
    const omarchyUrgent = {
      ...makeSession("s-ou-1", "Omarchy Urgent"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "s-ou-1",
    };

    let omarchyMode: "error" | "ok" = "error";
    let localCalls = 0;
    let omarchyCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        localCalls += 1;
        throw Object.assign(new Error("403 scope denied"), {
          status: 403,
          code: "remote_scope_denied",
        });
      }
      omarchyCalls += 1;
      if (omarchyMode === "error") {
        throw new Error("503 temporary head outage");
      }
      if (req.limit === 1 && !req.label_bucket) {
        return makePage([omarchyUrgent], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 1 }),
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      return makePage([omarchyUrgent], {
        label_catalog_revision: "c7",
        label_buckets: omarchyBuckets({ urgent: 1 }),
      });
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: {},
    });

    // Mixed 403 + 503 with zero healthy responses must NOT collapse into generic GroupLoadFailure
    // or show a misleading empty state; both explicit denial and retryable failure render.
    const deniedNote = await screen.findByTestId("session-sidebar-label-head-denied");
    expect(deniedNote).toHaveTextContent(/Access to sessions on This computer was denied/i);
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    expect(screen.queryByText(/No matching sessions/i)).not.toBeInTheDocument();
    const retryBtn = screen.getByRole("button", { name: "Retry" });

    const localCallsBeforeRetry = localCalls;
    const omarchyCallsBeforeRetry = omarchyCalls;
    omarchyMode = "ok";
    await user.click(retryBtn);

    // Retry must refetch ONLY the retryable 503 source and send zero requests to the 403 denied source.
    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "1"
      );
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-ou-1")
      ).toBeInTheDocument();
    });
    expect(localCalls).toBe(localCallsBeforeRetry);
    expect(omarchyCalls).toBeGreaterThan(omarchyCallsBeforeRetry);
    expect(screen.getByTestId("session-sidebar-label-head-denied")).toHaveTextContent(
      /Access to sessions on This computer was denied/i
    );
    expect(screen.getByTestId("session-sidebar-label-head-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: This computer"
    );
    expect(within(urgentSection).queryByTestId(localUrgent.id)).not.toBeInTheDocument();
  });

  it("Should render explicit denial notes with no Retry button and no misleading empty state when all heads are denied", async () => {
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => {
      throw Object.assign(new Error("403 forbidden"), {
        status: 403,
        code: "session_label_forbidden",
      });
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: {},
    });

    const deniedNotes = await screen.findAllByTestId("session-sidebar-label-head-denied");
    expect(deniedNotes).toHaveLength(2);
    expect(deniedNotes[0]).toHaveTextContent(/Access to sessions on This computer was denied/i);
    expect(deniedNotes[1]).toHaveTextContent(/Access to sessions on omarchy was denied/i);
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    expect(screen.queryByText(/No matching sessions/i)).not.toBeInTheDocument();
  });

  it("Should reject Together heads omitting an active catalog label ID without transmitting expected IDs, preserve healthy siblings, skip section queries, and recover on scoped Retry", async () => {
    const user = userEvent.setup();
    const localUrgent = makeSession("s-lu-1", "Local Urgent");
    const omarchyUrgent = {
      ...makeSession("s-ou-1", "Omarchy Urgent"),
      computerId: "cmp_omarchy",
      profile_name: "default",
    };

    let omarchyMode: "omitted-active" | "complete" = "omitted-active";
    let localHeadCalls = 0;
    let omarchyHeadCalls = 0;
    const omarchySectionRequests: SessionListFilters[] = [];
    const seenHeadKeys: string[][] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (req.limit === 1 && !req.label_bucket) {
        seenHeadKeys.push(Object.keys(req));
        if (cid === LOCAL_COMPUTER_ID) {
          localHeadCalls += 1;
          return makePage([localUrgent], {
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-normal", total: 0 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        omarchyHeadCalls += 1;
        if (omarchyMode === "omitted-active") {
          // Valid shape + null bucket, but omits active IDs `ol-high` and `ol-low` from OMARCHY_CATALOG.
          return makePage([omarchyUrgent], {
            label_catalog_revision: "c7",
            label_buckets: [
              { label_id: "ol-urgent", total: 2 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
          });
        }
        return makePage([omarchyUrgent], {
          label_catalog_revision: "c7",
          label_buckets: [
            { label_id: "ol-high", total: 0 },
            { label_id: "ol-urgent", total: 2 },
            { label_id: "ol-low", total: 0 },
            {
              label_id: "ol-legacy",
              total: 1,
              archived_label: {
                id: "ol-legacy",
                name: "Old Sev0",
                name_key: "old sev0",
                color: "#991B1B",
                group_id: "og-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }
      if (cid === "cmp_omarchy") {
        omarchySectionRequests.push(req);
        return makePage([omarchyUrgent], {
          label_catalog_revision: "c7",
          label_buckets: [
            { label_id: "ol-high", total: 0 },
            { label_id: "ol-urgent", total: 2 },
            { label_id: "ol-low", total: 0 },
            { label_id: null, total: 0 },
          ],
        });
      }
      return makePage([localUrgent], {
        label_catalog_revision: "c3",
        label_buckets: [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
      });
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: {
        [sessionLabelFoldKey("list", GROUP_REF, "cmp_omarchy:default:ol-legacy")]: true,
      },
    });

    // Healthy sibling stays visible with exact count 1, while omarchy is classified unavailable.
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "1"
      );
      expect(screen.getByTestId("session-sidebar-label-head-uncounted")).toHaveTextContent(
        "Partial counts · Not counted: omarchy"
      );
    });
    expect(await screen.findByTestId("session-sidebar-session-s-lu-1")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-s-ou-1")).not.toBeInTheDocument();
    expect(omarchySectionRequests).toEqual([]);
    // Never transmits expected active label IDs on the wire.
    for (const keys of seenHeadKeys) {
      expect(keys.some(key => key.includes("expected"))).toBe(false);
    }

    const localCallsBeforeRetry = localHeadCalls;
    const omarchyCallsBeforeRetry = omarchyHeadCalls;
    omarchyMode = "complete";
    await user.click(screen.getByRole("button", { name: "Retry" }));

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "3"
      );
      expect(screen.getByTestId("session-sidebar-label-section-count-ol-legacy")).toHaveTextContent(
        "1"
      );
      expect(screen.queryByTestId("session-sidebar-label-head-uncounted")).not.toBeInTheDocument();
    });
    expect(localHeadCalls).toBe(localCallsBeforeRetry);
    expect(omarchyHeadCalls).toBeGreaterThan(omarchyCallsBeforeRetry);
  });

  it("Should classify missing-axis Together heads with unknown page.total as unavailable instead of inferring zero, while keeping explicit zero and real totals intact", async () => {
    const user = userEvent.setup();
    const plainCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };
    const localUrgent = makeSession("s-lu-1", "Local Urgent");
    const plainRoot = {
      ...makeSession("s-p1", "Plain Root"),
      computerId: "cmp_plain",
    };

    let plainMode: "unknown-total" | "explicit-zero" | "real-total" = "unknown-total";
    let localHeadCalls = 0;
    const plainSectionRequests: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (req.limit === 1 && !req.label_bucket) {
        if (cid === LOCAL_COMPUTER_ID) {
          localHeadCalls += 1;
          return makePage([localUrgent], {
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-normal", total: 0 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (plainMode === "unknown-total") {
          return {
            sessions: [],
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, unit: "thread" },
          };
        }
        if (plainMode === "explicit-zero") {
          return makePage([], {
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0 },
          });
        }
        return makePage([plainRoot], {
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (cid === "cmp_plain") {
        plainSectionRequests.push(req);
        return makePage([plainRoot], { label_catalog_revision: "c1" });
      }
      return makePage([localUrgent], {
        label_catalog_revision: "c3",
        label_buckets: [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
      });
    });

    const { client } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_plain", name: "plain-box" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, plainCatalog]),
      folds: {
        [sessionLabelFoldKey("list", GROUP_REF, null)]: true,
      },
    });

    // Unknown missing-axis total classifies plain-box as unavailable and never queries its sections.
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "1"
      );
      expect(screen.getByTestId("session-sidebar-label-head-uncounted")).toHaveTextContent(
        "Partial counts · Not counted: plain-box"
      );
    });
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
    expect(plainSectionRequests).toEqual([]);

    // Scoped Retry returning explicit total: 0 recovers cleanly as healthy zero (no phantom No Priority).
    const localCallsBeforeRetry = localHeadCalls;
    plainMode = "explicit-zero";
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => {
      expect(screen.queryByTestId("session-sidebar-label-head-uncounted")).not.toBeInTheDocument();
    });
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
    expect(localHeadCalls).toBe(localCallsBeforeRetry);

    // Real nonnegative total: 2 populates No Priority with exact count 2.
    plainMode = "real-total";
    await client.invalidateQueries();
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");
    });
  });

  it("Should drop unavailable profile rows and header/aria totals on Urgent page-2 503 after head success, preserve High and lazy Normal, and recover from page 1 on Retry", async () => {
    const user = userEvent.setup();
    const localUrgent1 = {
      ...makeSession("s-lu-1", "Local Urgent 1"),
      created_at: "2026-04-17T15:10:00Z",
      updated_at: "2026-04-17T15:10:00Z",
    };
    const localUrgent2 = {
      ...makeSession("s-lu-2", "Local Urgent 2"),
      created_at: "2026-04-17T15:09:00Z",
      updated_at: "2026-04-17T15:09:00Z",
    };
    const omarchyUrgent1 = {
      ...makeSession("s-ou-1", "Omarchy Urgent 1"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-04-17T15:11:00Z",
      updated_at: "2026-04-17T15:11:00Z",
    };
    const omarchyUrgent2 = {
      ...makeSession("s-ou-2", "Omarchy Urgent 2"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-04-17T15:08:00Z",
      updated_at: "2026-04-17T15:08:00Z",
    };
    const localHigh1 = {
      ...makeSession("s-lh-1", "Local High 1"),
      created_at: "2026-04-17T15:07:00Z",
      updated_at: "2026-04-17T15:07:00Z",
    };
    const omarchyHigh1 = {
      ...makeSession("s-oh-1", "Omarchy High 1"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-04-17T15:06:00Z",
      updated_at: "2026-04-17T15:06:00Z",
    };

    let omarchyPage2Mode: "ok" | "error" = "error";
    const bucketRequests: Array<{ computerId: string; filters: SessionsQuery }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;

      if (req.limit === 1 && !req.label_bucket && req.skip_total === false) {
        if (cid === LOCAL_COMPUTER_ID) {
          return makePage([localUrgent1], {
            label_catalog_revision: "c3",
            label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
            page: { has_more: true, limit: 1, total: 4, working: 0, needs_you: 0 },
          });
        }
        return makePage([omarchyUrgent1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
          page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }

      bucketRequests.push({ computerId: cid, filters: req });

      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-urgent") {
        return makePage([localUrgent1, localUrgent2], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
        });
      }
      if (cid === "cmp_omarchy" && req.label_bucket === "ol-urgent") {
        if (!req.cursor) {
          return makePage([omarchyUrgent1], {
            label_catalog_revision: "c7",
            label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
            page: {
              has_more: true,
              next_cursor: "cur-ou-2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          });
        }
        if (omarchyPage2Mode === "error") {
          throw new Error("503 transient page-2 outage");
        }
        return makePage([omarchyUrgent2], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
        });
      }
      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-high") {
        return makePage([localHigh1], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
        });
      }
      if (cid === "cmp_omarchy" && req.label_bucket === "ol-high") {
        return makePage([omarchyHigh1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
        });
      }
      return makePage([]);
    });

    const normalFoldKey = sessionLabelFoldKey(
      "list",
      GROUP_REF,
      `${LOCAL_COMPUTER_ID}:default:ll-normal`
    );
    const { client } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: { [normalFoldKey]: true },
      statefulFolds: true,
    });

    // Before failure: both Urgent (4) and High (2) show full totals & accessible names; Normal stays lazy.
    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    const highSection = await screen.findByTestId("session-sidebar-label-section-ll-high");
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "4"
      );
      expect(within(urgentSection).getByRole("button", { name: "Urgent, 4" })).toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-ou-1")
      ).toBeInTheDocument();
      expect(within(highSection).getByRole("button", { name: "High, 2" })).toBeInTheDocument();
      expect(within(highSection).getByTestId("session-sidebar-session-s-oh-1")).toBeInTheDocument();
    });
    expect(bucketRequests.some(r => r.filters.label_bucket === "ll-normal")).toBe(false);

    // Trigger page 2 on Urgent where omarchy returns 503:
    // Urgent drops omarchy's count (4 -> 2), updates aria-label, removes stale s-ou-1, keeps local rows & High.
    await user.click(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-remote-load-more")
    );
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "2"
      );
      expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toBeInTheDocument();
      expect(
        within(urgentSection).queryByTestId("session-sidebar-session-s-ou-1")
      ).not.toBeInTheDocument();
    });
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-lu-1")).toBeInTheDocument();
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-lu-2")).toBeInTheDocument();
    expect(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-uncounted")
    ).toHaveTextContent(/Partial counts · Not counted: omarchy/i);
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-high")).toHaveTextContent(
      "2"
    );
    expect(within(highSection).getByRole("button", { name: "High, 2" })).toBeInTheDocument();
    expect(within(highSection).getByTestId("session-sidebar-session-s-oh-1")).toBeInTheDocument();

    // Collapsing Urgent preserves healthy total=2 & aria-label without fetching, and manual
    // setQueryData on the failed head while folded cannot restore total=4.
    const callsBeforeFold = bucketRequests.length;
    await user.click(within(urgentSection).getByRole("button", { name: "Urgent, 2" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    expect(bucketRequests.length).toBe(callsBeforeFold);

    const omarchyUrgentHeadQuery = client
      .getQueryCache()
      .getAll()
      .find(q => {
        const key = q.queryKey;
        const filters = key[key.length - 2] as SessionsQuery | undefined;
        return key[key.length - 1] === "first-page" && filters?.label_bucket === "ol-urgent";
      });
    expect(omarchyUrgentHeadQuery).toBeDefined();
    act(() => {
      client.setQueryData(
        omarchyUrgentHeadQuery!.queryKey,
        makePage([omarchyUrgent1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
          page: {
            has_more: true,
            next_cursor: "cur-ou-2",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        })
      );
    });
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toBeInTheDocument();

    // Reopening Urgent keeps total=2, keeps stale s-ou-1 hidden, and keeps Retry available without refetching.
    await user.click(within(urgentSection).getByRole("button", { name: "Urgent, 2" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toHaveAttribute(
      "aria-expanded",
      "true"
    );
    expect(
      within(urgentSection).queryByTestId("session-sidebar-session-s-ou-1")
    ).not.toBeInTheDocument();
    expect(bucketRequests.length).toBe(callsBeforeFold);

    // Retry rebuilds omarchy from page 1 (cursor undefined, no failed cursor replay) and restores total=4.
    const countBeforeRetry = bucketRequests.length;
    omarchyPage2Mode = "ok";
    await user.click(within(urgentSection).getByRole("button", { name: "Retry" }));
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "4"
      );
      expect(within(urgentSection).getByRole("button", { name: "Urgent, 4" })).toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-ou-1")
      ).toBeInTheDocument();
    });
    const retryCalls = bucketRequests
      .slice(countBeforeRetry)
      .filter(r => r.computerId === "cmp_omarchy" && r.filters.label_bucket === "ol-urgent");
    expect(retryCalls.length).toBeGreaterThanOrEqual(1);
    expect(retryCalls.every(r => !r.filters.cursor)).toBe(true);
    expect(
      within(urgentSection).queryByTestId("session-sidebar-label-section-ll-urgent-uncounted")
    ).not.toBeInTheDocument();
    expect(bucketRequests.some(r => r.filters.label_bucket === "ll-normal")).toBe(false);
  });

  it("Should drop denied profile rows and header/aria totals on Urgent 403 after success, render denial without Retry, and preserve High and lazy Normal", async () => {
    const user = userEvent.setup();
    const localUrgent1 = {
      ...makeSession("s-lu-1", "Local Urgent 1"),
      created_at: "2026-04-17T15:10:00Z",
      updated_at: "2026-04-17T15:10:00Z",
    };
    const localUrgent2 = {
      ...makeSession("s-lu-2", "Local Urgent 2"),
      created_at: "2026-04-17T15:09:00Z",
      updated_at: "2026-04-17T15:09:00Z",
    };
    const omarchyUrgent1 = {
      ...makeSession("s-ou-1", "Omarchy Urgent 1"),
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-04-17T15:11:00Z",
      updated_at: "2026-04-17T15:11:00Z",
    };
    const localHigh1 = makeSession("s-lh-1", "Local High 1");
    const omarchyHigh1 = {
      ...makeSession("s-oh-1", "Omarchy High 1"),
      computerId: "cmp_omarchy",
      profile_name: "default",
    };

    const bucketRequests: Array<{ computerId: string; filters: SessionsQuery }> = [];
    let omarchyUrgentDenied = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;

      if (req.limit === 1 && !req.label_bucket && req.skip_total === false) {
        if (cid === LOCAL_COMPUTER_ID) {
          return makePage([localUrgent1], {
            label_catalog_revision: "c3",
            label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
            page: { has_more: true, limit: 1, total: 4, working: 0, needs_you: 0 },
          });
        }
        return makePage([omarchyUrgent1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
          page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }

      bucketRequests.push({ computerId: cid, filters: req });

      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-urgent") {
        return makePage([localUrgent1, localUrgent2], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
        });
      }
      if (cid === "cmp_omarchy" && req.label_bucket === "ol-urgent") {
        if (!req.cursor && !omarchyUrgentDenied) {
          return makePage([omarchyUrgent1], {
            label_catalog_revision: "c7",
            label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
            page: {
              has_more: true,
              next_cursor: "cur-ou-2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          });
        }
        omarchyUrgentDenied = true;
        throw Object.assign(new Error("403 label forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-high") {
        return makePage([localHigh1], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets({ urgent: 2, high: 1, normal: 1 }),
        });
      }
      if (cid === "cmp_omarchy" && req.label_bucket === "ol-high") {
        return makePage([omarchyHigh1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
        });
      }
      return makePage([]);
    });

    const normalFoldKey = sessionLabelFoldKey(
      "list",
      GROUP_REF,
      `${LOCAL_COMPUTER_ID}:default:ll-normal`
    );
    const { client, rerenderWith } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: { [normalFoldKey]: true },
      statefulFolds: true,
    });

    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    const highSection = await screen.findByTestId("session-sidebar-label-section-ll-high");
    await waitFor(() => {
      expect(within(urgentSection).getByRole("button", { name: "Urgent, 4" })).toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-session-s-ou-1")
      ).toBeInTheDocument();
    });

    // Advance Urgent page 2 -> 403 denial drops stale omarchy row and count (4 -> 2), renders denial without Retry.
    await user.click(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-remote-load-more")
    );
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "2"
      );
      expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toBeInTheDocument();
      expect(
        within(urgentSection).queryByTestId("session-sidebar-session-s-ou-1")
      ).not.toBeInTheDocument();
      expect(
        within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-denied")
      ).toHaveTextContent(/Access to sessions on omarchy was denied/i);
    });
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-lu-1")).toBeInTheDocument();
    expect(within(urgentSection).getByTestId("session-sidebar-session-s-lu-2")).toBeInTheDocument();
    expect(within(urgentSection).queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-uncounted")
    ).toHaveTextContent(/Partial counts · Not counted: omarchy/i);
    expect(within(highSection).getByRole("button", { name: "High, 2" })).toBeInTheDocument();
    expect(within(highSection).getByTestId("session-sidebar-session-s-oh-1")).toBeInTheDocument();
    expect(bucketRequests.some(r => r.filters.label_bucket === "ll-normal")).toBe(false);

    // Collapsing Urgent must NOT count the denied profile again or fetch anything.
    const callsBeforeFold = bucketRequests.length;
    await user.click(within(urgentSection).getByRole("button", { name: "Urgent, 2" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(within(urgentSection).getByRole("button", { name: "Urgent, 2" })).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    expect(bucketRequests.length).toBe(callsBeforeFold);

    // Manual setQueryData on the denied head while folded must NOT restore the denied count.
    const omarchyUrgentHeadQuery = client
      .getQueryCache()
      .getAll()
      .find(q => {
        const key = q.queryKey;
        const filters = key[key.length - 2] as SessionsQuery | undefined;
        return key[key.length - 1] === "first-page" && filters?.label_bucket === "ol-urgent";
      });
    expect(omarchyUrgentHeadQuery).toBeDefined();
    act(() => {
      client.setQueryData(
        omarchyUrgentHeadQuery!.queryKey,
        makePage([omarchyUrgent1], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 2, high: 1 }),
          page: {
            has_more: true,
            next_cursor: "cur-ou-2",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        })
      );
    });
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );

    // Reopening Urgent preserves total=2, keeps s-ou-1 hidden, and keeps denial without Retry.
    await user.click(within(urgentSection).getByRole("button", { name: "Urgent, 2" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(
      within(urgentSection).queryByTestId("session-sidebar-session-s-ou-1")
    ).not.toBeInTheDocument();
    expect(
      within(urgentSection).getByTestId("session-sidebar-label-section-ll-urgent-denied")
    ).toHaveTextContent(/Access to sessions on omarchy was denied/i);
    expect(within(urgentSection).queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

    // Collapsing again and changing sort keeps the 403-denied selector blocked across sorts
    // without restoring the denied profile's count or fetching the folded Urgent section.
    await user.click(within(urgentSection).getByRole("button", { name: "Urgent, 2" }));
    const callsBeforeSortChange = bucketRequests.length;
    rerenderWith({ sort: "last_activity" });
    await waitFor(() => {
      const updatedUrgent = screen.getByTestId("session-sidebar-label-section-ll-urgent");
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "2"
      );
      expect(within(updatedUrgent).getByRole("button", { name: "Urgent, 2" })).toHaveAttribute(
        "aria-expanded",
        "false"
      );
    });
    expect(
      bucketRequests
        .slice(callsBeforeSortChange)
        .some(r => r.filters.label_bucket === "ll-urgent" || r.filters.label_bucket === "ol-urgent")
    ).toBe(false);
    expect(bucketRequests.some(r => r.filters.label_bucket === "ll-normal")).toBe(false);
  });

  it("Should prioritize 403 head denial over stale invalid cached data so retryAllHeads never retries a denied source", async () => {
    const user = userEvent.setup();
    const omarchyUrgent = {
      ...makeSession("s-ou-1", "Omarchy Urgent"),
      computerId: "cmp_omarchy",
      profile_name: "default",
    };

    let localMode: "invalid-cached" | "403" = "invalid-cached";
    let omarchyMode: "invalid" | "ok" = "invalid";
    let localHeadCalls = 0;
    let omarchyHeadCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (req.limit === 1 && !req.label_bucket) {
        if (cid === LOCAL_COMPUTER_ID) {
          localHeadCalls += 1;
          if (localMode === "403") {
            throw Object.assign(new Error("403 forbidden"), {
              status: 403,
              code: "session_label_forbidden",
            });
          }
          // Seed invalid cached head (omits active IDs ll-high & ll-normal).
          return makePage([], {
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        omarchyHeadCalls += 1;
        if (omarchyMode === "invalid") {
          return makePage([], {
            label_catalog_revision: "c7",
            label_buckets: [
              { label_id: "ol-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        return makePage([omarchyUrgent], {
          label_catalog_revision: "c7",
          label_buckets: omarchyBuckets({ urgent: 1 }),
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      return makePage([omarchyUrgent], {
        label_catalog_revision: "c7",
        label_buckets: omarchyBuckets({ urgent: 1 }),
      });
    });

    const { client } = renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      folds: {},
    });

    // Initially both heads have invalid cached data -> allHeadsFailed Retry renders.
    await screen.findByTestId("session-sidebar-label-groups-retry");

    // Local now fails with 403 while retaining its invalid cached head data in TanStack cache!
    localMode = "403";
    await act(async () => {
      await client.invalidateQueries();
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-head-denied")).toHaveTextContent(
        /Access to sessions on This computer was denied/i
      );
    });
    const localCallsBeforeRetry = localHeadCalls;
    const omarchyCallsBeforeRetry = omarchyHeadCalls;

    omarchyMode = "ok";
    await user.click(screen.getByRole("button", { name: "Retry" }));

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
        "1"
      );
    });
    // 403 denial took priority over stale invalid cached data: ZERO retry calls reached local.
    expect(localHeadCalls).toBe(localCallsBeforeRetry);
    expect(omarchyHeadCalls).toBeGreaterThan(omarchyCallsBeforeRetry);
  });

  it("Should render a Multiple Needs me root in each assigned label section and select each copy independently", async () => {
    const user = userEvent.setup();
    const needsRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-needs",
      fallbackGroupName: "Needs me",
      fallbackGroupNameKey: "needs me",
      fallbackGroupMode: "multiple",
    };
    const label = (id: string, name: string, groupId: string, position: number) => ({
      id,
      name,
      name_key: name.toLowerCase(),
      color: "#3B82F6",
      group_id: groupId,
      position,
      archived: false,
    });
    const needsCatalog: SessionLabelSourceCatalog = {
      ...LOCAL_CATALOG,
      groups: [
        { id: "lg-needs", name: "Needs me", name_key: "needs me", mode: "multiple", position: 0 },
        { id: "lg-flags", name: "Flags", name_key: "flags", mode: "multiple", position: 1 },
      ],
      labels: [
        label("ll-approve", "Approve", "lg-needs", 0),
        label("ll-decide", "Decide", "lg-needs", 1),
        label("ll-feedback", "Feedback", "lg-needs", 2),
        label("ll-test", "Test", "lg-needs", 3),
        label("ll-reference", "Reference", "lg-flags", 0),
        label("ll-focus", "Focus", "lg-flags", 1),
      ],
    };
    const shared = makeSession("s-shared", "Shared Root");
    // Overlapping buckets: the shared root counts in Approve and in Decide.
    const buckets = [
      { label_id: "ll-approve", total: 1 },
      { label_id: "ll-decide", total: 1 },
      { label_id: "ll-feedback", total: 0 },
      { label_id: "ll-test", total: 0 },
      { label_id: null, total: 0 },
    ];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      const rows =
        !req.label_bucket || req.label_bucket === "ll-approve" || req.label_bucket === "ll-decide"
          ? [shared]
          : [];
      return makePage(rows, {
        label_catalog_revision: "c3",
        label_buckets: buckets,
        page: { has_more: false, limit: req.limit ?? 50, total: 1, working: 0, needs_you: 0 },
      });
    });

    renderMultiBody({
      sources: [makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" })],
      labelSources: makeLabelSources([needsCatalog]),
      labelGroupBy: needsRef,
    });

    const approve = await screen.findByTestId("session-sidebar-label-section-ll-approve");
    const decide = screen.getByTestId("session-sidebar-label-section-ll-decide");
    const approveCopy = await within(approve).findByRole("checkbox", {
      name: "Select Shared Root",
    });
    const decideCopy = await within(decide).findByRole("checkbox", { name: "Select Shared Root" });
    expect(
      screen.queryByTestId("session-sidebar-label-section-ll-feedback")
    ).not.toBeInTheDocument();

    await user.click(approveCopy);
    await waitFor(() => expect(approveCopy).toBeChecked());
    expect(decideCopy).not.toBeChecked();

    await user.click(decideCopy);
    await waitFor(() => expect(decideCopy).toBeChecked());
    expect(approveCopy).toBeChecked();
  });

  // F-008: the daemon refuses `pinned=only` with the thread view, so a grouped Pinned read pages
  // rows on every computer, and the label contract checks the rows it asked for.
  it("Should render Pinned Together label sections from row pages when the daemon refuses threads with pinned=only", async () => {
    const localUrgent = makeSession("s-lu-pin", "Local Pinned Urgent");
    const remoteUrgent = makeSession("s-ru-pin", "Remote Pinned Urgent");
    const wire: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = normalizeSessionListFilters((filters ?? {}) as SessionListFilters);
      wire.push(req);
      if (req.pinned === "only" && (req.label_view === "threads" || req.sort === "label")) {
        throw new Error("pinned=only cannot be combined with label_view=threads or sort=label");
      }
      const local = (computerId ?? LOCAL_COMPUTER_ID) === LOCAL_COMPUTER_ID;
      return makePage([local ? localUrgent : remoteUrgent], {
        label_catalog_revision: local ? "c3" : "c7",
        label_buckets: local ? localBuckets({ urgent: 1 }) : omarchyBuckets({ urgent: 1 }),
        page: { has_more: false, limit: req.limit ?? 50, total: 1, unit: undefined },
      });
    });

    renderMultiBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      shelf: "pinned",
    });

    const sections = await screen.findByTestId("session-sidebar-together-label-sections");
    await waitFor(() =>
      expect(
        [...sections.querySelectorAll("section[data-label-bucket-name]")].map(node =>
          node.getAttribute("data-label-bucket-name")
        )
      ).toEqual(["Urgent"])
    );
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    expect(wire.length).toBeGreaterThan(0);
    for (const req of wire) {
      expect(req).toMatchObject({ pinned: "only", label_view: "rows" });
    }
  });
});
