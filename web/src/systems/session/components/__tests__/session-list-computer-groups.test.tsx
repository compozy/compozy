// Suite: Together flat List denial, partial-result, and ordinary empty presentation (UT-009)
// Invariant: SessionListTogetherFlatBody renders explicit per-profile denial notes without Retry
//            or misleading empty states on 403, preserves healthy sibling rows with partial-result
//            attribution, isolates Retry to retryable 503 profiles on mixed 403+503, and keeps
//            ordinary non-label flat browsing and true empty states unchanged.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionsQuery } from "../../types";
import { SessionListTogetherFlatBody } from "../session-list/session-list-computer-groups";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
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
}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = sessionListViewFixture({
    sort: "created",
    groupBy: "none",
    allProjects: true,
    groupFilters: { pinned: "exclude" },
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
});
