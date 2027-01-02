// Suite: Multi-profile single-computer List label section head validation
// Invariant: MultiProfileLabelSectionsBody validates every per-profile List head against its
//            owning catalog (requiring every active group label ID + null bucket without sending
//            expected IDs on wire, and requiring a real non-negative safe integer page.total on
//            missing-axis profiles), preserves healthy sibling profiles, classifies invalid heads
//            as unavailable with scoped Retry, never infers zero or queries sections for an
//            unavailable profile, and preserves explicit zero, real totals, and archived buckets.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { normalizeSessionListFilters } from "../../lib/session-list-query";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionListFilters } from "../../types";
import type { SessionListSingleBodyProps } from "../session-list/session-list-body";
import { MultiProfileLabelSectionsBody } from "../session-list/session-list-multi-profile-label-sections";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

const EMPTY_SET = new Set<string>();
const GROUP_REF = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single" as const,
};

function makeSession(id: string, name: string, profileName: string) {
  return {
    ...primarySessionFixture,
    id,
    name,
    profile_name: profileName,
    label_root_id: id,
  };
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
      unit: "thread",
      working: 0,
      needs_you: 0,
      ...pageOverrides,
    },
    ...rest,
  };
}

function makeSources(catalogs: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  return {
    sources: catalogs,
    bySourceKey: new Map(
      catalogs.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
    ),
    facets: buildSharedLabelFacets(catalogs),
    isLoading: false,
    hasAnySupportedSource: catalogs.some(src => src.status === "ok"),
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

const FOLDERS_STUB = {
  folders: [],
  byId: new Map(),
  move: vi.fn(),
  moveSessions: vi.fn(),
  reorder: vi.fn(),
  reorderSessions: vi.fn(),
  create: vi.fn(),
  rename: vi.fn(),
  remove: vi.fn(),
  dialog: null,
  setDialog: vi.fn(),
} as unknown as SessionListSingleBodyProps["folders"];

function renderMultiProfileBody(
  sources: SessionLabelSourcesModel,
  groupRef = GROUP_REF,
  shelf: "active" | "pinned" = "active"
) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const facet = sources.facets.find(
    item =>
      item.anchor?.computerId === groupRef.computerId &&
      item.anchor?.profileId === groupRef.profileId &&
      item.anchor?.id === groupRef.id
  );
  const view = sessionListViewFixture({
    aggregate: true,
    sort: "created",
    shelf,
    groupFilters: { pinned: shelf === "pinned" ? "only" : "exclude" },
    labelView: {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: groupRef,
    },
    labelSources: sources,
  });
  const props: SessionListSingleBodyProps = {
    view,
    threads: [],
    folders: FOLDERS_STUB,
    pinnedSection: null,
    filtering: false,
    normalizedFilter: "",
    collapsedThreads: EMPTY_SET,
    subagentThreads: new Map(),
    onThreadBranchChange: vi.fn(),
    onSelectSession: vi.fn(),
    onNewSession: vi.fn(),
    onProjectFolderDialog: vi.fn(),
    sessionActions: sessionLifecycleActionsFixture(),
    testIdPrefix: "session-sidebar",
  };
  const rendered = render(
    <QueryClientProvider client={client}>
      <MultiProfileLabelSectionsBody
        props={props}
        dataScope={{ kind: "all" }}
        computerId={LOCAL_COMPUTER_ID}
        groupRef={groupRef}
        labelSources={sources}
        facet={facet}
        containerClass="flex flex-col"
      />
    </QueryClientProvider>
  );
  return { ...rendered, client };
}

describe("MultiProfileLabelSectionsBody catalog-aware head validation", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should reject a profile head omitting an active label ID without sending expected IDs, keep healthy sibling visible, skip section queries, and recover on scoped Retry", async () => {
    const user = userEvent.setup();
    const defaultCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      status: "ok",
      groups: [],
      labels: [],
    };
    const workCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      profileName: "Work",
      revision: "c5",
      status: "ok",
      groups: [
        { id: "wg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "wl-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "wg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "wl-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "wg-prio",
          position: 1,
          archived: false,
        },
      ],
    };
    const workGroupRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "wg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };

    const defaultPlain = makeSession("s-def-p1", "Default Plain", "default");
    const workUrgent = makeSession("s-wrk-u1", "Work Urgent", "work");
    const workArchived = makeSession("s-wrk-arch", "Work Legacy", "work");

    let workMode: "omitted-active" | "complete" = "omitted-active";
    let defaultHeadCalls = 0;
    let workHeadCalls = 0;
    const workSectionCalls: SessionListFilters[] = [];
    const seenHeadKeys: string[][] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.label_bucket) {
        seenHeadKeys.push(Object.keys(req));
        if (req.profile === "default") {
          defaultHeadCalls += 1;
          return makePage([defaultPlain], {
            label_catalog_revision: "c3",
            page: { has_more: false, limit: 1, total: 1, unit: "thread" },
          });
        }
        workHeadCalls += 1;
        if (workMode === "omitted-active") {
          // Valid shape + null bucket, but omits active ID `wl-high` from workCatalog.
          return makePage([workUrgent], {
            label_catalog_revision: "c5",
            label_buckets: [
              { label_id: "wl-urgent", total: 2 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 2, unit: "thread" },
          });
        }
        return makePage([workUrgent], {
          label_catalog_revision: "c5",
          label_buckets: [
            { label_id: "wl-urgent", total: 2 },
            { label_id: "wl-high", total: 0 },
            {
              label_id: "wl-legacy",
              total: 1,
              archived_label: {
                id: "wl-legacy",
                name: "Old Sev0",
                name_key: "old sev0",
                color: "#991B1B",
                group_id: "wg-prio",
                position: 2,
                archived: true,
              },
            },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 3, unit: "thread" },
        });
      }
      if (req.profile === "work") {
        workSectionCalls.push(req);
        const workBuckets = [
          { label_id: "wl-urgent", total: 2 },
          { label_id: "wl-high", total: 0 },
          {
            label_id: "wl-legacy",
            total: 1,
            archived_label: {
              id: "wl-legacy",
              name: "Old Sev0",
              name_key: "old sev0",
              color: "#991B1B",
              group_id: "wg-prio",
              position: 2,
              archived: true,
            },
          },
          { label_id: null, total: 0 },
        ];
        if (req.label_bucket === "wl-legacy") {
          return makePage([workArchived], {
            label_catalog_revision: "c5",
            label_buckets: workBuckets,
            page: { has_more: false, limit: 50, total: 1, unit: "thread" },
          });
        }
        return makePage([workUrgent], {
          label_catalog_revision: "c5",
          label_buckets: workBuckets,
          page: { has_more: false, limit: 50, total: 2, unit: "thread" },
        });
      }
      return makePage([defaultPlain], {
        label_catalog_revision: "c3",
        page: { has_more: false, limit: 50, total: 1, unit: "thread" },
      });
    });

    renderMultiProfileBody(makeSources([defaultCatalog, workCatalog]), workGroupRef);

    // Healthy default sibling renders No Priority (1), while work is unavailable with Retry and zero section queries.
    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    expect(noneSection).toHaveTextContent("No Priority1");
    expect(await screen.findByTestId("session-sidebar-label-groups-retry")).toBeInTheDocument();
    expect(
      await within(noneSection).findByTestId("session-sidebar-session-s-def-p1")
    ).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-section-wl-urgent")).not.toBeInTheDocument();
    expect(workSectionCalls).toEqual([]);
    for (const keys of seenHeadKeys) {
      expect(keys.some(key => key.includes("expected"))).toBe(false);
    }

    // Scoped Retry refetches ONLY work (zero refetch on healthy default) and surfaces active + archived buckets.
    const defaultBeforeRetry = defaultHeadCalls;
    const workBeforeRetry = workHeadCalls;
    workMode = "complete";
    await user.click(screen.getByTestId("session-sidebar-label-groups-retry"));

    await waitFor(() => {
      expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-label-section-wl-urgent")).toHaveTextContent(
        "Urgent2"
      );
      expect(screen.getByTestId("session-sidebar-label-section-wl-legacy")).toHaveTextContent(
        /Old Sev0.*Archived.*1/
      );
      expect(screen.getByTestId("session-sidebar-label-section-none")).toHaveTextContent(
        "No Priority1"
      );
    });
    expect(defaultHeadCalls).toBe(defaultBeforeRetry);
    expect(workHeadCalls).toBeGreaterThan(workBeforeRetry);
  });

  it("Should classify a missing-axis profile with unknown page.total as unavailable instead of inferring zero, while keeping explicit zero and real totals intact", async () => {
    const user = userEvent.setup();
    const defaultCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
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
      ],
    };
    const personalCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalRoot = makeSession("s-per-1", "Personal Root", "personal");

    let personalMode: "unknown-total" | "explicit-zero" | "real-total" = "unknown-total";
    let defaultHeadCalls = 0;
    const personalSectionCalls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.label_bucket) {
        if (req.profile === "default") {
          defaultHeadCalls += 1;
          return makePage([], {
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 0 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 0, unit: "thread" },
          });
        }
        if (personalMode === "unknown-total") {
          return {
            sessions: [],
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, unit: "thread" },
          };
        }
        if (personalMode === "explicit-zero") {
          return makePage([], {
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, total: 0, unit: "thread" },
          });
        }
        return makePage([personalRoot], {
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 1, total: 2, unit: "thread" },
        });
      }
      if (req.profile === "personal") {
        personalSectionCalls.push(req);
        return makePage([personalRoot], {
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 50, total: 2, unit: "thread" },
        });
      }
      return makePage([], { label_catalog_revision: "c3" });
    });

    const { client } = renderMultiProfileBody(makeSources([defaultCatalog, personalCatalog]));

    // Unknown missing-axis total shows Retry (NOT misleading empty state) and queries zero sections.
    expect(await screen.findByTestId("session-sidebar-label-groups-retry")).toBeInTheDocument();
    expect(screen.queryByText(/No matching sessions in Priority/i)).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
    expect(personalSectionCalls).toEqual([]);

    // Scoped Retry with explicit total: 0 resolves cleanly as healthy empty state without refetching default.
    const defaultBeforeRetry = defaultHeadCalls;
    personalMode = "explicit-zero";
    await user.click(screen.getByTestId("session-sidebar-label-groups-retry"));
    await waitFor(() => {
      expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
      expect(screen.getByText(/No matching sessions in Priority/i)).toBeInTheDocument();
    });
    expect(defaultHeadCalls).toBe(defaultBeforeRetry);

    // Real nonnegative total: 2 renders No Priority with exact total 2.
    personalMode = "real-total";
    await client.invalidateQueries();
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-label-section-none")).toHaveTextContent(
        "No Priority2"
      );
    });
  });

  // F-008: the daemon refuses `pinned=only` with the thread view, so a grouped Pinned read pages
  // rows, and the label contract checks the rows it asked for.
  it("Should render Pinned label sections from row pages when the daemon refuses threads with pinned=only", async () => {
    const catalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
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
      ],
    };
    const pinnedUrgent = makeSession("s-pin-u1", "Pinned Urgent", "default");
    const wire: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = normalizeSessionListFilters((filters ?? {}) as SessionListFilters);
      wire.push(req);
      if (req.pinned === "only" && (req.label_view === "threads" || req.sort === "label")) {
        throw new Error("pinned=only cannot be combined with label_view=threads or sort=label");
      }
      return makePage(req.label_bucket === "ll-urgent" || req.limit === 1 ? [pinnedUrgent] : [], {
        label_catalog_revision: "c3",
        label_buckets: [
          { label_id: "ll-urgent", total: 1 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, limit: req.limit ?? 50, total: 1, unit: undefined },
      });
    });

    renderMultiProfileBody(makeSources([catalog]), GROUP_REF, "pinned");

    const urgent = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    expect(urgent).toHaveTextContent("Urgent1");
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    expect(wire.length).toBeGreaterThan(0);
    for (const req of wire) {
      expect(req).toMatchObject({ pinned: "only", label_view: "rows" });
    }
  });
});
