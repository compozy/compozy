// Suite: Together flat List denial, partial-result, and ordinary empty presentation (UT-009)
// Invariant: SessionListTogetherFlatBody renders explicit per-profile denial notes without Retry
//            or misleading empty states on 403, preserves healthy sibling rows with partial-result
//            attribution, isolates Retry to retryable 503 profiles on mixed 403+503, and keeps
//            ordinary non-label flat browsing and true empty states unchanged.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { buildRemoteSource } from "../../lib/computer-sessions-source-helpers";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { sessionDetailOptions } from "../../lib/query-options";
import { sessionFoldersOptions } from "../../lib/session-catalog-options";
import { sessionListGroupRowsLogic } from "../../lib/session-list-group-rows";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture, sessionFixtures } from "../../mocks/fixtures";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionsQuery } from "../../types";
import {
  SessionListTogetherFlatBody,
  SessionListTogetherProjectGroups,
} from "../session-list/session-list-computer-groups";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
}));

const mockAgentInstancesRead = vi.hoisted(() =>
  vi.fn(async (_computerId?: string) => ({ instances: [], capacity: {} }))
);

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: (_profiles: readonly string[], _signal?: AbortSignal, computerId?: string) =>
    mockAgentInstancesRead(computerId),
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
const SPAWNED_LINEAGE = sessionFixtures.find(session => session.lineage)!.lineage!;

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
    count: 1,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [primaryWorkspaceFixture],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: ["ws_remote_1"],
    retry: vi.fn(),
    ...overrides,
  };
}

function makeLabelSources(catalogs: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  return {
    sources: catalogs,
    facets: buildSharedLabelFacets(catalogs),
    bySourceKey: new Map(
      catalogs.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
    ),
    isLoading: false,
    hasAnySupportedSource: true,
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

function makePriorityCatalog(options: {
  computerId: string;
  computerName: string;
  profileId: string;
  revision: string;
  groupId: string;
  urgentId: string;
}): SessionLabelSourceCatalog {
  return {
    computerId: options.computerId,
    computerName: options.computerName,
    profileId: options.profileId,
    profileName: options.profileId,
    revision: options.revision,
    status: "ok",
    canManage: true,
    groups: [
      {
        id: options.groupId,
        name: "Priority",
        name_key: "priority",
        mode: "single",
        position: 0,
      },
    ],
    labels: [
      {
        id: options.urgentId,
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: options.groupId,
        position: 0,
        archived: false,
      },
    ],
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
      working: 0,
      needs_you: 0,
      unit: "thread",
      ...pageOverrides,
    },
    ...rest,
  };
}

const LOCAL_CATALOG = makePriorityCatalog({
  computerId: LOCAL_COMPUTER_ID,
  computerName: "This computer",
  profileId: "default",
  revision: "c3",
  groupId: "lg-prio",
  urgentId: "ll-urgent",
});

const OMARCHY_CATALOG = makePriorityCatalog({
  computerId: "cmp_omarchy",
  computerName: "omarchy",
  profileId: "default",
  revision: "c7",
  groupId: "og-prio",
  urgentId: "ol-urgent",
});

const URGENT_FILTER_REF = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "ll-urgent",
  fallbackLabelName: "Urgent",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single" as const,
};

function renderFlatBody(options: {
  sources: ComputerSessionsSource[];
  labelSources?: SessionLabelSourcesModel;
  includeFilter?: boolean;
  excludeFilter?: boolean;
  emptyMessage?: string | null;
  client?: QueryClient;
  shelf?: "active" | "pinned";
}) {
  const client =
    options.client ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = sessionListViewFixture({
    sort: "created",
    groupBy: "none",
    allProjects: true,
    shelf: options.shelf ?? "active",
    ...(options.shelf === "pinned" ? { filtering: true } : {}),
    groupFilters: { pinned: options.shelf === "pinned" ? "only" : "exclude" },
    labelView: {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: options.includeFilter ? [URGENT_FILTER_REF] : [],
      exclude: options.excludeFilter ? [URGENT_FILTER_REF] : [],
      groupBy: null,
    },
    labelSources: options.labelSources,
  });
  return render(
    <QueryClientProvider client={client}>
      <SessionListTogetherFlatBody
        collapsedThreads={EMPTY_SET}
        emptyMessage={options.emptyMessage ?? "No matching sessions."}
        filtering={Boolean(options.includeFilter || options.excludeFilter)}
        onSelectSession={vi.fn()}
        onThreadBranchChange={vi.fn()}
        scope={{ kind: "all" }}
        sessionActions={sessionLifecycleActionsFixture()}
        sources={options.sources}
        subagentThreads={{ has: () => false }}
        testIdPrefix="session-sidebar"
        view={view}
      />
    </QueryClientProvider>
  );
}

