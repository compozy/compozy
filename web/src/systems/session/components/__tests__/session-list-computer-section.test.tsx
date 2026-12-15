// Suite: Separate computer sections, states, headers, drag refusal, search hiding and Not counted footer (T-F7)
// Invariant: Each computer section renders its truthful read state (S1-S6, Q9), never fabricates
//            a zero count for failed/connecting/offline_empty computers (S11), folds offline/empty
//            computers by default (C6, S3), suppresses `+` without sessions:operate (F11) or local
//            execution (S12), hides zero-match online/offline sections during search (Opus 6, Astra 15),
//            and refuses real cross-computer row drags with the canonical message (F7, Astra 21).
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { useSessionListSelection } from "../../hooks/use-session-list-selection";
import { sessionCatalogOptions } from "../../lib/session-catalog-options";
import { SessionListComputerContext } from "../../lib/session-list-computer";
import { projectSessionGroup, sessionListGroupFilters } from "../../lib/session-list-groups";
import { sessionCatalogScopedFilters } from "../../lib/session-catalog-scope";
import { readCachedOfflineThreadsForComputer } from "../../lib/session-offline-catalog";
import { sessionRowKey } from "../../lib/session-row-ref";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { SessionListGroupBody } from "../session-list/session-list-group-body";
import { SessionListRow } from "../session-list/session-list-row";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { useSessionListDnd } from "../../hooks/use-session-list-dnd";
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
      { id: "other-worktree", filters: { worktree: "different-worktree" } },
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
        }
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
});
