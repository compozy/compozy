// Suite: Label-grouped Session List sections — sort/group contract, exact server counts,
//        empty-section hiding, error recovery with retry, and per-section cursor paging (#61, #64).
// Invariant: Combining label sort with label grouping sends sort="label" on both head and section
//            reads; bucket totals come from server label_buckets / page.total (never limited page
//            lengths); collapsed sections preserve server counts; empty buckets stay hidden; head
//            and section read errors surface Retry instead of silent empty state.
//            A Multiple group renders a root once per assigned label; each copy has its own
//            selection key and the sections publish their rows to the selection in catalog order.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { sessionKeys } from "../../lib/query-keys";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelFoldKey,
} from "../../lib/session-labels-view-state";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import {
  sessionListGroupedRows,
  sessionListGroupRowsLogic,
} from "../../lib/session-list-group-rows";
import { sessionListOccurrenceRowKey } from "../../lib/session-list-label-occurrence";
import { parseSessionRowKey } from "../../lib/session-row-ref";
import { primarySessionFixture } from "../../mocks/fixtures";
import {
  sessionListCatalogFixture,
  sessionListViewFixture,
} from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionListFilters } from "../../types";
import { SessionListLabelSectionsBody } from "../session-list/session-list-label-sections";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

vi.mock("@/systems/workspace", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/workspace")>();
  return {
    ...actual,
    useActiveWorkspace: () => ({
      dataScope: { kind: "all" as const },
      registeredWorkspaces: [],
    }),
  };
});

let mockProfileScope: {
  params: { profile: string } | { all_profiles: true };
  key: string;
  aggregate: boolean;
  destination: string;
  scopeLabel: string;
} = {
  params: { profile: "default" },
  key: "profile:default",
  aggregate: false,
  destination: "default",
  scopeLabel: "default",
};

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => mockProfileScope,
  };
});

const GROUP_REF = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
const EMPTY_SET = new Set<string>();
const NO_FOLDERS = {
  folders: [],
  enabled: false,
  loading: false,
  dnd: {
    enabled: false,
    manual: false,
    reorderable: false,
    dragging: null,
    dropTarget: null,
    sessionRow: () => ({}),
    folderRow: () => ({}),
    unfolderedZone: () => ({}),
    clear: vi.fn(),
  },
  moveSession: vi.fn(),
  reorderFolders: vi.fn(),
  reorderSessions: vi.fn(),
  create: vi.fn(),
  rename: vi.fn(),
  remove: vi.fn(),
  dialog: null,
  setDialog: vi.fn(),
} as unknown as Parameters<typeof SessionListLabelSectionsBody>[0]["folders"];

function buildLabelSources(): SessionLabelSourcesModel {
  const source: SessionLabelSourceCatalog = {
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "default",
    revision: "c3",
    status: "ok",
    groups: [
      {
        id: "lg-prio",
        name: "Priority",
        name_key: "priority",
        mode: "single",
        position: 0,
      },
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
  const facets = buildSharedLabelFacets([source]);
  return {
    sources: [source],
    bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), source]]),
    facets,
    isLoading: false,
    hasAnySupportedSource: true,
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

const NEEDS_REF = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-needs" };

/** A Multiple `Needs me` group beside a Multiple `Flags` group on one source. */
function buildMultipleLabelSources(): SessionLabelSourcesModel {
  const label = (id: string, name: string, groupId: string, position: number) => ({
    id,
    name,
    name_key: name.toLowerCase(),
    color: "#3B82F6",
    group_id: groupId,
    position,
    archived: false,
  });
  const source: SessionLabelSourceCatalog = {
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "default",
    revision: "c3",
    status: "ok",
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
  return {
    sources: [source],
    bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), source]]),
    facets: buildSharedLabelFacets([source]),
    isLoading: false,
    hasAnySupportedSource: true,
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

function pageResponse(
  sessions: SessionCatalogPageResponse["sessions"],
  overrides: Partial<SessionCatalogPageResponse> = {}
): SessionCatalogPageResponse {
  return {
    sessions,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: 0,
      needs_you: 0,
    },
    ...overrides,
  };
}

function renderBody(
  overrides: Omit<Partial<Parameters<typeof SessionListLabelSectionsBody>[0]>, "view"> & {
    view?: Partial<Parameters<typeof SessionListLabelSectionsBody>[0]["view"]>;
  } = {}
) {
  const { view: viewOverrides, ...restOverrides } = overrides;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = sessionListViewFixture({
    sort: "created",
    groupBy: "project",
    allProjects: true,
    groupFilters: {
      pinned: "exclude",
      include_labels: true,
      label_sort_group: "lg-prio",
      label_group_by: "lg-prio",
      label_catalog_revision: "c3",
      label_view: "threads",
    },
    labelView: {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: GROUP_REF,
      groupBy: GROUP_REF,
    },
    labelSources: buildLabelSources(),
    ...viewOverrides,
  });

  const rendered = render(
    <QueryClientProvider client={client}>
      <SessionListLabelSectionsBody
        embedded={false}
        testIdPrefix="session-sidebar"
        pinnedSection={restOverrides.pinnedSection ?? null}
        threads={[]}
        folders={NO_FOLDERS}
        filtering={false}
        normalizedFilter=""
        collapsedThreads={EMPTY_SET}
        subagentThreads={{ has: () => false }}
        onThreadBranchChange={vi.fn()}
        onSelectSession={vi.fn()}
        onNewSession={vi.fn()}
        onProjectFolderDialog={vi.fn()}
        sessionActions={sessionLifecycleActionsFixture()}
        {...restOverrides}
        view={view}
      />
    </QueryClientProvider>
  );
  return { ...rendered, client, view };
}

function makeSession(id: string, name: string) {
  return { ...primarySessionFixture, id, name };
}

