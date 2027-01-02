// Suite: Separate computer sections, states, headers, drag refusal, search hiding and Not counted footer (T-F7)
// Invariant: Each computer section renders its truthful read state (S1-S6, Q9), never fabricates
//            a zero count for failed/connecting/offline_empty computers (S11), folds offline/empty
//            computers by default (C6, S3), suppresses `+` without sessions:operate (F11) or local
//            execution (S12), hides zero-match online/offline sections during search (Opus 6, Astra 15),
//            and refuses real cross-computer row drags with the canonical message (F7, Astra 21).
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { resetProfileViews, setProfileView } from "@/systems/profiles/stores/profile-view-store";
import {
  clearActiveWorkspaceSelection,
  computerWorkspacesOptions,
  setActiveWorkspaceId,
  type DataScope,
} from "@/systems/workspace";

import { SessionApiError } from "../../adapters/session-api-errors";
import * as sessionCatalogApi from "../../adapters/session-catalog-api";
import { buildRemoteSource } from "../../lib/computer-sessions-source-helpers";
import { getUnlabeledCatalogDenialStore } from "../../lib/session-unlabeled-catalog-denial";

import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { useSessionListComputerView } from "../../hooks/use-session-list-computer-view";
import { useSessionListSelection } from "../../hooks/use-session-list-selection";
import { useSessionListView } from "../../hooks/use-session-list-view";
import { sessionSidebarStore } from "../../hooks/use-session-sidebar-state";
import { sessionCatalogOptions } from "../../lib/session-catalog-options";
import { SessionListComputerContext } from "../../lib/session-list-computer";
import { projectSessionGroup, sessionListGroupFilters } from "../../lib/session-list-groups";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { sessionLabelCatalogOptions } from "../../lib/session-labels-query-options";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "../../lib/session-labels-view-state";
import { sessionCatalogScopedFilters } from "../../lib/session-catalog-scope";
import {
  readCachedOfflineLabelMatchesForComputer,
  readCachedOfflineThreadsForComputer,
} from "../../lib/session-offline-catalog";
import { sessionRowKey } from "../../lib/session-row-ref";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { SessionList } from "../session-list/session-list";
import { SessionListGroupBody } from "../session-list/session-list-group-body";
import { SessionListRow } from "../session-list/session-list-row";
import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
} from "../../hooks/use-computer-sessions-sources";
import { useMultiComputerLabelFacets } from "../../hooks/use-multi-computer-label-facets";
import { useSessionLabelSources } from "../../hooks/use-session-label-sources";
import { useDeniedComputerSource } from "../../hooks/use-unlabeled-catalog-denial";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import { useSessionListDnd } from "../../hooks/use-session-list-dnd";
import { useSessionWindowComputerControls } from "../../hooks/use-session-window-computer-controls";
import { sessionFacetsOptions } from "../../lib/session-catalog-options";
import { getLabelFacetDenialStore } from "../../lib/session-label-facet-denial";
import { buildComputerPopulationFilters } from "../../lib/session-list-computer-filter";
import { sessionKeys } from "../../lib/query-keys";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionPayload } from "../../types";
import { SessionListComputerSection } from "../session-list/session-list-computer-section";
import { SessionListTotals } from "../session-list/session-list-totals";

const EMPTY_SET = new Set<string>();

function makeSource(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  const isLocal = overrides.key === LOCAL_COMPUTER_ID;
  return {
    isLocal,
    computer: LOCAL_COMPUTER,
    read: "ok",
    detail: isLocal ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    ...overrides,
  };
}

function renderSection(
  source: ComputerSessionsSource,
  options: {
    search?: string;
    onOpenComputerDetails?: (id: string) => void;
    client?: QueryClient;
  } = {}
) {
  const client =
    options.client ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onNewSession = vi.fn();
  const result = render(
    <QueryClientProvider client={client}>
      <SessionListComputerSection
        collapsedThreads={EMPTY_SET}
        groupBy="project"
        onNewSession={onNewSession}
        onOpenComputerDetails={options.onOpenComputerDetails}
        onSelectSession={vi.fn()}
        onThreadBranchChange={vi.fn()}
        search={options.search ?? ""}
        scope={{ kind: "all" }}
        sessionActions={sessionLifecycleActionsFixture()}
        source={source}
        subagentThreads={{ has: () => false }}
        testIdPrefix="test"
      />
    </QueryClientProvider>
  );
  return { ...result, client, onNewSession };
}

function LocalDragSourceRow() {
  const dnd = useSessionListDnd(
    {
      folders: [],
      moveSession: vi.fn(),
      reorderFolders: vi.fn(),
      reorderSessions: vi.fn(),
    },
    { manual: true, reorderable: true, computerId: LOCAL_COMPUTER_ID }
  );
  const handlers = dnd.sessionRow(
    "local_sess_1",
    { folderId: null, ids: ["local_sess_1"] },
    undefined,
    undefined,
    false,
    LOCAL_COMPUTER_ID
  );
  return (
    <div data-testid="local-drag-row" {...handlers}>
      Local session
    </div>
  );
}

function createDataTransfer() {
  return {
    dropEffect: "move",
    effectAllowed: "all",
    setData: vi.fn(),
    getData: vi.fn(() => ""),
  };
}