describe("SessionListTogetherFlatBody (UT-009)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should show explicit denial and partial-results attribution alongside healthy sibling rows without offering Retry on 403", async () => {
    const localSession = {
      ...primarySessionFixture,
      id: "s-local-u",
      name: "Local Healthy",
      label_root_id: "s-local-u",
    };
    const omarchyDefaultSession = {
      ...primarySessionFixture,
      id: "s-omarchy-d",
      name: "Omarchy Default Healthy",
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "s-omarchy-d",
    };
    const omarchyWork: SessionLabelSourceCatalog = {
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

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([localSession], { label_catalog_revision: "c3" });
      }
      if (req.profile === "work") {
        throw Object.assign(new Error("403 denied"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      return makePage([omarchyDefaultSession], { label_catalog_revision: "c7" });
    });

    renderFlatBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG, omarchyWork]),
      excludeFilter: true,
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-local-u")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-omarchy-d")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
        /Access to sessions on omarchy · work was denied/i
      );
    });
    expect(screen.getByTestId("session-sidebar-together-flat-uncounted")).toHaveTextContent(
      /Partial results · Not included: omarchy · work/i
    );
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(screen.queryByText("No matching sessions.")).not.toBeInTheDocument();
  });

  it("Should suppress misleading empty state when all label pages are denied and isolate Retry on mixed 403 + 503", async () => {
    const user = userEvent.setup();
    const omarchySession = {
      ...primarySessionFixture,
      id: "s-omarchy-u",
      name: "Omarchy Urgent",
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "s-omarchy-u",
    };

    // Case 1: all denied -> explicit denial notices, no Retry, no empty message.
    vi.mocked(fetchSessionCatalogPage).mockRejectedValue(
      Object.assign(new Error("403 forbidden"), { status: 403, code: "session_label_forbidden" })
    );
    const { unmount } = renderFlatBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      includeFilter: true,
    });

    const deniedNotes = await screen.findAllByTestId("session-sidebar-together-flat-denied");
    expect(deniedNotes).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(screen.queryByText("No matching sessions.")).not.toBeInTheDocument();
    unmount();

    // Case 2: mixed 403 (local) + 503 (omarchy) -> both notices visible, no empty message,
    // Retry refetches ONLY omarchy and sends zero calls to denied local.
    let omarchyMode: "error" | "ok" = "error";
    let localCalls = 0;
    let omarchyCalls = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        localCalls += 1;
        throw Object.assign(new Error("403 forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      omarchyCalls += 1;
      if (omarchyMode === "error") throw new Error("503 outage");
      return makePage([omarchySession], { label_catalog_revision: "c7" });
    });

    renderFlatBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      includeFilter: true,
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
        /Access to sessions on This computer was denied/i
      );
      expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    });
    expect(screen.queryByText("No matching sessions.")).not.toBeInTheDocument();

    const localBeforeRetry = localCalls;
    const omarchyBeforeRetry = omarchyCalls;
    omarchyMode = "ok";
    await user.click(screen.getByRole("button", { name: "Retry" }));

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-omarchy-u")).toBeInTheDocument();
    });
    expect(localCalls).toBe(localBeforeRetry);
    expect(omarchyCalls).toBeGreaterThan(omarchyBeforeRetry);
    expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
      /Access to sessions on This computer was denied/i
    );
    expect(screen.getByTestId("session-sidebar-together-flat-uncounted")).toHaveTextContent(
      /Partial results · Not included: This computer/i
    );
  });

  // CodeRabbit full review: on the Pinned shelf a pinned subagent's parent joins the list as
  // context, and its location line reads its session folder like every other row.
  it("Should give a context parent on the Together Pinned shelf its session folder segment", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const parent = {
      ...primarySessionFixture,
      id: "plain-parent",
      name: "Parent",
      workspace_id: "ws-alpha",
      folder_id: "sf-releases",
      pinned_at: null,
    };
    const pinnedChild = {
      ...primarySessionFixture,
      id: "pinned-child",
      name: "Child",
      workspace_id: "ws-alpha",
      pinned_at: "2026-11-18T09:00:00Z",
      parent_session_id: "plain-parent",
      tree_parent_session_id: "plain-parent",
      lineage: {
        ...SPAWNED_LINEAGE,
        spawn_role: "subagent",
        parent_session_id: "plain-parent",
        root_session_id: "plain-parent",
      },
    } as SessionCatalogPageResponse["sessions"][number];
    client.setQueryData(sessionDetailOptions("ws-alpha", "plain-parent").queryKey, parent);
    client.setQueryData(
      sessionFoldersOptions({ workspaceId: "ws-alpha", profile: parent.profile_name }).queryKey,
      [
        {
          id: "sf-releases",
          name: "Releases",
          workspace_id: "ws-alpha",
          profile_id: parent.profile_id ?? "",
          position: 0,
          session_count: 1,
          created_at: "2026-10-22T00:00:00Z",
          updated_at: "2026-10-22T00:00:00Z",
        },
      ]
    );
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(
      makePage([{ ...pinnedChild, label_root_id: "plain-parent" }], {
        label_catalog_revision: "c3",
        page: { has_more: false, limit: 50, total: 1, unit: undefined },
      })
    );

    renderFlatBody({
      client,
      shelf: "pinned",
      sources: [makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" })],
      includeFilter: true,
      labelSources: makeLabelSources([LOCAL_CATALOG]),
    });

    const line = await screen.findByTestId("session-row-location-plain-parent");
    await waitFor(() => expect(line).toHaveTextContent("Releases"));
  });

  it("Should preserve ordinary non-label flat browsing and true empty states when all sources succeed", async () => {
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(makePage([]));
    renderFlatBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      includeFilter: false,
      emptyMessage: "No sessions yet.",
    });

    expect(await screen.findByText("No sessions yet.")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-together-flat-denied")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-together-flat-uncounted")).not.toBeInTheDocument();
  });

  it("Should hold back local High rows and selection until a delayed peer Urgent first page settles, and release local as partial on peer failure", async () => {
    const localHighCatalog: SessionLabelSourceCatalog = {
      ...LOCAL_CATALOG,
      labels: [
        ...LOCAL_CATALOG.labels,
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 1,
          archived: false,
        },
      ],
    };
    const omarchyHighCatalog: SessionLabelSourceCatalog = {
      ...OMARCHY_CATALOG,
      labels: [
        ...OMARCHY_CATALOG.labels,
        {
          id: "ol-high",
          group_id: "og-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 1,
          archived: false,
        },
      ],
    };
    const localHighSession = {
      ...primarySessionFixture,
      id: "s-local-high",
      name: "Local High",
      created_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      label_root_id: "s-local-high",
      label_sort_key: {
        value_id: "ll-high",
        position: 1,
        archived: false,
        root_id: "s-local-high",
        created_at: "2026-12-15T12:00:00Z",
      },
    };
    const peerUrgentSession = {
      ...primarySessionFixture,
      id: "s-peer-urgent",
      name: "Peer Urgent",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T11:00:00Z",
      label_root_id: "s-peer-urgent",
      label_sort_key: {
        value_id: "ol-urgent",
        position: 0,
        archived: false,
        root_id: "s-peer-urgent",
        created_at: "2026-12-15T11:00:00Z",
      },
    };

    const renderWithSelection = (
      labelSources: SessionLabelSourcesModel,
      sources: ComputerSessionsSource[]
    ) => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const rowsStore = sessionListGroupRowsLogic.createStore();
      const selection: SessionRowSelection = {
        selectedIds: new Set<string>(),
        mode: false,
        toggle: vi.fn(),
        toggleRange: vi.fn(),
        selectOnly: vi.fn(),
      };
      const view = sessionListViewFixture({
        sort: "created",
        groupBy: "none",
        allProjects: true,
        groupFilters: { pinned: "exclude" },
        labelView: {
          ...DEFAULT_SESSION_LABEL_VIEW_STATE,
          sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
          groupBy: null,
        },
        labelSources,
      });
      const rendered = render(
        <QueryClientProvider client={client}>
          <SessionListGroupSelectionContext value={{ rows: rowsStore, selection }}>
            <SessionListTogetherFlatBody
              collapsedThreads={EMPTY_SET}
              emptyMessage="No matching sessions."
              filtering={false}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              scope={{ kind: "all" }}
              selection={selection}
              sessionActions={sessionLifecycleActionsFixture()}
              sources={sources}
              subagentThreads={{ has: () => false }}
              testIdPrefix="session-sidebar"
              view={view}
            />
          </SessionListGroupSelectionContext>
        </QueryClientProvider>
      );
      return { ...rendered, rowsStore };
    };

    const sources = [
      makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
      makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
    ];
    const labelSources = makeLabelSources([localHighCatalog, omarchyHighCatalog]);

    // 1. Delayed peer first page with Urgent while local settles immediately with High:
    //    NO High row and NO published selection may appear before Urgent settles!
    let resolvePeer: ((page: SessionCatalogPageResponse) => void) | null = null;
    let localSettled = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        localSettled = true;
        return makePage([localHighSession], { label_catalog_revision: "c3" });
      }
      return await new Promise<SessionCatalogPageResponse>(resolve => {
        resolvePeer = resolve;
      });
    });

    const first = renderWithSelection(labelSources, sources);
    await waitFor(() => {
      expect(localSettled).toBe(true);
      expect(resolvePeer).not.toBeNull();
    });
    // Allow TanStack Query to settle the resolved local first-page promise and commit React state.
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 25));
    });
    expect(screen.queryByTestId("session-sidebar-session-s-local-high")).not.toBeInTheDocument();
    const publishedWhilePending = first.rowsStore.getSnapshot().context.groups["together-flat"];
    expect(publishedWhilePending?.sessions ?? []).toEqual([]);
    expect(publishedWhilePending?.visibleOrder ?? []).toEqual([]);

    // Once peer Urgent arrives, Urgent renders BEFORE Local High and selection publishes both in order.
    await act(async () => {
      resolvePeer!(makePage([peerUrgentSession], { label_catalog_revision: "c7" }));
      resolvePeer = null;
    });
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-peer-urgent")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-local-high")).toBeInTheDocument();
    });
    const renderedIds = screen
      .getAllByTestId(/^session-sidebar-session-s-/)
      .map(el => el.getAttribute("data-testid"));
    expect(renderedIds).toEqual([
      "session-sidebar-session-s-peer-urgent",
      "session-sidebar-session-s-local-high",
    ]);
    const publishedAfterSettle = first.rowsStore.getSnapshot().context.groups["together-flat"];
    expect(publishedAfterSettle?.sessions.map(s => s.id)).toEqual([
      "s-peer-urgent",
      "s-local-high",
    ]);
    first.unmount();

    // 2. Peer failure (503) releases local High as partial with the existing partial notice & Retry.
    let rejectPeer: ((err: Error) => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([localHighSession], { label_catalog_revision: "c3" });
      }
      return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
        rejectPeer = reject;
      });
    });

    const second = renderWithSelection(labelSources, sources);
    await waitFor(() => expect(rejectPeer).not.toBeNull());
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 25));
    });
    expect(screen.queryByTestId("session-sidebar-session-s-local-high")).not.toBeInTheDocument();

    await act(async () => {
      rejectPeer!(new Error("503 peer outage"));
      rejectPeer = null;
    });
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-local-high")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-together-flat-uncounted")).toHaveTextContent(
        /Partial results · Not included: omarchy/i
      );
      expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    });
    second.unmount();
  });

  it("Should drop a stale chain on HTTP 409 session_label_stale continuation overflow without current_revision and restart cleanly at page 1 on Retry", async () => {
    const user = userEvent.setup();
    const localSession = {
      ...primarySessionFixture,
      id: "s-local-u",
      name: "Local Urgent",
      created_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
      label_root_id: "s-local-u",
    };
    const omarchyPage1 = {
      ...primarySessionFixture,
      id: "s-omarchy-u1",
      name: "Omarchy Urgent 1",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      label_root_id: "s-omarchy-u1",
    };
    const omarchyFreshHead = {
      ...primarySessionFixture,
      id: "s-omarchy-fresh",
      name: "Omarchy Fresh Head",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T13:00:00Z",
      updated_at: "2026-12-15T13:00:00Z",
      label_root_id: "s-omarchy-fresh",
    };

    let omarchyHeadCalls = 0;
    const omarchyCursors: Array<string | undefined> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const req = (filters ?? {}) as SessionsQuery;
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([localSession], { label_catalog_revision: "c3" });
      }
      omarchyCursors.push(req.cursor);
      if (req.cursor === "cur-overflow") {
        // Typed 409 session_label_stale cursor overflow WITHOUT current_revision.
        throw new SessionApiError("Cursor exclusion budget exceeded", 409, undefined, {
          code: "session_label_stale",
        });
      }
      omarchyHeadCalls += 1;
      if (omarchyHeadCalls === 1) {
        return makePage([omarchyPage1], {
          label_catalog_revision: "c7",
          page: {
            has_more: true,
            next_cursor: "cur-overflow",
            limit: 1,
            total: 2,
            working: 0,
            needs_you: 0,
          },
        });
      }
      return makePage([omarchyFreshHead], { label_catalog_revision: "c7" });
    });

    renderFlatBody({
      sources: [
        makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
        makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
      ],
      labelSources: makeLabelSources([LOCAL_CATALOG, OMARCHY_CATALOG]),
      includeFilter: true,
    });

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-omarchy-u1")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-remote-load-more")).toBeInTheDocument();
    });

    // Advance continuation -> backend returns HTTP 409 session_label_stale (no current_revision).
    await user.click(screen.getByTestId("session-sidebar-remote-load-more"));

    await waitFor(() => {
      expect(screen.queryByTestId("session-sidebar-session-s-omarchy-u1")).not.toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-local-u")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-together-flat-uncounted")).toHaveTextContent(
        /Partial results · Not included: omarchy/i
      );
      expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    });
    // Existing notice only — never expose raw error codes/messages or misleading empty state.
    expect(screen.queryByText(/session_label_stale/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/Cursor exclusion budget exceeded/i)).not.toBeInTheDocument();
    expect(screen.queryByText("No matching sessions.")).not.toBeInTheDocument();

    const cursorsBeforeRetry = omarchyCursors.length;
    await user.click(screen.getByRole("button", { name: "Retry" }));

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-omarchy-fresh")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-local-u")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("session-sidebar-together-flat-uncounted")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    // Restarted strictly at page 1 (cursor: undefined); never replayed cur-overflow.
    expect(omarchyCursors.slice(cursorsBeforeRetry)).toEqual([undefined]);
  });

  it("Should hold back local High rows and selection while a connected peer has pending initial facets or catalog discovery, then order Urgent before High or release partial on failure", async () => {
    const localHighCatalog: SessionLabelSourceCatalog = {
      ...LOCAL_CATALOG,
      labels: [
        ...LOCAL_CATALOG.labels,
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 1,
          archived: false,
        },
      ],
    };
    const omarchyLoadingCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "default",
      profileName: "default",
      revision: "",
      groups: [],
      labels: [],
      status: "loading",
    };
    const omarchyReadyCatalog: SessionLabelSourceCatalog = {
      ...OMARCHY_CATALOG,
      labels: [
        ...OMARCHY_CATALOG.labels,
        {
          id: "ol-high",
          group_id: "og-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 1,
          archived: false,
        },
      ],
    };
    const localHighSession = {
      ...primarySessionFixture,
      id: "s-local-high",
      name: "Local High",
      created_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      label_root_id: "s-local-high",
      label_sort_key: {
        value_id: "ll-high",
        position: 1,
        archived: false,
        root_id: "s-local-high",
        created_at: "2026-12-15T12:00:00Z",
      },
    };
    const peerUrgentSession = {
      ...primarySessionFixture,
      id: "s-peer-urgent",
      name: "Peer Urgent",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T11:00:00Z",
      label_root_id: "s-peer-urgent",
      label_sort_key: {
        value_id: "ol-urgent",
        position: 0,
        archived: false,
        root_id: "s-peer-urgent",
        created_at: "2026-12-15T11:00:00Z",
      },
    };

    let localSettled = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        localSettled = true;
        return makePage([localHighSession], { label_catalog_revision: "c3" });
      }
      return makePage([peerUrgentSession], { label_catalog_revision: "c7" });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const rowsStore = sessionListGroupRowsLogic.createStore();
    const selection: SessionRowSelection = {
      selectedIds: new Set<string>(),
      mode: false,
      toggle: vi.fn(),
      toggleRange: vi.fn(),
      selectOnly: vi.fn(),
    };

    const makeTree = (
      sources: ComputerSessionsSource[],
      labelSources: SessionLabelSourcesModel
    ) => (
      <QueryClientProvider client={client}>
        <SessionListGroupSelectionContext value={{ rows: rowsStore, selection }}>
          <SessionListTogetherFlatBody
            collapsedThreads={EMPTY_SET}
            emptyMessage="No matching sessions."
            filtering={false}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={{ kind: "all" }}
            selection={selection}
            sessionActions={sessionLifecycleActionsFixture()}
            sources={sources}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
            view={sessionListViewFixture({
              sort: "created",
              groupBy: "none",
              allProjects: true,
              groupFilters: { pinned: "exclude" },
              labelView: {
                ...DEFAULT_SESSION_LABEL_VIEW_STATE,
                sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
                groupBy: null,
              },
              labelSources,
            })}
          />
        </SessionListGroupSelectionContext>
      </QueryClientProvider>
    );

    const localSource = makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    // Connected registry entry whose initial facets query is still pending (`read: "connecting"`).
    const peerDiscoveryPending = makeComputerSource({
      key: "cmp_omarchy",
      name: "omarchy",
      read: "connecting",
      count: undefined,
    });
    const pendingLabelSources = makeLabelSources([localHighCatalog, omarchyLoadingCatalog]);

    const rendered = render(makeTree([localSource, peerDiscoveryPending], pendingLabelSources));
    await waitFor(() => expect(localSettled).toBe(true));
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 25));
    });

    // Local High MUST NOT render or publish to selection while the connected peer's discovery is pending.
    expect(screen.queryByTestId("session-sidebar-session-s-local-high")).not.toBeInTheDocument();
    const publishedWhileDiscovering = rowsStore.getSnapshot().context.groups["together-flat"];
    expect(publishedWhileDiscovering?.sessions ?? []).toEqual([]);
    expect(publishedWhileDiscovering?.visibleOrder ?? []).toEqual([]);

    // Once peer facets & catalog settle (`read: "ok"`), Urgent renders before Local High.
    const peerReady = makeComputerSource({ key: "cmp_omarchy", name: "omarchy", read: "ok" });
    const readyLabelSources = makeLabelSources([localHighCatalog, omarchyReadyCatalog]);
    rendered.rerender(makeTree([localSource, peerReady], readyLabelSources));
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-peer-urgent")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-local-high")).toBeInTheDocument();
    });
    const orderedIds = screen
      .getAllByTestId(/^session-sidebar-session-s-/)
      .map(el => el.getAttribute("data-testid"));
    expect(orderedIds).toEqual([
      "session-sidebar-session-s-peer-urgent",
      "session-sidebar-session-s-local-high",
    ]);
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-peer-urgent", "s-local-high"]);

    // Real discovery failure (`read: "failed"`) releases local High as partial with notice + Retry.
    const peerFailed = makeComputerSource({
      key: "cmp_omarchy",
      name: "omarchy",
      read: "failed",
      count: undefined,
    });
    const failedLabelSources = makeLabelSources([
      localHighCatalog,
      { ...omarchyLoadingCatalog, status: "error", error: "503" },
    ]);
    rendered.rerender(makeTree([localSource, peerFailed], failedLabelSources));
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-local-high")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-together-flat-uncounted")).toHaveTextContent(
        /Partial results · Not included: omarchy/i
      );
      expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    });
    rendered.unmount();
  });

  it("Should drop unlabeled peer rows and selection immediately without Retry when /api/sessions returns 403 remote_scope_denied while keeping local rows intact", async () => {
    const localSession = {
      ...primarySessionFixture,
      id: "s-local-plain",
      name: "Local Plain",
      created_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
    };
    const peerSession = {
      ...primarySessionFixture,
      id: "s-peer-plain",
      name: "Peer Plain",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
    };

    let peerMode: "ok" | "403" | "503" | "recovered" = "ok";
    const peerRecovered = {
      ...primarySessionFixture,
      id: "s-peer-recovered",
      name: "Peer Recovered",
      computerId: "cmp_omarchy",
      profile_name: "default",
      created_at: "2026-12-15T13:00:00Z",
      updated_at: "2026-12-15T13:00:00Z",
    };
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) return makePage([localSession]);
      if (peerMode === "403") {
        throw new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" });
      }
      if (peerMode === "503") {
        throw new Error("503 after denial");
      }
      if (peerMode === "recovered") return makePage([peerRecovered]);
      return makePage([peerSession]);
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const rowsStore = sessionListGroupRowsLogic.createStore();
    const selection: SessionRowSelection = {
      selectedIds: new Set<string>(),
      mode: false,
      toggle: vi.fn(),
      toggleRange: vi.fn(),
      selectOnly: vi.fn(),
    };
    const makeTree = (sources: ComputerSessionsSource[]) => (
      <QueryClientProvider client={client}>
        <SessionListGroupSelectionContext value={{ rows: rowsStore, selection }}>
          <SessionListTogetherFlatBody
            collapsedThreads={EMPTY_SET}
            emptyMessage="No matching sessions."
            filtering={false}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={{ kind: "all" }}
            selection={selection}
            sessionActions={sessionLifecycleActionsFixture()}
            sources={sources}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
            view={sessionListViewFixture({
              sort: "created",
              groupBy: "none",
              allProjects: true,
              groupFilters: { pinned: "exclude" },
            })}
          />
        </SessionListGroupSelectionContext>
      </QueryClientProvider>
    );
    const localSource = makeComputerSource({
      key: LOCAL_COMPUTER_ID,
      name: "This computer",
      read: "ok",
    });
    const peerOnline = makeComputerSource({ key: "cmp_omarchy", name: "omarchy", read: "ok" });
    const peerOffline = makeComputerSource({
      key: "cmp_omarchy",
      name: "omarchy",
      read: "offline",
    });

    const rendered = render(makeTree([localSource, peerOnline]));

    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-peer-plain")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-s-local-plain")).toBeInTheDocument();
    });
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-peer-plain", "s-local-plain"]);

    // 200 -> 403 remote_scope_denied while registry & facets stay ok.
    peerMode = "403";
    await act(async () => {
      await client.invalidateQueries();
    });

    await waitFor(() => {
      expect(screen.queryByTestId("session-sidebar-session-s-peer-plain")).not.toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
        /Access to sessions on omarchy was denied/i
      );
    });
    expect(screen.getByTestId("session-sidebar-session-s-local-plain")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-local-plain"]);

    // 200 -> 403 -> 503: pre-403 peer row MUST NOT return to DOM or selection; still NO Retry.
    peerMode = "503";
    await act(async () => {
      await client.invalidateQueries();
    });
    expect(screen.queryByTestId("session-sidebar-session-s-peer-plain")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-together-flat-denied")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-local-plain"]);

    // 200 -> 403 -> facets 403 via buildRemoteSource (#546): source model maps 403 facets
    // to read:"denied" so flat list and remote footer render a denial notice without Retry.
    const facetsRefetch = vi.fn();
    const peerFacetsDenied = buildRemoteSource({
      computer: makeComputerFixture({ id: "cmp_omarchy", name: "omarchy", status: "connected" }),
      facetsQuery: {
        status: "error",
        isError: true,
        error: new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" }),
        data: undefined,
        refetch: facetsRefetch,
      } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
      wsQuery: undefined,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: client,
    });
    expect(peerFacetsDenied.read).toBe("denied");
    expect(peerFacetsDenied.count).toBeNull();
    expect(peerFacetsDenied.detail).toBe("Access denied");
    rendered.rerender(makeTree([localSource, peerFacetsDenied]));
    expect(screen.queryByTestId("session-sidebar-session-s-peer-plain")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
      /Access to sessions on omarchy was denied/i
    );
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

    // 200 -> 403 -> offline: offline cache MUST NOT resurface peer row or selection; still NO Retry.
    rendered.rerender(makeTree([localSource, peerOffline]));
    expect(screen.queryByTestId("session-sidebar-session-s-peer-plain")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-together-flat-denied")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-local-plain"]);

    // New authorized 200 releases cleanly.
    peerMode = "recovered";
    rendered.rerender(makeTree([localSource, peerOnline]));
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-peer-recovered")).toBeInTheDocument();
      expect(screen.queryByTestId("session-sidebar-together-flat-denied")).not.toBeInTheDocument();
    });
    expect(
      rowsStore.getSnapshot().context.groups["together-flat"]?.sessions.map(s => s.id)
    ).toEqual(["s-peer-recovered", "s-local-plain"]);
    rendered.unmount();
    client.clear();
  });

  it("distinguishes facets 403 denial (no Retry) from transport 503 failure (keeps Retry) across flat and grouped Together List (#546)", async () => {
    const user = userEvent.setup();
    const localSession = {
      ...primarySessionFixture,
      id: "s-local-546",
      name: "Local 546",
      created_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
    };
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(makePage([localSession]));

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const rowsStore = sessionListGroupRowsLogic.createStore();
    const selection: SessionRowSelection = {
      selectedIds: new Set<string>(),
      mode: false,
      toggle: vi.fn(),
      toggleRange: vi.fn(),
      selectOnly: vi.fn(),
    };
    const localSource = makeComputerSource({
      key: LOCAL_COMPUTER_ID,
      name: "This computer",
      read: "ok",
    });
    const deniedRefetch = vi.fn();
    const deniedSource = buildRemoteSource({
      computer: makeComputerFixture({ id: "cmp_denied", name: "omarchy", status: "connected" }),
      facetsQuery: {
        status: "error",
        isError: true,
        error: new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" }),
        data: undefined,
        refetch: deniedRefetch,
      } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
      wsQuery: undefined,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: client,
    });
    const transportRefetch = vi.fn();
    const transportFailedSource = buildRemoteSource({
      computer: makeComputerFixture({ id: "cmp_503", name: "hetzner", status: "connected" }),
      facetsQuery: {
        status: "error",
        isError: true,
        error: new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" }),
        data: undefined,
        refetch: transportRefetch,
      } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
      wsQuery: undefined,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: client,
    });
    expect(deniedSource.read).toBe("denied");
    expect(transportFailedSource.read).toBe("failed");

    // 1. Together flat list: denied source renders denial notice without Retry,
    //    while transport failure renders ScopedComputerError with clickable Retry.
    const flatRendered = render(
      <QueryClientProvider client={client}>
        <SessionListGroupSelectionContext value={{ rows: rowsStore, selection }}>
          <SessionListTogetherFlatBody
            collapsedThreads={EMPTY_SET}
            emptyMessage="No matching sessions."
            filtering={false}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={{ kind: "all" }}
            selection={selection}
            sessionActions={sessionLifecycleActionsFixture()}
            sources={[localSource, deniedSource, transportFailedSource]}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
            view={sessionListViewFixture({
              sort: "created",
              groupBy: "none",
              allProjects: true,
              groupFilters: { pinned: "exclude" },
            })}
          />
        </SessionListGroupSelectionContext>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByTestId("session-sidebar-session-s-local-546")).toBeInTheDocument();
    });
    expect(screen.getByTestId("session-sidebar-together-flat-denied")).toHaveTextContent(
      /Access to sessions on omarchy was denied/i
    );
    const transportRow = screen.getByTestId("computer-load-error-cmp_503");
    expect(transportRow).toHaveAttribute("role", "alert");
    expect(transportRow).toHaveTextContent("Couldn't load sessions from hetzner");
    const retryButtons = screen.getAllByRole("button", { name: "Retry" });
    expect(retryButtons).toHaveLength(1);
    await user.click(retryButtons[0]!);
    expect(transportRefetch).toHaveBeenCalledTimes(1);
    expect(deniedRefetch).not.toHaveBeenCalled();
    flatRendered.unmount();

    // 2. Together grouped list (Project): SessionListRemoteFooter renders ScopedComputerError
    //    with denied=true (role="status", no Retry) for 403 and alert+Retry for 503.
    const groupedRendered = render(
      <QueryClientProvider client={client}>
        <SessionListGroupSelectionContext value={{ rows: rowsStore, selection }}>
          <SessionListTogetherProjectGroups
            collapsedThreads={EMPTY_SET}
            emptyMessage="No matching sessions."
            filtering={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sources={[localSource, deniedSource, transportFailedSource]}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
            view={sessionListViewFixture({
              sort: "created",
              groupBy: "project",
              allProjects: true,
              groupFilters: { pinned: "exclude" },
            })}
          />
        </SessionListGroupSelectionContext>
      </QueryClientProvider>
    );
    const deniedFooterRow = screen.getByTestId("computer-load-denied-cmp_denied");
    expect(deniedFooterRow).toHaveAttribute("role", "status");
    expect(deniedFooterRow).toHaveTextContent("Access to sessions on omarchy was denied.");
    expect(deniedFooterRow.querySelector("button")).toBeNull();
    const transportFooterRow = screen.getByTestId("computer-load-error-cmp_503");
    expect(transportFooterRow).toHaveAttribute("role", "alert");
    expect(transportFooterRow.querySelector("button")).toHaveTextContent("Retry");
    groupedRendered.unmount();
    client.clear();
  });
});