describe("SessionListLabelSectionsBody", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockProfileScope = {
      params: { profile: "default" },
      key: "profile:default",
      aggregate: false,
      destination: "default",
      scopeLabel: "default",
    };
  });

  it("Should send sort='label' on head and section reads, hide empty buckets, preserve exact server counts across collapsed sections and limited pages, and page via cursor", async () => {
    const user = userEvent.setup();
    const calls: (SessionListFilters & { cursor?: string })[] = [];
    const urgent1 = makeSession("sess-u1", "Urgent Root 1");
    const none1 = makeSession("sess-n1", "Unlabeled Root 1");
    const none2 = makeSession("sess-n2", "Unlabeled Root 2");
    const none3 = makeSession("sess-n3", "Unlabeled Root 3");

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (!req.label_bucket) {
        return pageResponse([urgent1], {
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 1 },
            { label_id: null, total: 3 },
          ],
          page: { has_more: true, limit: 1, total: 6, working: 0, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-urgent") {
        return pageResponse([urgent1], {
          page: {
            has_more: true,
            next_cursor: "cur-u2",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        });
      }
      if (req.label_bucket === "none") {
        if (req.cursor === "cur-none-2") {
          return pageResponse([none3], {
            page: { has_more: false, limit: 2, total: 3, working: 0, needs_you: 0 },
          });
        }
        return pageResponse([none1, none2], {
          page: {
            has_more: true,
            next_cursor: "cur-none-2",
            limit: 2,
            total: 3,
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([]);
    });

    // Fold Normal so we verify collapsed sections retain their exact server count (1, not 0).
    const normalFoldKey = sessionLabelFoldKey("list", GROUP_REF, "ll-normal");
    renderBody({
      view: {
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          sortGroup: GROUP_REF,
          groupBy: GROUP_REF,
          folds: { [normalFoldKey]: true },
        },
      },
    });

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-label-section-ll-urgent")).toBeInTheDocument()
    );

    // Empty High bucket (total=0) is hidden in List mode (_uiux.md §E).
    expect(screen.queryByTestId("session-sidebar-label-section-ll-high")).not.toBeInTheDocument();

    // Collapsed Normal section keeps exact server count (1), never falls back to 0.
    expect(screen.getByTestId("session-sidebar-label-section-ll-normal")).toHaveTextContent(
      "Normal1"
    );

    // Urgent has 1 row loaded on page 1, but displays exact server total (2).
    expect(screen.getByTestId("session-sidebar-label-section-ll-urgent")).toHaveTextContent(
      "Urgent2"
    );

    // No Priority has 2 of 3 rows loaded and shows exact server total (3) + Load more.
    await screen.findByTestId("session-sidebar-session-sess-u1");
    await screen.findByTestId("session-sidebar-session-sess-n1");
    const noneSection = screen.getByTestId("session-sidebar-label-section-none");
    expect(noneSection).toHaveTextContent("No Priority3");
    expect(screen.getByTestId("session-sidebar-session-sess-n2")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-sess-n3")).not.toBeInTheDocument();

    // Every single request sent sort="label" alongside label_sort_group (never omitted).
    expect(calls.length).toBeGreaterThanOrEqual(3);
    for (const req of calls) {
      expect(req.label_sort_group).toBe("lg-prio");
      expect(req.sort).toBe("label");
    }

    // Per-section Load more fetches cursor page and appends 3rd row.
    const loadMoreBtn = within(noneSection).getByRole("button", { name: "Load more" });
    await user.click(loadMoreBtn);
    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-session-sess-n3")).toBeInTheDocument()
    );
    expect(calls.some(c => c.label_bucket === "none" && c.cursor === "cur-none-2")).toBe(true);
  });

  it("Should render head and per-section Retry controls instead of silent empty state and recover on retry", async () => {
    const user = userEvent.setup();
    let headAttempts = 0;
    let urgentAttempts = 0;
    const urgent1 = makeSession("sess-u-recover", "Recovered Urgent");

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (!filters?.label_bucket) {
        headAttempts += 1;
        if (headAttempts === 1) {
          throw new Error("503 head failure");
        }
        return pageResponse([urgent1], {
          label_buckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      urgentAttempts += 1;
      if (urgentAttempts === 1) {
        throw new Error("503 bucket failure");
      }
      return pageResponse([urgent1], {
        page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
      });
    });

    renderBody();

    // Head bucket read failure surfaces Retry (never silent empty state).
    const headRetry = await screen.findByTestId("session-sidebar-label-groups-retry");
    await user.click(headRetry);

    // After head succeeds, Urgent section fails first load -> surfaces section Retry, keeping count 1.
    const sectionRetry = await screen.findByTestId("session-sidebar-label-section-retry-ll-urgent");
    expect(screen.getByTestId("session-sidebar-label-section-ll-urgent")).toHaveTextContent(
      "Urgent1"
    );
    await user.click(sectionRetry);

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-session-sess-u-recover")).toBeInTheDocument()
    );
  });

  it("Should reuse view.catalog head state without issuing a duplicate head request and delegate retry", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();

    renderBody({
      view: {
        catalog: sessionListCatalogFixture({
          failed: true,
          retry,
        }),
      },
    });

    const headRetry = await screen.findByTestId("session-sidebar-label-groups-retry");
    await user.click(headRetry);
    expect(retry).toHaveBeenCalledTimes(1);
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
  });

  it("Should suppress the empty-group message when pinned rows are visible above", async () => {
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(
      pageResponse([], {
        label_buckets: [
          { label_id: "ll-urgent", total: 0 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0 },
      })
    );

    renderBody({
      pinnedSection: <div data-testid="pinned-marker">Pinned item</div>,
      view: {
        pinned: {
          sessions: [makeSession("sess-pin", "Pinned Root")],
          total: 1,
          loading: false,
          failed: false,
          hasMore: false,
          paging: false,
          loadMore: vi.fn(),
          retry: vi.fn(),
        } as unknown as Parameters<typeof SessionListLabelSectionsBody>[0]["view"]["pinned"],
      },
    });

    await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalled());
    expect(screen.getByTestId("pinned-marker")).toBeInTheDocument();
    expect(screen.queryByText(/No matching sessions in Priority/i)).not.toBeInTheDocument();
  });

  it("Should display only used archived buckets with exact collapsed count from view.catalog and hide empty active/missing sections", async () => {
    const user = userEvent.setup();
    const calls: (SessionListFilters & { cursor?: string })[] = [];
    const archivedRoot = makeSession("sess-arch-1", "Archived Urgent Root");

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (req.label_bucket === "ll-arch-urgent") {
        return pageResponse([archivedRoot], {
          page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
        });
      }
      return pageResponse([]);
    });

    const archivedFoldKey = sessionLabelFoldKey("list", GROUP_REF, "ll-arch-urgent");
    renderBody({
      view: {
        catalog: sessionListCatalogFixture({
          labelBuckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            {
              label_id: "ll-arch-urgent",
              total: 1,
              archived_label: {
                id: "ll-arch-urgent",
                name: "Archived Urgent",
                name_key: "archived urgent",
                color: "#EF4444",
                group_id: "lg-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 0 },
          ],
          total: 1,
        }),
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
          folds: { [archivedFoldKey]: true },
        },
        toggleLabelFold: vi.fn(),
      },
    });

    const archivedSection = await screen.findByTestId(
      "session-sidebar-label-section-ll-arch-urgent"
    );
    expect(archivedSection).toHaveTextContent("Archived Urgent");
    expect(archivedSection).toHaveTextContent("Archived");
    expect(archivedSection).toHaveTextContent("1");
    expect(screen.queryByTestId("session-sidebar-label-section-ll-urgent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-section-ll-high")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
    // Collapsed used archived bucket + hidden empty buckets trigger zero reads.
    expect(calls).toHaveLength(0);

    // Unfolded render loads only the used archived bucket.
    renderBody({
      view: {
        catalog: sessionListCatalogFixture({
          labelBuckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            {
              label_id: "ll-arch-urgent",
              total: 1,
              archived_label: {
                id: "ll-arch-urgent",
                name: "Archived Urgent",
                name_key: "archived urgent",
                color: "#EF4444",
                group_id: "lg-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 0 },
          ],
          total: 1,
        }),
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
        },
      },
    });

    await screen.findByTestId("session-sidebar-session-sess-arch-1");
    expect(calls.every(c => c.label_bucket === "ll-arch-urgent")).toBe(true);
    void user;
  });

  it("Should render a single No {group} fallback section with exact server count when the target computer lacks the grouping axis, and hide it when total is 0", async () => {
    const missingGroupRef = {
      computerId: "comp_other" as const,
      profileId: "default",
      id: "lg-remote-only",
      fallbackGroupName: "Severity",
      fallbackGroupNameKey: "severity",
      fallbackGroupMode: "single" as const,
    };
    const localOnlySources: SessionLabelSourcesModel = {
      ...buildLabelSources(),
      sources: [
        {
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          profileName: "default",
          revision: "c1",
          status: "ok",
          groups: [],
          labels: [],
        },
      ],
      bySourceKey: new Map([
        [
          sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
          {
            computerId: LOCAL_COMPUTER_ID,
            computerName: "This computer",
            profileId: "default",
            profileName: "default",
            revision: "c1",
            status: "ok",
            groups: [],
            labels: [],
          },
        ],
      ]),
      facets: [],
    };
    const r1 = makeSession("sess-miss-1", "Unclassified Thread 1");
    const calls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      calls.push(req);
      if (req.limit === 1) {
        return pageResponse([r1], {
          page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }
      return pageResponse([r1], {
        page: { has_more: true, limit: 50, total: 3, working: 0, needs_you: 0 },
      });
    });

    const { unmount } = renderBody({
      view: {
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_catalog_revision: "c1",
          label_view: "threads",
        },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: missingGroupRef,
        },
        labelSources: localOnlySources,
      },
    });

    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    expect(noneSection).toHaveTextContent("No Severity3");
    await screen.findByTestId("session-sidebar-session-sess-miss-1");
    // Head read requested skip_total=false without label_group_by.
    expect(
      calls.some(c => c.limit === 1 && c.skip_total === false && c.label_group_by === undefined)
    ).toBe(true);
    unmount();

    // When server confirms total === 0, hide the empty No Severity section.
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(
      pageResponse([], {
        page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0 },
      })
    );
    renderBody({
      view: {
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_catalog_revision: "c1",
          label_view: "threads",
        },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: missingGroupRef,
        },
        labelSources: localOnlySources,
      },
    });

    await screen.findByText(/No matching sessions in Severity/i);
    expect(screen.queryByTestId("session-sidebar-label-section-none")).not.toBeInTheDocument();
  });

  it("Should fan out per-profile label section reads on All profiles without all_profiles=true and merge missing-axis profiles into No {group}", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
    };

    const defaultSource: SessionLabelSourceCatalog = {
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
        {
          id: "ll-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "lg-prio",
          position: 1,
          archived: false,
        },
      ],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const multiSources: SessionLabelSourcesModel = {
      sources: [defaultSource, personalSource],
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), defaultSource],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "personal"), personalSource],
      ]),
      facets: buildSharedLabelFacets([defaultSource, personalSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const defaultUrgent = {
      ...makeSession("sess-def-u1", "Default Urgent"),
      label_root_id: "sess-def-u1",
    };
    const defaultUnlabeled = {
      ...makeSession("sess-def-n1", "Default Unlabeled"),
      label_root_id: "sess-def-n1",
    };
    const personalRoot = {
      ...makeSession("sess-per-1", "Personal Unclassified"),
      label_root_id: "sess-per-1",
    };
    const calls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      calls.push(req);
      if (req.profile === "default") {
        const defaultBuckets = [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: null, total: 1 },
        ];
        if (req.limit === 1) {
          return pageResponse([defaultUrgent], {
            label_catalog_revision: "c3",
            label_buckets: defaultBuckets,
            page: { has_more: true, limit: 1, total: 2, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        if (req.label_bucket === "ll-urgent") {
          return pageResponse([defaultUrgent], {
            label_catalog_revision: "c3",
            label_buckets: defaultBuckets,
            page: {
              has_more: false,
              limit: 50,
              total: 1,
              unit: "thread",
              working: 0,
              needs_you: 0,
            },
          });
        }
        return pageResponse([defaultUnlabeled], {
          label_catalog_revision: "c3",
          label_buckets: defaultBuckets,
          page: { has_more: false, limit: 50, total: 1, unit: "thread", working: 0, needs_you: 0 },
        });
      }
      if (req.profile === "personal") {
        return pageResponse([personalRoot], {
          label_catalog_revision: "c1",
          page: {
            has_more: false,
            limit: req.limit ?? 50,
            total: 2,
            unit: "thread",
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([]);
    });

    renderBody({
      view: {
        aggregate: true,
        groupFilters: { pinned: "exclude", include_labels: true },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
        },
        labelSources: multiSources,
      },
    });

    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    expect(urgentSection).toHaveTextContent("Urgent1");
    expect(screen.queryByTestId("session-sidebar-label-section-ll-high")).not.toBeInTheDocument();

    // No Priority aggregates default's missing bucket (1) + personal's total (2) = 3.
    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    expect(noneSection).toHaveTextContent("No Priority3");
    await screen.findByTestId("session-sidebar-session-sess-def-u1");
    await screen.findByTestId("session-sidebar-session-sess-def-n1");
    await screen.findByTestId("session-sidebar-session-sess-per-1");

    // Never sends all_profiles=true on any head or section read.
    expect(calls.length).toBeGreaterThanOrEqual(4);
    expect(calls.some(c => c.all_profiles === true)).toBe(false);
    expect(calls.some(c => c.profile === "default")).toBe(true);
    expect(calls.some(c => c.profile === "personal")).toBe(true);
  });

  it("Should suppress misleading empty text on mixed multi-profile head failure with healthy-zero and skip denied 403 profiles on Retry", async () => {
    const user = userEvent.setup();
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
    };

    const healthyZero: SessionLabelSourceCatalog = {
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
    const flakySource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "flaky",
      profileName: "Flaky",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const deniedSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "denied",
      profileName: "Denied",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const sources: SessionLabelSourcesModel = {
      sources: [healthyZero, flakySource, deniedSource],
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), healthyZero],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "flaky"), flakySource],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "denied"), deniedSource],
      ]),
      facets: buildSharedLabelFacets([healthyZero, flakySource, deniedSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    let flakyAttempts = 0;
    let deniedAttempts = 0;
    const recoveredFlaky = {
      ...makeSession("sess-flaky-1", "Recovered Flaky"),
      label_root_id: "sess-flaky-1",
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.profile === "default") {
        return pageResponse([], {
          label_catalog_revision: "c3",
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 0, unit: "thread", working: 0, needs_you: 0 },
        });
      }
      if (req.profile === "denied") {
        deniedAttempts += 1;
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      }
      if (req.profile === "flaky") {
        flakyAttempts += 1;
        if (flakyAttempts === 1) throw new Error("503 flaky head error");
        return pageResponse([recoveredFlaky], {
          label_catalog_revision: "c1",
          page: {
            has_more: false,
            limit: req.limit ?? 50,
            total: 1,
            unit: "thread",
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([]);
    });

    renderBody({
      view: {
        aggregate: true,
        groupFilters: { pinned: "exclude", include_labels: true },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
        },
        labelSources: sources,
      },
    });

    const retryBtn = await screen.findByTestId("session-sidebar-label-groups-retry");
    expect(screen.queryByText(/No matching sessions in Priority/i)).not.toBeInTheDocument();
    const deniedBeforeRetry = deniedAttempts;

    await user.click(retryBtn);
    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    expect(noneSection).toHaveTextContent("No Priority1");
    await screen.findByTestId("session-sidebar-session-sess-flaky-1");
    expect(deniedAttempts).toBe(deniedBeforeRetry);
  });

  it("Should drop unavailable profile counts, preserve healthy siblings, and recover from page 1 on Retry for multi-profile section page-2 503 (#212)", async () => {
    const user = userEvent.setup();
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
    };

    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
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
    const workSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      profileName: "Work",
      revision: "c3",
      status: "ok",
      groups: [
        { id: "lg-prio-w", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-urgent-w",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "lg-prio-w",
          position: 0,
          archived: false,
        },
        {
          id: "ll-high-w",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "lg-prio-w",
          position: 1,
          archived: false,
        },
        {
          id: "ll-normal-w",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "lg-prio-w",
          position: 2,
          archived: false,
        },
      ],
    };
    // Distinct same-computer groups stay profile-qualified unless one profile lacks the axis;
    // test shared missing-axis bucket (`No Priority`) where both profiles participate together.
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    void workSource;
    const sources: SessionLabelSourcesModel = {
      sources: [defaultSource, personalSource],
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), defaultSource],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "personal"), personalSource],
      ]),
      facets: buildSharedLabelFacets([defaultSource, personalSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const defNone1 = {
      ...makeSession("sess-def-n1", "Default None 1"),
      label_root_id: "sess-def-n1",
      created_at: "2026-06-05T10:00:00Z",
    };
    const defNone2 = {
      ...makeSession("sess-def-n2", "Default None 2"),
      label_root_id: "sess-def-n2",
      created_at: "2026-06-04T10:00:00Z",
    };
    const perNone1 = {
      ...makeSession("sess-per-n1", "Personal None 1"),
      label_root_id: "sess-per-n1",
      created_at: "2026-06-03T10:00:00Z",
    };
    const perNone2 = {
      ...makeSession("sess-per-n2", "Personal None 2"),
      label_root_id: "sess-per-n2",
      created_at: "2026-06-02T10:00:00Z",
    };
    const defUrg1 = {
      ...makeSession("sess-def-u1", "Default Urgent 1"),
      label_root_id: "sess-def-u1",
      created_at: "2026-06-05T11:00:00Z",
    };

    let failPersonalPage2 = true;
    const calls: (SessionListFilters & { cursor?: string })[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (req.profile === "default") {
        const defaultBuckets = [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 1 },
          { label_id: null, total: 2 },
        ];
        if (req.limit === 1) {
          return pageResponse([defUrg1], {
            label_catalog_revision: "c3",
            label_buckets: defaultBuckets,
            page: { has_more: true, limit: 1, total: 4, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        if (req.label_bucket === "ll-urgent") {
          return pageResponse([defUrg1], {
            label_catalog_revision: "c3",
            label_buckets: defaultBuckets,
            page: {
              has_more: false,
              limit: 50,
              total: 1,
              unit: "thread",
              working: 0,
              needs_you: 0,
            },
          });
        }
        return pageResponse([defNone1, defNone2], {
          label_catalog_revision: "c3",
          label_buckets: defaultBuckets,
          page: { has_more: false, limit: 50, total: 2, unit: "thread", working: 0, needs_you: 0 },
        });
      }
      if (req.profile === "personal") {
        if (req.limit === 1) {
          return pageResponse([perNone1], {
            label_catalog_revision: "c1",
            page: { has_more: true, limit: 1, total: 2, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        if (req.cursor === "cur-per-2") {
          if (failPersonalPage2) throw new Error("503 personal page 2");
          return pageResponse([perNone2], {
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        return pageResponse([perNone1], {
          label_catalog_revision: "c1",
          page: {
            has_more: true,
            next_cursor: "cur-per-2",
            limit: 1,
            total: 2,
            unit: "thread",
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([]);
    });

    const normalFoldKey = sessionLabelFoldKey("list", GROUP_REF, "ll-normal");
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function FoldHarness() {
      const [folds, setFolds] = useState<Record<string, boolean>>({ [normalFoldKey]: true });
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "project",
        allProjects: true,
        aggregate: true,
        groupFilters: { pinned: "exclude", include_labels: true },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
          folds,
        },
        toggleLabelFold: (key, defaultCollapsed = false) =>
          setFolds(prev => ({ ...prev, [key]: !(prev[key] ?? defaultCollapsed) })),
        labelSources: sources,
      });
      return (
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix="session-sidebar"
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          view={view}
        />
      );
    }
    render(
      <QueryClientProvider client={client}>
        <FoldHarness />
      </QueryClientProvider>
    );

    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    await screen.findByTestId("session-sidebar-session-sess-per-n1");
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("4");
    expect(within(noneSection).getByRole("button", { name: "No Priority, 4" })).toBeInTheDocument();

    // Collapsed Normal stays lazy (zero section page reads).
    expect(calls.some(c => c.label_bucket === "ll-normal")).toBe(false);

    // Load page 2 on No Priority -> personal fails with 503.
    await user.click(within(noneSection).getByRole("button", { name: "Load more" }));

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2")
    );
    expect(
      within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" })
    ).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-sess-def-n1")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-sess-per-n1")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-section-none-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: Personal"
    );
    // Sibling Urgent stays completely unaffected.
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "1"
    );

    // Fold No Priority (#297): ZERO fetches on fold, healthy count (2) and partial aria-label stay intact.
    const callsBeforeFold = calls.length;
    await user.click(within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");
    expect(
      within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" })
    ).toHaveAttribute("aria-expanded", "false");
    expect(calls.length).toBe(callsBeforeFold);

    // Reopen No Priority: failed profile stays gated until explicit Retry.
    await user.click(within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");
    expect(screen.queryByTestId("session-sidebar-session-sess-per-n1")).not.toBeInTheDocument();

    // Retry rebuilds personal from page 1 (byte-identical page 1) and restores count to 4.
    failPersonalPage2 = false;
    await user.click(within(noneSection).getByRole("button", { name: "Retry" }));
    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("4")
    );
    expect(screen.getByTestId("session-sidebar-session-sess-per-n1")).toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-label-section-none-uncounted")
    ).not.toBeInTheDocument();
  });

  it("Should render explicit denial without Retry and partial counts on multi-profile section 403 (#212)", async () => {
    const user = userEvent.setup();
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
    };

    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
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
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const sources: SessionLabelSourcesModel = {
      sources: [defaultSource, personalSource],
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), defaultSource],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "personal"), personalSource],
      ]),
      facets: buildSharedLabelFacets([defaultSource, personalSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const defNone1 = {
      ...makeSession("sess-def-n1", "Default None 1"),
      label_root_id: "sess-def-n1",
    };
    const perNone1 = {
      ...makeSession("sess-per-n1", "Personal None 1"),
      label_root_id: "sess-per-n1",
    };

    const calls: (SessionListFilters & { cursor?: string })[] = [];
    let personalDenied = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (req.profile === "default") {
        const defaultBuckets = [
          { label_id: "ll-urgent", total: 0 },
          { label_id: null, total: 2 },
        ];
        if (req.limit === 1) {
          return pageResponse([defNone1], {
            label_catalog_revision: "c3",
            label_buckets: defaultBuckets,
            page: { has_more: true, limit: 1, total: 2, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        return pageResponse([defNone1], {
          label_catalog_revision: "c3",
          label_buckets: defaultBuckets,
          page: { has_more: false, limit: 50, total: 2, unit: "thread", working: 0, needs_you: 0 },
        });
      }
      if (req.profile === "personal") {
        if (req.limit === 1) {
          return pageResponse([perNone1], {
            label_catalog_revision: "c1",
            page: { has_more: true, limit: 1, total: 2, unit: "thread", working: 0, needs_you: 0 },
          });
        }
        if (req.cursor === "cur-per-2" || personalDenied) {
          personalDenied = true;
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return pageResponse([perNone1], {
          label_catalog_revision: "c1",
          page: {
            has_more: true,
            next_cursor: "cur-per-2",
            limit: 1,
            total: 2,
            unit: "thread",
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([]);
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function Fold403Harness() {
      const [folds, setFolds] = useState<Record<string, boolean>>({});
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "project",
        allProjects: true,
        aggregate: true,
        groupFilters: { pinned: "exclude", include_labels: true },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          groupBy: GROUP_REF,
          folds,
        },
        toggleLabelFold: (key, defaultCollapsed = false) =>
          setFolds(prev => ({ ...prev, [key]: !(prev[key] ?? defaultCollapsed) })),
        labelSources: sources,
      });
      return (
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix="session-sidebar"
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          view={view}
        />
      );
    }
    render(
      <QueryClientProvider client={client}>
        <Fold403Harness />
      </QueryClientProvider>
    );

    const noneSection = await screen.findByTestId("session-sidebar-label-section-none");
    await screen.findByTestId("session-sidebar-session-sess-per-n1");
    await user.click(within(noneSection).getByRole("button", { name: "Load more" }));

    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2")
    );
    expect(screen.getByTestId("session-sidebar-label-section-none-denied")).toHaveTextContent(
      /Personal.*denied/i
    );
    expect(within(noneSection).queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-sess-def-n1")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-sess-per-n1")).not.toBeInTheDocument();

    // Fold and reopen after 403 (#297): zero fetches on fold, denied profile stays uncounted & hidden.
    const callsBeforeFold = calls.length;
    await user.click(within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");
    expect(
      within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" })
    ).toHaveAttribute("aria-expanded", "false");
    expect(calls.length).toBe(callsBeforeFold);

    await user.click(within(noneSection).getByRole("button", { name: "No Priority, 2 (partial)" }));
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("2");
    expect(screen.getByTestId("session-sidebar-label-section-none-denied")).toHaveTextContent(
      /Personal.*denied/i
    );
    expect(within(noneSection).queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-sess-per-n1")).not.toBeInTheDocument();
  });

  it("Should render eligible cached offline matches in grouped sections without live totals or network calls (#250)", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const offlineSource: SessionLabelSourceCatalog = {
      ...buildLabelSources().sources[0]!,
      status: "offline",
    };
    const offlineSources: SessionLabelSourcesModel = {
      sources: [offlineSource],
      bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), offlineSource]]),
      facets: buildSharedLabelFacets([offlineSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const cachedUrgent = {
      ...makeSession("sess-off-u1", "Cached Urgent"),
      lineage: undefined,
      label_root_id: "sess-off-u1",
      profile_name: "default",
      session_labels: [offlineSource.labels[0]!],
    };
    const cachedUnlabeled = {
      ...makeSession("sess-off-n1", "Cached Unlabeled"),
      lineage: undefined,
      label_root_id: "sess-off-n1",
      profile_name: "default",
      session_labels: [],
    };
    const cachedUnknown = {
      ...makeSession("sess-off-unk", "Unknown Label Membership"),
      lineage: undefined,
      label_root_id: "sess-off-unk",
      profile_name: "default",
    };
    const cacheKey = sessionKeys.forComputer(LOCAL_COMPUTER_ID).catalogPage({
      pinned: "exclude",
      profile: "default",
      all_workspaces: true,
    });
    client.setQueryData(cacheKey, {
      pages: [pageResponse([cachedUrgent, cachedUnlabeled, cachedUnknown])],
      pageParams: [undefined],
    });

    const view = sessionListViewFixture({
      sort: "created",
      groupBy: "project",
      allProjects: true,
      groupFilters: { pinned: "exclude", include_labels: true },
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
      labelSources: offlineSources,
    });

    render(
      <QueryClientProvider client={client}>
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix="session-sidebar"
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          readOnly
          view={view}
        />
      </QueryClientProvider>
    );

    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    expect(screen.getByTestId("session-sidebar-label-section-ll-urgent")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-sess-off-u1")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-section-none")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-sess-off-n1")).toBeInTheDocument();
    // Unknown session_labels membership fails closed and never leaks into No Priority.
    expect(screen.queryByTestId("session-sidebar-session-sess-off-unk")).not.toBeInTheDocument();
    // Offline sections never fabricate live totals from cached row counts.
    expect(
      screen.queryByTestId("session-sidebar-label-section-count-ll-urgent")
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-label-section-count-none")
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Urgent, cached offline matches" })
    ).toBeInTheDocument();
  });

  it("Should reject incomplete single-profile grouped head buckets into retryable failure instead of zeroing sections (#280)", async () => {
    const retry = vi.fn();
    renderBody({
      view: {
        catalog: sessionListCatalogFixture({
          labelBuckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: "ll-high", total: 0 },
            // Missing ll-normal and explicit null bucket.
          ],
          total: 1,
          retry,
        }),
      },
    });

    const retryBtn = await screen.findByTestId("session-sidebar-label-groups-retry");
    expect(screen.queryByTestId("session-sidebar-label-section-ll-urgent")).not.toBeInTheDocument();
    await userEvent.setup().click(retryBtn);
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("Should render explicit denial without Retry when all multi-profile heads return 403 (#212)", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
    };

    const defaultSource: SessionLabelSourceCatalog = {
      ...buildLabelSources().sources[0]!,
      profileName: "Default",
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const sources: SessionLabelSourcesModel = {
      sources: [defaultSource, personalSource],
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), defaultSource],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "personal"), personalSource],
      ]),
      facets: buildSharedLabelFacets([defaultSource, personalSource]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    vi.mocked(fetchSessionCatalogPage).mockRejectedValue(
      new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" })
    );

    renderBody({
      view: {
        aggregate: true,
        groupFilters: { pinned: "exclude", include_labels: true },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
        labelSources: sources,
      },
    });

    const deniedNotes = await screen.findAllByTestId("session-sidebar-label-groups-denied");
    expect(deniedNotes).toHaveLength(2);
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    expect(screen.queryByText(/No matching sessions/i)).not.toBeInTheDocument();
  });

  it("Should reject unsafe, negative, and absent missing-axis totals into Retry while preserving explicit 0, and surface view.catalog 403 denial without Retry (#297)", async () => {
    const missingGroupRef = {
      computerId: "comp_other" as const,
      profileId: "default",
      id: "lg-remote-only",
      fallbackGroupName: "Severity",
      fallbackGroupNameKey: "severity",
      fallbackGroupMode: "single" as const,
    };
    const localNoAxis: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const noAxisSources: SessionLabelSourcesModel = {
      sources: [localNoAxis],
      bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localNoAxis]]),
      facets: [],
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    for (const invalidTotal of [undefined, -1, 1.5, Number.NaN, Number.MAX_SAFE_INTEGER + 1]) {
      const { unmount } = renderBody({
        view: {
          catalog: sessionListCatalogFixture({ total: invalidTotal }),
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: missingGroupRef },
          labelSources: noAxisSources,
        },
      });
      expect(await screen.findByTestId("session-sidebar-label-groups-retry")).toBeInTheDocument();
      unmount();
    }

    // Explicit 0 renders clean empty state without Retry.
    const zeroRender = renderBody({
      view: {
        catalog: sessionListCatalogFixture({ total: 0 }),
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: missingGroupRef },
        labelSources: noAxisSources,
      },
    });
    expect(await screen.findByText(/No matching sessions in Severity/i)).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    zeroRender.unmount();

    // view.catalog denial renders explicit denial without Retry.
    const viewDeniedRender = renderBody({
      view: {
        catalog: sessionListCatalogFixture({ failed: true, denied: true }),
      },
    });
    expect(await screen.findByTestId("session-sidebar-label-groups-denied")).toHaveTextContent(
      /denied/i
    );
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
    viewDeniedRender.unmount();

    // Standalone bucketHead 403 renders explicit denial without Retry.
    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(
      new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" })
    );
    renderBody();
    expect(await screen.findByTestId("session-sidebar-label-groups-denied")).toHaveTextContent(
      /denied/i
    );
    expect(screen.queryByTestId("session-sidebar-label-groups-retry")).not.toBeInTheDocument();
  });

  it("Should immediately hide cached rows, counts, and Retry on single-profile 403 after success, hold across manual setQueryData and fold/reopen, keep siblings, and recover on genuine authorized refetch (#309)", async () => {
    const user = userEvent.setup();
    const urgent1 = makeSession("sess-sp-u1", "Urgent Page 1");
    const urgent2 = makeSession("sess-sp-u2", "Urgent Page 2");
    const none1 = makeSession("sess-sp-n1", "Sibling None");
    const calls: (SessionListFilters & { cursor?: string })[] = [];
    let denyUrgent = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (!req.label_bucket) {
        return pageResponse([urgent1], {
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-urgent") {
        if (denyUrgent) {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (req.cursor === "cur-sp-u2") {
          return pageResponse([urgent2], {
            page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
          });
        }
        return pageResponse([urgent1], {
          page: {
            has_more: true,
            next_cursor: "cur-sp-u2",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([none1], {
        page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const sources = buildLabelSources();
    function SingleProfileFoldHarness() {
      const [folds, setFolds] = useState<Record<string, boolean>>({});
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "project",
        allProjects: true,
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_sort_group: "lg-prio",
          label_group_by: "lg-prio",
          label_catalog_revision: "c3",
          label_view: "threads",
        },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          sortGroup: GROUP_REF,
          groupBy: GROUP_REF,
          folds,
        },
        toggleLabelFold: (key, defaultCollapsed = false) =>
          setFolds(prev => ({ ...prev, [key]: !(prev[key] ?? defaultCollapsed) })),
        labelSources: sources,
      });
      return (
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix="session-sidebar"
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          view={view}
        />
      );
    }

    render(
      <QueryClientProvider client={client}>
        <SingleProfileFoldHarness />
      </QueryClientProvider>
    );

    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    await screen.findByTestId("session-sidebar-session-sess-sp-u1");
    await screen.findByTestId("session-sidebar-session-sess-sp-n1");
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );

    // Page-2 Load more returns 403 while page-1 row is cached.
    denyUrgent = true;
    await user.click(within(urgentSection).getByRole("button", { name: "Load more" }));

    await screen.findByTestId("session-sidebar-label-section-ll-urgent-denied");
    expect(screen.queryByTestId("session-sidebar-session-sess-sp-u1")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-label-section-count-ll-urgent")
    ).not.toBeInTheDocument();
    expect(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    ).toBeInTheDocument();
    expect(within(urgentSection).queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    expect(
      within(urgentSection).queryByRole("button", { name: "Load more" })
    ).not.toBeInTheDocument();
    // Sibling No Priority remains completely intact.
    expect(screen.getByTestId("session-sidebar-session-sess-sp-n1")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-section-count-none")).toHaveTextContent("1");

    // Manual cache write MUST NOT resurrect rows or clear denial.
    const urgentQuery = client
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).lists() })
      .find(q => {
        const f = q.queryKey[6] as SessionListFilters | undefined;
        return f?.label_bucket === "ll-urgent";
      });
    expect(urgentQuery).toBeDefined();
    client.setQueryData(urgentQuery!.queryKey, {
      pages: [pageResponse([urgent1])],
      pageParams: [undefined],
    });
    expect(screen.queryByTestId("session-sidebar-session-sess-sp-u1")).not.toBeInTheDocument();
    expect(
      screen.getByTestId("session-sidebar-label-section-ll-urgent-denied")
    ).toBeInTheDocument();

    // Collapse & reopen while denied: zero fetches on fold; under `#846` reopen checks access
    // against the denied server while keeping denial & unavailable count without leaks.
    const callsBeforeFold = calls.length;
    await user.click(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    );
    expect(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    ).toHaveAttribute("aria-expanded", "false");
    expect(calls.length).toBe(callsBeforeFold);

    await user.click(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    );
    expect(screen.queryByTestId("session-sidebar-session-sess-sp-u1")).not.toBeInTheDocument();
    expect(
      screen.getByTestId("session-sidebar-label-section-ll-urgent-denied")
    ).toBeInTheDocument();

    // Genuine fresh authorized recovery (byte-identical page 1 via invalidateQueries) restores page 1 + Load more.
    denyUrgent = false;
    const callsBeforeRecover = calls.length;
    await client.invalidateQueries({ queryKey: urgentQuery!.queryKey, exact: true });

    await screen.findByTestId("session-sidebar-session-sess-sp-u1");
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    expect(
      screen.queryByTestId("session-sidebar-label-section-ll-urgent-denied")
    ).not.toBeInTheDocument();
    const recoveryCalls = calls
      .slice(callsBeforeRecover)
      .filter(c => c.label_bucket === "ll-urgent");
    expect(recoveryCalls.length).toBe(1);
    expect(recoveryCalls[0]!.cursor).toBeUndefined();

    // Continuation works again after recovery.
    await user.click(within(urgentSection).getByRole("button", { name: "Load more" }));
    await screen.findByTestId("session-sidebar-session-sess-sp-u2");
  });

  it("Should hide stale rows on single-profile labeled page-2 503, hold across fold/reopen, and restart from page 1 on explicit Retry (#309)", async () => {
    const user = userEvent.setup();
    const urgent1 = makeSession("sess-503-u1", "Urgent 503 Page 1");
    const urgent2 = makeSession("sess-503-u2", "Urgent 503 Page 2");
    const none1 = makeSession("sess-503-n1", "Sibling None 503");
    const calls: (SessionListFilters & { cursor?: string })[] = [];
    let failPage2 = true;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (!req.label_bucket) {
        return pageResponse([urgent1], {
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: true, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-urgent") {
        if (req.cursor === "cur-503-u2") {
          if (failPage2) throw new Error("503 page 2 failure");
          return pageResponse([urgent2], {
            page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
          });
        }
        return pageResponse([urgent1], {
          page: {
            has_more: true,
            next_cursor: "cur-503-u2",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        });
      }
      return pageResponse([none1], {
        page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const sources = buildLabelSources();
    function SingleProfile503Harness() {
      const [folds, setFolds] = useState<Record<string, boolean>>({});
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "project",
        allProjects: true,
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_sort_group: "lg-prio",
          label_group_by: "lg-prio",
          label_catalog_revision: "c3",
          label_view: "threads",
        },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          sortGroup: GROUP_REF,
          groupBy: GROUP_REF,
          folds,
        },
        toggleLabelFold: (key, defaultCollapsed = false) =>
          setFolds(prev => ({ ...prev, [key]: !(prev[key] ?? defaultCollapsed) })),
        labelSources: sources,
      });
      return (
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix="session-sidebar"
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          view={view}
        />
      );
    }

    render(
      <QueryClientProvider client={client}>
        <SingleProfile503Harness />
      </QueryClientProvider>
    );

    const urgentSection = await screen.findByTestId("session-sidebar-label-section-ll-urgent");
    await screen.findByTestId("session-sidebar-session-sess-503-u1");

    // Page-2 Load more hits 503 -> stale page-1 row & live count hidden, Retry surfaced, sibling intact.
    await user.click(within(urgentSection).getByRole("button", { name: "Load more" }));
    await screen.findByTestId("session-sidebar-label-section-retry-ll-urgent");
    expect(screen.queryByTestId("session-sidebar-session-sess-503-u1")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-label-section-count-ll-urgent")
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-sess-503-n1")).toBeInTheDocument();

    // Collapse & reopen: zero fetches, stays gated until explicit Retry.
    const callsBeforeFold = calls.length;
    await user.click(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    );
    await user.click(
      within(urgentSection).getByRole("button", { name: "Urgent, count unavailable" })
    );
    expect(calls.length).toBe(callsBeforeFold);

    // Explicit Retry restarts from page 1 (cursor === undefined), NOT cur-503-u2.
    failPage2 = false;
    const callsBeforeRetry = calls.length;
    await user.click(screen.getByTestId("session-sidebar-label-section-retry-ll-urgent"));
    await screen.findByTestId("session-sidebar-session-sess-503-u1");
    expect(screen.getByTestId("session-sidebar-label-section-count-ll-urgent")).toHaveTextContent(
      "2"
    );
    const retryCalls = calls.slice(callsBeforeRetry).filter(c => c.label_bucket === "ll-urgent");
    expect(retryCalls.length).toBe(1);
    expect(retryCalls[0]!.cursor).toBeUndefined();

    // Load more then loads page 2 cleanly.
    await user.click(within(urgentSection).getByRole("button", { name: "Load more" }));
    await screen.findByTestId("session-sidebar-session-sess-503-u2");
  });

  it("Should keep single-profile 403 denied across full unmount/remount, second observer, manual setQueryData, and pending authorized refetch on the same QueryClient (#313)", async () => {
    const user = userEvent.setup();
    const urgent1 = makeSession("sess-remount-u1", "Urgent Secret Row");
    const urgent2 = makeSession("sess-remount-u2", "Urgent Page 2");
    let denyUrgent = false;
    let deferredRecover: ((value: SessionCatalogPageResponse) => void) | null = null;
    const calls: (SessionListFilters & { cursor?: string })[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      calls.push(req);
      if (!req.label_bucket) {
        return pageResponse([urgent1], {
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: true, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (denyUrgent) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (req.cursor === "cur-remount-u2") {
        return pageResponse([urgent2], {
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (
        deferredRecover === null &&
        calls.filter(c => c.label_bucket === "ll-urgent").length >= 3
      ) {
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          deferredRecover = resolve;
        });
      }
      return pageResponse([urgent1], {
        page: {
          has_more: true,
          next_cursor: "cur-remount-u2",
          limit: 1,
          total: 2,
          working: 0,
          needs_you: 0,
        },
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const sources = buildLabelSources();
    function ObserverView({ prefix }: { prefix: string }) {
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "project",
        allProjects: true,
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_sort_group: "lg-prio",
          label_group_by: "lg-prio",
          label_catalog_revision: "c3",
          label_view: "threads",
        },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          sortGroup: GROUP_REF,
          groupBy: GROUP_REF,
        },
        labelSources: sources,
      });
      return (
        <SessionListLabelSectionsBody
          embedded={false}
          testIdPrefix={prefix}
          pinnedSection={null}
          threads={[]}
          folders={NO_FOLDERS}
          filtering={false}
          normalizedFilter=""
          collapsedThreads={EMPTY_SET}
          subagentThreads={{ has: () => false }}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          onNewSession={vi.fn()}
          onProjectFolderDialog={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          view={view}
        />
      );
    }

    const first = render(
      <QueryClientProvider client={client}>
        <ObserverView prefix="win1" />
      </QueryClientProvider>
    );

    await screen.findByTestId("win1-session-sess-remount-u1");
    denyUrgent = true;
    await user.click(
      within(screen.getByTestId("win1-label-section-ll-urgent")).getByRole("button", {
        name: "Load more",
      })
    );
    await screen.findByTestId("win1-label-section-ll-urgent-denied");

    // Verify shared QueryClient does NOT retain denied cached rows as fresh success.
    const urgentQuery = client
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).lists() })
      .find(q => (q.queryKey[6] as SessionListFilters | undefined)?.label_bucket === "ll-urgent");
    expect(urgentQuery).toBeDefined();
    expect(urgentQuery!.state.data).toBeUndefined();
    expect(urgentQuery!.state.status).toBe("error");

    // 1. Unmount completely, attempt a manual setQueryData while unmounted, then immediately remount.
    first.unmount();
    client.setQueryData(urgentQuery!.queryKey, {
      pages: [pageResponse([urgent1])],
      pageParams: [undefined],
    });
    expect(urgentQuery!.state.data).toBeUndefined();

    render(
      <QueryClientProvider client={client}>
        <ObserverView prefix="win1" />
        <ObserverView prefix="win2" />
      </QueryClientProvider>
    );

    // Neither remounted win1 nor second observer win2 leaks old rows or counts (under `#846`
    // remount re-checks the denied server silently).
    await screen.findByTestId("win1-label-section-ll-urgent-denied");
    await screen.findByTestId("win2-label-section-ll-urgent-denied");
    expect(screen.queryByTestId("win1-session-sess-remount-u1")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win2-session-sess-remount-u1")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win1-label-section-count-ll-urgent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win2-label-section-count-ll-urgent")).not.toBeInTheDocument();

    // 2. While an authorized page-1 refetch is pending, neither observer leaks old rows or counts.
    denyUrgent = false;
    const recoveryPromise = client.invalidateQueries({
      queryKey: urgentQuery!.queryKey,
      exact: true,
    });
    await waitFor(() => expect(deferredRecover).not.toBeNull());
    expect(screen.queryByTestId("win1-session-sess-remount-u1")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win2-session-sess-remount-u1")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win1-label-section-count-ll-urgent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win2-label-section-count-ll-urgent")).not.toBeInTheDocument();

    // 3. Resolve genuine authorized page-1 response -> both observers recover cleanly.
    deferredRecover!(
      pageResponse([urgent1], {
        page: {
          has_more: true,
          next_cursor: "cur-remount-u2",
          limit: 1,
          total: 2,
          working: 0,
          needs_you: 0,
        },
      })
    );
    await recoveryPromise;

    await screen.findByTestId("win1-session-sess-remount-u1");
    await screen.findByTestId("win2-session-sess-remount-u1");
    expect(screen.getByTestId("win1-label-section-count-ll-urgent")).toHaveTextContent("2");
    expect(screen.getByTestId("win2-label-section-count-ll-urgent")).toHaveTextContent("2");
    expect(screen.queryByTestId("win1-label-section-ll-urgent-denied")).not.toBeInTheDocument();
    expect(screen.queryByTestId("win2-label-section-ll-urgent-denied")).not.toBeInTheDocument();
  });

  it("Should render a Multiple root once per assigned label with independent selection keys and publish section rows in catalog order", async () => {
    const user = userEvent.setup();
    const shared = makeSession("sess-shared", "Shared Root");
    const solo = makeSession("sess-solo", "Decide Root");
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (!req.label_bucket) {
        // Overlapping buckets: the shared root counts in Approve and in Decide.
        return pageResponse([shared], {
          label_buckets: [
            { label_id: "ll-approve", total: 1 },
            { label_id: "ll-decide", total: 2 },
            { label_id: "ll-feedback", total: 0 },
            { label_id: "ll-test", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-approve") return pageResponse([shared]);
      if (req.label_bucket === "ll-decide") return pageResponse([solo, shared]);
      return pageResponse([]);
    });
    const rows = sessionListGroupRowsLogic.createStore();
    const approveKey = sessionListOccurrenceRowKey(shared, undefined, "label:ll-approve");
    const selection: SessionRowSelection = {
      selectedIds: new Set([approveKey]),
      mode: true,
      toggle: vi.fn(),
      toggleRange: vi.fn(),
      selectOnly: vi.fn(),
    };

    renderBody({
      selection,
      groupSelection: { rows, selection },
      view: {
        groupFilters: {
          pinned: "exclude",
          include_labels: true,
          label_group_by: "lg-needs",
          label_catalog_revision: "c3",
          label_view: "threads",
        },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: NEEDS_REF },
        labelSources: buildMultipleLabelSources(),
      },
    });

    const approve = await screen.findByTestId("session-sidebar-label-section-ll-approve");
    const decide = screen.getByTestId("session-sidebar-label-section-ll-decide");
    await within(approve).findByTestId("session-sidebar-session-sess-shared");
    await within(decide).findByTestId("session-sidebar-session-sess-shared");
    expect(within(decide).getByTestId("session-sidebar-session-sess-solo")).toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-label-section-ll-feedback")
    ).not.toBeInTheDocument();

    // Each section publishes its own copies, in catalog order: Approve, then Decide.
    await waitFor(() =>
      expect(sessionListGroupedRows(rows.getSnapshot().context.groups).visibleOrder).toHaveLength(3)
    );
    const order = sessionListGroupedRows(rows.getSnapshot().context.groups).visibleOrder;
    expect(order[0]).toBe(approveKey);
    expect(order.map(key => parseSessionRowKey(key).sessionId)).toEqual([
      "sess-shared",
      "sess-solo",
      "sess-shared",
    ]);
    expect(new Set(order).size).toBe(3);

    // Selecting the Approve copy leaves the Decide copy unselected; actions keep the real id.
    expect(within(approve).getByRole("checkbox", { name: "Select Shared Root" })).toBeChecked();
    const decideCopy = within(decide).getByRole("checkbox", { name: "Select Shared Root" });
    expect(decideCopy).not.toBeChecked();
    await user.click(decideCopy);
    expect(selection.toggle).toHaveBeenCalledWith(order[2]);
    expect(parseSessionRowKey(order[2]!).sessionId).toBe("sess-shared");
  });
});