describe("SessionListComputerSection and Not counted footer (T-F7)", () => {
  it("Should render failed, needs_pro, incompatible and offline_empty notes without fabricating counts", () => {
    const failed = makeSource({
      key: "cmp_fail",
      name: "devbox",
      read: "failed",
      count: null,
    });
    renderSection(failed);
    expect(screen.getByText(/Couldn't load sessions from devbox/i)).toBeInTheDocument();
    const retry = screen.getByRole("button", { name: "Retry" });
    fireEvent.click(retry);
    expect(failed.retry).toHaveBeenCalledTimes(1);

    const denied = makeSource({
      key: "cmp_denied",
      name: "locked-box",
      read: "denied",
      detail: "Access denied",
      count: null,
      canOperate: false,
      canCreate: false,
    });
    renderSection(denied);
    const deniedRow = screen.getByTestId("computer-load-denied-cmp_denied");
    expect(deniedRow).toHaveAttribute("role", "status");
    expect(deniedRow).toHaveTextContent("Access to sessions on locked-box was denied.");
    expect(deniedRow.querySelector("button")).toBeNull();

    const needsPro = makeSource({
      key: "cmp_pro",
      name: "mini-build",
      read: "needs_pro",
      detail: "Needs Pro",
      count: null,
      canOperate: false,
      canCreate: false,
    });
    renderSection(needsPro);
    expect(
      screen.getByText("Pro lists sessions from more than one remote computer.")
    ).toBeInTheDocument();

    const onDetails = vi.fn();
    const incompatible = makeSource({
      key: "cmp_old",
      name: "gpu-vm",
      read: "incompatible",
      detail: "Update needed",
      count: null,
      canOperate: false,
      canCreate: false,
    });
    renderSection(incompatible, { onOpenComputerDetails: onDetails });
    expect(
      screen.getByText("Update CompozyOS on gpu-vm to list its sessions.")
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(onDetails).toHaveBeenCalledWith("cmp_old");

    // Offline empty defaults to folded (C6/S3) and offers Reconnect, never 0 count.
    const offlineEmpty = makeSource({
      key: "cmp_off",
      name: "homelab",
      read: "offline_empty",
      detail: "Offline · 2h ago",
      count: null,
      canOperate: false,
      canCreate: false,
    });
    renderSection(offlineEmpty);
    const offlineSection = screen.getByTestId("test-computer-cmp_off");
    expect(offlineSection).toHaveAttribute("data-collapsed", "true");
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeInTheDocument();
  });

  it("Should suppress + when canCreate is false (S12 / F11) and refuse a real cross-computer row drag (F7 / Astra 21)", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const noOperate = makeSource({
      key: "cmp_ro",
      name: "readonly-box",
      read: "ok",
      count: 1,
      canOperate: false,
      canCreate: false,
    });
    render(
      <QueryClientProvider client={client}>
        <LocalDragSourceRow />
        <SessionListComputerSection
          collapsedThreads={EMPTY_SET}
          groupBy="project"
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          search=""
          sessionActions={sessionLifecycleActionsFixture()}
          source={noOperate}
          subagentThreads={{ has: () => false }}
          testIdPrefix="test"
        />
      </QueryClientProvider>
    );
    expect(screen.queryByRole("button", { name: /New session/i })).not.toBeInTheDocument();

    const dragRow = screen.getByTestId("local-drag-row");
    const section = screen.getByTestId("test-computer-cmp_ro");
    const dataTransfer = createDataTransfer();

    fireEvent.dragStart(dragRow, { dataTransfer });
    fireEvent.dragOver(section, { dataTransfer });
    expect(screen.getByTestId("test-computer-cmp_ro-drop-refused")).toHaveTextContent(
      "Sessions stay on the computer that runs them."
    );
    expect(dataTransfer.dropEffect).toBe("none");

    fireEvent.dragEnd(dragRow, { dataTransfer });
    expect(screen.queryByTestId("test-computer-cmp_ro-drop-refused")).not.toBeInTheDocument();
  });

  it("Should hide online zero-match sections and filter offline sections from cached rows during search (Opus 6 / Astra 15)", () => {
    const onlineZero = makeSource({
      key: "cmp_zero",
      name: "empty-box",
      read: "ok",
      count: 0,
    });
    const { container } = renderSection(onlineZero, { search: "webhook" });
    expect(container).toBeEmptyDOMElement();

    const offlineClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const cachedPage: Omit<SessionCatalogPageResponse, "sessions"> & {
      sessions: SessionPayload[];
    } = {
      sessions: [
        {
          ...primarySessionFixture,
          id: "off_1",
          name: "Retry SPEI webhook",
          computerId: "cmp_off",
        },
        { ...primarySessionFixture, id: "off_2", name: "Vacuum archive", computerId: "cmp_off" },
      ],
      page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
    };
    offlineClient.setQueryData(
      sessionKeys.forComputer("cmp_off").catalogPage({
        all_workspaces: true,
        all_profiles: true,
        ...buildComputerPopulationFilters({
          shelf: "active",
          showAutomation: false,
          excludePinned: true,
          search: "webhook",
        }),
      }),
      cachedPage
    );

    const unrelated = [
      { id: "archived-match", filters: { archive: "only" as const } },
      { id: "later-match", filters: { later: "only" as const } },
    ];
    for (const { id, filters } of unrelated) {
      offlineClient.setQueryData(
        sessionKeys.forComputer("cmp_off").catalogPage({
          all_workspaces: true,
          all_profiles: true,
          ...buildComputerPopulationFilters({
            shelf: "active",
            showAutomation: false,
            excludePinned: true,
            search: "webhook",
          }),
          ...filters,
        }),
        { ...cachedPage, sessions: [{ ...primarySessionFixture, id, name: "Unrelated webhook" }] }
      );
    }

    const offlineSource = makeSource({
      key: "cmp_off",
      name: "workstation",
      read: "offline",
      detail: "Offline · 2h ago",
      count: 2,
      canOperate: false,
      canCreate: false,
    });

    const matchRender = renderSection(offlineSource, {
      search: "webhook",
      client: offlineClient,
    });
    expect(matchRender.getByTestId("test-computer-cmp_off")).toBeInTheDocument();
    expect(
      matchRender.getByTestId("test-computer-cmp_off-offline-search-note")
    ).toBeInTheDocument();
    expect(matchRender.queryByText("Unrelated webhook")).not.toBeInTheDocument();
    matchRender.unmount();

    const noMatchRender = renderSection(offlineSource, {
      search: "definitely-absent",
      client: offlineClient,
    });
    expect(noMatchRender.container).toBeEmptyDOMElement();
  });

  // Invariant: the text and the placement of a section belong to the same read. A draft that the
  // list does not read yet hides no section and says nothing about its matches (BR-8).
  it("Should keep the sections of a Drawer list until its text settles", async () => {
    clearActiveWorkspaceSelection();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const scopeId = "separate-drawer-draft-search";
    const registry = {
      local: DEFAULT_COMPUTERS_LIST.local,
      computers: [
        {
          ...DEFAULT_COMPUTERS_LIST.computers[0]!,
          id: "cmp_studio",
          name: "Studio",
          status: "connected" as const,
          enabled: true,
        },
      ],
    };
    client.setQueryData(computersListOptions(true).queryKey, registry);
    sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "project" });
    sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
    sessionSidebarStore.trigger.alwaysOnChanged({ scopeId, alwaysOn: "drawer" });

    const main = { ...primarySessionFixture, id: "main", name: "Audit", workspace_id: "ws_studio" };
    const searches: URL[] = [];
    const json = (body: unknown, status = 200) => Response.json(body, { status });
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost");
      const { pathname, searchParams } = url;
      const studio = pathname.startsWith("/c/cmp_studio/");
      const path = pathname.replace("/c/cmp_studio", "");
      // Each computer holds always-on agents only, so a placed read has no rows.
      const placed = searchParams.get("instance_threads") === "exclude";
      const all = studio && !placed ? 1 : 0;
      if (path === "/api/computers") return json(registry);
      if (path === "/api/profiles/selection") return json({ active: "default", view: "default" });
      if (path === "/api/profiles")
        return json([{ id: "default", name: "default", default: true }]);
      if (path === "/api/workspaces") {
        return json({
          workspaces: studio ? [{ id: "ws_studio", name: "Studio app", root_dir: "/tmp/app" }] : [],
        });
      }
      if (path === "/api/agent-instances") {
        return json({ instances: [], next_cursor: "", max_active_instances: 0, active_count: 0 });
      }
      if (path === "/api/session-labels") {
        return json({
          revision: "c1",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (path === "/api/settings/shell") return json({ config: { sessions: {} } });
      if (path === "/api/sessions/folders") return json({ folders: [] });
      if (path === "/api/sessions/facets") {
        const facets = {
          all,
          working: 0,
          needs_you: 0,
          idle: all,
          finished: 0,
          terminal_approvals: 0,
          instances_needing_attention: 0,
          board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
        };
        return json({
          facets,
          by_workspace: all > 0 ? [{ workspace_id: "ws_studio", facets }] : [],
          by_profile: [],
          later: 0,
          ...(placed ? { instance_threads: "exclude" } : {}),
        });
      }
      if (path === "/api/sessions") {
        if (searchParams.has("q")) searches.push(url);
        const sessions = searchParams.get("pinned") === "only" || all === 0 ? [] : [main];
        return json({
          sessions,
          page: { has_more: false, next_cursor: "", limit: 50, total: sessions.length },
        });
      }
      return json({ error: "not found" }, 404);
    });

    function DrawerList() {
      const view = useSessionListView({ scope: { kind: "all" } });
      return (
        <SessionList
          collapsedThreadIds={[]}
          disconnected={false}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          sessions={view.catalog?.sessions ?? []}
          subagentThreadIds={[]}
          testIdPrefix="drawer"
          view={view}
        />
      );
    }

    try {
      render(
        <QueryClientProvider client={client}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeId}>
              <DrawerList />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const toggle = () => screen.getByTestId("drawer-computer-cmp_studio-toggle");
      await waitFor(() => expect(toggle()).toHaveTextContent(/0$/));

      fireEvent.change(screen.getByRole("searchbox", { name: "Search sessions" }), {
        target: { value: "Audit" },
      });
      expect(toggle()).toBeInTheDocument();
      expect(screen.queryByText(/^No sessions match/)).not.toBeInTheDocument();

      await waitFor(() => expect(toggle()).toHaveTextContent(/1$/));
      expect(searches.some(url => url.pathname.startsWith("/c/cmp_studio/"))).toBe(true);
      expect(searches.filter(url => url.searchParams.has("instance_threads"))).toEqual([]);
    } finally {
      fetchSpy.mockRestore();
      client.clear();
    }
  });

  it("Should select the same Profile group from both computer sections", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const view = sessionListViewFixture({ groupBy: "profile" });
    const sessionActions = sessionLifecycleActionsFixture();
    const computers = ["local", "cmp_remote"];
    const groups = computers.map(computerId => ({
      ...projectSessionGroup(
        "ws-shared",
        { all: 1, working: 0, needs_you: 0 },
        {
          workspaces: [{ id: "ws-shared", name: "Shared" }],
          lens: { profile: "default" },
          computerId,
        },
        "en"
      ),
      key: "profile:default",
      kind: "profile" as const,
    }));
    for (const [index, computerId] of computers.entries()) {
      const group = groups[index]!;
      const filters = sessionCatalogScopedFilters(
        group.scope,
        sessionListGroupFilters(view, group, true),
        group.lens
      );
      client.setQueryData(sessionKeys.forComputer(computerId).folders("ws-shared", "default"), []);
      client.setQueryData(sessionCatalogOptions(filters, computerId).queryKey, {
        pageParams: [undefined],
        pages: [
          {
            sessions: [
              {
                ...primarySessionFixture,
                id: "shared-session",
                name: `Session on ${computerId}`,
                computerId,
              },
            ],
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          },
        ],
      });
    }

    function SeparateGroups() {
      const { bulk, groupSelection } = useSessionListSelection({
        grouped: true,
        selectionKey: "separate-profile",
        shelf: "active",
        sessions: [],
        visibleThreads: [],
        collapsedThreads: EMPTY_SET,
        sessionActions,
      });
      return (
        <div data-testid="selection-host" onKeyDown={bulk.onKeyDown}>
          <SessionListGroupSelectionContext value={groupSelection}>
            {groups.map((group, index) => (
              <section key={computers[index]}>
                <SessionListGroupBody
                  group={group}
                  path={[index]}
                  filtering={false}
                  view={view}
                  collapsedThreads={EMPTY_SET}
                  subagentThreads={{ has: () => false }}
                  onThreadBranchChange={vi.fn()}
                  onSelectSession={vi.fn()}
                  onNewSession={vi.fn()}
                  sessionActions={sessionActions}
                  renderSubgroup={() => null}
                  testIdPrefix={computers[index]!}
                />
              </section>
            ))}
          </SessionListGroupSelectionContext>
          <output data-testid="selection-count">{bulk.rowSelection.selectedIds.size}</output>
        </div>
      );
    }

    render(
      <QueryClientProvider client={client}>
        <SeparateGroups />
      </QueryClientProvider>
    );
    expect(screen.getByText("Session on local")).toBeInTheDocument();
    expect(screen.getByText("Session on cmp_remote")).toBeInTheDocument();
    fireEvent.keyDown(screen.getByTestId("selection-host"), { key: "a", metaKey: true });
    expect(screen.getByTestId("selection-count")).toHaveTextContent("2");
  });

  it("Should render Not counted footer naming unanswered computers (R9)", () => {
    render(
      <SessionListTotals
        testIdPrefix="test"
        totals={{ needsYou: 2, working: 1, idle: 4 }}
        uncountedNames={["devbox", "homelab"]}
      />
    );
    expect(screen.getByTestId("test-not-counted")).toHaveTextContent(
      "Not counted: devbox, homelab"
    );
  });

  it("Should keep offline computer read-only (including label editing), exclude unpermitted orphan children via real offline boundary, and restore totals + editability on reconnect (UT-008)", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const urgentLabel = {
      id: "l-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      group_id: "g-prio",
      position: 0,
      archived: false,
    };
    const offlineCachedRoot: SessionPayload = {
      ...primarySessionFixture,
      id: "off-root",
      name: "Cached root",
      computerId: "cmp_omarchy",
      lineage: undefined,
      label_root_id: "off-root",
      session_labels: [urgentLabel],
    };
    const permittedChild: SessionPayload = {
      ...primarySessionFixture,
      id: "off-child-ok",
      name: "Permitted child",
      computerId: "cmp_omarchy",
      tree_parent_session_id: "off-root",
      label_root_id: "off-root",
    };
    const orphanChild: SessionPayload = {
      ...primarySessionFixture,
      id: "off-child-orphan",
      name: "Hidden orphan child",
      computerId: "cmp_omarchy",
      tree_parent_session_id: "unpermitted-parent",
      label_root_id: "unpermitted-parent",
    };

    // Supply ALL THREE rows (permitted root, permitted child, AND unpermitted orphan child)
    // directly into the cached catalog page so the real offline read/filter boundary filters them.
    const cachedPage: SessionCatalogPageResponse = {
      sessions: [offlineCachedRoot, permittedChild, orphanChild],
      page: { has_more: false, next_cursor: "", limit: 50, total: 3 },
    };
    const filters = sessionCatalogScopedFilters(
      { kind: "all" },
      buildComputerPopulationFilters({ shelf: "active", showAutomation: false }),
      { all_profiles: true }
    );
    client.setQueryData(sessionCatalogOptions(filters, "cmp_omarchy").queryKey, {
      pageParams: [undefined],
      pages: [cachedPage],
    });
    client.setQueryData(sessionKeys.forComputer("cmp_omarchy").labelCatalogForProfile("default"), {
      revision: "c1",
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [urgentLabel],
    });

    // 1. Real offline read/filter boundary keeps permitted root + child and excludes orphanChild.
    const unfilteredOffline = readCachedOfflineThreadsForComputer(client, "cmp_omarchy", filters);
    expect(unfilteredOffline.sessions.map(s => s.id)).toEqual(["off-root", "off-child-ok"]);
    expect(unfilteredOffline.sessions.map(s => s.id)).not.toContain("off-child-orphan");

    const labelFilteredOffline = readCachedOfflineThreadsForComputer(client, "cmp_omarchy", {
      ...filters,
      label: ["l-urgent"],
    });
    expect(labelFilteredOffline.sessions.map(s => s.id)).toEqual(["off-root", "off-child-ok"]);

    // 2. Real SessionListRow + SessionListComputerSection prove label editing permissions are
    //    disabled while offline and restored on reconnect.
    const openLabelPicker = vi.fn();
    const computerEntriesFor = (offline: boolean, canOperate: boolean) =>
      new Map(
        unfilteredOffline.sessions.map(row => [
          sessionRowKey({ computerId: "cmp_omarchy", sessionId: row.id }),
          {
            id: "cmp_omarchy",
            name: "omarchy",
            platform: "linux_x86_64" as const,
            iconKind: "desktop" as const,
            offline,
            canOperate,
          },
        ])
      );
    const offlineComputerMap = computerEntriesFor(true, false);
    const onlineComputerMap = computerEntriesFor(false, true);

    const offlineSource = makeSource({
      key: "cmp_omarchy",
      name: "omarchy",
      read: "offline",
      detail: "Offline · cached",
      count: null,
      canOperate: false,
      canCreate: false,
    });
    const renderOfflineOrOnline = (
      source: ComputerSessionsSource,
      computerMap: typeof offlineComputerMap
    ) => (
      <QueryClientProvider client={client}>
        <SessionLabelPickerContext value={openLabelPicker}>
          <SessionListComputerContext value={computerMap}>
            <SessionListComputerSection
              collapsedThreads={EMPTY_SET}
              groupBy="none"
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              search=""
              scope={{ kind: "all" }}
              sessionActions={sessionLifecycleActionsFixture()}
              source={source}
              subagentThreads={{ has: () => false }}
              testIdPrefix="test"
            />
            {unfilteredOffline.sessions.map(row => (
              <SessionListRow
                key={row.id}
                session={row}
                computerId="cmp_omarchy"
                onSelect={vi.fn()}
                sessionActions={sessionLifecycleActionsFixture()}
                testIdPrefix="offline-row"
              />
            ))}
          </SessionListComputerContext>
        </SessionLabelPickerContext>
      </QueryClientProvider>
    );

    const { rerender } = render(renderOfflineOrOnline(offlineSource, offlineComputerMap));

    // Offline: permitted root + child visible, orphanChild absent, New session absent,
    // AND root label marks are read-only (no aria-haspopup="dialog", aria-label="Labels, …", clicking never opens picker).
    expect(screen.getByText("Cached root")).toBeInTheDocument();
    expect(screen.getByText("Permitted child")).toBeInTheDocument();
    expect(screen.queryByText(orphanChild.name!)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New session/i })).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-row-actions-off-root")).not.toBeInTheDocument();
    const offlineMarks = screen.getByTestId("offline-row-labels-marks-off-root");
    expect(offlineMarks).not.toHaveAttribute("aria-haspopup", "dialog");
    expect(offlineMarks).toHaveAttribute("aria-label", expect.stringMatching(/^Labels, /));
    fireEvent.click(offlineMarks);
    expect(openLabelPicker).not.toHaveBeenCalled();

    // Reconnect restores online state, live count, New session +, and editable label picker trigger.
    const reconnectedSource = makeSource({
      key: "cmp_omarchy",
      name: "omarchy",
      read: "ok",
      detail: "via LAN",
      count: 3,
      canOperate: true,
      canCreate: true,
    });
    rerender(renderOfflineOrOnline(reconnectedSource, onlineComputerMap));
    expect(screen.getByRole("button", { name: /New session/i })).toBeInTheDocument();
    expect(screen.getByTestId("test-computer-cmp_omarchy")).toHaveTextContent("3");
    const onlineMarks = screen.getByTestId("offline-row-labels-marks-off-root");
    expect(onlineMarks).toHaveAttribute("aria-haspopup", "dialog");
    expect(onlineMarks).toHaveAttribute("aria-label", expect.stringMatching(/^Edit labels, /));
    fireEvent.click(onlineMarks);
    expect(openLabelPicker).toHaveBeenCalledTimes(1);
    expect(openLabelPicker).toHaveBeenCalledWith(
      expect.objectContaining({
        computerId: "cmp_omarchy",
        targets: [expect.objectContaining({ id: "off-root" })],
      })
    );
    client.clear();
  });

  it("Should filter offline multi-profile computer caches per profile and fail closed without a cached catalog or known membership", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerId = "cmp_peer_multi" as const;

    const urgentLabelA = {
      id: "ll-a-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      group_id: "lg-a-prio",
      position: 0,
      archived: false,
    };
    const lowLabelA = {
      id: "ll-a-low",
      name: "Low",
      name_key: "low",
      color: "#64748B",
      group_id: "lg-a-prio",
      position: 1,
      archived: false,
    };
    const catalogA: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer",
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "ca3",
      status: "offline",
      groups: [
        { id: "lg-a-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [urgentLabelA, lowLabelA],
    };
    const catalogB: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "cb1",
      status: "offline",
      groups: [],
      labels: [],
    };
    const catalogUnverified: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer",
      profileId: "prof-unverified",
      profileName: "Unverified",
      revision: "",
      status: "offline",
      groups: [],
      labels: [],
    };

    // Prime an all_profiles cached page holding rows from all 3 profiles, including one row
    // with unknown session_labels (undefined).
    const aUrgent: SessionPayload = {
      ...primarySessionFixture,
      id: "a-urgent",
      name: "Profile A Urgent",
      profile_name: "prof-a",
      label_root_id: "a-urgent",
      session_labels: [urgentLabelA],
    };
    const aLow: SessionPayload = {
      ...primarySessionFixture,
      id: "a-low",
      name: "Profile A Low",
      profile_name: "prof-a",
      label_root_id: "a-low",
      session_labels: [lowLabelA],
    };
    const aUnknown: SessionPayload = {
      ...primarySessionFixture,
      id: "a-unknown",
      name: "Profile A Unknown Membership",
      profile_name: "prof-a",
      label_root_id: "a-unknown",
      session_labels: undefined,
    };
    const bUnlabeled: SessionPayload = {
      ...primarySessionFixture,
      id: "b-unlabeled",
      name: "Profile B Unlabeled",
      profile_name: "prof-b",
      label_root_id: "b-unlabeled",
      session_labels: [],
    };
    const unverifiedRow: SessionPayload = {
      ...primarySessionFixture,
      id: "u-row",
      name: "Unverified Profile Row",
      profile_name: "prof-unverified",
      label_root_id: "u-row",
      session_labels: [urgentLabelA],
    };

    const cachedQuery = sessionCatalogOptions(
      { all_workspaces: true, all_profiles: true, include_labels: true },
      peerId
    );
    client.setQueryData(cachedQuery.queryKey, {
      pages: [
        {
          sessions: [aUrgent, aLow, aUnknown, bUnlabeled, unverifiedRow],
          page: { has_more: false, limit: 50, total: 5, working: 0, needs_you: 0 },
        } satisfies SessionCatalogPageResponse,
      ],
      pageParams: [undefined],
    });

    const sources = [catalogA, catalogB, catalogUnverified];
    const labelSources = {
      sources,
      bySourceKey: new Map(
        sources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
      ),
      facets: buildSharedLabelFacets(sources),
      hasAnySupportedSource: true,
    };

    // 1. Include Urgent: returns ONLY a-urgent (excludes a-low, a-unknown, b-unlabeled, and u-row without cached revision).
    const urgentMatches = readCachedOfflineLabelMatchesForComputer({
      queryClient: client,
      computerId: peerId,
      scope: { kind: "all" },
      baseFilters: { include_labels: true },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [{ computerId: peerId, profileId: "prof-a", id: urgentLabelA.id }],
      },
      labelSources,
    });
    expect(urgentMatches.sessions.map(s => s.id)).toEqual(["a-urgent"]);

    // 2. No labels (unlabeled: true): returns ONLY confirmed empty b-unlabeled (excludes a-unknown and u-row!).
    const unlabeledMatches = readCachedOfflineLabelMatchesForComputer({
      queryClient: client,
      computerId: peerId,
      scope: { kind: "all" },
      baseFilters: { include_labels: true },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      },
      labelSources,
    });
    expect(unlabeledMatches.sessions.map(s => s.id)).toEqual(["b-unlabeled"]);

    // 3. Single-profile computer without cached catalog revision fails closed (0 rows).
    const unverifiedOnly = readCachedOfflineLabelMatchesForComputer({
      queryClient: client,
      computerId: peerId,
      scope: { kind: "all" },
      baseFilters: { include_labels: true },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      },
      labelSources: {
        sources: [catalogUnverified],
        bySourceKey: new Map([[sourceCatalogKey(peerId, "prof-unverified"), catalogUnverified]]),
        facets: [],
        hasAnySupportedSource: false,
      },
    });
    expect(unverifiedOnly.sessions).toEqual([]);

    // 4. Bucketed offline label grouping returns exact per-profile matches (missing-axis prof-b lands in None bucket).
    const groupRef = { computerId: peerId, profileId: "prof-a", id: "lg-a-prio" };
    const noneBucketMatches = readCachedOfflineLabelMatchesForComputer({
      queryClient: client,
      computerId: peerId,
      scope: { kind: "all" },
      baseFilters: { include_labels: true },
      labelView: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: groupRef,
      },
      labelSources,
      bucketIdBySource: new Map([
        [sourceCatalogKey(peerId, "prof-a"), null],
        [sourceCatalogKey(peerId, "prof-b"), null],
      ]),
    });
    expect(noneBucketMatches.sessions.map(s => s.id)).toEqual(["b-unlabeled"]);
    expect(
      noneBucketMatches.byProfile.find(p => p.profileId === "prof-b")?.missingGroupingAxis
    ).toBe(true);

    // 5. Real `useSessionListComputerView` consumer filters offline multi-profile rows per profile
    // and preserves ordinary non-label offline browsing when label filters are cleared.
    client.setQueryData(sessionLabelCatalogOptions("prof-a", peerId).queryKey, {
      revision: "ca3",
      groups: [...catalogA.groups],
      labels: [...catalogA.labels],
    });
    client.setQueryData(sessionLabelCatalogOptions("prof-b", peerId).queryKey, {
      revision: "cb1",
      groups: [],
      labels: [],
    });
    // Re-seed cached population matching `view.groupFilters` for an active shelf offline view.
    const activeCached = sessionCatalogOptions(
      {
        all_workspaces: true,
        all_profiles: true,
        ...buildComputerPopulationFilters({
          shelf: "active",
          showAutomation: false,
          excludePinned: true,
          search: "",
        }),
      },
      peerId
    );
    client.setQueryData(activeCached.queryKey, {
      pages: [
        {
          sessions: [aUrgent, aLow, aUnknown, bUnlabeled, unverifiedRow],
          page: { has_more: false, limit: 50, total: 5, working: 0, needs_you: 0 },
        } satisfies SessionCatalogPageResponse,
      ],
      pageParams: [undefined],
    });

    const scopeId = "win-offline-label-consumer";
    const viewKey = sessionLabelViewKey("local", "all");
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey,
      view: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [{ computerId: peerId, profileId: "prof-a", id: urgentLabelA.id }],
      },
    });
    const offlinePeerSource = makeSource({
      key: peerId,
      name: "Peer",
      read: "offline",
      canOperate: false,
      canCreate: false,
      profiles: [
        { id: "p-a", name: "prof-a", archived: false },
        { id: "p-b", name: "prof-b", archived: false },
        { id: "p-u", name: "prof-unverified", archived: false },
      ],
    });
    function OfflineComputerViewProbe({ src }: { src: ComputerSessionsSource }) {
      const vm = useSessionListComputerView({ source: src, search: "", scoped: false });
      return (
        <output data-testid="offline-listed-ids">
          {vm.listedSessions.map(s => s.id).join(",")}
        </output>
      );
    }
    const hookRender = render(
      <QueryClientProvider client={client}>
        <WindowScopeContext value={scopeId}>
          <OfflineComputerViewProbe src={offlinePeerSource} />
        </WindowScopeContext>
      </QueryClientProvider>
    );
    expect(hookRender.getByTestId("offline-listed-ids")).toHaveTextContent("a-urgent");

    // Clearing label filters restores ordinary offline browsing of all cached rows.
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey,
      view: DEFAULT_SESSION_LABEL_VIEW_STATE,
    });
    hookRender.rerender(
      <QueryClientProvider client={client}>
        <WindowScopeContext value={scopeId}>
          <OfflineComputerViewProbe src={offlinePeerSource} />
        </WindowScopeContext>
      </QueryClientProvider>
    );
    expect(hookRender.getByTestId("offline-listed-ids")).toHaveTextContent(
      "a-urgent,a-low,a-unknown,b-unlabeled,u-row"
    );
    hookRender.unmount();

    client.clear();
  });

  it("propagates computer-wide catalog 403 through Separate List buildRemoteSource and SessionListComputerSection without Retry (#564)", async () => {
    const peerId = "cmp_peer_sep_list";
    const peerComputer = makeComputerFixture({
      id: peerId,
      name: "peer-list",
      status: "connected",
    });
    const validFacets = {
      facets: {
        all: 5,
        working: 2,
        needs_you: 1,
        board: { needs_you: 1, working: 2, waiting: 2, in_review: 0, done: 0 },
      },
      later: 0,
    } as NonNullable<ComputerSessionsSource["facets"]>;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const buildSource = () =>
      buildRemoteSource({
        computer: peerComputer,
        facetsQuery: {
          status: "success",
          isError: false,
          error: null,
          data: validFacets,
          refetch: vi.fn(),
        } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
        wsQuery: undefined,
        profilesQuery: undefined,
        includeProfiles: false,
        scope: { kind: "all" },
        focusedRepoKey: null,
        queryClient: client,
      });

    expect(buildSource().read).toBe("ok");
    expect(buildSource().count).toBe(5);

    const store = getUnlabeledCatalogDenialStore(client);
    const rendered = render(
      <QueryClientProvider client={client}>
        <SessionListComputerSection
          collapsedThreads={new Set()}
          groupBy="none"
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          search=""
          sessionActions={sessionLifecycleActionsFixture()}
          source={buildSource()}
          subagentThreads={{ has: () => false }}
          testIdPrefix="session-sidebar"
        />
      </QueryClientProvider>
    );

    // Record computer-wide 403 while facets stay 200 (all = 5).
    await act(async () => {
      store?.recordDenied(
        peerId,
        new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
      );
    });

    await waitFor(() => {
      expect(buildSource().read).toBe("denied");
      expect(buildSource().count).toBeNull();
      const deniedRow = screen.getByTestId(`computer-load-denied-${peerId}`);
      expect(deniedRow).toHaveAttribute("role", "status");
      expect(deniedRow).toHaveTextContent("Access to sessions on peer-list was denied.");
      expect(deniedRow.querySelector("button")).toBeNull();
    });
    expect(screen.queryByTestId(`session-sidebar-computer-${peerId}-toggle`)).not.toHaveTextContent(
      "5"
    );
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

    rendered.unmount();
    client.clear();
  });

  it("Should neither project denial nor issue session probes in Separate List for a confirmed zero-match project scope after an earlier 403 (#612)", async () => {
    const peerId = "cmp_peer_zero_match_sep";
    const peerComputer = makeComputerFixture({
      id: peerId,
      name: "peer-list",
      status: "connected",
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client);
    store?.recordDenied(
      peerId,
      new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
    );
    expect(store?.isDenied(peerId)).toBe(true);

    const fetchPageSpy = vi
      .spyOn(sessionCatalogApi, "fetchSessionCatalogPage")
      .mockResolvedValue({ sessions: [], page: { has_more: false, limit: 1 } });
    try {
      const zeroMatchSource = buildRemoteSource({
        computer: peerComputer,
        facetsQuery: undefined,
        wsQuery: {
          status: "success",
          isError: false,
          isLoading: false,
          data: [{ id: "ws_other", name: "other", repository_key: "repo:other" }],
          refetch: vi.fn(),
        } as unknown as Parameters<typeof buildRemoteSource>[0]["wsQuery"],
        profilesQuery: undefined,
        includeProfiles: false,
        scope: { kind: "project", workspaceId: "ws_focus" },
        focusedRepoKey: "repo:focus",
        queryClient: client,
      });
      expect(zeroMatchSource.read).toBe("ok");
      expect(zeroMatchSource.count).toBe(0);
      expect(zeroMatchSource.matchedWorkspaceIds).toEqual([]);

      const rendered = render(
        <QueryClientProvider client={client}>
          <SessionListComputerSection
            collapsedThreads={new Set()}
            groupBy="none"
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={{ kind: "project", workspaceId: "ws_focus" }}
            search=""
            sessionActions={sessionLifecycleActionsFixture()}
            source={zeroMatchSource}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
          />
        </QueryClientProvider>
      );

      await act(async () => {
        await Promise.resolve();
      });
      expect(fetchPageSpy).not.toHaveBeenCalled();
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();

      rendered.unmount();
      client.clear();
    } finally {
      fetchPageSpy.mockRestore();
    }
  });

  it("Should show count 0 with zero peer reads and no denied notice in List Separate via real parent hooks when switching from All projects (facets 403) to a zero-match project with or without Unlabeled, while registry revocation still shows denied (#631)", async () => {
    const peerId = "cmp_peer_631_list";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const makeRegistry = (overrides: Record<string, unknown> = {}) => ({
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "PeerList631",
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
          ...overrides,
        },
      ],
    });
    let currentRegistry = makeRegistry();
    client.setQueryData(computersListOptions(true).queryKey, currentRegistry);

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    const peerSessionUrls: string[] = [];
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/computers") {
        return jsonResp(currentRegistry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({
          workspaces: [{ id: "ws_other", name: "Other", repository_key: "repo:other" }],
        });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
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
      if (
        url.pathname === "/api/session-labels" ||
        url.pathname === `/c/${peerId}/api/session-labels`
      ) {
        return jsonResp({ revision: "c1", groups: [], labels: [] });
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp({
          facets: { all: 1, needs_you: 0, working: 1, idle: 0, archived: 0 },
          later: 0,
        });
      }
      if (
        url.pathname === `/c/${peerId}/api/sessions/facets` ||
        url.pathname === `/c/${peerId}/api/sessions`
      ) {
        peerSessionUrls.push(`${url.pathname}${url.search}`);
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    function SeparateListHarness({
      scope,
      labelView,
    }: {
      scope: DataScope;
      labelView?: SessionLabelViewState;
    }) {
      const rawSources = useComputerSessionsSources({
        scope,
        lens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        includeProfiles: true,
      });
      const labelSources = useSessionLabelSources({
        multiSources: rawSources.sources,
        enabled: rawSources.hasRemoteComputers,
        labelView: labelView
          ? { include: labelView.include, exclude: labelView.exclude, columnGroup: null }
          : null,
      });
      const effectiveSources = useMultiComputerLabelFacets({
        computerSources: rawSources,
        scope,
        localLens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        filterParams: {},
        labelView,
        labelSources,
      });
      const peer = effectiveSources.sources.find(s => s.key === peerId);
      if (!peer) return null;
      return (
        <SessionListComputerSection
          collapsedThreads={EMPTY_SET}
          groupBy="none"
          labelSources={labelSources}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          scope={scope}
          search=""
          sessionActions={sessionLifecycleActionsFixture()}
          source={peer}
          subagentThreads={{ has: () => false }}
          testIdPrefix="session-sidebar"
        />
      );
    }

    try {
      const rendered = render(
        <QueryClientProvider client={client}>
          <SeparateListHarness scope={{ kind: "all" }} />
        </QueryClientProvider>
      );

      // 1. In All projects, facets 403 denies the peer while registry stays connected.
      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on PeerList631 was denied."
        );
      });
      expect(getUnlabeledCatalogDenialStore(client)?.isDenied(peerId)).toBe(true);
      expect(
        client
          .getQueryCache()
          .findAll({ queryKey: sessionKeys.forComputer(peerId).all })
          .some(q => q.state.status === "error")
      ).toBe(true);

      // 2. Switch to a project with no matching workspace on peer (WITHOUT Unlabeled):
      //    count 0, zero new peer reads, and no access-denied notice.
      const readsBeforeProject = peerSessionUrls.length;
      rendered.rerender(
        <QueryClientProvider client={client}>
          <SeparateListHarness scope={{ kind: "project", workspaceId: "ws_focus" }} />
        </QueryClientProvider>
      );

      await waitFor(() => {
        expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          "0"
        );
      });
      expect(peerSessionUrls.slice(readsBeforeProject)).toEqual([]);

      // 3. Turn ON Unlabeled under the same zero-match project:
      //    must STILL show count 0, zero new peer reads, and no access-denied notice.
      const unlabeledView: SessionLabelViewState = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      };
      const readsBeforeUnlabeled = peerSessionUrls.length;
      rendered.rerender(
        <QueryClientProvider client={client}>
          <SeparateListHarness
            labelView={unlabeledView}
            scope={{ kind: "project", workspaceId: "ws_focus" }}
          />
        </QueryClientProvider>
      );

      await waitFor(() => {
        expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          "0"
        );
      });
      expect(peerSessionUrls.slice(readsBeforeUnlabeled)).toEqual([]);

      // 4. Registry revocation (connected peer loses sessions:operate scope) under the same
      //    zero-match project MUST STILL win and show denied (both with Unlabeled and without).
      currentRegistry = makeRegistry({ scopes: ["settings:write"] });
      act(() => {
        client.setQueryData(computersListOptions(true).queryKey, currentRegistry);
      });
      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on PeerList631 was denied."
        );
        expect(
          screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)
        ).not.toHaveTextContent("0");
      });

      // Also verify device_revoked without Unlabeled still shows denied under zero-match project.
      currentRegistry = makeRegistry({
        status: "needs_attention",
        scopes: [],
        diagnosis: {
          failingStep: "computer",
          code: "device_revoked",
          message: "Revoked",
          at: "2026-12-15T10:00:00Z",
          steps: [],
        },
      });
      act(() => {
        client.setQueryData(computersListOptions(true).queryKey, currentRegistry);
      });
      rendered.rerender(
        <QueryClientProvider client={client}>
          <SeparateListHarness scope={{ kind: "project", workspaceId: "ws_focus" }} />
        </QueryClientProvider>
      );
      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on PeerList631 was denied."
        );
      });
      expect(peerSessionUrls.slice(readsBeforeProject)).toEqual([]);

      rendered.unmount();
      client.clear();
    } finally {
      fetchSpy.mockRestore();
    }
  });

  it("Should veto Separate List and Kanban probes when registry drops sessions:operate after a 403, preserve q + workspace_ids on valid-scope probes, and keep denial visible without wider probing while project workspaces are pending (#639/#647)", async () => {
    vi.useFakeTimers();
    const peerId = "cmp_peer_639_probe";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const makeRegistry = (scopes: string[]) => ({
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Peer639",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes,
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
    });
    let currentRegistry = makeRegistry(["sessions:operate", "settings:write"]);
    client.setQueryData(computersListOptions(true).queryKey, currentRegistry);

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    let resolvePeerWorkspaces: ((resp: Response) => void) | null = null;
    const peerProbeUrls: URL[] = [];
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/computers") {
        return jsonResp(currentRegistry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        return new Promise<Response>(resolve => {
          resolvePeerWorkspaces = resolve;
        });
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp({
          facets: { all: 1, needs_you: 0, working: 1, idle: 0, archived: 0 },
          later: 0,
        });
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        peerProbeUrls.push(url);
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    // Seed a prior 403 denial in the shared store before mounting the project-scoped searched section.
    getUnlabeledCatalogDenialStore(client)?.recordDenied(
      peerId,
      new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
    );

    const localWorkspaces = [
      {
        id: "ws_focus",
        name: "Focus",
        root_dir: "/tmp/focus",
        add_dirs: [] as string[],
        repository_key: "repo:focus",
        created_at: "2026-12-15T00:00:00Z",
        updated_at: "2026-12-15T00:00:00Z",
      },
    ];
    const projectScope: DataScope = { kind: "project", workspaceId: "ws_focus" };
    function SearchedProbeHarness({ includeKanbanProbe }: { includeKanbanProbe: boolean }) {
      const sources = useComputerSessionsSources({
        scope: projectScope,
        lens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        search: "ABC",
        workspaces: localWorkspaces,
      });
      const peer = sources.sources.find(s => s.key === peerId);
      if (!peer) return null;
      return (
        <>
          <SessionListComputerSection
            collapsedThreads={EMPTY_SET}
            groupBy="none"
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={projectScope}
            search="ABC"
            sessionActions={sessionLifecycleActionsFixture()}
            source={peer}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
          />
          {includeKanbanProbe ? <KanbanProbeMirror source={peer} /> : null}
        </>
      );
    }

    function KanbanProbeMirror({ source }: { source: ComputerSessionsSource }) {
      const effective = useDeniedComputerSource(
        source,
        {
          all_workspaces: true,
          all_profiles: true,
          workspace_ids: ["ws_peer_focus"],
          limit: 1,
        },
        { probeAllowed: true, emptyRemoteMatch: false }
      );
      return <div data-testid="kanban-probe-read">{effective.read}</div>;
    }

    const flush = async (ms = 0) => {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });
      for (let step = 0; step < 3; step += 1) {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(0);
        });
      }
    };

    try {
      let rendered!: ReturnType<typeof render>;
      await act(async () => {
        rendered = render(
          <QueryClientProvider client={client}>
            <SearchedProbeHarness includeKanbanProbe={false} />
          </QueryClientProvider>
        );
      });
      await flush(50);

      // 1. Pending workspaces window (#647): denial stays visible and ZERO wider session probes fire.
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on Peer639 was denied."
      );
      expect(peerProbeUrls).toEqual([]);

      // 2. Once peer workspaces resolve with a matching repo under valid sessions:operate scope (#639):
      //    the probe MUST include both q=ABC and workspace_ids=ws_peer_focus (never wider than the view).
      expect(resolvePeerWorkspaces).not.toBeNull();
      await act(async () => {
        resolvePeerWorkspaces?.(
          jsonResp({
            workspaces: [{ id: "ws_peer_focus", name: "Focus", repository_key: "repo:focus" }],
          })
        );
      });
      await flush(50);

      expect(peerProbeUrls.length).toBeGreaterThanOrEqual(1);
      for (const probeUrl of peerProbeUrls) {
        expect(probeUrl.searchParams.get("limit")).toBe("1");
        expect(probeUrl.searchParams.get("q")).toBe("ABC");
        expect(probeUrl.searchParams.getAll("workspace_ids")).toEqual(["ws_peer_focus"]);
      }

      // 3. Registry drops sessions:operate (peer stays connected with only settings:write) after 403 (#639):
      //    BOTH Separate List and Kanban probes MUST send ZERO requests across multiple 15s cadences.
      currentRegistry = makeRegistry(["settings:write"]);
      const probesBeforeVeto = peerProbeUrls.length;
      await act(async () => {
        client.setQueryData(computersListOptions(true).queryKey, currentRegistry);
        rendered.rerender(
          <QueryClientProvider client={client}>
            <SearchedProbeHarness includeKanbanProbe={true} />
          </QueryClientProvider>
        );
      });
      await flush(50);
      await flush(15_000);
      await flush(15_000);
      await flush(15_000);

      expect(peerProbeUrls.slice(probesBeforeVeto)).toEqual([]);
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on Peer639 was denied."
      );
      expect(screen.getByTestId("kanban-probe-read")).toHaveTextContent("denied");

      rendered.unmount();
    } finally {
      vi.useRealTimers();
      fetchSpy.mockRestore();
      client.clear();
    }
  });

  it("Should translate Separate section search counts and recovery probes per profile under Unlabeled with zero wider all_profiles reads, show header count 1 for 1 unlabeled + 1 labeled ABC root, and fail closed without a valid catalog (#669)", async () => {
    const peerId = "cmp_peer_669_unlabeled";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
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
          name: "Peer669",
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
    client.setQueryData(computersListOptions(true).queryKey, registry);

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    const unlabeledRoot: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-abc-unlabeled",
      name: "ABC unlabeled root",
      workspace_id: "ws_peer_focus",
      profile_id: "default",
      profile_name: "default",
      label_root_id: "sess-abc-unlabeled",
      session_labels: [],
    };
    const labeledRoot: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-abc-labeled",
      name: "ABC labeled root",
      workspace_id: "ws_peer_focus",
      profile_id: "default",
      profile_name: "default",
      label_root_id: "sess-abc-labeled",
      session_labels: [
        {
          id: "lbl-1",
          name: "Urgent",
          name_key: "urgent",
          group_id: "grp-1",
          color: "red",
          position: 0,
          archived: false,
        },
      ],
    };

    let catalogMode: "ok" | "503" = "ok";
    let workspacesMode: "ok" | "503" = "ok";
    let peerSessionsMode: "ok" | "403" = "ok";
    let peerCatalog503Count = 0;
    let peerWorkspaces503Count = 0;
    const peerSessionUrls: URL[] = [];
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/settings/shell") {
        return jsonResp({
          config: { sessions: { sort: "created", group_by: "none", computers: "separate" } },
        });
      }
      if (url.pathname === "/api/computers") {
        return jsonResp(registry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [
            { id: "ws_focus", name: "Focus", repository_key: "repo:focus" },
            { id: "ws_nomatch", name: "NoMatch", repository_key: "repo:nomatch" },
          ],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        if (workspacesMode === "503") {
          peerWorkspaces503Count += 1;
          return jsonResp({ error: "Workspaces unavailable" }, 503);
        }
        return jsonResp({
          workspaces: [{ id: "ws_peer_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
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
      if (url.pathname === "/api/session-labels") {
        return jsonResp({ revision: "loc-1", groups: [], labels: [] });
      }
      if (url.pathname === `/c/${peerId}/api/session-labels`) {
        if (catalogMode === "503") {
          peerCatalog503Count += 1;
          return jsonResp({ error: "Catalog unavailable" }, 503);
        }
        return jsonResp({
          revision: "peer-c1",
          groups: [{ id: "grp-1", name: "Priority", kind: "single", position: 0 }],
          labels: [
            {
              id: "lbl-1",
              name: "Urgent",
              group_id: "grp-1",
              color: "red",
              position: 0,
              archived: false,
            },
          ],
        });
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp({
          facets: { all: 0, needs_you: 0, working: 0, idle: 0, archived: 0 },
          later: 0,
        });
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        const isUnlabeled = url.searchParams.get("unlabeled") === "true";
        const rev = url.searchParams.get("label_catalog_revision");
        const count = isUnlabeled ? 1 : 2;
        return jsonResp({
          facets: { all: count, needs_you: 0, working: count, idle: 0, archived: 0 },
          later: 0,
          ...(rev ? { label_catalog_revision: rev, label_view: "threads" } : {}),
        });
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        peerSessionUrls.push(url);
        if (peerSessionsMode === "403") {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        const isUnlabeled = url.searchParams.get("unlabeled") === "true";
        const rev = url.searchParams.get("label_catalog_revision");
        const isAllProjects =
          url.searchParams.get("all_workspaces") === "true" &&
          url.searchParams.getAll("workspace_ids").length === 0;
        const rows = isUnlabeled ? [unlabeledRoot] : [unlabeledRoot, labeledRoot];
        return jsonResp({
          sessions: rows,
          ancestors: [],
          page: {
            has_more: isAllProjects && isUnlabeled,
            limit: 50,
            total: isAllProjects && isUnlabeled ? 9 : rows.length,
            ...(rev ? { unit: "thread" } : {}),
          },
          ...(rev ? { label_catalog_revision: rev } : {}),
        });
      }
      return jsonResp({
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    const localWorkspaces = [
      {
        id: "ws_focus",
        name: "Focus",
        root_dir: "/tmp/focus",
        add_dirs: [] as string[],
        repository_key: "repo:focus",
        created_at: "2026-12-15T00:00:00Z",
        updated_at: "2026-12-15T00:00:00Z",
      },
      {
        id: "ws_nomatch",
        name: "NoMatch",
        root_dir: "/tmp/nomatch",
        add_dirs: [] as string[],
        repository_key: "repo:nomatch",
        created_at: "2026-12-15T00:00:00Z",
        updated_at: "2026-12-15T00:00:00Z",
      },
    ];
    const projectScope: DataScope = { kind: "project", workspaceId: "ws_focus" };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const scopeId = "win-669-unlabeled";
    const labelViewKey = sessionLabelViewKey("all", "default");
    setProfileView({ kind: "profile", profile: "default" });
    setActiveWorkspaceId("ws_focus");
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    function UnlabeledSearchHarness({ scope = projectScope }: { scope?: DataScope }) {
      const rawSources = useComputerSessionsSources({
        scope,
        lens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        search: "ABC",
        includeProfiles: true,
        workspaces: localWorkspaces,
        hasLabelFilter: true,
      });
      const labelSources = useSessionLabelSources({
        multiSources: rawSources.sources,
        enabled: rawSources.hasRemoteComputers,
        labelView: {
          include: unlabeledView.include,
          exclude: unlabeledView.exclude,
          columnGroup: null,
        },
      });
      const effectiveSources = useMultiComputerLabelFacets({
        computerSources: rawSources,
        scope,
        localLens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        filterParams: {},
        search: "ABC",
        labelView: unlabeledView,
        labelSources,
      });
      const peer = effectiveSources.sources.find(s => s.key === peerId);
      if (!peer) return null;
      return (
        <SessionListComputerSection
          collapsedThreads={EMPTY_SET}
          groupBy="none"
          labelSources={labelSources}
          labelView={unlabeledView}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          scope={scope}
          search="ABC"
          sessionActions={sessionLifecycleActionsFixture()}
          source={peer}
          subagentThreads={{ has: () => false }}
          testIdPrefix="session-sidebar"
        />
      );
    }

    try {
      // 1. Online Unlabeled + search "ABC": header shows 1 (NOT 2), and every /api/sessions request
      //    uses concrete per-profile label params with zero all_profiles reads.
      const rendered = render(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={client}>
            <UnlabeledSearchHarness />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          "1"
        );
        expect(screen.getByText("ABC unlabeled root")).toBeInTheDocument();
      });
      expect(screen.queryByText("ABC labeled root")).not.toBeInTheDocument();
      expect(peerSessionUrls.length).toBeGreaterThanOrEqual(1);
      for (const reqUrl of peerSessionUrls) {
        expect(reqUrl.searchParams.get("all_profiles")).toBeNull();
        expect(reqUrl.searchParams.get("profile")).toBe("default");
        expect(reqUrl.searchParams.get("unlabeled")).toBe("true");
        expect(reqUrl.searchParams.get("label_catalog_revision")).toBe("peer-c1");
        expect(reqUrl.searchParams.get("q")).toBe("ABC");
        expect(reqUrl.searchParams.getAll("workspace_ids")).toEqual(["ws_peer_focus"]);
      }

      // 2. Post-403 denial in the real Unlabeled harness (catalog becomes forbidden while denied):
      //    neither parent probe nor section probe may issue a wide all_profiles read.
      peerSessionsMode = "403";
      const countBeforeDenial = peerSessionUrls.length;
      act(() => {
        getUnlabeledCatalogDenialStore(client)?.recordDenied(
          peerId,
          new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
        );
      });

      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on Peer669 was denied."
        );
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls.slice(countBeforeDenial)).toEqual([]);

      rendered.unmount();

      // 3. Post-403 denial with a valid translated catalog available: the section recovery probe
      //    MUST use per-profile unlabeled+revision+q+workspace_ids params (zero wide all_profiles probes).
      const probeClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      getUnlabeledCatalogDenialStore(probeClient)?.recordDenied(
        peerId,
        new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
      );
      const validPeerCatalog: SessionLabelSourceCatalog = {
        computerId: peerId,
        computerName: "Peer669",
        profileId: "default",
        profileName: "default",
        status: "ok",
        revision: "peer-c1",
        groups: [
          { id: "grp-1", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        ],
        labels: [
          {
            id: "lbl-1",
            name: "Urgent",
            name_key: "urgent",
            group_id: "grp-1",
            color: "red",
            position: 0,
            archived: false,
          },
        ],
        archivedLabels: [],
        archivedLabelsStatus: "idle",
        canManage: true,
        error: undefined,
      };
      const validLabelSources = {
        sources: [validPeerCatalog],
        bySourceKey: new Map([[sourceCatalogKey(peerId, "default"), validPeerCatalog]]),
        facets: buildSharedLabelFacets([validPeerCatalog]),
        hasAnySupportedSource: true,
        allUnsupported: false,
        isLoading: false,
        confirmedGroupInvalidation: () => ({ invalid: false }),
        retrySource: vi.fn(),
        loadArchivedForSource: vi.fn(),
      };
      const validPeerSource = makeSource({
        key: peerId,
        name: "Peer669",
        computer: makeComputerFixture({
          id: peerId,
          name: "Peer669",
          status: "connected",
          scopes: ["sessions:operate", "settings:write"],
        }),
        read: "ok",
        profilesStatus: "ok",
        matchedWorkspaceIds: ["ws_peer_focus"],
      });
      const countBeforeValidProbe = peerSessionUrls.length;
      const validProbeRendered = render(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={probeClient}>
            <SessionListComputerSection
              collapsedThreads={EMPTY_SET}
              groupBy="none"
              labelSources={validLabelSources}
              labelView={unlabeledView}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              scope={projectScope}
              search="ABC"
              sessionActions={sessionLifecycleActionsFixture()}
              source={validPeerSource}
              subagentThreads={{ has: () => false }}
              testIdPrefix="session-sidebar"
            />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on Peer669 was denied."
        );
        expect(
          peerSessionUrls
            .slice(countBeforeValidProbe)
            .some(reqUrl => reqUrl.searchParams.get("limit") === "1")
        ).toBe(true);
      });
      for (const reqUrl of peerSessionUrls.slice(countBeforeValidProbe)) {
        expect(reqUrl.searchParams.get("all_profiles")).toBeNull();
        expect(reqUrl.searchParams.get("profile")).toBe("default");
        expect(reqUrl.searchParams.get("unlabeled")).toBe("true");
        expect(reqUrl.searchParams.get("label_catalog_revision")).toBe("peer-c1");
        expect(reqUrl.searchParams.get("q")).toBe("ABC");
        expect(reqUrl.searchParams.getAll("workspace_ids")).toEqual(["ws_peer_focus"]);
      }

      validProbeRendered.unmount();
      probeClient.clear();

      // 4. No valid catalog available (catalog 503): wait for proof the 503 settled (#694/#710),
      //    then assert neither count read nor wide probe ran and header stays not counted.
      const freshClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      freshClient.setQueryData(computersListOptions(true).queryKey, registry);
      catalogMode = "503";
      peerSessionsMode = "ok";
      const countBeforeNoCatalog = peerSessionUrls.length;
      const catalog503Before = peerCatalog503Count;

      const noCatalogRendered = render(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={freshClient}>
            <UnlabeledSearchHarness />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      await waitFor(() => {
        expect(peerCatalog503Count).toBeGreaterThan(catalog503Before);
        expect(
          freshClient.getQueryState(sessionLabelCatalogOptions("default", peerId).queryKey)?.status
        ).toBe("error");
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer669Connected$/
        );
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls.slice(countBeforeNoCatalog)).toEqual([]);

      // Even if a prior 403 denial exists while catalog is unavailable, zero wide probes may run.
      act(() => {
        getUnlabeledCatalogDenialStore(freshClient)?.recordDenied(
          peerId,
          new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
        );
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls.slice(countBeforeNoCatalog)).toEqual([]);

      noCatalogRendered.unmount();
      freshClient.clear();

      // 5. All-projects cached search total (9) MUST NOT bleed into a no-match project after a
      //    workspaces 503 refresh (#703): 200 no-match hides with zero reads, 503 shows unknown
      //    counter with zero new reads.
      const scopeClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      scopeClient.setQueryData(computersListOptions(true).queryKey, registry);
      catalogMode = "ok";
      workspacesMode = "ok";
      peerSessionsMode = "ok";
      const allProjectsScope: DataScope = { kind: "all" };
      const noMatchScope: DataScope = { kind: "project", workspaceId: "ws_nomatch" };

      const scopeRendered = render(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={scopeClient}>
            <UnlabeledSearchHarness scope={allProjectsScope} />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer669Connected9$/
        );
      });

      const countBeforeNoMatch = peerSessionUrls.length;
      scopeRendered.rerender(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={scopeClient}>
            <UnlabeledSearchHarness scope={noMatchScope} />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      await waitFor(() => {
        expect(
          screen.queryByTestId(`session-sidebar-computer-${peerId}-toggle`)
        ).not.toBeInTheDocument();
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls.slice(countBeforeNoMatch)).toEqual([]);

      // Trigger a workspaces 503 refresh while keeping the cached empty match array.
      workspacesMode = "503";
      const ws503Before = peerWorkspaces503Count;
      await act(async () => {
        await scopeClient.invalidateQueries({
          queryKey: computerWorkspacesOptions(peerId).queryKey,
        });
      });

      await waitFor(() => {
        expect(peerWorkspaces503Count).toBeGreaterThan(ws503Before);
        expect(scopeClient.getQueryState(computerWorkspacesOptions(peerId).queryKey)?.status).toBe(
          "error"
        );
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer669Connected$/
        );
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls.slice(countBeforeNoMatch)).toEqual([]);

      scopeRendered.unmount();
      scopeClient.clear();
    } finally {
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: DEFAULT_SESSION_LABEL_VIEW_STATE,
      });
      clearActiveWorkspaceSelection();
      resetProfileViews();
      fetchSpy.mockRestore();
      client.clear();
    }
  });

  it("excludes per-profile offline matches accurately under exclude label filter + search and respects per-profile 403 facet denial (#684/#690)", async () => {
    const peerId = "comp_peer_690";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/settings/shell") {
        return new Response(
          JSON.stringify({
            config: { sessions: { sort: "created", group_by: "none", computers: "separate" } },
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return new Response(JSON.stringify({ workspaces: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return new Response(
          JSON.stringify([
            {
              id: "default",
              name: "default",
              is_default: true,
              color: "#3B82F6",
              icon: null,
              emoji: null,
              archived_at: null,
            },
          ]),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      return new Response(
        JSON.stringify({ sessions: [], ancestors: [], page: { has_more: false, limit: 50 } }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    });

    const scope: DataScope = { kind: "all" };
    const scopeId = "win-690-offline-exclude";
    const labelViewKey = sessionLabelViewKey("all", "default");
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    const basePopulation = buildComputerPopulationFilters({
      shelf: "active",
      showAutomation: false,
      filterParams: {},
      worktreeId: undefined,
      search: undefined,
      excludePinned: true,
    });
    const peerDefaultFilters = sessionCatalogScopedFilters(scope, basePopulation, {
      profile: "default",
    });
    const peerWorkFilters = sessionCatalogScopedFilters(scope, basePopulation, {
      profile: "work",
    });

    const defaultUrgentCatalog: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer690",
      profileId: "default",
      profileName: "default",
      status: "offline",
      revision: "peer-default-c1",
      groups: [
        { id: "grp-def", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "lbl-default-urgent",
          name: "Urgent",
          name_key: "urgent",
          group_id: "grp-def",
          color: "red",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "idle",
      canManage: true,
      error: undefined,
    };
    const workUrgentCatalog: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer690",
      profileId: "work",
      profileName: "work",
      status: "offline",
      revision: "peer-work-c1",
      groups: [
        { id: "grp-work", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "lbl-work-urgent",
          name: "Urgent",
          name_key: "urgent",
          group_id: "grp-work",
          color: "red",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "idle",
      canManage: true,
      error: undefined,
    };
    const labelSources = {
      sources: [defaultUrgentCatalog, workUrgentCatalog],
      bySourceKey: new Map([
        [sourceCatalogKey(peerId, "default"), defaultUrgentCatalog],
        [sourceCatalogKey(peerId, "work"), workUrgentCatalog],
      ]),
      facets: buildSharedLabelFacets([defaultUrgentCatalog, workUrgentCatalog]),
      hasAnySupportedSource: true,
      allUnsupported: false,
      isLoading: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
      retrySource: vi.fn(),
      loadArchivedForSource: vi.fn(),
    };
    const excludeUrgentView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      exclude: [
        {
          computerId: peerId,
          profileId: "work",
          id: "lbl-work-urgent",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
        },
      ],
    };
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: excludeUrgentView,
    });

    const workUrgentAbc: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-peer-work-urgent-abc",
      name: "Work Urgent ABC",
      workspace_id: "ws_peer",
      profile_name: "work",
      session_labels: [
        {
          id: "lbl-work-urgent",
          name: "Urgent",
          name_key: "urgent",
          group_id: "grp-work",
          color: "red",
          position: 0,
          archived: false,
        },
      ],
      label_root_id: "sess-peer-work-urgent-abc",
    };
    const defaultCleanAbc: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-peer-default-clean-abc",
      name: "Default Clean ABC",
      workspace_id: "ws_peer",
      profile_name: "default",
      session_labels: [],
      label_root_id: "sess-peer-default-clean-abc",
    };
    const workCleanAbc: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-peer-work-clean-abc",
      name: "Work Clean ABC",
      workspace_id: "ws_peer",
      profile_name: "work",
      session_labels: [],
      label_root_id: "sess-peer-work-clean-abc",
    };

    const offlinePeerSource = makeSource({
      key: peerId,
      name: "Peer690",
      computer: makeComputerFixture({
        id: peerId,
        name: "Peer690",
        status: "offline",
        scopes: ["sessions:operate"],
      }),
      read: "offline",
      profilesStatus: "ok",
      profiles: [
        {
          id: "default",
          name: "default",
          color: "#3B82F6",
          icon: null,
          emoji: null,
          archived: false,
        },
        {
          id: "work",
          name: "work",
          color: "#10B981",
          icon: null,
          emoji: null,
          archived: false,
        },
      ],
    });

    function seedOfflinePages(defaultRows: SessionPayload[], workRows: SessionPayload[]) {
      client.setQueryData(sessionCatalogOptions(peerDefaultFilters, peerId).queryKey, {
        pages: [
          {
            sessions: defaultRows,
            ancestors: [],
            page: { has_more: false, limit: 50, total: defaultRows.length },
          },
        ],
        pageParams: [undefined],
      });
      client.setQueryData(sessionCatalogOptions(peerWorkFilters, peerId).queryKey, {
        pages: [
          {
            sessions: workRows,
            ancestors: [],
            page: { has_more: false, limit: 50, total: workRows.length },
          },
        ],
        pageParams: [undefined],
      });
    }

    const renderPeer = () => (
      <WindowScopeContext value={scopeId}>
        <QueryClientProvider client={client}>
          <SessionListComputerSection
            collapsedThreads={EMPTY_SET}
            groupBy="none"
            labelSources={labelSources}
            labelView={excludeUrgentView}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={scope}
            search="ABC"
            sessionActions={sessionLifecycleActionsFixture()}
            source={offlinePeerSource}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
          />
        </QueryClientProvider>
      </WindowScopeContext>
    );

    try {
      // Scenario 1: only `work`'s excluded Urgent ABC session exists -> 0 matches across both
      // profiles; default's pass must NOT strip `profile` via `all_profiles: true` and leak `work`.
      seedOfflinePages([], [workUrgentAbc]);
      const rendered = render(renderPeer());

      await waitFor(() => {
        expect(
          screen.queryByTestId(`session-sidebar-computer-${peerId}-toggle`)
        ).not.toBeInTheDocument();
      });
      expect(screen.queryByText("Work Urgent ABC")).not.toBeInTheDocument();

      // Scenario 1b: add a clean match in `default` alongside `work`'s excluded Urgent ABC ->
      // header count is 1 (matching the single body row), and Work Urgent ABC never renders.
      seedOfflinePages([defaultCleanAbc], [workUrgentAbc]);
      rendered.rerender(renderPeer());

      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          "1"
        );
      });
      const toggle = screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`);
      if (toggle.getAttribute("data-collapsed") === "true") {
        fireEvent.click(toggle);
      }
      await waitFor(() => {
        expect(screen.getByText("Default Clean ABC")).toBeInTheDocument();
      });
      expect(screen.queryByText("Work Urgent ABC")).not.toBeInTheDocument();

      // Scenario 2 (#664 + #684 + #690): add a clean `work` match, then record a per-profile 403
      // label-facet denial on `work` -> header count stays 1 (only `default`), and `work` never leaks.
      getLabelFacetDenialStore(client);
      await act(async () => {
        seedOfflinePages([defaultCleanAbc], [workUrgentAbc, workCleanAbc]);
        await client
          .fetchQuery({
            ...sessionFacetsOptions(
              { ...peerWorkFilters, exclude_label: ["lbl-work-urgent"] },
              peerId
            ),
            queryFn: () =>
              Promise.reject(
                new SessionApiError("Label access denied", 403, undefined, {
                  code: "session_label_forbidden",
                })
              ),
          })
          .catch(() => {});
        rendered.rerender(renderPeer());
      });

      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          "1"
        );
        expect(screen.getByText("Default Clean ABC")).toBeInTheDocument();
      });
      expect(screen.queryByText("Work Clean ABC")).not.toBeInTheDocument();
      expect(screen.queryByText("Work Urgent ABC")).not.toBeInTheDocument();

      rendered.unmount();
    } finally {
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: DEFAULT_SESSION_LABEL_VIEW_STATE,
      });
      resetProfileViews();
      fetchSpy.mockRestore();
      client.clear();
    }
  });

  it("top-bar computer selector does not fire a wide denial-recovery probe when population changes under Unlabeled + search (#689)", async () => {
    const peerId = "comp_peer_689";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerSessionUrls: URL[] = [];
    const peerFacetsUrls: URL[] = [];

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
          name: "Peer689",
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
    client.setQueryData(computersListOptions(true).queryKey, registry);

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/settings/shell") {
        return jsonResp({
          config: { sessions: { sort: "created", group_by: "none", computers: "separate" } },
        });
      }
      if (url.pathname === "/api/computers") {
        return jsonResp(registry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [{ id: "ws_focus_689", name: "Focus", repository_key: "repo:focus689" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({
          workspaces: [{ id: "ws_peer_689", name: "Focus", repository_key: "repo:focus689" }],
        });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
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
      if (url.pathname === "/api/session-labels") {
        return jsonResp({ revision: "loc-1", groups: [], labels: [] });
      }
      if (url.pathname === `/c/${peerId}/api/session-labels`) {
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp({
          facets: { all: 0, needs_you: 0, working: 0, idle: 0, archived: 0 },
          later: 0,
        });
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        peerFacetsUrls.push(url);
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        peerSessionUrls.push(url);
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    const localWorkspaces = [
      {
        id: "ws_focus_689",
        name: "Focus",
        root_dir: "/tmp/focus689",
        add_dirs: [] as string[],
        repository_key: "repo:focus689",
        created_at: "2026-12-15T00:00:00Z",
        updated_at: "2026-12-15T00:00:00Z",
      },
    ];
    const projectScope: DataScope = { kind: "project", workspaceId: "ws_focus_689" };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const scopeId = "win-689-selector-probe";
    const labelViewKey = sessionLabelViewKey("all", "default");
    setProfileView({ kind: "profile", profile: "default" });
    setActiveWorkspaceId("ws_focus_689");
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.showAutomationChanged({ scopeId, show: false });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    function SelectorAndListHarness() {
      const selectorControls = useSessionWindowComputerControls();
      const showAutomation = selectorControls.computerSources.sources.length >= 0;
      const rawSources = useComputerSessionsSources({
        scope: projectScope,
        lens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        search: "ABC",
        includeProfiles: true,
        workspaces: localWorkspaces,
        hasLabelFilter: true,
      });
      const labelSources = useSessionLabelSources({
        multiSources: rawSources.sources,
        enabled: rawSources.hasRemoteComputers,
        labelView: {
          include: unlabeledView.include,
          exclude: unlabeledView.exclude,
          columnGroup: null,
        },
      });
      const effectiveSources = useMultiComputerLabelFacets({
        computerSources: rawSources,
        scope: projectScope,
        localLens: { profile: "default" },
        shelf: "active",
        showAutomation: false,
        filterParams: {},
        search: "ABC",
        labelView: unlabeledView,
        labelSources,
      });
      const peer = effectiveSources.sources.find(s => s.key === peerId);
      return (
        <div data-testid="selector-mounted" data-has-sources={String(showAutomation)}>
          {peer ? (
            <SessionListComputerSection
              collapsedThreads={EMPTY_SET}
              groupBy="none"
              labelSources={labelSources}
              labelView={unlabeledView}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              scope={projectScope}
              search="ABC"
              sessionActions={sessionLifecycleActionsFixture()}
              source={peer}
              subagentThreads={{ has: () => false }}
              testIdPrefix="session-sidebar"
            />
          ) : null}
        </div>
      );
    }

    try {
      const rendered = render(
        <WindowScopeContext value={scopeId}>
          <QueryClientProvider client={client}>
            <SelectorAndListHarness />
          </QueryClientProvider>
        </WindowScopeContext>
      );

      // Record link-wide denial from the peer (as happens on a 403 sessions/facets read).
      act(() => {
        getUnlabeledCatalogDenialStore(client)?.recordDenied(
          peerId,
          new SessionApiError("Scope denied", 403, undefined, { code: "remote_scope_denied" })
        );
      });

      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on Peer689 was denied."
        );
        expect(peerFacetsUrls.length).toBeGreaterThanOrEqual(1);
      });
      expect(peerSessionUrls).toEqual([]);

      // Toggle `Show automation` -> changes selector's facets key to an uncached population.
      // Selector MUST NOT fire a wide `/sessions?limit=1&all_profiles=true` denial-recovery probe.
      const facetsBeforeToggle = peerFacetsUrls.length;
      act(() => {
        sessionSidebarStore.trigger.showAutomationChanged({ scopeId, show: true });
      });

      await waitFor(() => {
        expect(
          peerFacetsUrls
            .slice(facetsBeforeToggle)
            .some(reqUrl => reqUrl.searchParams.get("exclude_automation") === null)
        ).toBe(true);
      });
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(peerSessionUrls).toEqual([]);

      rendered.unmount();
    } finally {
      sessionSidebarStore.trigger.showAutomationChanged({ scopeId, show: false });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: DEFAULT_SESSION_LABEL_VIEW_STATE,
      });
      clearActiveWorkspaceSelection();
      resetProfileViews();
      fetchSpy.mockRestore();
      client.clear();
    }
  });

  it("never infers online search header total from row count when page.total is omitted, and counts distinct authorized roots offline with partial note (#698)", async () => {
    const peerId = "comp_peer_698";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let sessionsMode: "total-1" | "omit-total" = "total-1";

    const rootMatch: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-698-root",
      name: "ABC root thread",
      workspace_id: "ws_peer_698",
      profile_name: "default",
      lineage: undefined,
      label_root_id: "sess-698-root",
      session_labels: [],
    };
    const childMatch: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-698-child",
      name: "ABC child follow-up",
      workspace_id: "ws_peer_698",
      profile_name: "default",
      lineage: {
        parent_session_id: "sess-698-root",
        root_session_id: "sess-698-root",
        kind: "provenance",
        spawn_depth: 1,
        spawn_role: "worker",
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 4, max_depth: 1, ttl_seconds: 7200 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
      label_root_id: "sess-698-root",
      session_labels: [],
    };

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === "/api/settings/shell") {
        return jsonResp({
          config: { sessions: { sort: "created", group_by: "none", computers: "separate" } },
        });
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({ workspaces: [] });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp([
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
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        const rev = url.searchParams.get("label_catalog_revision") ?? "peer-698-c1";
        return jsonResp({
          sessions: [rootMatch, childMatch],
          ancestors: [],
          page: {
            has_more: sessionsMode === "omit-total",
            limit: 50,
            unit: "thread",
            ...(sessionsMode === "total-1" ? { total: 1 } : {}),
          },
          label_catalog_revision: rev,
        });
      }
      return jsonResp({
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    const scope: DataScope = { kind: "all" };
    const scopeId = "win-698-root-count";
    const labelViewKey = sessionLabelViewKey("all", "default");
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    const makeCatalog = (status: "ok" | "offline"): SessionLabelSourceCatalog => ({
      computerId: peerId,
      computerName: "Peer698",
      profileId: "default",
      profileName: "default",
      status,
      revision: "peer-698-c1",
      groups: [],
      labels: [],
      archivedLabels: [],
      archivedLabelsStatus: "idle",
      canManage: true,
      error: undefined,
    });

    const makeLabelSources = (status: "ok" | "offline") => {
      const cat = makeCatalog(status);
      return {
        sources: [cat],
        bySourceKey: new Map([[sourceCatalogKey(peerId, "default"), cat]]),
        facets: buildSharedLabelFacets([cat]),
        hasAnySupportedSource: true,
        allUnsupported: false,
        isLoading: false,
        confirmedGroupInvalidation: () => ({ invalid: false }),
        retrySource: vi.fn(),
        loadArchivedForSource: vi.fn(),
      };
    };

    const onlineSource = makeSource({
      key: peerId,
      name: "Peer698",
      detail: "Connected",
      computer: makeComputerFixture({
        id: peerId,
        name: "Peer698",
        status: "connected",
        scopes: ["sessions:operate"],
      }),
      read: "ok",
      profilesStatus: "ok",
    });

    const offlineSource = makeSource({
      key: peerId,
      name: "Peer698",
      detail: "Offline",
      computer: makeComputerFixture({
        id: peerId,
        name: "Peer698",
        status: "offline",
        scopes: ["sessions:operate"],
      }),
      read: "offline",
      profilesStatus: "ok",
    });

    const renderSectionFor = (mode: "online" | "offline") => (
      <WindowScopeContext value={scopeId}>
        <QueryClientProvider client={client}>
          <SessionListComputerSection
            collapsedThreads={EMPTY_SET}
            groupBy="none"
            labelSources={makeLabelSources(mode === "online" ? "ok" : "offline")}
            labelView={unlabeledView}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={scope}
            search="ABC"
            sessionActions={sessionLifecycleActionsFixture()}
            source={mode === "online" ? onlineSource : offlineSource}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
          />
        </QueryClientProvider>
      </WindowScopeContext>
    );

    try {
      // Phase 1 (control online): page returns 2 rows (root + child) with page.total = 1 -> header shows 1.
      const rendered = render(renderSectionFor("online"));
      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer698Connected1$/
        );
      });

      // Phase 2 (online, omitted page.total + has_more: true): header MUST show NO total (not 2!).
      sessionsMode = "omit-total";
      await act(async () => {
        await client.invalidateQueries({ queryKey: sessionKeys.forComputer(peerId).lists() });
      });
      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer698Connected$/
        );
      });

      // Phase 3 (offline with both root + child cached): header counts 1 distinct authorized root
      // (NOT 2 rows!) and shows the existing offline search partiality note.
      const basePopulation = buildComputerPopulationFilters({
        shelf: "active",
        showAutomation: false,
        filterParams: {},
        worktreeId: undefined,
        search: undefined,
        excludePinned: true,
      });
      const peerDefaultFilters = sessionCatalogScopedFilters(scope, basePopulation, {
        profile: "default",
      });
      client.setQueryData(sessionCatalogOptions(peerDefaultFilters, peerId).queryKey, {
        pages: [
          {
            sessions: [rootMatch, childMatch],
            ancestors: [],
            page: { has_more: true, limit: 50 },
          },
        ],
        pageParams: [undefined],
      });

      rendered.rerender(renderSectionFor("offline"));
      await waitFor(() => {
        expect(screen.getByTestId(`session-sidebar-computer-${peerId}-toggle`)).toHaveTextContent(
          /^Peer698Offline1$/
        );
        expect(
          screen.getByTestId(`session-sidebar-computer-${peerId}-offline-search-note`)
        ).toHaveTextContent("Matches from the rows seen before it went offline.");
      });

      rendered.unmount();
    } finally {
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: DEFAULT_SESSION_LABEL_VIEW_STATE,
      });
      resetProfileViews();
      fetchSpy.mockRestore();
      client.clear();
    }
  });
});