// Invariant (#2471): a Together grouped list mounts the always-on read notice per answered
// computer, over that computer's own read and groups, so no computer reports another's state.
describe("SessionListTogetherProjectGroups always-on read notice", () => {
  it("Should report a computer's failed read once, only for that computer", async () => {
    mockAgentInstancesRead.mockReset().mockRejectedValue(new Error("down"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const facets = { by_workspace: [], instance_threads: "exclude" } as never;
    const local = makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer", facets });
    const offline = makeComputerSource({ key: "cmp_omarchy", name: "omarchy", read: "failed" });
    render(
      <QueryClientProvider client={client}>
        <SessionListTogetherProjectGroups
          collapsedThreads={EMPTY_SET}
          emptyMessage="No matching sessions."
          filtering={false}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          sources={[local, offline]}
          subagentThreads={{ has: () => false }}
          testIdPrefix="session-sidebar"
          view={sessionListViewFixture({
            groupBy: "project",
            allProjects: true,
            alwaysOn: "drawer",
            alwaysOnPlacement: "drawer",
            placementParams: { instance_threads: "exclude" },
          })}
        />
      </QueryClientProvider>
    );

    const status = await screen.findByTestId(
      `session-sidebar-${LOCAL_COMPUTER_ID}-always-on-read-status`
    );
    await waitFor(() => expect(status).toHaveTextContent("Couldn’t load always-on agents"));
    expect(mockAgentInstancesRead).not.toHaveBeenCalledWith("cmp_omarchy");
    expect(screen.queryByTestId("session-sidebar-cmp_omarchy-always-on-read-status")).toBeNull();
    expect(screen.getAllByText("Couldn’t load always-on agents")).toHaveLength(1);
    client.clear();
  });
});
