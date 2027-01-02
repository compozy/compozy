import * as catalogApi from "../../adapters/session-catalog-api";
import * as seenApi from "../../adapters/session-mark-seen-api";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import {
  QueryClient,
  QueryClientProvider,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query";
import {
  act,
  fireEvent,
  isInaccessible,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { formatAbsoluteTime, toast, UIProvider } from "@compozy/ui";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi, type MockInstance } from "vitest";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { createDeferred } from "@/test/event-recorder";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { allModelsListOptions, type ProviderModelPayload } from "@/systems/model-catalog";
import {
  clearActiveWorkspaceSelection,
  focusUser,
  rehydrateActiveWorkspaceStore,
  setActiveWorkspaceId,
  workspacesListOptions,
  workspaceBadgeIdentity,
  SHELL_WORKTREE_SCOPE,
  type DataScope,
} from "@/systems/workspace";
import { rehydrateProfileViewStore, resetProfileViews, setProfileView } from "@/systems/profiles";
import { sessionPanelKeys } from "@/systems/session-panels/lib/query-options";
import { providerListOptions, type ProviderSummary } from "@/systems/providers";
import { computerRegistryKeys } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import { primaryAgentFixture } from "@/systems/agent/testing";
import {
  AgentInstanceApiError,
  agentsListOptions,
  type AgentInstancePayload,
} from "@/systems/agent";

import { primarySessionFixture } from "../../testing";
import { sessionRuntimeWithModel } from "../../mocks/fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { MultiComputerPinnedRead } from "../../hooks/use-multi-computer-pinned";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionLifecycleAction } from "../../hooks/session-lifecycle-types";
import {
  profileSessionGroups,
  projectSessionGroup,
  projectSessionGroups,
} from "../../lib/session-list-groups";
import {
  buildProjectGroupTree,
  projectGroupsForView,
  projectGroupTreeGroups,
} from "../../lib/workspace-folders";
import { searchSessionFixtures } from "../../mocks/session-search-handlers";
import { workspaceFolderFixture } from "../../mocks/workspace-layout-handlers";
import {
  sessionListCatalogFixture,
  sessionListViewFixture,
} from "../../mocks/session-list-view-fixtures";
import {
  SessionClearContext,
  type SessionClearRequest,
} from "../../contexts/session-clear-context-value";
import type { SessionThreadSegment } from "../../lib/session-thread-branch";
import type { SessionPayload, WorkspacePlacementPayload } from "../../types";
import { useSessionSubagentBranch } from "../../hooks/use-session-subagent-branch";
import { useSubagentRoster } from "../../hooks/use-subagent-roster";
import { sessionKeys } from "../../lib/query-keys";
import { sessionLabelCatalogOptions } from "../../lib/session-labels-query-options";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "../../lib/session-labels-view-state";
import { sessionListShelfStore } from "../../lib/session-list-shelf";
import { startSessionDeparture } from "../../stores/session-departures-store";
import { useSessionListView } from "../../hooks/use-session-list-view";
import { SubagentDrawerContext } from "../../contexts/subagent-drawer-context";
import { SessionWindowPhoneContext } from "../../contexts/session-window-phone-context";
import {
  resolveSessionSidebarScope,
  sessionSidebarStore,
} from "../../hooks/use-session-sidebar-state";
import { sessionWindowDrawerLogic } from "../../contexts/session-window-drawer-store";
import { sessionParentPickerStore } from "../../hooks/use-session-parent-picker";
import { sessionScopedDetailOptions, sessionTranscriptOptions } from "../../lib/query-options";
import { preloadSessionEntry } from "../../lib/session-entry-preload";
import { sessionFindRequestStore } from "../../lib/session-find-request";
import { sessionRowKey } from "../../lib/session-row-ref";
import { subagentViewFromPayload } from "../../lib/subagent-payload";
import { SessionListChildBranch } from "../session-list/session-list-child-branch";
import { SessionListSubagentBranch } from "../session-list/session-list-subagent-branch";
import { SessionListSubagentActionsHost } from "../session-list/session-list-subagent-actions";
import { SessionListShownRowsProvider } from "../session-list/session-list-shown-rows-provider";
import { SessionListThreadCatalog } from "../session-list/session-list-thread-catalog";
import { SessionListThreadList } from "../session-list/session-list-thread-list";
import { listMatchCount } from "../session-list/session-list-computer-counts";
import {
  sessionListHeaderCount,
  sessionListVisibleCount,
} from "../session-list/session-list-core-helpers";
import {
  buildSessionListShelfThreads,
  buildSessionListThreads,
} from "../../lib/session-list-threads";
import { alwaysOnShelfOmittedSources } from "../../lib/always-on-shelf";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { useSessionListSelection } from "../../hooks/use-session-list-selection";
import { SessionListMultiComputerBody } from "../session-list/session-list-body";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { shareCatalogData } from "../../lib/session-catalog-sharing";
import { formatLaterReturn } from "../../lib/session-later";
import { DEFAULT_SESSION_LIST_FILTERS } from "../../lib/session-list-filter";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { ArchivedCleanup } from "../session-list/archived-cleanup";
import { SessionSidebar } from "../session-sidebar";
import { SessionViewOptionsMenu } from "../session-view-options-menu";
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from "@tanstack/react-router";
import { SessionLabelPickerHost } from "../session-labels/session-label-picker-host";
import { SessionLabelPicker } from "../session-labels/session-label-picker";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import { sessionMenuTree } from "../../lib/session-menu-tree";
import { agentKeys } from "@/systems/agent";
import { AgentIdentityProvider } from "@/systems/agent/components/agent-identity-provider";

const archivedCleanupDialog = vi.hoisted(() => ({ loads: 0 }));
const renderedRows = vi.hoisted(() => [] as string[]);
const mockListAgentInstances = vi.hoisted(() => vi.fn(async () => [] as AgentInstancePayload[]));
// Profiles the next instance read could not reach, as the per-profile read reports them.
const mockUnreadAgentProfiles = vi.hoisted(() => ({ profiles: [] as string[] }));
const mockEnsureAgentInstanceMain = vi.hoisted(() =>
  vi.fn(async (ref: { id: string; profile_name: string }) =>
    agentInstanceFixture({
      id: ref.id,
      profile_name: ref.profile_name,
      main_session_id: `sess-ensured-${ref.id}`,
    })
  )
);
const mockUnarchiveAgentInstance = vi.hoisted(() =>
  vi.fn(async (ref: { id: string; profile_name: string }) =>
    agentInstanceFixture({
      id: ref.id,
      profile_name: ref.profile_name,
      state: "paused",
    })
  )
);

// The instance row isn't under test in legacy suites, and these suites count catalog reads.
vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async (profiles: readonly string[]) => {
    const instances = await mockListAgentInstances();
    // Like the per-profile read, only a requested profile can come back unread.
    const unreadProfiles = mockUnreadAgentProfiles.profiles.filter(name => profiles.includes(name));
    return { instances, capacity: {}, ...(unreadProfiles.length > 0 ? { unreadProfiles } : {}) };
  },
  ensureAgentInstanceMain: (...args: [{ id: string; profile_name: string }]) =>
    mockEnsureAgentInstanceMain(...args),
  unarchiveAgentInstance: (...args: [{ id: string; profile_name: string }]) =>
    mockUnarchiveAgentInstance(...args),
}));

// Records each render of a row and keeps the real row.
vi.mock("../session-list/session-list-row-view", async importOriginal => {
  const actual = await importOriginal<typeof import("../session-list/session-list-row-view")>();
  return {
    ...actual,
    SessionListRowView: (props: React.ComponentProps<typeof actual.SessionListRowView>) => {
      renderedRows.push(props.session.id);
      return <actual.SessionListRowView {...props} />;
    },
  };
});

// Counts the acquisition of the dialog's module and keeps the real dialog.
vi.mock("../session-list/archived-cleanup-dialog", async importOriginal => {
  archivedCleanupDialog.loads += 1;
  return importOriginal<typeof import("../session-list/archived-cleanup-dialog")>();
});

// Dynamic JavaScript acquisition is an I/O boundary; these tests exercise the real query cache.
vi.mock("@/systems/os/lib/app-registry", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/os/lib/app-registry")>()),
  preloadOsAppCode: vi.fn().mockResolvedValue(undefined),
}));

// Invariant: the shared catalog routes selection gestures to bulk controls without navigation.
// Owner: SessionList through its sidebar host; no existing session-list component suite.
const sessions = [
  {
    ...primarySessionFixture,
    id: "running",
    name: "Running work",
    archived_at: null,
    state: "active" as const,
  },
  {
    ...primarySessionFixture,
    id: "stopped",
    name: "Stopped work",
    archived_at: null,
    state: "stopped" as const,
  },
  {
    ...primarySessionFixture,
    id: "other",
    name: "Other work",
    archived_at: null,
    state: "stopped" as const,
  },
];
/** A subagent whose parent runs on another computer: this computer holds no parent row for it. */
function remoteRootSession(patch: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...sessions[1]!,
    id: "far",
    name: "Far work",
    lineage: {
      spawn_role: "subagent",
      root_session_id: "far",
      kind: "spawn",
      spawn_depth: 1,
      auto_stop_on_parent: false,
      notify_creator: false,
      spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    },
    started_by: {
      kind: "computer",
      computer_id: "cmp_laptop",
      computer_name: "laptop",
      session_id: "lead",
      title: "Ship the release",
    },
    ...patch,
  };
}
type MenuUser = ReturnType<typeof userEvent.setup>;

/**
 * Opens a submenu from the keyboard and resolves once focus sits inside it. jsdom has no geometry
 * for a submenu's hover guard, so a pointer crossing from its trigger may close it on the way.
 */
async function openSubmenu(user: MenuUser, trigger: HTMLElement) {
  await waitFor(() => expect(trigger.closest('[role="menu"]')).toBeInTheDocument());
  trigger.focus();
  await user.keyboard("{ArrowRight}");
  await waitFor(() => {
    const submenu = document.activeElement?.closest('[role="menu"]');
    expect(submenu).toBeTruthy();
    expect(submenu).not.toContainElement(trigger);
  });
}

/** Activates a menu item from the keyboard. */
async function chooseItem(user: MenuUser, item: HTMLElement) {
  item.focus();
  await user.keyboard("{Enter}");
}

const view: SessionListViewModel = sessionListViewFixture({
  sort: "last_activity",
  setSort: vi.fn(),
  setShelf: vi.fn(),
  ownerOf: () => ({ id: "default", name: "default", archived: false }),
});
function catalogProvider(name: string, displayName: string): ProviderSummary {
  return {
    enabled: true,
    name,
    display_name: displayName,
    default: false,
    reviewer_mode: "",
    auth_status: {
      mode: "native_cli",
      env_policy: "inherit",
      home_policy: "operator",
      state: "authenticated",
      login: { configured: true, presence: "present" },
    },
  };
}
function catalogModel(provider: string, id: string, displayName: string): ProviderModelPayload {
  return {
    provider_id: provider,
    model_id: id,
    display_name: displayName,
    availability_state: "available_live",
    available: true,
    curated: true,
    deprecated: false,
    featured: false,
    hidden: false,
    stale: false,
    sources: [],
  };
}
/** The rail lives in a session window whose composer has already read the runtime catalog. */
function seedRuntimeCatalog(queryClient: QueryClient, computerId?: SessionPayload["computerId"]) {
  queryClient.setQueryData(providerListOptions({ computerId }).queryKey, {
    providers: [catalogProvider("codex", "Codex"), catalogProvider("claude", "Claude Code")],
  });
  queryClient.setQueryData(
    allModelsListOptions({ view: "all", includeStale: true, computerId }).queryKey,
    {
      models: [
        catalogModel("codex", "gpt-6.1-sol", "GPT-6.1 Sol"),
        catalogModel("claude", "claude-opus-5-5", "Claude Opus 5.5"),
      ],
    }
  );
}
function renderList(
  overrides: {
    onNewSession?: (options?: { folderId?: string }) => void;
    sessions?: SessionPayload[];
    revealedSession?: SessionPayload | null;
    currentSessionId?: string;
    collapsedThreadIds?: string[];
    subagentThreadIds?: string[];
    view?: SessionListViewModel;
    actions?: {
      onAdopt?: () => void;
      onMakeTopLevel?: () => void;
      pendingAction?: SessionLifecycleAction | null;
      pendingSessionIds?: readonly string[];
    };
    /** The session window's clear request for the session it has open. */
    clear?: SessionClearRequest;
    /** The desktop shell the rail opens windows through; absent outside the shell. */
    shell?: OsShellHandle;
    drawer?: React.ContextType<typeof SubagentDrawerContext>;
    /** Opens the label picker; absent where no host can edit labels. */
    openLabels?: React.ContextType<typeof SessionLabelPickerContext>;
    /** The session window is phone width, as its split measures it. */
    phone?: boolean;
  } = {}
) {
  const onSelect = vi.fn();
  const actions = {
    pendingAction: null,
    pendingSessionIds: [],
    onStop: vi.fn(),
    onRename: vi.fn(),
    onArchive: vi.fn(),
    onUnarchive: vi.fn(),
    onDelete: vi.fn(),
    onStopMany: vi.fn(),
    onArchiveMany: vi.fn(),
    onUnarchiveMany: vi.fn(),
    onMoveToLater: vi.fn(),
    onMoveToLaterMany: vi.fn(),
    onBackFromLater: vi.fn(),
    onBackFromLaterMany: vi.fn(),
    onMarkSeen: vi.fn(),
    onMarkSeenMany: vi.fn(),
    onMakeTopLevelMany: vi.fn(),
    onMoveUnderMany: vi.fn(),
    onDeleteMany: vi.fn(),
    ...overrides.actions,
  };
  const onBranch = vi.fn<(sessionId: string, segment: SessionThreadSegment | null) => void>();
  const props = {
    open: true,
    sessions: overrides.sessions ?? sessions,
    revealedSession: overrides.revealedSession,
    currentSessionId: overrides.currentSessionId,
    disconnected: false,
    view: overrides.view ?? view,
    onSelectSession: onSelect,
    onNewSession: overrides.onNewSession ?? vi.fn(),
    sessionActions: actions,
  };
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  queryClient.setQueryDefaults(agentKeys.lists(), { initialData: [], staleTime: Infinity });
  seedRuntimeCatalog(queryClient);
  // The rail's branch flags, held the way the sidebar store holds them: opening the
  // subagent list folds the children, and a fold closes both.
  function BranchHost(
    hostProps: Omit<
      React.ComponentProps<typeof SessionSidebar>,
      "collapsedThreadIds" | "subagentThreadIds" | "onThreadBranchChange"
    >
  ) {
    const [collapsed, setCollapsed] = useState(overrides.collapsedThreadIds ?? []);
    const [subagents, setSubagents] = useState(overrides.subagentThreadIds ?? []);
    return (
      <SessionSidebar
        {...hostProps}
        collapsedThreadIds={collapsed}
        subagentThreadIds={subagents}
        onThreadBranchChange={(sessionId, segment) => {
          onBranch(sessionId, segment);
          setCollapsed(ids => [
            ...ids.filter(id => id !== sessionId),
            ...(segment === "children" ? [] : [sessionId]),
          ]);
          setSubagents(ids => [
            ...ids.filter(id => id !== sessionId),
            ...(segment === "subagents" ? [sessionId] : []),
          ]);
        }}
      />
    );
  }
  const tree = (node: React.ReactNode) => (
    <QueryClientProvider client={queryClient}>
      <AgentIdentityProvider>
        <OsShellContext value={overrides.shell ?? null}>
          <SubagentDrawerContext value={overrides.drawer ?? null}>
            <SessionClearContext value={overrides.clear ?? null}>
              <SessionWindowPhoneContext value={overrides.phone ?? false}>
                <SessionLabelPickerContext value={overrides.openLabels ?? null}>
                  {node}
                </SessionLabelPickerContext>
              </SessionWindowPhoneContext>
            </SessionClearContext>
          </SubagentDrawerContext>
        </OsShellContext>
      </AgentIdentityProvider>
    </QueryClientProvider>
  );
  const rendered = render(tree(<BranchHost {...props} />));
  return {
    onSelect,
    onBranch,
    actions,
    queryClient,
    update: (
      nextSessions: SessionPayload[],
      nextView = view,
      nextCurrentSessionId = props.currentSessionId
    ) =>
      rendered.rerender(
        tree(
          <BranchHost
            {...props}
            sessions={nextSessions}
            view={nextView}
            currentSessionId={nextCurrentSessionId}
          />
        )
      ),
  };
}

// Invariant: a row shows the catalog name beside its face when space permits.
// The accessible name still identifies the agent when the label collapses.
describe("SessionList agent identity", () => {
  const session = { ...sessions[0]!, agent_name: "code_implementer" };

  it("Should render the catalog's label and avatar on the row", async () => {
    const { queryClient } = renderList({ sessions: [session] });
    act(() => {
      queryClient.setQueryData(agentKeys.list(session.workspace_id, session.profile_name), [
        { name: "code_implementer", label: "Builder", resolved_appearance: null },
      ]);
    });

    expect(await screen.findByRole("button", { name: /Builder/ })).toBeInTheDocument();
    expect(screen.getByText("Builder")).toHaveAttribute("aria-hidden", "true");
    expect(screen.getByTestId(`session-agent-mark-${session.id}`)).toHaveAttribute(
      "data-slot",
      "agent-avatar"
    );
  });

  // Invariant: line 2 writes the model, and only a session that needs you replaces it with why.
  it("Should write the model on line 2 and the needs-you words in its place", () => {
    const runtime = {
      ...session.runtime,
      effective: { provider: "claude", model: "claude-opus-4-1", reasoning_effort: "high" },
    };
    renderList({
      sessions: [
        { ...session, id: "model-row", badge: "running", runtime },
        { ...session, id: "asking-row", badge: "waiting-for-input", runtime },
      ],
    });

    const working = screen.getByTestId("session-sidebar-session-model-row").parentElement!;
    expect(within(working).getByText("claude-opus-4-1 high")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-model-row")).toHaveAccessibleName(
      /claude-opus-4-1 high/
    );
    expect(within(working).queryByText("Working")).not.toBeInTheDocument();
    const asking = screen.getByTestId("session-sidebar-session-asking-row").parentElement!;
    expect(within(asking).getByText("Needs your answer")).toBeInTheDocument();
    expect(within(asking).queryByText("claude-opus-4-1 high")).not.toBeInTheDocument();
  });

  it("Should write the wait for quota on line 2, with its return time when one is known", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime("2026-12-30T14:00:00Z");
      const wait = {
        provider: "codex",
        since: "2026-12-30T13:55:00Z",
        attempt: 1,
        state: "waiting",
        message_waiting: false,
      } as const;
      const waiting = { ...session, badge: "waiting", waiting_on: "provider_quota" } as const;
      renderList({
        sessions: [
          { ...waiting, id: "timed", quota_wait: { ...wait, until: "2026-12-30T14:41:00Z" } },
          { ...waiting, id: "untimed", quota_wait: wait },
        ],
      });
      const timed = screen.getByTestId("session-sidebar-session-timed").parentElement!;
      expect(within(timed).getByText("Waiting for quota · 41m")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-session-timed")).toHaveAccessibleName(
        /Waiting for quota until /
      );
      expect(timed.querySelector('[data-slot="state-glyph"]')).toHaveAttribute(
        "data-state",
        "delegated"
      );
      const untimed = screen.getByTestId("session-sidebar-session-untimed").parentElement!;
      expect(within(untimed).getByText("Waiting for quota")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should render a deleted agent's humanized slug", () => {
    renderList({ sessions: [session] });

    expect(screen.getByRole("button", { name: /Code Implementer/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /code_implementer/ })).not.toBeInTheDocument();
  });
});

// Invariant: an operator's untitled session reads "New session", while a session an automation, an
// always-on agent or another agent started names its origin even when that name is its agent's
// (#1388).
// Owner: SessionList row title; canonical suite: this file.
describe("SessionList row title", () => {
  const base = { ...sessions[0]!, agent_name: "issue-triage", instance_id: undefined };

  it("Should name automation and always-on rows by origin and keep operator rows untitled", () => {
    renderList({
      sessions: [
        { ...base, id: "automation-row", type: "system", name: "issue-triage" },
        { ...base, id: "job-row", type: "system", name: "nightly-checkout" },
        { ...base, id: "always-on-row", type: "user", instance_id: "ainst-1", name: undefined },
        { ...base, id: "spawned-row", type: "spawned", name: undefined },
        { ...base, id: "operator-row", type: "user", name: "issue-triage" },
      ],
    });

    // getByText matches a whole element's text, so a prefixed or combined title fails.
    const row = (id: string) => within(screen.getByTestId(`session-sidebar-session-${id}`));
    expect(row("automation-row").getByText("issue-triage")).toBeInTheDocument();
    expect(row("job-row").getByText("nightly-checkout")).toBeInTheDocument();
    expect(row("always-on-row").getByText("issue-triage")).toBeInTheDocument();
    expect(row("spawned-row").getByText("issue-triage")).toBeInTheDocument();
    expect(row("operator-row").getByText("New session")).toBeInTheDocument();
    expect(row("operator-row").queryByText("issue-triage")).not.toBeInTheDocument();
  });
});

// Invariant: a phone-width session window heads its rail with the window's List | Kanban
// controls, and a wider window leaves them to the head, so they never show twice.
// Owner: SessionSidebar; canonical suite: this file.
describe("SessionSidebar view controls", () => {
  const shellView = () =>
    resolveSessionSidebarScope(
      sessionSidebarStore.getSnapshot().context.byScope,
      SHELL_WORKTREE_SCOPE
    ).view;
  afterEach(() => {
    sessionSidebarStore.trigger.viewChanged({ scopeId: SHELL_WORKTREE_SCOPE, view: "list" });
  });

  it("Should leave the view controls to the head in a wider window", () => {
    renderList();
    expect(screen.queryByTestId("session-sidebar-view-controls")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-view-toggle")).not.toBeInTheDocument();
  });

  it("Should head the rail with List and Kanban in a phone-width window", async () => {
    const user = userEvent.setup();
    renderList({ phone: true });
    const controls = screen.getByTestId("session-sidebar-view-controls");
    expect(within(controls).getByRole("button", { name: "List" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await user.click(within(controls).getByRole("button", { name: "Kanban" }));
    expect(shellView()).toBe("kanban");
  });
});

// Invariant: catalog intent warms one scoped session head before selection, without crossing a
// workspace/profile boundary or rereading retained history. Owner: SessionList entry + Query cache.
describe("SessionList entry preloading", () => {
  const session = sessions[0]!;
  const workspace = {
    id: session.workspace_id!,
    name: "Session project",
    root_dir: "/tmp/session-project",
    add_dirs: [],
    created_at: session.created_at,
    updated_at: session.updated_at,
  };
  const transcript = {
    entries: [],
    epoch: 1,
    generation: 1,
    max_sequence: 210,
    has_older: true,
    next_before_sequence: 10,
    limit: 200,
  };
  const readPaths: string[] = [];

  beforeEach(async () => {
    await Promise.all([rehydrateActiveWorkspaceStore(), rehydrateProfileViewStore()]);
    setActiveWorkspaceId(workspace.id);
    setProfileView({ kind: "profile", profile: session.profile_name });
    readPaths.length = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async request => {
        const url = new URL(request instanceof Request ? request.url : request);
        readPaths.push(`${url.pathname}${url.search}`);
        return Response.json(url.pathname.endsWith("/transcript") ? transcript : { session });
      })
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    clearActiveWorkspaceSelection();
    resetProfileViews();
  });

  function renderedEntry(target = session) {
    const rendered = renderList({ sessions: [target] });
    rendered.queryClient.setQueryData(workspacesListOptions().queryKey, [workspace]);
    return rendered;
  }

  it("Should fetch detail and one transcript head before clicking, then reuse both on mount", async () => {
    const { queryClient, onSelect } = renderedEntry();
    const row = screen.getByTestId(`session-sidebar-session-${session.id}`);
    fireEvent.pointerEnter(row);
    expect(readPaths).toEqual([]);
    await waitFor(() => expect(readPaths).toHaveLength(2));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(readPaths).toEqual([
      `/api/sessions/${session.id}?profile=${session.profile_name}&include_health=true`,
      `/api/workspaces/${workspace.id}/sessions/${session.id}/transcript?tool_images=reference`,
    ]);
    expect(onSelect).not.toHaveBeenCalled();

    fireEvent.click(row);
    expect(onSelect).toHaveBeenCalledWith(session);
    const observer = renderHook(
      () => {
        useQuery(sessionScopedDetailOptions(session.id, { profile: session.profile_name }));
        useInfiniteQuery(sessionTranscriptOptions(workspace.id, session.id));
      },
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(readPaths).toHaveLength(2);
    observer.unmount();
    queryClient.clear();
  });

  it.each([{ workspace_id: "foreign-project" }, { profile_name: "foreign-profile" }])(
    "Should skip speculative session data outside the selected scope: %j",
    async overrides => {
      const target = { ...session, ...overrides };
      const { queryClient } = renderedEntry(target);
      await preloadSessionEntry(queryClient, target);
      expect(readPaths).toEqual([]);
      queryClient.clear();
    }
  );

  it("Should retry a failed detail read on later intent and then warm the transcript", async () => {
    vi.mocked(globalThis.fetch).mockImplementationOnce(async request => {
      const url = new URL(request instanceof Request ? request.url : request);
      readPaths.push(`${url.pathname}${url.search}`);
      return Response.json({ error: "Temporarily unavailable" }, { status: 503 });
    });
    const { queryClient } = renderedEntry();
    const row = screen.getByTestId(`session-sidebar-session-${session.id}`);
    const detail = sessionScopedDetailOptions(session.id, { profile: session.profile_name });
    fireEvent.pointerEnter(row);
    await waitFor(() => expect(queryClient.getQueryState(detail.queryKey)?.status).toBe("error"));
    expect(readPaths).toHaveLength(1);
    expect(
      queryClient.getQueryData(sessionTranscriptOptions(workspace.id, session.id).queryKey)
    ).toBeUndefined();

    fireEvent.pointerLeave(row);
    fireEvent.pointerEnter(row);
    await waitFor(() => expect(readPaths).toHaveLength(3));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(readPaths).toEqual([
      `/api/sessions/${session.id}?profile=${session.profile_name}&include_health=true`,
      `/api/sessions/${session.id}?profile=${session.profile_name}&include_health=true`,
      `/api/workspaces/${workspace.id}/sessions/${session.id}/transcript?tool_images=reference`,
    ]);
    queryClient.clear();
  });

  it("Should skip a queued session read when the profile changes before intent settles", async () => {
    vi.useFakeTimers();
    try {
      const { queryClient } = renderedEntry();
      fireEvent.pointerEnter(screen.getByTestId(`session-sidebar-session-${session.id}`));
      void act(() => setProfileView({ kind: "profile", profile: "other" }));
      await act(() => vi.advanceTimersByTimeAsync(100));
      expect(readPaths).toEqual([]);
      expect(queryClient.isFetching()).toBe(0);
      queryClient.clear();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should not read the transcript after a profile switch while detail is in flight", async () => {
    let resolveDetail!: (response: Response) => void;
    vi.mocked(globalThis.fetch).mockImplementationOnce(
      () => new Promise<Response>(resolve => (resolveDetail = resolve))
    );
    const { queryClient } = renderedEntry();
    const preload = preloadSessionEntry(queryClient, session);
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalledTimes(1));
    void act(() => setProfileView({ kind: "profile", profile: "other" }));
    resolveDetail(Response.json({ session }));
    await preload;
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
    expect(
      queryClient.getQueryData(sessionTranscriptOptions(workspace.id, session.id).queryKey)
    ).toBeUndefined();
    queryClient.clear();
  });

  it("Should preserve a stale multi-page transcript without refetching history on intent", async () => {
    const { queryClient } = renderedEntry();
    const options = sessionTranscriptOptions(workspace.id, session.id);
    const retained = {
      pages: [
        { ...transcript, cursor: transcript.max_sequence },
        { ...transcript, has_older: false, max_sequence: 10, cursor: 10 },
      ],
      pageParams: [undefined, { beforeSequence: 10, epoch: 1, generation: 1 }],
    };
    queryClient.setQueryData(options.queryKey, retained, { updatedAt: Date.now() - 60_000 });
    await preloadSessionEntry(queryClient, session);
    expect(readPaths).toHaveLength(1);
    expect(readPaths[0]).not.toContain("/transcript");
    expect(queryClient.getQueryData(options.queryKey)).toBe(retained);
    queryClient.clear();
  });
});

// USW W-08: a session running with the agent's `unrestricted` grant carries the warning-tone
// Unrestricted badge on line 2, named for assistive tech with the grant's plain description.
describe("SessionList unrestricted grant", () => {
  it("W-08 shows the Unrestricted badge only on sessions with the grant", () => {
    renderList({
      sessions: [
        { ...sessions[0]!, effective_workspace_access: "unrestricted" },
        { ...sessions[1]!, effective_workspace_access: "" },
      ],
    });

    expect(screen.getByTestId("session-row-unrestricted-running")).toHaveAccessibleName(
      "Unrestricted: This agent can read and change every project and profile."
    );
    expect(screen.queryByTestId("session-row-unrestricted-stopped")).not.toBeInTheDocument();
  });
});

describe("SessionList selection", () => {
  // Invariant: when the window's session changes (a notification jump landing in this window,
  // #1927) the rail reveals that session's own row only as far as needed, once per change, also
  // when the row mounts later (the Pinned section loading); a refresh of the same session never
  // scrolls the list back.
  function recordRowScrolls() {
    const scrolled: { id: string; options: unknown }[] = [];
    const spy = vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (
      this: Element,
      options?: boolean | ScrollIntoViewOptions
    ) {
      const id = this.getAttribute("data-session-id");
      if (id !== null) scrolled.push({ id, options });
    });
    return { scrolled, restore: () => spy.mockRestore() };
  }
  const nearest = (id: string) => ({ id, options: { block: "nearest" } });

  it("Should reveal the current row once each time the current session changes", () => {
    const { scrolled, restore } = recordRowScrolls();
    const { update } = renderList({ currentSessionId: "running" });
    expect(scrolled).toEqual([nearest("running")]);

    update([...sessions]);
    expect(scrolled).toHaveLength(1);

    update(sessions, view, "stopped");
    expect(scrolled).toEqual([nearest("running"), nearest("stopped")]);

    // A session with no row yet, then back: the earlier session is revealed again.
    update(sessions, view, "unlisted");
    update(sessions, view, "running");
    expect(scrolled).toEqual([nearest("running"), nearest("stopped"), nearest("running")]);
    restore();
  });

  it("Should reveal the current row when it mounts after the session became current", async () => {
    const { scrolled, restore } = recordRowScrolls();
    const pinned: SessionPayload = {
      ...primarySessionFixture,
      id: "pinned",
      name: "Launch plan",
      archived_at: null,
      state: "stopped",
      pinned_at: "2026-11-18T09:00:00Z",
    };
    const pinnedRead = (rows: SessionPayload[]) => ({
      sessions: rows,
      loading: false,
      failed: false,
      more: false,
      retry: vi.fn(),
    });
    const { update } = renderList({
      currentSessionId: "pinned",
      view: { ...view, pinned: pinnedRead([]) },
    });
    expect(scrolled).toEqual([]);

    // Same sessions array and current session: only the Pinned read delivers the row.
    update(sessions, { ...view, pinned: pinnedRead([pinned]) }, "pinned");
    await waitFor(() => expect(scrolled).toEqual([nearest("pinned")]));
    restore();
  });

  // Invariant: hovering a row swaps its compact time for the actions, so the row
  // target itself still reveals the full title and timestamp to mouse users.
  it("keeps the full title and timestamp on the row target while hover hides the compact time", () => {
    renderList();
    const running = sessions.find(session => session.id === "running")!;
    expect(screen.getByTestId("session-sidebar-session-running")).toHaveAttribute(
      "title",
      `Running work\n${formatAbsoluteTime(running.updated_at)}`
    );
  });

  it("Should refresh the tool and time without losing the selected row or its position", async () => {
    const user = userEvent.setup();
    const { update } = renderList();
    const row = screen.getByTestId("session-sidebar-session-running");
    await user.click(screen.getByRole("checkbox", { name: "Select Running work" }));
    const before = screen.getAllByTestId(/^session-sidebar-session-/);
    const at = "2026-12-29T16:18:29Z";
    const activity = {
      current_tool: "Inspect files",
      last_activity_at: at,
      elapsed_ms: 300,
      elapsed_seconds: 0,
      idle_seconds: 0,
      iteration_current: 1,
      iteration_max: 5,
    };
    update(
      sessions.map(session => (session.id === "running" ? { ...session, activity } : session))
    );
    expect(screen.getAllByTestId(/^session-sidebar-session-/)).toEqual(before);
    expect(screen.getByTestId("session-sidebar-session-running")).toBe(row);
    expect(row).toHaveAttribute("aria-pressed", "true");
    expect(row).toHaveAccessibleName(/Inspect files/);
    expect(row).toHaveAttribute("title", `Running work\n${formatAbsoluteTime(at)}`);
  });

  it("Should offer all five sort choices and send the selected stable order", async () => {
    const user = userEvent.setup();
    const setSort = vi.fn();
    renderList({ view: { ...view, sort: "created", setSort } });
    await user.click(screen.getByRole("button", { name: "View options" }));
    const choices = await screen.findAllByRole("menuitemradio");
    expect(choices.map(choice => choice.textContent)).toEqual([
      "Created",
      "Name",
      "Last activity",
      "Attention first",
      "Manual",
    ]);
    expect(screen.getByRole("menuitemradio", { name: "Created" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await user.click(screen.getByRole("menuitemradio", { name: "Name" }));
    expect(setSort).toHaveBeenCalledWith("name");
  });

  it.each([
    ["created", false],
    ["name", false],
    ["created", true],
    ["name", true],
  ] as const)(
    "Should preserve %s catalog order for nested running children (subagents: %s)",
    (sort, subagents) => {
      const parent = { ...sessions[0]!, id: "parent", name: "Parent work" };
      const lineage = {
        ...(subagents ? { spawn_role: "subagent" } : {}),
        parent_session_id: "parent",
        root_session_id: "parent",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      };
      const children = [
        { ...sessions[0]!, id: "child-b", name: "Beta work", lineage },
        { ...sessions[0]!, id: "child-a", name: "Alpha work", lineage },
      ];
      const ordered =
        sort === "name" ? [parent, ...[...children].reverse()] : [parent, ...children];
      const stableView = { ...view, sort, ...(subagents ? { search: "work" } : {}) };
      const { update } = renderList({ sessions: ordered, view: stableView });
      const rowIds = () =>
        screen.getAllByTestId(/^session-sidebar-session-/).map(row => row.dataset.testid);
      const before = rowIds();
      expect(before).toEqual(ordered.map(session => `session-sidebar-session-${session.id}`));
      update(
        ordered.map((session, index) => ({
          ...session,
          updated_at: `2026-10-16T15:0${index}:00Z`,
          badge: index === 1 ? "waiting-for-input" : "running",
        })),
        stableView
      );
      expect(rowIds()).toEqual(before);
    }
  );

  it("selects with the checkbox, shows eligible verbs, and keeps filtered selection", async () => {
    const user = userEvent.setup();
    const { onSelect, actions } = renderList();
    const row = screen.getByTestId("session-sidebar-session-running");
    const checkbox = screen.getByRole("checkbox", { name: "Select Running work" });
    expect(row.contains(checkbox)).toBe(false);
    await user.click(checkbox);
    expect(onSelect).not.toHaveBeenCalled();
    expect(row).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("toolbar", { name: "Selected sessions" })).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-actions-running")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-sidebar-session-stopped"));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
    await user.type(screen.getByRole("searchbox", { name: "Search sessions" }), "Stopped");
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent(
      "2 selected· 1 hidden"
    );
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    expect(await screen.findByTestId("session-sidebar-selection-stop")).toHaveTextContent(
      "1 active"
    );
    // A running row in the selection archives too, after the daemon stops it.
    expect(screen.getByTestId("session-sidebar-selection-archive")).toHaveTextContent(
      "Stop and archive2 sessions"
    );
    // A verb no selected session can take is absent, not a disabled "0 sessions" row.
    expect(screen.queryByTestId("session-sidebar-selection-unarchive")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-sidebar-selection-stop"));
    expect(actions.onStopMany).toHaveBeenCalledWith([sessions[0], sessions[1]]);
  });

  it("supports modifier selection, visible ranges, select all, keyboard toggles, and Esc", async () => {
    const user = userEvent.setup();
    const { onSelect, actions } = renderList();
    const first = screen.getByTestId("session-sidebar-session-running");
    fireEvent.click(first, { ctrlKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-other"), { shiftKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("3 selected");
    expect(screen.getByTestId("session-sidebar-selection-all")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    first.focus();
    await user.keyboard(" ");
    expect(first).toHaveAttribute("aria-pressed", "false");
    fireEvent.keyDown(first, { key: "a", metaKey: true });
    expect(
      within(screen.getByRole("toolbar")).getByTestId("session-sidebar-selection-count")
    ).toHaveTextContent("3 selected");
    fireEvent.keyDown(first, { key: "Backspace", metaKey: true });
    expect(actions.onDeleteMany).toHaveBeenCalled();
    fireEvent.keyDown(first, { key: "Escape" });
    expect(screen.queryByRole("toolbar", { name: "Selected sessions" })).not.toBeInTheDocument();
    expect(screen.getByTestId("session-row-actions-running")).toBeInTheDocument();
    await user.click(first);
    expect(onSelect).toHaveBeenCalledExactlyOnceWith(sessions[0]);
  });

  // Invariant: after the selection clears mid-batch, every target the batch is running shows
  // progress, a queued or settled target does not, and every row's controls stay locked.
  it("Should show progress on each running batch target and lock every row", () => {
    renderList({ actions: { pendingAction: "stop", pendingSessionIds: ["running", "other"] } });
    for (const id of ["running", "stopped", "other"]) {
      expect(screen.getByTestId(`session-row-actions-${id}`)).toBeDisabled();
    }
    const progress = (id: string) =>
      within(screen.getByTestId(`session-row-actions-${id}`)).queryByRole("status");
    expect(progress("running")).toBeInTheDocument();
    expect(progress("other")).toBeInTheDocument();
    expect(progress("stopped")).not.toBeInTheDocument();
  });

  // Invariant: single actions do not wait for each other. Only the row that works is locked, and
  // its button can keep the focus, because a question about the row returns the focus to it.
  it("Should lock only the row that works during a single action", async () => {
    const user = userEvent.setup();
    const { actions } = renderList({ actions: { pendingSessionIds: ["running"] } });
    const working = screen.getByTestId("session-row-actions-running");
    expect(working).toHaveAttribute("aria-disabled", "true");
    expect(within(working).getByRole("status")).toBeInTheDocument();
    working.focus();
    expect(working).toHaveFocus();

    const other = screen.getByTestId("session-row-actions-stopped");
    expect(within(other).queryByRole("status")).not.toBeInTheDocument();
    await user.click(other);
    await user.click(await screen.findByTestId("session-row-archive-stopped"));
    expect(actions.onArchive).toHaveBeenCalledExactlyOnceWith(sessions[1]);
  });

  it.each([{ ctrlKey: true }, { metaKey: true }])(
    "keeps editable filter shortcuts separate from bulk actions (%o)",
    modifier => {
      const { actions } = renderList();
      const filter = screen.getByRole("searchbox", { name: "Search sessions" });
      expect(fireEvent.keyDown(filter, { key: "a", ...modifier })).toBe(true);
      fireEvent.keyUp(filter, { key: "a", ...modifier });
      expect(screen.queryByRole("toolbar", { name: "Selected sessions" })).not.toBeInTheDocument();
      fireEvent.click(screen.getByTestId("session-sidebar-session-running"), modifier);
      expect(fireEvent.keyDown(filter, { key: "a", ...modifier })).toBe(true);
      fireEvent.keyUp(filter, { key: "a", ...modifier });
      expect(fireEvent.keyDown(filter, { key: "Backspace", ...modifier })).toBe(true);
      fireEvent.keyUp(filter, { key: "Backspace", ...modifier });
      expect(actions.onDeleteMany).not.toHaveBeenCalled();
      expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    }
  );

  it("prunes departed rows but retains failures and derives updated eligibility from payloads", async () => {
    const user = userEvent.setup();
    const { update } = renderList();
    fireEvent.click(screen.getByTestId("session-sidebar-session-running"), { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-stopped"));
    const stopped = { ...sessions[0]!, state: "stopped" as const };
    update([stopped, sessions[1]!, sessions[2]!]);
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    expect(await screen.findByTestId("session-sidebar-selection-archive")).toHaveTextContent(
      "2 stopped"
    );
    expect(screen.queryByTestId("session-sidebar-selection-stop")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    update([sessions[1]!, sessions[2]!]);
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    expect(screen.getByTestId("session-sidebar-session-stopped")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    update([sessions[2]!]);
    expect(screen.queryByRole("toolbar", { name: "Selected sessions" })).not.toBeInTheDocument();
  });

  it("clears selection when the list's identity changes", () => {
    const { update } = renderList();
    fireEvent.click(screen.getByTestId("session-sidebar-session-running"), { metaKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    update(sessions, { ...view, selectionKey: "another-breadth" });
    expect(screen.queryByRole("toolbar", { name: "Selected sessions" })).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-running")).not.toHaveAttribute(
      "aria-pressed"
    );
  });

  // #1029: a context click inside a multi-selection acts on the whole selection with the
  // bar's verbs; one outside it retargets the selection to that row (Finder) and keeps the
  // per-session menu, which a single selection also keeps.
  it("scopes a selected row's context menu to the whole multi-selection", async () => {
    const user = userEvent.setup();
    const { actions } = renderList();
    const running = screen.getByTestId("session-sidebar-session-running");
    fireEvent.click(running, { metaKey: true });
    fireEvent.contextMenu(running);
    expect(await screen.findByTestId("session-row-menu-copy-running")).toBeVisible();
    await user.keyboard("{Escape}");
    fireEvent.click(screen.getByTestId("session-sidebar-session-stopped"));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
    fireEvent.contextMenu(running);
    expect(await screen.findByTestId("session-sidebar-selection-menu-count")).toHaveTextContent(
      "2 sessions"
    );
    expect(screen.queryByTestId("session-row-menu-copy-running")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-selection-menu-stop")).toHaveTextContent("1 active");
    expect(screen.getByTestId("session-sidebar-selection-menu-archive")).toHaveTextContent(
      "Stop and archive2 sessions"
    );
    expect(screen.getByTestId("session-sidebar-selection-menu-delete-item")).toHaveTextContent(
      "Delete 2 sessions"
    );
    // The list's ⌘⌫ cannot reach a portaled context menu, so its hint stays on the bar only.
    expect(screen.getByTestId("session-sidebar-selection-menu-delete-item")).not.toHaveTextContent(
      "⌘⌫"
    );
    await user.click(screen.getByTestId("session-sidebar-selection-menu-archive"));
    expect(actions.onArchiveMany).toHaveBeenCalledWith([sessions[0], sessions[1]]);
    expect(actions.onArchive).not.toHaveBeenCalled();

    // Shift+F10 opens the same selection menu from the keyboard.
    running.focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    await user.click(await screen.findByTestId("session-sidebar-selection-menu-delete-item"));
    expect(actions.onDeleteMany).toHaveBeenCalledWith(
      [sessions[0], sessions[1]],
      expect.any(Function)
    );

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-other"));
    expect(await screen.findByTestId("session-row-menu-copy-other")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    expect(screen.getByTestId("session-sidebar-session-other")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(running).toHaveAttribute("aria-pressed", "false");
  });

  it("Should keep a keyboard menu on its own row and dismiss it when that row leaves", async () => {
    const user = userEvent.setup();
    const { update, actions } = renderList();
    const first = screen.getByTestId("session-row-actions-running");
    const second = screen.getByTestId("session-row-actions-stopped");
    first.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByTestId("session-row-archive-running")).toHaveTextContent(
      "Stop and archive session"
    );
    expect(first).toHaveAttribute("aria-expanded", "true");
    expect(second).toHaveAttribute("aria-expanded", "false");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(first).toHaveFocus());
    await user.click(second);
    expect(await screen.findByTestId("session-row-archive-stopped")).toBeVisible();
    expect(screen.queryByTestId("session-row-archive-running")).not.toBeInTheDocument();
    update([
      { ...sessions[0]!, name: "Updated neighbor" },
      { ...sessions[1]!, state: "active" },
      sessions[2]!,
    ]);
    expect(screen.getByTestId("session-row-archive-stopped")).toHaveTextContent(
      "Stop and archive session"
    );
    update([sessions[0]!, sessions[2]!]);
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    expect(actions.onArchive).not.toHaveBeenCalled();
    await user.click(screen.getByTestId("session-row-actions-running"));
    await user.click(await screen.findByTestId("session-row-archive-running"));
    expect(actions.onArchive).toHaveBeenCalledExactlyOnceWith(sessions[0]);
  });

  it("offers stop and archive on a running session row in one action", async () => {
    const user = userEvent.setup();
    const { actions } = renderList();

    await user.click(screen.getByTestId("session-row-actions-running"));
    const archive = await screen.findByTestId("session-row-archive-running");
    expect(archive).toHaveTextContent("Stop and archive session");
    await user.click(archive);
    expect(actions.onArchive).toHaveBeenCalledExactlyOnceWith(sessions[0]);
  });

  // #952: Clear conversation left the window head; the window offers it on its own session's row
  // only (clearing resets that window's runtime thread), unavailable while nothing can be cleared.
  it("offers Clear conversation only on the row of the window's own session", async () => {
    const user = userEvent.setup();
    const request = vi.fn();
    renderList({ clear: { sessionId: "running", canClear: true, request } });

    await user.click(screen.getByTestId("session-row-actions-other"));
    expect(await screen.findByTestId("session-row-delete-other")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-clear-other")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");

    await user.click(screen.getByTestId("session-row-actions-running"));
    await user.click(await screen.findByTestId("session-row-clear-running"));
    expect(request).toHaveBeenCalledOnce();
  });

  it("shows Clear conversation unavailable while the conversation cannot be cleared", async () => {
    const user = userEvent.setup();
    renderList({ clear: { sessionId: "running", canClear: false, request: vi.fn() } });
    await user.click(screen.getByTestId("session-row-actions-running"));
    expect(await screen.findByTestId("session-row-clear-running")).toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });
});

// Invariant: ADR-005 — subagent sessions never take sidebar rows; the parent row carries one
// chip from `subagent_summary`, the viewed subagent is revealed under its parent, plain spawned
// children keep nesting, and a subagent session has no standalone archive verb.
// Owner: SessionList through its sidebar host (same suite as the selection invariants).
describe("SessionList subagents", () => {
  const lineage = (parent: string, spawnRole?: string): NonNullable<SessionPayload["lineage"]> => ({
    parent_session_id: parent,
    root_session_id: parent,
    kind: "spawn",
    ...(spawnRole ? { spawn_role: spawnRole } : {}),
    spawn_depth: 1,
    auto_stop_on_parent: true,
    notify_creator: true,
    spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
    permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
  });
  const row = (id: string, patch: Partial<SessionPayload> = {}): SessionPayload => ({
    ...primarySessionFixture,
    id,
    name: `Session ${id}`,
    archived_at: null,
    state: "active",
    badge: "done",
    ...patch,
  });
  // The daemon names the most urgent state; a seen failure stays counted but is never it.
  const summary = (live: number, total: number, failed = 0, attention = 0) => ({
    subagent_summary: {
      live,
      total,
      failed,
      attention,
      most_urgent: attention > 0 ? "attention" : failed > 0 ? "failed" : live > 0 ? "running" : "",
    },
  });
  const wireSubagent = (index: number, status: string) => ({
    subagent_id: `sub-${index}`,
    workspace_id: primarySessionFixture.workspace_id ?? "",
    parent_session_id: "parent",
    parent_turn_id: "turn-1",
    child_session_id: `child-${index}`,
    origin: "delegated",
    isolation: "shared",
    provider_tool_call_id: null,
    title: `Subagent ${index}`,
    role: "",
    status,
    work_state: "working",
    progress: "",
    result: null,
    result_preview: "",
    result_truncated: false,
    error: null,
    delivery: "none",
    depth: 1,
    wait_timed_out: false,
    archived_at: null as string | null,
    runtime: { agent: "coder", provider: "claude", model: "", reasoning_effort: "", speed: "" },
    started_at: `2026-10-08T12:${String(index).padStart(2, "0")}:00Z`,
    settled_at: null,
    created_at: `2026-10-08T12:${String(index).padStart(2, "0")}:00Z`,
    updated_at: `2026-10-08T12:${String(index).padStart(2, "0")}:00Z`,
  });

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should keep a viewed verification judge out of default rows and child counts", () => {
    const judge = row("judge", {
      type: "system",
      lineage: { ...lineage("parent"), kind: "provenance", auto_stop_on_parent: false },
    });
    renderList({ sessions: [row("parent")], revealedSession: judge, currentSessionId: judge.id });
    expect(screen.getByTestId("session-sidebar-session-parent")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-session-judge")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-thread-toggle-parent")).not.toBeInTheDocument();
  });

  // CodeRabbit round 1 (BR-10): the Always-on shelf lists only its agents, so the window's open
  // subagent is never revealed there as a row of its own; other shelves keep the reveal.
  it("Should keep a revealed subagent out of the Always-on shelf's rows", () => {
    const main = row("agent-main");
    const viewed = row("viewed-sub", { lineage: lineage("agent-main", "subagent") });
    const { update } = renderList({
      sessions: [main],
      revealedSession: viewed,
      view: { ...view, shelf: "always_on" },
    });

    expect(screen.getByTestId("session-sidebar-session-agent-main")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-session-viewed-sub")).not.toBeInTheDocument();

    update([main], view);
    expect(screen.getByTestId("session-sidebar-session-viewed-sub")).toBeInTheDocument();
  });

  it("UT-W18: reveals only the viewed subagent under its parent and keeps plain children nested", () => {
    const parent = row("parent", summary(1, 3));
    const plainChild = row("plain", { lineage: lineage("parent") });
    const viewed = row("viewed-sub", { lineage: lineage("parent", "subagent") });
    renderList({ sessions: [parent, plainChild], revealedSession: viewed });

    const thread = screen.getByTestId("session-sidebar-thread-parent");
    expect(within(thread).getByTestId("session-sidebar-session-plain")).toBeInTheDocument();
    expect(within(thread).getByTestId("session-sidebar-session-viewed-sub")).toBeInTheDocument();
    expect(screen.getAllByTestId(/^session-sidebar-session-/)).toHaveLength(3);
    // Only the plain child counts toward the branch; the revealed subagent never folds.
    expect(screen.getByRole("button", { name: "1 child session" })).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  });

  // Invariant: a row on its way out leaves at once and comes back when its request gives it up.
  // The root of a thread stays while a child that the archive does not take still needs it.
  it("Should take a leaving session off the list and keep the root of a remaining child", () => {
    const parent = row("parent");
    const child = row("child", { lineage: lineage("parent") });
    renderList({ sessions: [parent, child, row("alone")] });
    const shown = () =>
      screen
        .queryAllByTestId(/^session-sidebar-session-/)
        .map(element => element.getAttribute("data-session-id"));
    const leave = (...rows: SessionPayload[]) => {
      let release = () => {};
      act(() => {
        release = startSessionDeparture("archive", rows);
      });
      return () => act(() => release());
    };
    const before = shown();
    expect([...before].sort()).toEqual(["alone", "child", "parent"]);

    const returnAlone = leave(row("alone"));
    expect(shown()).not.toContain("alone");
    returnAlone();
    expect(shown()).toEqual(before);

    const returnRoot = leave(parent);
    expect(shown()).toEqual(before);
    const returnChild = leave(child);
    expect(shown()).toEqual(["alone"]);
    returnChild();
    returnRoot();
    expect(shown()).toEqual(before);
  });

  it("UT-W18: a parent whose only child is the viewed subagent gets no child-session toggle", () => {
    const viewed = row("viewed-sub", { lineage: lineage("parent", "subagent") });
    renderList({ sessions: [row("parent", summary(1, 3))], revealedSession: viewed });

    expect(screen.getByTestId("session-sidebar-session-viewed-sub")).toBeVisible();
    expect(screen.queryByRole("button", { name: /child session/ })).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-thread-toggle-parent")).toHaveAttribute(
      "data-segment",
      "subagents"
    );
  });

  // Invariant (#1132): Expand all opens a row's only list and keeps one list per row.
  it("Should open only a childless row's subagents under Expand all", async () => {
    vi.mocked(globalThis.fetch).mockImplementation(async () => subagentPage(0, 1));
    renderList({
      sessions: [
        row("solo", summary(0, 1)),
        row("parent", summary(1, 1)),
        row("plain", { lineage: lineage("parent") }),
      ],
      view: { ...view, foldAll: "expanded" },
    });

    expect(await screen.findByTestId("session-sidebar-subagents-solo")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-plain")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-subagents-parent")).toBeNull();
  });

  // Invariant (#1132): Collapse all folds rows the store has no flag for; an opened row stays open.
  it("Should fold every thread under Collapse all except one opened by hand", () => {
    renderList({
      sessions: [
        row("one", {}),
        row("one-child", { lineage: lineage("one") }),
        row("two", {}),
        row("two-child", { lineage: lineage("two") }),
      ],
      view: { ...view, foldAll: "collapsed", openThreadIds: ["two"] },
    });

    expect(screen.queryByTestId("session-sidebar-session-one-child")).toBeNull();
    expect(screen.getByTestId("session-sidebar-session-two-child")).toBeVisible();
  });

  // Invariant (spec-cycle panel S5): a folded branch with live children names them in words,
  // attention comes first. An open branch keeps its count and describes activity separately.
  it("Should summarize a folded branch's live children in words", () => {
    const children = [
      row("one", {}),
      row("one-a", { lineage: lineage("one"), badge: "running" }),
      row("one-b", { lineage: lineage("one"), badge: "running" }),
      row("one-c", { lineage: lineage("one") }),
      row("two", {}),
      row("two-a", { lineage: lineage("two"), badge: "running" }),
      row("two-b", { lineage: lineage("two"), badge: "waiting-for-input" }),
      row("rest", {}),
      row("rest-a", { lineage: lineage("rest") }),
    ];
    const list = renderList({ sessions: children, view: { ...view, foldAll: "collapsed" } });

    expect(screen.getByRole("button", { name: "Toggle 3 sessions · 2 working" })).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    expect(
      screen.getByRole("button", { name: "Toggle 2 sessions · 1 needs you · 1 working" })
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "Toggle 1 child session" })).toBeVisible();

    list.update(children, { ...view, foldAll: "collapsed", openThreadIds: ["one"] });
    const expanded = screen.getByRole("button", { name: "Toggle 3 child sessions" });
    expect(expanded).toHaveAttribute("aria-expanded", "true");
    expect(expanded).toHaveTextContent("3 child sessions");
    expect(expanded).toHaveAccessibleDescription("3 sessions · 2 working");
  });

  it("Should count idle children separately from finished and failed children", () => {
    const list = renderList({
      sessions: [
        row("release", summary(1, 4)),
        ...(["idle", "running", "idle", "done", "failed"] as const).map((badge, index) =>
          row("worker-" + index, { lineage: lineage("release"), badge })
        ),
      ],
      view: { ...view, foldAll: "collapsed" },
    });
    const group = screen.getByRole("group", { name: "Child sessions and subagents" });
    const children = within(group).getByRole("button", { name: "5 sessions · 1 working · 2 idle" });
    expect(children).toHaveAttribute("data-state", "failed");
    expect(within(group).getByRole("button", { name: "1 of 4 subagents running" })).toHaveAttribute(
      "aria-controls",
      children.getAttribute("aria-controls")
    );

    list.update(
      [
        row("release", summary(1, 4)),
        row("worker-0", { lineage: lineage("release"), badge: "idle" }),
        row("worker-1", { lineage: lineage("release"), badge: "idle" }),
      ],
      { ...view, foldAll: "collapsed" }
    );
    const idle = screen.getByRole("button", { name: "2 child sessions" });
    expect(idle).toHaveTextContent("2 child sessions");
    expect(screen.getByText("2 idle")).toBeInTheDocument();
    expect(idle).toHaveAccessibleDescription("2 sessions · 2 idle");
    expect(idle).toHaveAttribute("title", "2 sessions · 2 idle");
  });

  // Invariant (#1846): Expand groups folds child session lists like Collapse all, opens no
  // subagent list, keeps a thread opened by hand open, and never hides a search result.
  it("Should fold child sessions and leave subagents closed under Expand groups", () => {
    vi.mocked(globalThis.fetch).mockImplementation(async () => subagentPage(0, 1));
    const sessions = [
      row("solo", summary(0, 1)),
      row("one", {}),
      row("one-child", { lineage: lineage("one") }),
      row("two", {}),
      row("two-child", { lineage: lineage("two") }),
    ];
    const grouped = { ...view, foldAll: "groups" as const, openThreadIds: ["two"] };
    const list = renderList({ sessions, view: grouped });

    expect(screen.queryByTestId("session-sidebar-session-one-child")).toBeNull();
    expect(screen.getByTestId("session-sidebar-session-two-child")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-subagents-solo")).toBeNull();

    list.update(sessions, { ...grouped, search: "one" });
    expect(screen.getByTestId("session-sidebar-session-one-child")).toBeVisible();
  });

  // Invariant (#1132): Collapse all never hides a search result behind its parent's fold.
  it("Should show a matching child under Collapse all while searching", () => {
    renderList({
      sessions: [row("one", {}), row("one-child", { lineage: lineage("one") })],
      view: { ...view, foldAll: "collapsed", search: "one" },
    });

    expect(screen.getByTestId("session-sidebar-session-one-child")).toBeVisible();
  });

  // Invariant (#1644): a continued child renders in its original parent's thread beside the
  // stopped session it continues; continuing a top-level session keeps the new row top-level.
  it("Should render a continued child inside its original parent's thread", () => {
    const continued = (id: string, source: string, treeParent?: string) =>
      row(id, {
        lineage: { ...lineage(source), kind: "continue", auto_stop_on_parent: false },
        ...(treeParent ? { tree_parent_session_id: treeParent } : {}),
      });
    renderList({
      sessions: [
        row("parent"),
        row("worker", { state: "stopped", lineage: lineage("parent") }),
        continued("worker-next", "worker", "parent"),
        row("solo"),
        continued("solo-next", "solo"),
      ],
    });

    const thread = screen.getByTestId("session-sidebar-thread-parent");
    expect(within(thread).getByTestId("session-sidebar-session-worker")).toBeVisible();
    expect(within(thread).getByTestId("session-sidebar-session-worker-next")).toBeVisible();
    expect(within(thread).queryByTestId("session-sidebar-session-solo-next")).toBeNull();
    expect(screen.getByTestId("session-sidebar-session-solo-next")).toBeVisible();
  });

  // Invariant (#1474): an open child list shows six children in list order, then "Show N more"
  // reveals the rest and "Show less" folds back; the same control ends the subagent list.
  describe("child session cap", () => {
    const parentWithChildren = (
      count: number,
      patch: Record<number, Partial<SessionPayload>> = {}
    ) => [
      row("parent"),
      ...Array.from({ length: count }, (_, index) =>
        row(`child-${index + 1}`, { lineage: lineage("parent"), ...patch[index + 1] })
      ),
    ];
    const childRowIds = () =>
      within(screen.getByTestId("session-sidebar-thread-parent"))
        .getAllByTestId(/^session-sidebar-session-child-/)
        .map(element => element.dataset.testid?.replace("session-sidebar-session-", ""));

    it("Should cap the children at six and expand and collapse with Show more and Show less", async () => {
      const user = userEvent.setup();
      renderList({ sessions: [...parentWithChildren(9), row("after")] });

      expect(childRowIds()).toEqual([
        "child-1",
        "child-2",
        "child-3",
        "child-4",
        "child-5",
        "child-6",
      ]);
      expect(screen.getByTestId("session-sidebar-session-after")).toBeVisible();
      await user.click(screen.getByRole("button", { name: "Show 3 more" }));
      expect(childRowIds()).toHaveLength(9);
      await user.click(screen.getByRole("button", { name: "Show less" }));
      expect(childRowIds()).toHaveLength(6);
      expect(screen.getByRole("button", { name: "Show 3 more" })).toBeInTheDocument();
    });

    it("Should retain both reveals when the same parent has different child lists", async () => {
      const user = userEvent.setup();
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      client.setQueryDefaults(agentKeys.lists(), { initialData: [], staleTime: Infinity });
      seedRuntimeCatalog(client);
      const firstSix = parentWithChildren(6).slice(1);
      const threads = ["viewed", "selected"].map(id => ({
        id,
        session: row("parent"),
        childSessions: [...firstSix, row(id, { lineage: lineage("parent") })],
      }));
      const catalog = (reveal: boolean) => (
        <QueryClientProvider client={client}>
          <SessionListThreadCatalog
            threads={threads}
            collapsedThreads={new Set<string>()}
            currentSessionId={reveal ? "viewed" : undefined}
            selectedIds={reveal ? new Set(["selected"]) : undefined}
          >
            {threads.map(({ id, session, childSessions }) => (
              <SessionListChildBranch
                key={id}
                session={session}
                childSessions={childSessions}
                childRow={child => <span key={child.id}>{child.id}</span>}
                testIdPrefix={id}
              />
            ))}
          </SessionListThreadCatalog>
        </QueryClientProvider>
      );

      const { rerender } = render(catalog(true));
      expect(screen.getByText("viewed")).toBeVisible();
      expect(screen.getByText("selected")).toBeVisible();
      rerender(catalog(false));
      expect(screen.getByText("viewed")).toBeVisible();
      expect(screen.getByText("selected")).toBeVisible();

      await user.click(screen.getByTestId("viewed-children-more-parent"));
      expect(screen.queryByText("viewed")).toBeNull();
      expect(screen.queryByText("selected")).toBeNull();
      expect(screen.getAllByRole("button", { name: "Show 1 more" })).toHaveLength(2);
    });

    it("Should show no control while every child fits under the cap", () => {
      renderList({ sessions: parentWithChildren(6) });

      expect(childRowIds()).toHaveLength(6);
      expect(screen.queryByTestId("session-sidebar-children-more-parent")).toBeNull();
    });

    it("Should subscribe to a capped group's owner only while its children are shown", async () => {
      const user = userEvent.setup();
      const owner = { profile_id: "design", profile_name: "design" };
      const items = parentWithChildren(8, { 7: owner, 8: owner });
      const { queryClient, update } = renderList({ sessions: items });
      const queryKey = agentsListOptions(items[7]!.workspace_id, "design").queryKey;
      const catalog = () => queryClient.getQueryCache().find({ queryKey, exact: true });
      expect(catalog()).toBeUndefined();

      await user.click(screen.getByRole("button", { name: "Show 2 more" }));
      expect(childRowIds()).toHaveLength(8);
      expect(catalog()?.getObserversCount()).toBe(1);
      act(() => {
        queryClient.setQueryData(queryKey, [
          { ...primaryAgentFixture, name: items[7]!.agent_name, label: "Design lead" },
        ]);
      });
      const seventh = () => screen.getByTestId("session-sidebar-session-child-7");
      await waitFor(() => expect(seventh()).toHaveAccessibleName(/Design lead/));
      await user.click(screen.getByRole("button", { name: "Show less" }));
      expect(catalog()?.getObserversCount()).toBe(0);

      update(items, view, "child-7");
      expect(seventh()).toHaveAccessibleName(/Design lead/);
      update(items, view, "parent");
      expect(seventh()).toHaveAccessibleName(/Design lead/);
      expect(catalog()?.getObserversCount()).toBe(1);
      expect(childRowIds()).toHaveLength(7);
    });

    it("Should defer an open nested branch until its parent passes the cap", async () => {
      const user = userEvent.setup();
      const helper = row("helper", {
        lineage: { ...lineage("child-7"), root_session_id: "parent", spawn_depth: 2 },
        annotation: { namespace: "swarm", key: "sw_1", kind: "helper", name: "helper", fold: true },
        profile_name: "design",
      });
      const { queryClient } = renderList({
        sessions: [...parentWithChildren(7), helper],
        view: { ...view, openThreadIds: ["parent", "child-7"] },
      });
      const queryKey = agentsListOptions(helper.workspace_id, helper.profile_name).queryKey;
      expect(queryClient.getQueryState(queryKey)).toBeUndefined();
      expect(screen.queryByTestId("session-sidebar-session-helper")).toBeNull();
      await user.click(screen.getByRole("button", { name: "Show 1 more" }));
      expect(screen.getByTestId("session-sidebar-session-helper")).toBeVisible();
      expect(queryClient.getQueryCache().find({ queryKey })?.getObserversCount()).toBe(1);
    });

    // UT-060: the row shows and speaks the line that the board card shows.
    it.each([
      [{ outcome: "delivered", left: 2 }, "Delivered · 2 left for you"],
      [{}, "3 members · 1 needs you · 2 working"],
    ])("Should show and speak the group line of a lead with %o", (facts, text) => {
      const lead = row("lead", {
        annotation: {
          namespace: "swarm",
          key: "sw_1",
          kind: "lead",
          name: "lead",
          fold: false,
          ...facts,
        },
        annotated: { total: 3, needs_you: 1, waiting: 0, working: 2 },
      });
      renderList({ sessions: [lead] });
      expect(screen.getByTestId("session-sidebar-group-summary-lead")).toHaveTextContent(text);
      expect(screen.getByTestId("session-sidebar-session-lead")).toHaveAccessibleName(
        expect.stringContaining(text)
      );
    });

    it("Should keep the expanded branch and its keyboard menu when annotations change", async () => {
      const user = userEvent.setup();
      const items = parentWithChildren(8);
      const { queryClient, update } = renderList({ sessions: items });
      const parent = items[0]!;
      const panelKey = sessionPanelKeys.list({
        workspaceId: parent.workspace_id!,
        sessionId: parent.id,
        profile: parent.profile_name,
      });
      queryClient.setQueryData(panelKey, {
        panels: [
          {
            extension: "swarm",
            id: "members",
            icon: "puzzle",
            title: "Members",
            healthy: true,
            badge: { count: 2, tone: "attention" },
          },
        ],
      });
      await user.click(screen.getByRole("button", { name: "Show 2 more" }));
      const trigger = screen.getByTestId("session-row-actions-child-8");
      trigger.focus();
      await user.keyboard("{Enter}");
      expect(await screen.findByTestId("session-row-archive-child-8")).toBeVisible();

      const lead = {
        ...parent,
        annotation: { namespace: "swarm", key: "sw_1", kind: "lead", name: "lead", fold: false },
        annotated: { total: 8, needs_you: 0, waiting: 0, working: 0 },
      } satisfies SessionPayload;
      update([lead, ...items.slice(1)]);
      expect(screen.getByTestId("session-sidebar-thread-toggle-parent")).toHaveAttribute(
        "aria-label",
        "Toggle 8 members · 2 need you"
      );
      // Panel attention and the catalog's working count must both reach assistive technology.
      update([{ ...lead, annotated: { ...lead.annotated, working: 3 } }, ...items.slice(1)]);
      const toggle = screen.getByTestId("session-sidebar-thread-toggle-parent");
      expect(toggle).toHaveAccessibleName("Toggle 8 members · 2 need you · 3 working");
      expect(toggle).toHaveAttribute("title", "8 members · 2 need you · 3 working");
      expect(screen.getByTestId("session-row-archive-child-8")).toBeVisible();
      await user.keyboard("{Escape}");
      await waitFor(() => expect(trigger).toHaveFocus());
      update(items);
      expect(trigger).toHaveFocus();
      expect(childRowIds()).toHaveLength(8);
      expect(queryClient.getQueryCache().find({ queryKey: panelKey })?.getObserversCount()).toBe(0);
    });

    // Invariant (#1732): children that need you or are running lead the open list in their list
    // order; the open child past the cap still stays in its place.
    it("Should lead with active children and keep the open child past the cap", () => {
      renderList({
        sessions: parentWithChildren(10, {
          8: { badge: "waiting-for-input" },
          9: { badge: "running" },
        }),
        currentSessionId: "child-10",
      });

      expect(childRowIds()).toEqual([
        "child-8",
        "child-9",
        "child-1",
        "child-2",
        "child-3",
        "child-4",
        "child-10",
      ]);
      expect(screen.getByRole("button", { name: "Show 3 more" })).toBeInTheDocument();
    });

    // Invariant (#1732): active children never hide behind "Show more", even past the cap.
    it("Should show every active child when they outnumber the cap", () => {
      const running = { badge: "running" } as const;
      renderList({
        sessions: parentWithChildren(10, {
          2: running,
          3: running,
          5: running,
          6: { badge: "failed" },
          8: running,
          9: running,
          10: running,
        }),
      });

      expect(childRowIds()).toEqual([
        "child-2",
        "child-3",
        "child-5",
        "child-6",
        "child-8",
        "child-9",
        "child-10",
      ]);
      expect(screen.getByRole("button", { name: "Show 3 more" })).toBeInTheDocument();
    });

    // Invariant (#1732): a child that starts running past the cap moves to the front, and returns
    // to its place in the list once it settles.
    it("Should move a child to the front while it runs and back once it settles", () => {
      const children = parentWithChildren(9);
      const { update } = renderList({ sessions: children });
      const firstSix = ["child-1", "child-2", "child-3", "child-4", "child-5", "child-6"];
      expect(childRowIds()).toEqual(firstSix);

      update(
        children.map(child => (child.id === "child-8" ? { ...child, badge: "running" } : child))
      );
      expect(childRowIds()).toEqual([
        "child-8",
        "child-1",
        "child-2",
        "child-3",
        "child-4",
        "child-5",
      ]);

      update(children);
      expect(childRowIds()).toEqual(firstSix);
      expect(screen.getByRole("button", { name: "Show 3 more" })).toBeInTheDocument();
    });

    it("Should select hidden children in a range and show them", () => {
      renderList({ sessions: [...parentWithChildren(8), row("after")] });

      fireEvent.click(screen.getByTestId("session-sidebar-session-child-5"), { metaKey: true });
      fireEvent.click(screen.getByTestId("session-sidebar-session-after"), { shiftKey: true });
      expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("5 selected");
      expect(childRowIds()).toHaveLength(8);
      expect(screen.getByTestId("session-sidebar-session-child-8")).toHaveAttribute(
        "aria-pressed",
        "true"
      );
      expect(screen.queryByTestId("session-sidebar-children-more-parent")).toBeNull();

      // Deselecting a revealed child keeps it in place until Show less folds the list back.
      fireEvent.click(screen.getByTestId("session-sidebar-session-child-8"));
      expect(screen.getByTestId("session-sidebar-session-child-8")).toHaveAttribute(
        "aria-pressed",
        "false"
      );
      expect(childRowIds()).toHaveLength(8);
      fireEvent.click(screen.getByRole("button", { name: "Show less" }));
      expect(childRowIds()).toEqual([
        "child-1",
        "child-2",
        "child-3",
        "child-4",
        "child-5",
        "child-6",
        "child-7",
      ]);
      expect(screen.getByRole("button", { name: "Show 1 more" })).toBeInTheDocument();
    });

    it("Should select every child with select all and show them", () => {
      renderList({ sessions: parentWithChildren(8) });

      const first = screen.getByTestId("session-sidebar-session-child-1");
      fireEvent.click(first, { metaKey: true });
      fireEvent.keyDown(first, { key: "a", metaKey: true });
      expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("9 selected");
      expect(childRowIds()).toHaveLength(8);
      expect(screen.queryByTestId("session-sidebar-children-more-parent")).toBeNull();
    });
  });

  it("UT-W18: keeps the viewed subagent visible when its parent's plain children are folded", () => {
    const parent = row("parent", summary(1, 3));
    const plainChild = row("plain", { lineage: lineage("parent") });
    const viewed = row("viewed-sub", { lineage: lineage("parent", "subagent") });
    renderList({
      sessions: [parent, plainChild],
      revealedSession: viewed,
      collapsedThreadIds: ["parent"],
    });

    expect(screen.getByTestId("session-sidebar-thread-toggle-parent")).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    // A folded list does not mount; the viewed subagent stays outside the fold.
    expect(screen.queryByTestId("session-sidebar-session-plain")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-viewed-sub")).toBeVisible();
  });

  it("Should browse delegated work on a revealed subagent outside its parent fold", async () => {
    const user = userEvent.setup();
    const parent = row("parent", summary(1, 3));
    const viewed = row("viewed-sub", {
      ...summary(1, 1),
      lineage: lineage("parent", "subagent"),
    });
    vi.mocked(globalThis.fetch).mockResolvedValue(subagentPage(0, 1));
    const { onBranch } = renderList({
      sessions: [parent],
      revealedSession: viewed,
      collapsedThreadIds: ["parent"],
    });
    await user.click(screen.getByRole("button", { name: "1 of 1 subagent running" }));
    expect(onBranch).toHaveBeenLastCalledWith("viewed-sub", "subagents");
    expect(await screen.findByTestId("session-sidebar-subagents-viewed-sub")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-session-viewed-sub")).toBeVisible();
  });

  // Invariant: a subagent the thread shows as a session row outside its fold is not listed again
  // in its parent's open subagent roster.
  it("Should leave a subagent shown as a session row out of its parent's roster", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(subagentPage(1, 3));
    const viewed = row("child-1", { lineage: lineage("parent", "subagent") });
    renderList({
      sessions: [row("parent", summary(2, 2))],
      revealedSession: viewed,
      subagentThreadIds: ["parent"],
    });

    expect(
      await screen.findByRole("button", { name: "Open Subagent 2 · claude · Coder" })
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Open Subagent 1 · claude · Coder" })
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-child-1")).toBeVisible();
  });

  it("Should not report first-page loading when the branch query is disabled", () => {
    const queryClient = new QueryClient();
    queryClient.setQueryDefaults(agentKeys.lists(), { initialData: [], staleTime: Infinity });
    const { result } = renderHook(() => useSessionSubagentBranch("", "unscoped", 0), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    expect(result.current.loading).toBe(false);
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  const detailResponse = (sessionsById: Record<string, SessionPayload>) =>
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const id = new URL((input as Request).url).pathname.split("/").at(-1) ?? "";
      const session = sessionsById[id];
      return session
        ? new Response(JSON.stringify({ session }), {
            headers: { "Content-Type": "application/json" },
          })
        : Response.json({ error: "Session not found", code: "session_not_found" }, { status: 404 });
    });

  // m19 / S9: the backend pages search matches only; a matched subagent whose parent did not
  // match is nested under that parent, loaded as a non-matching context row — never a root.
  it("UT-W18: nests a search-matched subagent under its loaded, non-matching parent", async () => {
    const offPageParent = row("parent-off", { name: "Ship checkout v2" });
    const matched = row("matched-sub", {
      name: "Audit payment webhooks",
      lineage: lineage("parent-off", "subagent"),
    });
    detailResponse({ "parent-off": offPageParent });
    renderList({ sessions: [matched], view: { ...view, search: "webhook", setSearch: vi.fn() } });

    // While the parent loads, the match is held back rather than shown as a root.
    expect(screen.queryByTestId("session-sidebar-thread-matched-sub")).not.toBeInTheDocument();
    const thread = await screen.findByTestId("session-sidebar-thread-parent-off");
    expect(within(thread).getByTestId("session-sidebar-session-parent-off")).toBeVisible();
    expect(within(thread).getByTestId("session-sidebar-session-matched-sub")).toBeVisible();
    await expectFetchRequest({
      path: `/api/workspaces/${primarySessionFixture.workspace_id}/sessions/parent-off?include_health=true&all_profiles=true`,
    });
  });

  it("UT-W18: reveals a depth-2 subagent under its nearest on-page ancestor", async () => {
    const parent = row("parent", summary(1, 1));
    const middle = row("mid-sub", { lineage: lineage("parent", "subagent") });
    const viewed = row("grand-sub", { lineage: lineage("mid-sub", "subagent") });
    detailResponse({ "mid-sub": middle });
    renderList({ sessions: [parent], revealedSession: viewed });

    const thread = await screen.findByTestId("session-sidebar-thread-parent");
    await waitFor(() =>
      expect(within(thread).getByTestId("session-sidebar-session-grand-sub")).toBeVisible()
    );
    expect(within(thread).getByTestId("session-sidebar-session-mid-sub")).toBeVisible();
    expect(screen.queryByRole("button", { name: /child session/ })).not.toBeInTheDocument();
  });

  // Review round 2: a deleted ancestor no longer hides its descendant for good.
  it("UT-W18: shows a viewed subagent whose parent was deleted, labelled as such", async () => {
    const viewed = row("orphan-sub", { lineage: lineage("deleted-parent", "subagent") });
    detailResponse({});
    renderList({ sessions: [row("other")], revealedSession: viewed });

    const orphan = await screen.findByTestId("session-sidebar-session-orphan-sub");
    expect(orphan).toHaveTextContent("Subagent of a deleted session");
    expect(screen.getByTestId("session-sidebar-session-other")).not.toHaveTextContent(
      "Subagent of a deleted session"
    );
  });

  // computer-distribution S6: a list without the parent names it, also while its computer is away.
  it("Should name the parent of a subagent that a session on another computer started", () => {
    const child = (id: string, started_by: SessionPayload["started_by"]) =>
      row(id, {
        lineage: { ...lineage(id, "subagent"), parent_session_id: undefined },
        started_by,
      });
    renderList({
      sessions: [
        child("far", {
          kind: "computer",
          computer_id: "cmp_laptop",
          computer_name: "laptop",
          session_id: "lead",
          title: "Ship the release",
        }),
        child("hidden", { hidden: true }),
      ],
    });
    expect(screen.getByTestId("session-sidebar-session-far")).toHaveTextContent(
      "Subagent of Ship the release on laptop"
    );
    expect(screen.getByTestId("session-sidebar-session-hidden")).toHaveTextContent(
      "Subagent of another session"
    );
  });

  // Invariant: a session has one place in the list. The section of its own computer wins over the
  // branch of its parent, and the branch lists it again when that row is not on screen.
  const remoteChild = (index: number) =>
    row(`child-${index}`, {
      name: `Subagent ${index}`,
      computerId: "cmp_devbox",
      lineage: { ...lineage(`child-${index}`, "subagent"), parent_session_id: undefined },
      started_by: {
        kind: "computer",
        computer_id: "cmp_laptop",
        computer_name: "laptop",
        session_id: "parent",
        title: "Ship the release",
      },
    });
  const remoteSubagent = (index: number) => ({
    ...wireSubagent(index, "running"),
    child_session_id: "",
    computer: {
      id: "cmp_devbox",
      name: "devbox",
      session_id: `child-${index}`,
      workspace_id: "ws_devbox",
      connection: "connected",
      start: "confirmed",
    },
  });
  const serveSubagents = (subagents: unknown[], ready?: Promise<void>) =>
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const { pathname } = new URL((input as Request).url);
      if (!pathname.endsWith("/sessions/parent/subagents")) {
        return new Response("not found", { status: 404 });
      }
      await ready;
      return Response.json({ subagents });
    });
  /** The parent in the section of this computer, and its subagents in the section of theirs. */
  const renderSections = (parent: SessionPayload, children: SessionPayload[]) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryDefaults(agentKeys.lists(), { initialData: [], staleTime: Infinity });
    seedRuntimeCatalog(client);
    seedRuntimeCatalog(client, "cmp_devbox");
    const openParent = new Set([parent.id]);
    const sessionActions = sessionLifecycleActionsFixture();
    const section = (rows: SessionPayload[]) => (
      <SessionListThreadList
        threads={buildSessionListThreads(rows, "")}
        collapsedThreads={openParent}
        subagentThreads={openParent}
        onThreadBranchChange={vi.fn()}
        onSelectSession={vi.fn()}
        sessionActions={sessionActions}
        testIdPrefix="session-sidebar"
        emptyMessage={null}
      />
    );
    const tree = (remote: SessionPayload[]) => (
      <QueryClientProvider client={client}>
        <AgentIdentityProvider>
          <SessionListShownRowsProvider>
            <SessionListSubagentActionsHost>
              {section([parent])}
              {section(remote)}
            </SessionListSubagentActionsHost>
          </SessionListShownRowsProvider>
        </AgentIdentityProvider>
      </QueryClientProvider>
    );
    const { rerender } = render(tree(children));
    return { showRemote: (remote: SessionPayload[]) => rerender(tree(remote)) };
  };

  it("Should list a subagent of another computer once while its own row is on screen", async () => {
    const parent = row("parent", summary(1, 2));
    const child = remoteChild(1);
    serveSubagents([remoteSubagent(1), wireSubagent(2, "running")]);
    const { showRemote } = renderSections(parent, [child]);

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    expect(await within(branch).findByText("Subagent 2")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-child-1")).toBeVisible();
    expect(within(branch).queryByText("Subagent 1")).not.toBeInTheDocument();
    expect(within(branch).queryByText(/^Shown under/)).not.toBeInTheDocument();

    showRemote([]);
    expect(screen.queryByTestId("session-sidebar-session-child-1")).not.toBeInTheDocument();
    expect(await within(branch).findByText("Subagent 1")).toBeInTheDocument();

    showRemote([child]);
    await waitFor(() => expect(within(branch).queryByText("Subagent 1")).not.toBeInTheDocument());
    expect(screen.getByTestId("session-sidebar-session-child-1")).toBeVisible();
  });

  it.each([
    ["en", 1, "Shown under its computer."],
    ["en", 2, "Shown under their computer."],
    ["pt-BR", 1, "Exibido no computador dele."],
    ["pt-BR", 2, "Exibidos no computador de cada um."],
  ] as const)(
    "Should say where the subagents are when the open branch has no rows (%s, %i)",
    async (locale, total, text) => {
      const previous = getLocalePreference();
      setLocalePreference(locale);
      try {
        const parent = row("parent", summary(total, total));
        const indexes = Array.from({ length: total }, (_, offset) => offset + 1);
        const ready = createDeferred<void>();
        serveSubagents(indexes.map(remoteSubagent), ready.promise);
        const { showRemote } = renderSections(parent, indexes.map(remoteChild));

        const branch = await screen.findByTestId("session-sidebar-subagents-parent");
        expect(within(branch).queryByText(text)).not.toBeInTheDocument();
        ready.resolve();
        expect(await within(branch).findByText(text)).toBeVisible();
        expect(branch.querySelector('[data-slot="session-subagent-row"]')).toBeNull();

        showRemote([]);
        await waitFor(() =>
          expect(branch.querySelectorAll('[data-slot="session-subagent-row"]')).toHaveLength(total)
        );
        expect(within(branch).queryByText(text)).not.toBeInTheDocument();
      } finally {
        act(() => setLocalePreference(previous));
      }
    }
  );

  it("reads no subagent cache for a folded branch across list re-renders", () => {
    const parent = row("parent", summary(1, 2));
    const { queryClient, update } = renderList({ sessions: [parent] });
    const subscribe = vi.spyOn(queryClient.getQueryCache(), "subscribe");

    update([{ ...parent, name: "Renamed parent" }]);
    update([{ ...parent, name: "Renamed again" }]);

    expect(subscribe).not.toHaveBeenCalled();
  });

  it("UT-W18: never promotes a viewed subagent whose parent is off the page", () => {
    const orphan = row("orphan-sub", { lineage: lineage("elsewhere", "subagent") });
    renderList({ sessions: [row("other")], revealedSession: orphan });

    expect(screen.queryByTestId("session-sidebar-session-orphan-sub")).not.toBeInTheDocument();
  });

  const subagentPage = (from: number, to: number, nextCursor?: string) =>
    new Response(
      JSON.stringify({
        subagents: Array.from({ length: to - from }, (_, offset) =>
          wireSubagent(from + offset, from + offset < 3 ? "running" : "completed")
        ),
        ...(nextCursor ? { next_cursor: nextCursor } : {}),
      }),
      { headers: { "Content-Type": "application/json" } }
    );

  // Invariant: only a roster the branch read itself is current. Cached pages shown during the
  // refetch, which can predate rows the selection holds, expose no roster to reconcile; the
  // completed read does. The cache is past the branch's stale time, so the mount reads again.
  // Owner: useSessionSubagentBranch.
  it("Should expose a branch roster only once its own read completes", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    queryClient.setQueryDefaults(agentKeys.lists(), { initialData: [], staleTime: Infinity });
    const workspaceId = primarySessionFixture.workspace_id ?? "";
    queryClient.setQueryData(
      sessionKeys.subagentBranch(workspaceId, "parent"),
      { pages: [{ subagents: [wireSubagent(5, "completed")] }], pageParams: [""] } as never,
      { updatedAt: Date.now() - 60_000 }
    );
    let respond!: (response: Response) => void;
    vi.mocked(globalThis.fetch).mockImplementation(
      () =>
        new Promise<Response>(resolve => {
          respond = resolve;
        })
    );
    const { result } = renderHook(() => useSessionSubagentBranch(workspaceId, "parent", 2), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    expect(result.current.rows.map(row => row.id)).toEqual(["sub-5"]);
    expect(result.current.roster).toBeNull();

    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled());
    expect(result.current.roster).toBeNull();
    await act(async () => respond(subagentPage(3, 5)));
    await waitFor(() =>
      expect(result.current.roster?.map(row => row.id).sort()).toEqual(["sub-3", "sub-4"])
    );
  });

  // Invariant: an opened branch keeps the rows' place while its first page is read, sized by the
  // parent's summary, and hands it to the real rows. Owner: the rail's subagent branch.
  it("Should hold an opened branch's place with placeholder rows until its list answers", async () => {
    let answer: (page: Response) => void = () => undefined;
    vi.mocked(globalThis.fetch).mockImplementation(
      () =>
        new Promise<Response>(resolve => {
          answer = resolve;
        })
    );
    renderList({ sessions: [row("parent", summary(0, 3))], subagentThreadIds: ["parent"] });

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    const loading = within(branch).getByRole("status");
    expect(loading).toHaveTextContent("Loading subagents");
    expect(loading.querySelectorAll(':scope > [aria-hidden="true"]')).toHaveLength(3);

    answer(subagentPage(0, 3));

    expect(await within(branch).findAllByRole("button", { name: /^Open Subagent/ })).toHaveLength(
      3
    );
    expect(within(branch).queryByRole("status")).not.toBeInTheDocument();
  });

  // Invariant: branch rows carry the session StateGlyph and word — running and completed never
  // read alike — and the loaded rows order active work first (#1732). Owner: the rail's subagent
  // branch.
  it("Should mark branch rows with distinct glyphs and words, most urgent first", async () => {
    const settledAt = "2026-10-08T12:30:00Z";
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          subagents: [
            { ...wireSubagent(4, "completed"), settled_at: settledAt },
            wireSubagent(3, "running"),
            { ...wireSubagent(2, "failed"), settled_at: settledAt },
            wireSubagent(1, "waiting"),
          ],
        }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    renderList({ sessions: [row("parent", summary(2, 4, 1, 1))], subagentThreadIds: ["parent"] });

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    await waitFor(() =>
      expect(within(branch).getAllByRole("button", { name: /^Open Subagent/ })).toHaveLength(4)
    );
    const rows = [...branch.querySelectorAll('[data-slot="session-subagent-row"]')];
    expect(rows.map(node => node.getAttribute("data-state"))).toEqual([
      "attention",
      "running",
      "failed",
      "done",
    ]);
    expect(
      rows.map(node => node.querySelector('[data-slot="state-glyph"]')?.getAttribute("data-state"))
    ).toEqual(["attention", "running", "failed", "done"]);
    const open = (title: string) =>
      within(branch).getByRole("button", { name: `Open ${title} · claude · Coder` });
    expect(within(open("Subagent 3")).getByText("Subagent 3")).toHaveAttribute(
      "title",
      "Subagent 3"
    );
    expect(open("Subagent 3")).toHaveAttribute("aria-description", "Working");
    expect(open("Subagent 4")).toHaveAttribute("aria-description", "Done");
    // Only a subagent that needs you says its state in words; the glyph says the rest.
    expect(within(open("Subagent 1")).getByText("Waiting for you")).toBeInTheDocument();
    expect(within(open("Subagent 2")).getByText("Failed")).toBeInTheDocument();
    expect(within(open("Subagent 3")).queryByText("Working")).not.toBeInTheDocument();
    expect(within(open("Subagent 4")).queryByText("Done")).not.toBeInTheDocument();
  });

  it("Should write that a subagent waits for quota in its branch row", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({ subagents: [{ ...wireSubagent(1, "running"), waiting_for_quota: true }] }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    renderList({ sessions: [row("parent", summary(1, 1))], subagentThreadIds: ["parent"] });
    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    const open = await within(branch).findByRole("button", { name: /^Open Subagent 1/ });
    expect(within(open).getByText("Waiting for quota")).toBeInTheDocument();
    expect(open).toHaveAttribute("aria-description", "Waiting for quota");
  });

  // Invariant: a sidebar without a drawer must not advertise an action with no target.
  // Owner/canonical suite: session sidebar navigation, this file.
  it("Should keep a pending child without a drawer host non-interactive", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          subagents: [{ ...wireSubagent(1, "failed"), child_session_id: null }],
        }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    renderList({ sessions: [row("parent", summary(1, 1))], subagentThreadIds: ["parent"] });
    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    expect(await within(branch).findByText("Subagent 1")).toBeVisible();
    expect(
      within(branch)
        .getAllByText("Failed")
        .some(node => !isInaccessible(node))
    ).toBe(true);
    expect(
      within(branch).queryByRole("button", { name: "Open Subagent 1 · claude · Coder" })
    ).not.toBeInTheDocument();
  });

  it("Should name a subagent with its recorded owner catalog and runtime", async () => {
    const parent = row("foreign-parent", {
      ...summary(1, 1),
      workspace_id: "foreign-workspace",
      profile_name: "marketing",
    });
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          subagents: [
            {
              ...wireSubagent(1, "running"),
              runtime: {
                agent: "coder",
                provider: "claude",
                model: "opus",
                reasoning_effort: "high",
                speed: "",
              },
            },
          ],
        }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    const { queryClient } = renderList({ sessions: [parent], subagentThreadIds: [parent.id] });
    void act(() =>
      queryClient.setQueryData(agentsListOptions("foreign-workspace", "marketing").queryKey, [
        { ...primaryAgentFixture, name: "coder", label: "Foreign Coder" },
      ])
    );
    expect(
      await screen.findByRole("button", {
        name: "Open Subagent 1 · claude · Opus high · Foreign Coder",
      })
    ).toHaveAccessibleDescription("Working");
  });

  // Issue #919: the subagent list reads nothing while folded, then short pages on demand.
  it("UT-W17: opens a bounded subagent branch that reads one page and pages with Show more", async () => {
    const user = userEvent.setup();
    const parent = row("parent", { badge: "running", ...summary(3, 21) });
    vi.mocked(globalThis.fetch).mockImplementation(async input =>
      new URL((input as Request).url).searchParams.get("cursor") === "page-2"
        ? subagentPage(8, 16, "page-3")
        : subagentPage(0, 8, "page-2")
    );
    const { onBranch } = renderList({ sessions: [parent] });

    const toggle = screen.getByRole("button", { name: "3 of 21 subagents running" });
    expect(toggle).toHaveTextContent("3/21");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(globalThis.fetch).not.toHaveBeenCalled();

    await user.click(toggle);
    expect(onBranch).toHaveBeenLastCalledWith("parent", "subagents");
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    await waitFor(() =>
      expect(within(branch).getAllByRole("button", { name: /^Open Subagent/ })).toHaveLength(8)
    );
    await expectFetchRequest({
      path: `/api/workspaces/${primarySessionFixture.workspace_id}/sessions/parent/subagents?all_profiles=true&limit=8&order=urgency`,
    });

    await user.click(within(branch).getByRole("button", { name: "Show 8 more" }));
    await waitFor(() =>
      expect(within(branch).getAllByRole("button", { name: /^Open Subagent/ })).toHaveLength(16)
    );
    await expectFetchRequest({
      callIndex: 1,
      path: `/api/workspaces/${primarySessionFixture.workspace_id}/sessions/parent/subagents?all_profiles=true&limit=8&order=urgency&cursor=page-2`,
    });
    expect(within(branch).getByRole("button", { name: "Show 5 more" })).toBeInTheDocument();
    expect(globalThis.fetch).toHaveBeenCalledTimes(2);

    // Folding unmounts the list; reopening reads the cache, not the route.
    await user.click(toggle);
    expect(onBranch).toHaveBeenLastCalledWith("parent", null);
    await waitFor(() =>
      expect(screen.queryByTestId("session-sidebar-subagents-parent")).not.toBeInTheDocument()
    );
  });

  // Invariant: rank changes across pages never duplicate a subagent or inflate the shown count.
  // Owner: subagent branch view model; canonical suite: session-list UT-W17.
  it("Should deduplicate subagents repeated across urgency pages", async () => {
    const user = userEvent.setup();
    vi.mocked(globalThis.fetch).mockImplementation(async input =>
      new URL((input as Request).url).searchParams.get("cursor") === "page-2"
        ? subagentPage(7, 15)
        : subagentPage(0, 8, "page-2")
    );
    renderList({
      sessions: [row("parent", { badge: "running", ...summary(3, 15) })],
      subagentThreadIds: ["parent"],
    });
    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    await user.click(await within(branch).findByRole("button", { name: "Show 7 more" }));
    await waitFor(() =>
      expect(within(branch).getAllByRole("button", { name: /^Open Subagent/ })).toHaveLength(15)
    );
    expect(within(branch).queryByRole("button", { name: /^Show .* more/ })).not.toBeInTheDocument();
  });

  // Invariant (#1732): the daemon pages active work first, so while every loaded row is active the
  // branch reads the next page, and it shows every active row past its page size.
  it("Should read on while a page holds only active subagents and show every active row", async () => {
    const page = (rows: Array<[number, string]>, nextCursor?: string) =>
      new Response(
        JSON.stringify({
          subagents: rows.map(([index, status]) => wireSubagent(index, status)),
          ...(nextCursor ? { next_cursor: nextCursor } : {}),
        }),
        { headers: { "Content-Type": "application/json" } }
      );
    const range = (from: number, to: number, status: string): Array<[number, string]> =>
      Array.from({ length: to - from }, (_, offset) => [from + offset, status]);
    vi.mocked(globalThis.fetch).mockImplementation(async input =>
      new URL((input as Request).url).searchParams.get("cursor") === "page-2"
        ? page([...range(8, 11, "running"), ...range(11, 16, "completed")], "page-3")
        : page(range(0, 8, "running"), "page-2")
    );
    renderList({
      sessions: [row("parent", { badge: "running", ...summary(11, 30) })],
      subagentThreadIds: ["parent"],
    });

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    await waitFor(() =>
      expect(branch.querySelectorAll('[data-slot="session-subagent-row"]')).toHaveLength(11)
    );
    const states = [...branch.querySelectorAll('[data-slot="session-subagent-row"]')].map(node =>
      node.getAttribute("data-state")
    );
    expect(new Set(states)).toEqual(new Set(["running"]));
    expect(globalThis.fetch).toHaveBeenCalledTimes(2);
    expect(within(branch).getByRole("button", { name: "Show 8 more" })).toBeInTheDocument();
  });

  // Invariant (#1732 review): the branch reads on only once a first-page refetch has landed, so
  // fetchNextPage never cancels that refetch and leaves a stale first page.
  it("Should not read the next page while a stale first page refetches", async () => {
    const user = userEvent.setup();
    const json = (body: unknown) =>
      new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } });
    const firstPage = () => ({
      subagents: Array.from({ length: 8 }, (_, index) => wireSubagent(index, "running")),
      next_cursor: "page-2",
    });
    let answer: (page: Response) => void = () => undefined;
    const cursors: Array<string | null> = [];
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const cursor = new URL((input as Request).url).searchParams.get("cursor");
      cursors.push(cursor);
      if (cursor === "page-2") return json({ subagents: [wireSubagent(8, "completed")] });
      return new Promise<Response>(resolve => {
        answer = resolve;
      });
    });
    const { queryClient } = renderList({
      sessions: [row("parent", { badge: "running", ...summary(8, 9) })],
    });
    queryClient.setQueryData(
      sessionKeys.subagentBranch(primarySessionFixture.workspace_id ?? "", "parent"),
      { pages: [firstPage()], pageParams: [""] },
      { updatedAt: 0 }
    );

    await user.click(screen.getByRole("button", { name: "8 of 9 subagents running" }));
    await waitFor(() => expect(cursors).toEqual([null]));
    // The loaded page is all active, but the refetch is still in flight: nothing reads on yet.
    await act(() => new Promise(resolve => setTimeout(resolve, 50)));
    expect(cursors).toEqual([null]);
    answer(json(firstPage()));
    await waitFor(() => expect(cursors).toEqual([null, "page-2"]));
    const branch = screen.getByTestId("session-sidebar-subagents-parent");
    await waitFor(() =>
      expect(branch.querySelectorAll('[data-slot="session-subagent-row"]')).toHaveLength(8)
    );
  });

  // Invariant (#1732): a live roster orders like the paged route before the branch cuts its rows,
  // so a running subagent past the newest page shows, and a status change reorders the rows.
  it("Should show a live roster's running subagent past the page and follow its transitions", async () => {
    const user = userEvent.setup();
    const parent = row("parent", { badge: "running", ...summary(1, 12) });
    const { queryClient } = renderList({ sessions: [parent] });
    const workspaceId = primarySessionFixture.workspace_id ?? "";
    // Newest first, the oldest subagent the only one working.
    const roster = (running: number) => ({
      rows: Array.from({ length: 12 }, (_, offset) => 11 - offset).map(index =>
        subagentViewFromPayload({
          ...wireSubagent(index, index === running ? "running" : "completed"),
        } as never)
      ),
      staleIds: new Set<string>(),
    });
    queryClient.setQueryData(sessionKeys.subagentRoster(workspaceId, "parent"), roster(0));
    renderHook(() => useSubagentRoster(workspaceId, "parent"), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    await user.click(screen.getByRole("button", { name: "1 of 12 subagents running" }));

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    const rows = () => [...branch.querySelectorAll('[data-slot="session-subagent-row"]')];
    await waitFor(() => expect(rows()).toHaveLength(8));
    expect(rows()[0]).toHaveTextContent("Subagent 0");
    expect(rows()[0]).toHaveAttribute("data-state", "running");

    act(() => {
      queryClient.setQueryData(sessionKeys.subagentRoster(workspaceId, "parent"), roster(1));
    });
    await waitFor(() => expect(rows()[0]).toHaveTextContent(/Subagent 1(?!\d)/));
    expect(rows()[0]).toHaveAttribute("data-state", "running");
    expect(within(branch).queryByText("Subagent 0")).not.toBeInTheDocument();
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  // Invariant: the stream's roster holds archived rows too; the live branch shows them like the
  // list route does, only under an archived parent. An archive from the rail then leaves the
  // branch at once while the parent's conversation stays open. Owner: the live branch projection.
  it.each([
    { parent: "active", archivedAt: null, shown: ["Subagent 2"] },
    { parent: "archived", archivedAt: "2026-10-08T14:00:00Z", shown: ["Subagent 1", "Subagent 2"] },
  ])(
    "Should show archived live roster rows only under an archived parent: $parent",
    async ({ archivedAt, shown }) => {
      const user = userEvent.setup();
      const parent = row("parent", { ...summary(0, 2), archived_at: archivedAt });
      const { queryClient } = renderList({ sessions: [parent] });
      const workspaceId = primarySessionFixture.workspace_id ?? "";
      queryClient.setQueryData(sessionKeys.subagentRoster(workspaceId, "parent"), {
        rows: [
          { ...wireSubagent(1, "completed"), archived_at: "2026-10-08T13:00:00Z" },
          wireSubagent(2, "completed"),
        ].map(payload => subagentViewFromPayload(payload as never)),
        staleIds: new Set<string>(),
      });
      renderHook(() => useSubagentRoster(workspaceId, "parent"), {
        wrapper: ({ children }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      });
      await user.click(screen.getByRole("button", { name: "2 subagents" }));

      const branch = await screen.findByTestId("session-sidebar-subagents-parent");
      await waitFor(() =>
        expect(branch.querySelectorAll('[data-slot="session-subagent-row"]')).toHaveLength(
          shown.length
        )
      );
      for (const title of ["Subagent 1", "Subagent 2"]) {
        if (shown.includes(title)) expect(within(branch).getByText(title)).toBeInTheDocument();
        else expect(within(branch).queryByText(title)).not.toBeInTheDocument();
      }
      expect(globalThis.fetch).not.toHaveBeenCalled();
    }
  );

  // M9: an open parent's stream-fed roster feeds the branch; the list route stays cold.
  // Invariant: only this parent's workspace-qualified roster updates its live
  // branch; removing its last stream observer restores the authoritative list.
  // Owning layer: roster/query integration; canonical suite: this sidebar suite.
  it("Should keep a live branch scoped and fall back when its stream owner leaves", async () => {
    const user = userEvent.setup();
    const parent = row("parent", { badge: "running", ...summary(1, 1) });
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          subagents: [{ ...wireSubagent(1, "running"), title: "Cold list row" }],
        }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    const { queryClient } = renderList({ sessions: [parent] });
    const workspaceId = primarySessionFixture.workspace_id ?? "";
    const roster = (title: string) => ({
      rows: [subagentViewFromPayload({ ...wireSubagent(1, "running"), title } as never)],
      staleIds: new Set<string>(),
    });
    queryClient.setQueryData(sessionKeys.subagentRoster(workspaceId, "parent"), roster("Live row"));
    const owner = renderHook(() => useSubagentRoster(workspaceId, "parent"), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    await user.click(screen.getByRole("button", { name: "1 of 1 subagent running" }));
    expect(await screen.findByText("Live row")).toBeInTheDocument();
    act(() => {
      queryClient.setQueryData(
        sessionKeys.subagentRoster("another-workspace", "parent"),
        roster("Foreign row")
      );
      queryClient.setQueryData(
        sessionKeys.subagentRoster(workspaceId, "parent"),
        roster("Updated live row")
      );
    });
    expect(await screen.findByText("Updated live row")).toBeInTheDocument();
    expect(screen.queryByText("Foreign row")).not.toBeInTheDocument();
    expect(globalThis.fetch).not.toHaveBeenCalled();

    owner.unmount();
    expect(await screen.findByText("Cold list row")).toBeInTheDocument();
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
  });

  it("UT-W17: shows the total alone for failures and a quiet count once everything settled", () => {
    renderList({
      sessions: [
        row("failed-parent", summary(0, 6, 2)),
        row("clean-parent", summary(0, 4)),
        row("seen-parent", {
          subagent_summary: { live: 0, total: 5, failed: 1, attention: 0, most_urgent: "" },
        }),
      ],
    });

    const failed = screen.getByRole("button", { name: "6 subagents, 2 failed" });
    expect(failed).toHaveTextContent(/^6$/);
    expect(failed).toHaveAttribute("data-state", "failed");
    // Settled subagents stay browsable: the indicator keeps the count, without a glyph.
    const clean = screen.getByRole("button", { name: "4 subagents" });
    expect(clean).toHaveTextContent(/^4$/);
    expect(clean).not.toHaveAttribute("data-state");
    // The operator saw this failure, so its parent stops raising it.
    expect(screen.getByRole("button", { name: "5 subagents" })).not.toHaveAttribute("data-state");
  });

  it("UT-W14: a parent the daemon reports waiting on sessions with live subagents leads with running", () => {
    renderList({
      sessions: [
        row("waiting-parent", { badge: "waiting", waiting_on: "sessions", ...summary(2, 2) }),
        row("working-parent", { badge: "running", ...summary(2, 2) }),
      ],
    });

    const waiting = screen.getByTestId("session-sidebar-session-waiting-parent");
    // Its live subagents lift the waiting mark to running (#1926); the word still names its state.
    const mark = within(waiting).getByRole("img", {
      name: "Session badge: waiting, working below",
    });
    expect(mark).toHaveAttribute("data-waiting-on", "sessions");
    expect(mark.querySelector("[data-state]")).toHaveAttribute("data-state", "running");
    expect(waiting.closest("li") ?? waiting.parentElement!).toHaveTextContent(
      "Waiting on sessions"
    );
    // The row's own mark carries the delegated ring; the branch draws escalations only (#1926).
    expect(
      screen.getAllByRole("button", { name: "2 of 2 subagents running" })[0]
    ).not.toHaveAttribute("data-state");
    const working = screen.getByTestId("session-sidebar-session-working-parent");
    expect(within(working).getByRole("img")).toHaveAttribute("data-badge", "running");
  });

  // Invariant (#1926): running work sits in the row's leading mark column. A resting row
  // with a running child session or live subagent draws the running glyph there, its own
  // badge token unchanged; an escalation keeps its tone; the branch toggle draws no running.
  it("Should lead a resting parent's mark with running work below it", () => {
    renderList({
      sessions: [
        row("idle-parent"),
        row("kid", { badge: "running", lineage: lineage("idle-parent") }),
        row("sub-parent", summary(1, 2)),
        row("asking-parent", { badge: "waiting-for-input", ...summary(1, 1) }),
        row("quiet-parent", summary(0, 2)),
      ],
    });
    const mark = (id: string) =>
      within(screen.getByTestId(`session-sidebar-session-${id}`)).getByRole("img", {
        name: /^Session badge:/,
      });
    const glyph = (id: string) => mark(id).querySelector("[data-state]");

    for (const id of ["idle-parent", "sub-parent"]) {
      expect(mark(id)).toHaveAccessibleName("Session badge: done, working below");
      expect(mark(id)).toHaveAttribute("data-badge", "done");
      expect(glyph(id)).toHaveAttribute("data-state", "running");
    }
    expect(glyph("asking-parent")).toHaveAttribute("data-state", "attention");
    expect(mark("asking-parent")).not.toHaveAttribute("data-descendants");
    expect(glyph("quiet-parent")).toHaveAttribute("data-state", "done");
    expect(screen.getByTestId("session-sidebar-thread-toggle-idle-parent")).not.toHaveAttribute(
      "data-state"
    );
    expect(screen.getByRole("button", { name: "1 of 2 subagents running" })).not.toHaveAttribute(
      "data-state"
    );
  });

  it("UT-075: reads the daemon's waiting reason, never a client guess from monitors or subagents", () => {
    renderList({
      sessions: [
        row("watching", {
          badge: "waiting",
          waiting_on: "monitor",
          monitor_summary: { active: 1 },
        }),
        row("watching-running", { badge: "running", monitor_summary: { active: 1 } }),
        row("finished", { badge: "done", monitor_summary: { active: 1 }, ...summary(1, 1) }),
      ],
    });

    const watching = screen.getByTestId("session-sidebar-session-watching");
    const mark = within(watching).getByRole("img");
    expect(mark).toHaveAttribute("data-badge", "waiting");
    expect(mark).toHaveAttribute("data-waiting-on", "monitor");
    expect(mark.querySelector("[data-state]")).toHaveAttribute("data-state", "monitoring");
    const running = screen.getByTestId("session-sidebar-session-watching-running");
    expect(within(running).getByRole("img")).toHaveAttribute("data-badge", "running");
    const finished = screen.getByTestId("session-sidebar-session-finished");
    expect(within(finished).getByRole("img")).toHaveAttribute("data-badge", "done");
  });

  it("opens a subagent's own session from its branch row", async () => {
    const user = userEvent.setup();
    const parent = row("branch-parent", summary(1, 1));
    vi.mocked(globalThis.fetch).mockResolvedValue(subagentPage(0, 1));
    const { onSelect } = renderList({ sessions: [parent], subagentThreadIds: ["branch-parent"] });

    await user.click(
      await screen.findByRole("button", { name: "Open Subagent 0 · claude · Coder" })
    );

    expect(onSelect).toHaveBeenCalledExactlyOnceWith({
      id: "child-0",
      agent_name: "coder",
      workspace_id: parent.workspace_id,
    });
  });

  // Invariant: a remote branch reads and mutates only workers on its parent computer.
  // Owner: sidebar branch and action routing. Canonical suite: SessionList.
  it("Should read, open, stop and delete a subagent on the remote parent computer", async () => {
    const user = userEvent.setup();
    const computer = DEFAULT_COMPUTERS_LIST.computers[0]!;
    const parent = row("parent", summary(1, 1));
    const workspaceId = parent.workspace_id ?? "";
    const drawerStore = sessionWindowDrawerLogic.createStore();
    const open = vi.fn();
    const child = wireSubagent(1, "running");
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const request = input as Request;
      const path = new URL(request.url).pathname;
      if (request.method === "DELETE") return new Response(null, { status: 204 });
      const headers = { "Content-Type": "application/json" };
      if (request.method === "POST") return new Response("{}", { status: 202, headers });
      const title = path.startsWith(`/c/${computer.id}/`) ? "Remote worker" : "Controller worker";
      return new Response(JSON.stringify({ subagents: [{ ...child, title }] }), { headers });
    });
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    queryClient.setQueryData(computerRegistryKeys.list(), DEFAULT_COMPUTERS_LIST);
    render(
      <QueryClientProvider client={queryClient}>
        <SubagentDrawerContext value={{ store: drawerStore, open, content: () => null }}>
          <SessionListSubagentActionsHost>
            <SessionListSubagentBranch
              computerId={computer.id}
              workspaceId={workspaceId}
              profile={parent.profile_name}
              sessionId={parent.id}
              total={1}
              onSelectSession={vi.fn()}
              testIdPrefix="session-sidebar"
            />
          </SessionListSubagentActionsHost>
        </SubagentDrawerContext>
      </QueryClientProvider>
    );

    const worker = await screen.findByRole("button", {
      name: "Open Remote worker · claude · Coder",
    });
    expect(screen.queryByText("Controller worker")).not.toBeInTheDocument();
    await user.click(worker);
    expect(open).toHaveBeenCalledWith(
      expect.objectContaining({ id: "sub-1" }),
      { newWindow: false },
      workspaceId,
      computer.id
    );
    drawerStore.trigger.opened({
      subagent: subagentViewFromPayload(child as never),
      workspaceId,
      trigger: null,
    });
    fireEvent.contextMenu(worker);
    await user.click(await screen.findByRole("menuitem", { name: "Stop subagent" }));
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    fireEvent.contextMenu(worker);
    await user.click(await screen.findByRole("menuitem", { name: "Delete subagent" }));
    await user.click(await screen.findByTestId("subagent-delete-dialog-confirm"));

    const branchPath = `/c/${computer.id}/api/workspaces/${workspaceId}/sessions/${parent.id}/subagents`;
    const workerPath = `/c/${computer.id}/api/workspaces/${workspaceId}/subagents/sub-1`;
    await waitFor(() => {
      const calls = fetcher.mock.calls
        .map(([request]) => request as Request)
        .map(request => [request.method, new URL(request.url).pathname]);
      expect(calls).toEqual(
        expect.arrayContaining([
          ["GET", branchPath],
          ["POST", `${workerPath}/cancel`],
          ["DELETE", workerPath],
        ])
      );
      expect(calls.some(([, path]) => path?.startsWith("/api/"))).toBe(false);
    });
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Delete subagent" })).toBeNull()
    );
    expect(drawerStore.getSnapshot().context.selected?.subagent.id).toBe("sub-1");
  });

  // Both controls own one branch. The selected
  // segment folds the branch, the chevron reopens the first list, one list shows at a time.
  it("Should switch between child sessions and subagents through the two row controls", async () => {
    const user = userEvent.setup();
    const parent = row("parent", summary(1, 2));
    const child = row("plain", { lineage: lineage("parent") });
    vi.mocked(globalThis.fetch).mockResolvedValue(subagentPage(0, 2));
    const { onBranch } = renderList({ sessions: [parent, child] });

    const group = screen.getByRole("group", { name: "Child sessions and subagents" });
    const children = within(group).getByRole("button", { name: "1 child session" });
    const subagents = within(group).getByRole("button", { name: "1 of 2 subagents running" });
    const chevron = screen.getByRole("button", { name: "Toggle child sessions and subagents" });
    expect(children).toHaveAttribute("aria-expanded", "true");
    expect(subagents).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByTestId("session-sidebar-session-plain")).toBeVisible();
    expect(globalThis.fetch).not.toHaveBeenCalled();

    await user.click(subagents);
    expect(onBranch).toHaveBeenLastCalledWith("parent", "subagents");
    expect(subagents).toHaveAttribute("aria-expanded", "true");
    expect(children).toHaveAttribute("aria-expanded", "false");
    expect(
      await screen.findByRole("button", { name: "Open Subagent 1 · claude · Coder" })
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByTestId("session-sidebar-session-plain")).not.toBeInTheDocument()
    );

    // Pressing the selected segment folds the branch, like the chevron.
    await user.click(subagents);
    expect(onBranch).toHaveBeenLastCalledWith("parent", null);
    expect(chevron).toHaveAttribute("aria-expanded", "false");

    await user.click(chevron);
    expect(onBranch).toHaveBeenLastCalledWith("parent", "children");
    expect(children).toHaveAttribute("aria-expanded", "true");
    expect(await screen.findByTestId("session-sidebar-session-plain")).toBeVisible();
  });

  // Invariant: a settled subagent session archives on its own; a live one follows its parent and
  // offers no Archive. Neither moves to Later. Owner: the session row menu, this suite.
  it.each([
    { name: "settled", patch: { state: "stopped", badge: "stopped" }, archives: true },
    {
      name: "live",
      patch: {
        state: "active",
        badge: "running",
        activity: { turn_id: "turn-1" } as SessionPayload["activity"],
      },
      archives: false,
    },
  ] satisfies { name: string; patch: Partial<SessionPayload>; archives: boolean }[])(
    "Should offer Archive on a $name subagent session row only once it settles",
    async ({ patch, archives }) => {
      const user = userEvent.setup();
      const parent = row("parent", { state: "stopped", badge: "stopped" });
      const viewed = row("viewed-sub", { ...patch, lineage: lineage("parent", "subagent") });
      renderList({ sessions: [parent], revealedSession: viewed });

      await user.click(screen.getByTestId("session-row-actions-viewed-sub"));
      expect(await screen.findByTestId("session-row-delete-viewed-sub")).toBeInTheDocument();
      expect(Boolean(screen.queryByTestId("session-row-archive-viewed-sub"))).toBe(archives);
      // A subagent session follows its parent into and out of Later, too.
      expect(screen.queryByTestId("session-row-later-viewed-sub")).not.toBeInTheDocument();
      await user.keyboard("{Escape}");
      await user.click(screen.getByTestId("session-row-actions-parent"));
      expect(await screen.findByTestId("session-row-archive-parent")).toBeInTheDocument();
      expect(screen.getByTestId("session-row-later-parent")).toBeInTheDocument();
    }
  );

  // Invariant: a subagent row is a row, not a link: right-click and Shift+F10 open its own
  // verbs, while left click still opens the child session. Owner: rail's subagent branch.
  it("Should open a subagent row's menu from a right-click and from Shift+F10", async () => {
    const user = userEvent.setup();
    vi.mocked(globalThis.fetch).mockResolvedValue(subagentPage(1, 2));
    const { onSelect } = renderList({
      sessions: [row("parent", summary(1, 1))],
      subagentThreadIds: ["parent"],
    });

    const open = await screen.findByRole("button", {
      name: "Open Subagent 1 · claude · Coder",
    });
    await user.click(screen.getByTestId("session-sidebar-subagent-menu-sub-1-more"));
    expect(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-stop")).toBeVisible();
    expect(onSelect).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    fireEvent.contextMenu(open);
    expect(await screen.findByRole("menuitem", { name: "Copy" })).toBeVisible();
    expect(screen.getByTestId("session-sidebar-subagent-menu-sub-1-stop")).toBeVisible();
    expect(onSelect).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());

    open.focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    expect(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-copy")).toBeVisible();
    expect(onSelect).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");

    fireEvent.click(open);
    expect(onSelect).toHaveBeenCalledWith(
      expect.objectContaining({ id: "child-1", agent_name: "coder" })
    );
  });

  // Invariant: menu gating per row kind and state. A delegated row offers Rename and Delete; Stop
  // only while live; Archive only when settled and its child runs no turn; Unarchive only when
  // archived; Mark seen only with dismissible attention. A provider-native row follows the
  // parent turn and offers Copy only. Owner: rail's subagent row menu.
  it("Should offer each subagent verb only on the rows that can take it", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          subagents: [
            wireSubagent(1, "running"),
            { ...wireSubagent(2, "completed"), settled_at: "2026-10-08T12:30:00Z" },
            { ...wireSubagent(3, "running"), origin: "provider_native" },
            {
              ...wireSubagent(4, "completed"),
              archived_at: "2026-10-08T13:00:00Z",
              attention_dismissible: true,
            },
            { ...wireSubagent(5, "completed"), child_activity: "working" },
          ],
        }),
        { headers: { "Content-Type": "application/json" } }
      )
    );
    renderList({ sessions: [row("parent", summary(1, 5))], subagentThreadIds: ["parent"] });

    const user = userEvent.setup();
    const close = async () => {
      await user.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    };
    const openMenu = async (testId: string) => {
      fireEvent.contextMenu(await screen.findByTestId(testId));
      expect(await screen.findByRole("menuitem", { name: "Copy" })).toBeVisible();
    };

    const verbs = [
      "Rename subagent",
      "Mark seen",
      "Stop subagent",
      "Archive subagent",
      "Unarchive subagent",
      "Delete subagent",
    ];
    const offered = () => verbs.filter(name => screen.queryByRole("menuitem", { name }) !== null);
    const expected: Record<string, string[]> = {
      // Live: no Archive until it settles.
      "sub-1": ["Rename subagent", "Stop subagent", "Delete subagent"],
      "sub-2": ["Rename subagent", "Archive subagent", "Delete subagent"],
      // Provider-native: Copy only.
      "sub-3": [],
      "sub-4": ["Rename subagent", "Mark seen", "Unarchive subagent", "Delete subagent"],
      // Settled, but its child still runs a turn.
      "sub-5": ["Rename subagent", "Delete subagent"],
    };
    for (const [id, names] of Object.entries(expected)) {
      await openMenu(`session-sidebar-subagent-menu-${id}`);
      expect(offered()).toEqual(names);
      await close();
    }
    // Later, Pin, Move, Fork and Continue stay hidden: a subagent has no place of its own.
    await openMenu("session-sidebar-subagent-menu-sub-2");
    for (const name of [/later/i, /^pin/i, /^move/i, /^fork/i, /^continue/i]) {
      expect(screen.queryByRole("menuitem", { name })).not.toBeInTheDocument();
    }
    await close();
  });

  // Invariant: the daemon refuses to unarchive a subagent while its parent stays archived, so an
  // archived row under an archived parent offers no Unarchive; Rename and Delete stay. Owner:
  // rail's subagent row menu.
  it("Should hide Unarchive on an archived subagent under an archived parent", async () => {
    vi.mocked(globalThis.fetch).mockImplementation(
      rosterServer([{ ...wireSubagent(1, "completed"), archived_at: "2026-10-08T13:00:00Z" }])
    );
    renderList({
      sessions: [row("parent", { ...summary(0, 1), archived_at: "2026-10-08T14:00:00Z" })],
      subagentThreadIds: ["parent"],
    });

    fireEvent.contextMenu(await openSubagent(1));
    expect(await screen.findByRole("menuitem", { name: "Delete subagent" })).toBeVisible();
    expect(screen.getByRole("menuitem", { name: "Rename subagent" })).toBeVisible();
    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Unarchive subagent" })).not.toBeInTheDocument();
  });

  // Invariant: Delete confirms, then permanently removes the delegated row and its child
  // session in the parent's profile; the rail drops the row and closes only its matching drawer.
  // Owner: rail's subagent actions + branch; canonical suite: this sidebar suite.
  it.each([
    {
      name: "matching drawer",
      id: "sub-1",
      workspaceId: primarySessionFixture.workspace_id ?? "",
      closes: true,
    },
    {
      name: "another subagent",
      id: "sub-2",
      workspaceId: primarySessionFixture.workspace_id ?? "",
      closes: false,
    },
    {
      name: "another workspace",
      id: "sub-1",
      workspaceId: "other-workspace",
      closes: false,
    },
  ])(
    "Should close only the matching drawer after confirmed deletion: $name",
    async ({ id, workspaceId, closes }) => {
      const user = userEvent.setup();
      let rows = [wireSubagent(1, "running")];
      const drawerStore = sessionWindowDrawerLogic.createStore();
      const selectedSubagent = { ...subagentViewFromPayload(rows[0]!), id };
      drawerStore.trigger.opened({ subagent: selectedSubagent, workspaceId, trigger: null });
      const fetcher = vi.fn(async (input: RequestInfo | URL) => {
        const request = input as Request;
        if (request.method === "DELETE") {
          const subagentId = new URL(request.url).pathname.split("/").at(-1);
          rows = rows.filter(item => item.subagent_id !== subagentId);
          return new Response(null, { status: 204 });
        }
        return new Response(JSON.stringify({ subagents: rows }), {
          headers: { "Content-Type": "application/json" },
        });
      });
      vi.mocked(globalThis.fetch).mockImplementation(fetcher);
      renderList({
        sessions: [row("parent", summary(1, 1))],
        subagentThreadIds: ["parent"],
        drawer: { store: drawerStore, open: vi.fn(), content: () => null },
      });

      const branch = await screen.findByTestId("session-sidebar-subagents-parent");
      const open = await within(branch).findByRole("button", {
        name: "Open Subagent 1 · claude · Coder",
      });
      fireEvent.contextMenu(open);
      await user.click(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-delete"));

      expect(await screen.findByRole("dialog", { name: "Delete subagent" })).toBeVisible();
      await user.click(screen.getByTestId("subagent-delete-dialog-confirm"));

      await waitFor(() => {
        const request = fetcher.mock.calls
          .map(([input]) => input as Request)
          .find(item => item.method === "DELETE");
        expect(request).toBeDefined();
        const url = new URL(request!.url);
        expect(url.pathname).toBe(
          `/api/workspaces/${primarySessionFixture.workspace_id}/subagents/sub-1`
        );
        expect(url.searchParams.get("profile")).toBe("default");
      });
      await waitFor(() => expect(within(branch).queryByText("Subagent 1")).not.toBeInTheDocument());
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "Delete subagent" })).not.toBeInTheDocument()
      );
      expect(drawerStore.getSnapshot().context.selected).toEqual(
        closes ? null : { subagent: selectedSubagent, workspaceId }
      );
    }
  );

  // Invariant: the confirmation owns its host's lifetime, not the branch's. The catalog stream
  // reports the deletion (the parent's summary falls to zero, so the rail unmounts the branch)
  // before the DELETE answers; the pending dialog must survive, then close on its answer while
  // the row stays gone. Owner: SessionList's subagent-actions host above the threads.
  it("Should keep the delete confirmation mounted while the parent's branch disappears", async () => {
    const user = userEvent.setup();
    let releaseDelete: (response: Response) => void = () => undefined;
    const deleteAnswer = new Promise<Response>(resolve => {
      releaseDelete = resolve;
    });
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      if ((input as Request).method === "DELETE") return deleteAnswer;
      return subagentPage(1, 2);
    });
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    const { update } = renderList({
      sessions: [row("parent", summary(1, 1))],
      subagentThreadIds: ["parent"],
    });

    const branch = await screen.findByTestId("session-sidebar-subagents-parent");
    fireEvent.contextMenu(await within(branch).findByTestId("session-sidebar-subagent-menu-sub-1"));
    await user.click(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-delete"));
    await user.click(await screen.findByTestId("subagent-delete-dialog-confirm"));
    await waitFor(() =>
      expect(fetcher.mock.calls.some(([input]) => (input as Request).method === "DELETE")).toBe(
        true
      )
    );

    update([row("parent", summary(0, 0))]);

    expect(screen.queryByTestId("session-sidebar-subagents-parent")).not.toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Delete subagent" })).toBeVisible();
    const confirm = screen.getByTestId("subagent-delete-dialog-confirm");
    expect(confirm).toHaveTextContent("Deleting");
    expect(confirm).toBeDisabled();

    await act(async () => {
      releaseDelete(new Response(null, { status: 204 }));
      await deleteAnswer;
    });

    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Delete subagent" })).not.toBeInTheDocument()
    );
    expect(screen.queryByTestId("session-sidebar-subagents-parent")).not.toBeInTheDocument();
    expect(screen.queryByText("Subagent 1")).not.toBeInTheDocument();
  });

  it("Should stop a live delegated subagent from its row menu", async () => {
    const user = userEvent.setup();
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const request = input as Request;
      if (request.method === "POST") {
        return new Response(JSON.stringify({ subagent_id: "sub-1", status: "cancel_requested" }), {
          status: 202,
          headers: { "Content-Type": "application/json" },
        });
      }
      return subagentPage(1, 2);
    });
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    renderList({ sessions: [row("parent", summary(1, 1))], subagentThreadIds: ["parent"] });

    const open = await screen.findByRole("button", {
      name: "Open Subagent 1 · claude · Coder",
    });
    fireEvent.contextMenu(open);
    await user.click(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-stop"));

    await waitFor(() => {
      const request = fetcher.mock.calls
        .map(([input]) => input as Request)
        .find(item => item.method === "POST");
      expect(request).toBeDefined();
      const url = new URL(request!.url);
      expect(url.pathname).toBe(
        `/api/workspaces/${primarySessionFixture.workspace_id}/subagents/sub-1/cancel`
      );
      expect(url.searchParams.get("profile")).toBe("default");
    });
  });

  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  /** Serves one roster; DELETE answers 204 and other writes echo the addressed row. */
  const rosterServer = (rows: ReturnType<typeof wireSubagent>[]) =>
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input as Request;
      if (request.method === "GET") return json({ subagents: rows });
      if (request.method === "DELETE") return new Response(null, { status: 204 });
      const id = new URL(request.url).pathname.split("/").find(part => part.startsWith("sub-"));
      return json(rows.find(item => item.subagent_id === id) ?? rows[0]);
    });
  const writes = (fetcher: ReturnType<typeof rosterServer>) =>
    fetcher.mock.calls
      .map(([input]) => input as Request)
      .filter(request => request.method !== "GET")
      .map(request => `${request.method} ${new URL(request.url).pathname}`);
  const subagentPath = (rest: string) =>
    `/api/workspaces/${primarySessionFixture.workspace_id}/subagents/${rest}`;
  const openSubagent = (index: number) =>
    screen.findByRole("button", { name: `Open Subagent ${index} · claude · Coder` });

  // Invariant: Select all reaches only the rows on screen. A subagent the thread shows as a session
  // row outside its fold is left out of the parent's roster, and out of the selection's rows too.
  it("Should leave a roster row hidden behind its session row out of Select all", async () => {
    vi.mocked(globalThis.fetch).mockImplementation(
      rosterServer([wireSubagent(1, "running"), wireSubagent(2, "running")])
    );
    const viewed = row("child-1", { lineage: lineage("parent", "subagent") });
    renderList({
      sessions: [row("parent", summary(2, 2))],
      revealedSession: viewed,
      subagentThreadIds: ["parent"],
    });

    await openSubagent(2);
    expect(
      screen.queryByRole("button", { name: "Open Subagent 1 · claude · Coder" })
    ).not.toBeInTheDocument();
    const parent = screen.getByTestId("session-sidebar-session-parent");
    fireEvent.click(parent, { metaKey: true });
    fireEvent.keyDown(parent, { key: "a", metaKey: true });
    // The parent, the viewed subagent's session row and Subagent 2: never the hidden roster row.
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("3 selected");
  });

  // Invariant: mixed selection counts. Delegated subagent rows join the rail's selection beside
  // session rows under one count, and every count names the members it acts on; a
  // provider-native row has no checkbox and its ⌘-click never selects it. Owner: the rail's bulk
  // selection and its selection menu.
  it("Should count selected subagents and sessions under one selection", async () => {
    const user = userEvent.setup();
    vi.mocked(globalThis.fetch).mockImplementation(
      rosterServer([
        wireSubagent(1, "running"),
        wireSubagent(2, "completed"),
        wireSubagent(3, "completed"),
        { ...wireSubagent(4, "running"), origin: "provider_native" },
      ])
    );
    renderList({ sessions: [row("parent", summary(1, 4))], subagentThreadIds: ["parent"] });

    for (const index of [1, 2, 3]) fireEvent.click(await openSubagent(index), { ctrlKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-parent"), { metaKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("4 selected");

    expect(screen.queryByRole("checkbox", { name: "Select Subagent 4" })).not.toBeInTheDocument();
    // Without a drawer host a provider-native row is plain text: ⌘-click on it selects nothing.
    fireEvent.click(await screen.findByText("Subagent 4"), { metaKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("4 selected");

    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    // The live parent archives after a stop; only the two settled subagents archive.
    expect(await screen.findByTestId("session-sidebar-selection-archive")).toHaveTextContent(
      "Stop and archive1 session and 2 subagents"
    );
    expect(screen.getByTestId("session-sidebar-selection-delete-item")).toHaveTextContent(
      "Delete 1 session and 3 subagents"
    );
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    // A mixed selection's heading names no single noun.
    fireEvent.contextMenu(await openSubagent(2));
    expect(await screen.findByTestId("session-sidebar-selection-menu-count")).toHaveTextContent(
      "4 selected"
    );
  });

  // Invariant: a subagent-only bulk delete confirms once for every row and deletes each through
  // `DELETE /subagents/:id`, never as a session. Owner: the rail's subagent actions.
  it("Should bulk delete selected subagents through the subagent route", async () => {
    const user = userEvent.setup();
    const fetcher = rosterServer([wireSubagent(1, "running"), wireSubagent(2, "completed")]);
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    const { actions } = renderList({
      sessions: [row("parent", summary(1, 2))],
      subagentThreadIds: ["parent"],
    });

    fireEvent.click(await openSubagent(1), { metaKey: true });
    fireEvent.click(await openSubagent(2), { metaKey: true });
    await user.click(screen.getByTestId("session-sidebar-selection-delete"));
    expect(await screen.findByRole("dialog", { name: "Delete 2 subagents" })).toBeVisible();
    await user.click(screen.getByTestId("subagent-delete-dialog-confirm"));

    await waitFor(() =>
      expect([...writes(fetcher)].sort()).toEqual([
        `DELETE ${subagentPath("sub-1")}`,
        `DELETE ${subagentPath("sub-2")}`,
      ])
    );
    expect(actions.onDeleteMany).not.toHaveBeenCalled();
  });

  // Invariant: bulk Archive is settled-only. A live subagent in the selection sits it out with a
  // receipt; only settled rows reach `POST /subagents/:id/archive`. Owner: the rail's subagent
  // bulk verbs.
  it("Should archive only the settled subagents of a selection", async () => {
    const user = userEvent.setup();
    const fetcher = rosterServer([
      wireSubagent(1, "running"),
      wireSubagent(2, "completed"),
      wireSubagent(3, "failed"),
    ]);
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    renderList({ sessions: [row("parent", summary(1, 3))], subagentThreadIds: ["parent"] });

    for (const index of [1, 2, 3]) fireEvent.click(await openSubagent(index), { metaKey: true });
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    // An all-subagent selection names subagents, never sessions.
    expect(await screen.findByTestId("session-sidebar-selection-delete-item")).toHaveTextContent(
      "Delete 3 subagents"
    );
    const success = vi.spyOn(toast, "success");
    await user.click(await screen.findByTestId("session-sidebar-selection-archive"));

    await waitFor(() =>
      expect([...writes(fetcher)].sort()).toEqual([
        `POST ${subagentPath("sub-2/archive")}`,
        `POST ${subagentPath("sub-3/archive")}`,
      ])
    );
    // The live subagent never reaches the archive route; its receipt says why.
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith("2 subagents archived", {
        description: "1 skipped: 1 still running.",
      })
    );
    success.mockRestore();
  });

  // Invariant: a mixed Stop or Archive runs its subagent half only once the session half's batch
  // ran. A canceled processes confirmation never reports, so the subagents stay untouched. An
  // archived parent takes its own subagents; under a parent whose archive failed they archive on
  // their own. Owner: the rail's bulk selection over the lifecycle handlers.
  it.each([
    { verb: "stop", parent: "done", written: "sub-1/cancel" },
    { verb: "archive", parent: "done", written: null },
    { verb: "archive", parent: "failed", written: "sub-2/archive" },
  ] as const)(
    "Should run a mixed $verb's subagent half only after the session half (parent $parent)",
    async ({ verb, parent, written }) => {
      const user = userEvent.setup();
      const fetcher = rosterServer([wireSubagent(1, "running"), wireSubagent(2, "completed")]);
      vi.mocked(globalThis.fetch).mockImplementation(fetcher);
      const { actions } = renderList({
        sessions: [row("parent", summary(1, 2))],
        subagentThreadIds: ["parent"],
      });

      fireEvent.click(await openSubagent(verb === "stop" ? 1 : 2), { metaKey: true });
      fireEvent.click(screen.getByTestId("session-sidebar-session-parent"), { metaKey: true });
      await user.click(screen.getByTestId("session-sidebar-selection-more"));
      await user.click(await screen.findByTestId(`session-sidebar-selection-${verb}`));

      const handler = verb === "stop" ? actions.onStopMany : actions.onArchiveMany;
      expect(handler).toHaveBeenCalledExactlyOnceWith(
        [expect.objectContaining({ id: "parent" })],
        expect.any(Function)
      );
      // Until the session batch reports (a canceled confirmation never does), nothing is sent.
      expect(writes(fetcher)).toEqual([]);
      const onSettled = vi.mocked(handler!).mock.calls[0]![1]!;
      void act(() => onSettled([{ id: "parent", status: parent }]));
      if (written)
        await waitFor(() => expect(writes(fetcher)).toEqual([`POST ${subagentPath(written)}`]));
      else {
        await act(async () => {});
        expect(writes(fetcher)).toEqual([]);
      }
    }
  );

  // Invariant: bulk Unarchive never sends a subagent whose parent is archived; the batch skips
  // it with a receipt that names the next step, even when such rows are the whole selection.
  // Owner: the rail's subagent bulk verbs.
  it("Should skip subagents under an archived parent in a bulk unarchive", async () => {
    const user = userEvent.setup();
    const fetcher = rosterServer([
      { ...wireSubagent(1, "completed"), archived_at: "2026-10-08T13:00:00Z" },
    ]);
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    renderList({
      sessions: [row("parent", { ...summary(0, 1), archived_at: "2026-10-08T14:00:00Z" })],
      subagentThreadIds: ["parent"],
    });

    // Only that row is selected: the verb still shows, so its receipt can name the next step.
    fireEvent.click(await openSubagent(1), { metaKey: true });
    const info = vi.spyOn(toast, "info");
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await user.click(await screen.findByTestId("session-sidebar-selection-unarchive"));

    await waitFor(() =>
      expect(info).toHaveBeenCalledWith("No subagents unarchived", {
        description: "1 skipped: 1 under an archived parent. Unarchive the parent session first.",
      })
    );
    expect(writes(fetcher)).toEqual([]);
    info.mockRestore();
  });

  // Invariant: the Archived shelf lists an archived subagent session under its active parent,
  // read as a context row, and its session menu offers Unarchive there (the parent's subagent
  // list hides archived rows). Owner: SessionList's subagent context on the Archived shelf.
  it("Should offer Unarchive on an archived subagent session under an active parent on the Archived shelf", async () => {
    const user = userEvent.setup();
    const parent = row("parent");
    const archived = row("sub-session", {
      lineage: lineage("parent", "subagent"),
      archived_at: "2026-10-08T13:00:00Z",
      state: "stopped",
    });
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      return new URL(request.url).pathname.endsWith("/sessions/parent")
        ? json({ session: parent })
        : json({}, 404);
    });
    const { actions } = renderList({ sessions: [archived], view: { ...view, shelf: "archive" } });

    const thread = await screen.findByTestId("session-sidebar-thread-parent");
    const subagentRow = within(thread).getByTestId("session-sidebar-session-sub-session");
    // It nests under its parent, never as "Subagent of a deleted session".
    expect(subagentRow).not.toHaveTextContent("Subagent of a deleted session");
    fireEvent.contextMenu(subagentRow);
    await chooseItem(user, await screen.findByRole("menuitem", { name: "Unarchive session" }));
    expect(actions.onUnarchive).toHaveBeenCalledWith(
      expect.objectContaining({ id: "sub-session" })
    );
  });

  // Invariant: an archived subagent session whose listed parent is archived cannot unarchive
  // first. Its session menu hides Unarchive, and a bulk Unarchive leaves it out with a receipt
  // reason. Owner: SessionList's session menu and bulk selection on the Archived shelf.
  it("Should keep an archived subagent session under an archived parent out of Unarchive", async () => {
    const user = userEvent.setup();
    const parent = row("parent", {
      name: "Audit parent",
      archived_at: "2026-10-08T14:00:00Z",
      state: "stopped",
    });
    const archived = row("sub-session", {
      name: "Audit child",
      lineage: lineage("parent", "subagent"),
      archived_at: "2026-10-08T13:00:00Z",
      state: "stopped",
    });
    const { actions } = renderList({
      sessions: [parent, archived],
      view: { ...view, shelf: "archive", search: "audit", setSearch: vi.fn() },
    });

    const thread = await screen.findByTestId("session-sidebar-thread-parent");
    const subagentRow = within(thread).getByTestId("session-sidebar-session-sub-session");
    fireEvent.contextMenu(subagentRow);
    expect(await screen.findByRole("menu")).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Unarchive session" })).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());

    fireEvent.click(within(thread).getByTestId("session-sidebar-session-parent"), {
      metaKey: true,
    });
    fireEvent.click(subagentRow, { metaKey: true });
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await user.click(await screen.findByTestId("session-sidebar-selection-unarchive"));
    expect(actions.onUnarchiveMany).toHaveBeenCalledExactlyOnceWith(
      [expect.objectContaining({ id: "parent" })],
      new Map([["under an archived parent", 1]])
    );
  });

  // Invariant: a mixed Unarchive whose session members all wait for an archived parent still runs
  // the session half, so its receipt names them beside the subagent half's receipt.
  // Owner: the rail's bulk selection over the lifecycle handlers.
  it("Should name waiting sessions in a mixed Unarchive with no eligible session", async () => {
    const user = userEvent.setup();
    vi.mocked(globalThis.fetch).mockImplementation(
      rosterServer([{ ...wireSubagent(1, "completed"), archived_at: "2026-10-08T13:00:00Z" }])
    );
    const parent = row("parent", {
      ...summary(0, 1),
      archived_at: "2026-10-08T14:00:00Z",
      state: "stopped",
    });
    const waiting = row("sub-session", {
      lineage: lineage("parent", "subagent"),
      archived_at: "2026-10-08T13:00:00Z",
      state: "stopped",
    });
    const { actions } = renderList({
      sessions: [parent, waiting],
      revealedSession: waiting,
      subagentThreadIds: ["parent"],
    });

    fireEvent.click(await openSubagent(1), { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-sub-session"), { metaKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await user.click(await screen.findByTestId("session-sidebar-selection-unarchive"));
    expect(actions.onUnarchiveMany).toHaveBeenCalledExactlyOnceWith(
      [],
      new Map([["under an archived parent", 1]])
    );
  });

  // Invariant: Rename on a delegated row renames the roster row and its child session together
  // through `PATCH /subagents/:id`, and the row shows the name of the answer before a reread.
  // Owner: the rail's subagent actions.
  it("Should rename a subagent through the subagent route", async () => {
    const user = userEvent.setup();
    const subagent = wireSubagent(1, "completed");
    let renamed = false;
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      if ((input as Request).method === "PATCH") {
        renamed = true;
        return json({ ...subagent, title: "Audit of the rail" });
      }
      if (renamed) return new Promise<Response>(() => undefined);
      return json({ subagents: [subagent] });
    });
    vi.mocked(globalThis.fetch).mockImplementation(fetcher);
    renderList({ sessions: [row("parent", summary(0, 1))], subagentThreadIds: ["parent"] });

    fireEvent.contextMenu(await openSubagent(1));
    await user.click(await screen.findByTestId("session-sidebar-subagent-menu-sub-1-rename"));
    expect(await screen.findByRole("dialog", { name: "Rename subagent" })).toBeVisible();
    const name = screen.getByTestId("session-rename-name");
    await user.clear(name);
    await user.type(name, "Audit the rail");
    await user.click(screen.getByTestId("session-rename-confirm"));

    await waitFor(() => expect(writes(fetcher)).toEqual([`PATCH ${subagentPath("sub-1")}`]));
    const patch = fetcher.mock.calls
      .map(([input]) => input as Request)
      .find(request => request.method === "PATCH");
    expect(new URL(patch!.url).searchParams.get("profile")).toBe("default");
    expect(await patch!.clone().json()).toEqual({ title: "Audit the rail" });
    expect(
      await screen.findByRole("button", { name: "Open Audit of the rail · claude · Coder" })
    ).toBeVisible();
  });
});

// Invariant (#1076): Later mirrors the archive — one toolbar toggle beside Archive, mutually
// exclusive with it, counting the scope's parked sessions; a parked row shows why it waits,
// when it comes back and its waiting messages, and offers Back from Later instead of Move to
// Later. Owner: SessionList through its sidebar host (same suite as the archive verbs).
describe("SessionList Later", () => {
  const parked: SessionPayload = {
    ...primarySessionFixture,
    id: "parked",
    name: "Parked work",
    archived_at: null,
    state: "stopped",
    later: {
      parked_at: "2026-10-30T09:00:00Z",
      reason: "Waiting on the vendor",
      return_at: "2026-11-04T09:00:00Z",
      pending_messages: 2,
    },
  };

  it("Should switch the list between Active, Later and the archive from the toolbar", async () => {
    const user = userEvent.setup();
    const setShelf = vi.fn();
    const { update } = renderList({ view: { ...view, laterCount: 3, setShelf } });

    const later = screen.getByTestId("session-sidebar-later");
    expect(later).toHaveAccessibleName("Later, 3");
    expect(screen.getByTestId("session-sidebar-later-count")).toHaveTextContent("3");
    expect(later).toHaveAttribute("aria-pressed", "false");
    await user.click(later);
    expect(setShelf).toHaveBeenLastCalledWith("later");

    update(sessions, { ...view, shelf: "later", laterCount: 3, setShelf });
    expect(screen.getByTestId("session-sidebar-later")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("session-sidebar-archived")).toHaveAttribute("aria-pressed", "false");
    await user.click(screen.getByTestId("session-sidebar-archived"));
    expect(setShelf).toHaveBeenLastCalledWith("archive");

    // From the archive, Later switches straight to Later rather than back to Active.
    update(sessions, { ...view, shelf: "archive", laterCount: 3, setShelf });
    await user.click(screen.getByTestId("session-sidebar-later"));
    expect(setShelf).toHaveBeenLastCalledWith("later");

    update(sessions, { ...view, shelf: "later", laterCount: 3, setShelf });
    await user.click(screen.getByTestId("session-sidebar-later"));
    expect(setShelf).toHaveBeenLastCalledWith("active");
  });

  it("Should show no count while nothing is in Later", () => {
    renderList({ view: { ...view, laterCount: 0 } });
    expect(screen.getByTestId("session-sidebar-later")).toHaveAccessibleName("Later");
    expect(screen.queryByTestId("session-sidebar-later-count")).not.toBeInTheDocument();
  });

  it("Should show the Later note and announce its reason outside the Later list", () => {
    renderList({ sessions: [parked] });

    const target = screen.getByTestId("session-sidebar-session-parked");
    expect(within(target.parentElement!).getByText("Later")).toBeInTheDocument();
    expect(target).toHaveAccessibleName(/In Later, Waiting on the vendor/);
  });

  it("Should show a parked row's reason, return date and waiting messages", () => {
    renderList({ sessions: [parked], view: { ...view, shelf: "later" } });

    expect(screen.getByTestId("session-later-reason-parked")).toHaveTextContent(
      "Waiting on the vendor"
    );
    expect(screen.getByTestId("session-later-return-parked")).toHaveTextContent(
      `Back ${formatLaterReturn("2026-11-04T09:00:00Z")}`
    );
    expect(screen.getByTestId("session-later-parked-parked")).toHaveTextContent(/Parked/);
    const pending = screen.getByTestId("session-later-pending-parked");
    expect(pending).toHaveTextContent("2");
    expect(pending).toHaveAttribute("title", "2 messages waiting");
    expect(screen.getByTestId("session-sidebar-session-parked")).toHaveTextContent(
      "In Later, Waiting on the vendor"
    );
  });

  // #1086: reasons are Markdown; the one-line row reads them as plain text.
  it("Should read a Markdown reason as one plain line", async () => {
    const markdown = {
      ...parked,
      later: {
        ...parked.later!,
        reason:
          "Waiting on **the vendor**\n\n- rerun `make **gate**`\n- see [spec](https://x.dev/a_(v2)) \\*now\\*" +
          "\n\n> - check _docs_ at [d](https://x.dev/a_(b(c))) ``**go**``\n\n```\nrun fix_this\n```" +
          "\n\n| step | owner |\n| --- | --- |\n| gate | **<b>me</b>** |" +
          "\n\n<div>\nhidden\n</div>" +
          "\n\nAT&amp;T `a&amp;b` \\&amp; &#38;copy; &copy first<br>second",
      },
    };
    renderList({ sessions: [markdown], view: { ...view, shelf: "later" } });

    const reason = screen.getByTestId("session-later-reason-parked");
    // Parsed as GFM: code spans, escapes, and code lines stay literal; links keep
    // their label; nested block markers and underscore emphasis drop.
    const plain =
      "Waiting on the vendor · rerun make **gate** · see spec *now* · check docs at d **go** · run fix_this · step · owner · gate · me · AT&T a&amp;b &amp; &copy; &copy first · second";
    await waitFor(() => expect(reason.textContent).toBe(plain));
    // Table rows keep their cells on one line of the title.
    expect(reason).toHaveAttribute(
      "title",
      "Waiting on the vendor\nrerun make **gate**\nsee spec *now*\ncheck docs at d **go**\nrun fix_this\nstep · owner\ngate · me\nAT&T a&amp;b &amp; &copy; &copy first\nsecond"
    );
    expect(screen.getByTestId("session-sidebar-session-parked")).toHaveTextContent(
      `In Later, ${plain}`
    );
  });

  it("Should name the Later view when it is empty", () => {
    renderList({ sessions: [], view: { ...view, shelf: "later", scopeLabel: "marketing" } });
    expect(screen.getByText("No sessions in Later in marketing yet.")).toBeInTheDocument();
  });

  it("Should move a selection to Later and bring its parked sessions back", async () => {
    const user = userEvent.setup();
    const { actions } = renderList({ sessions: [sessions[1]!, parked] });
    const stopped = screen.getByTestId("session-sidebar-session-stopped");
    fireEvent.click(stopped, { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-parked"), { metaKey: true });
    fireEvent.contextMenu(stopped);

    expect(await screen.findByTestId("session-sidebar-selection-menu-later")).toHaveTextContent(
      "Move to Later…1 session"
    );
    expect(screen.getByTestId("session-sidebar-selection-menu-back-from-later")).toHaveTextContent(
      "Back from Later1 in Later"
    );
    await user.click(screen.getByTestId("session-sidebar-selection-menu-later"));
    expect(actions.onMoveToLaterMany).toHaveBeenCalledWith([sessions[1], parked]);

    fireEvent.contextMenu(stopped);
    await user.click(await screen.findByTestId("session-sidebar-selection-menu-back-from-later"));
    expect(actions.onBackFromLaterMany).toHaveBeenCalledWith([sessions[1], parked]);
  });

  it("Should offer Move to Later on an active row and Back from Later on a parked one", async () => {
    const user = userEvent.setup();
    const { actions } = renderList({ sessions: [sessions[1]!, parked] });

    await user.click(screen.getByTestId("session-row-actions-stopped"));
    const later = await screen.findByTestId("session-row-later-stopped");
    expect(later).toHaveTextContent("Move to Later…");
    await user.click(later);
    expect(actions.onMoveToLater).toHaveBeenCalledExactlyOnceWith(sessions[1]);

    await user.click(screen.getByTestId("session-row-actions-parked"));
    expect(screen.queryByTestId("session-row-later-parked")).not.toBeInTheDocument();
    await user.click(await screen.findByTestId("session-row-back-from-later-parked"));
    expect(actions.onBackFromLater).toHaveBeenCalledExactlyOnceWith(parked);
  });
});

// Invariant (#1827): the active list shows pinned sessions on their own in a Pinned section above
// every group and row (oldest pin first, foldable, counted unless searching); a pinned list is
// never "empty"; a row pins from its own button and unpins from its menu through the session's pin
// route; a subagent row offers neither. Owner: SessionList through its sidebar host.
describe("SessionList Pinned", () => {
  const pinned: SessionPayload = {
    ...primarySessionFixture,
    id: "pinned",
    name: "Launch plan",
    archived_at: null,
    state: "stopped",
    pinned_at: "2026-11-18T09:00:00Z",
  };
  const pinnedRead = (rows: SessionPayload[], more = false) => ({
    sessions: rows,
    loading: false,
    failed: false,
    more,
    retry: vi.fn(),
  });

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should keep the pin, title, and fold key while translating the header", () => {
    const previous = getLocalePreference();
    const toggleGroup = vi.fn();
    try {
      setLocalePreference("en");
      renderList({ sessions: [], view: { ...view, pinned: pinnedRead([pinned]), toggleGroup } });
      const section = screen.getByTestId("session-sidebar-pinned");
      expect(section).toHaveAccessibleName("Pinned");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(section).toHaveAccessibleName("Fixadas");
      expect(within(section).getByTestId("session-sidebar-session-pinned")).toHaveTextContent(
        "Launch plan"
      );
      fireEvent.click(screen.getByTestId("session-sidebar-pinned-toggle"));
      expect(toggleGroup).toHaveBeenCalledExactlyOnceWith("pinned");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should list pinned sessions above the list and show no empty state below them", async () => {
    const user = userEvent.setup();
    const toggleGroup = vi.fn();
    const { update } = renderList({
      sessions: [],
      view: { ...view, pinned: pinnedRead([pinned]), toggleGroup },
    });

    const section = screen.getByTestId("session-sidebar-pinned");
    expect(section).toHaveAccessibleName("Pinned");
    expect(within(section).getByTestId("session-sidebar-session-pinned")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-pinned-toggle")).toHaveTextContent("Pinned1");
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
    // A pinned row is out of its folder and order for now: Move ▸ offers neither.
    await user.click(screen.getByTestId("session-row-actions-pinned"));
    expect(screen.queryByTestId("session-row-up-pinned")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");

    await user.click(screen.getByTestId("session-sidebar-pinned-toggle"));
    expect(toggleGroup).toHaveBeenCalledExactlyOnceWith("pinned");
    update([], {
      ...view,
      pinned: pinnedRead([pinned], true),
      collapsedGroupKeys: new Set(["pinned"]),
    });
    expect(screen.getByTestId("session-sidebar-pinned-toggle")).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    expect(screen.getByTestId("session-sidebar-pinned-toggle")).toHaveTextContent("Pinned100+");
    expect(screen.queryByTestId("session-sidebar-session-pinned")).not.toBeInTheDocument();

    // A search narrows the rows, so the header names no count; no pins means no section.
    update([], { ...view, search: "launch", setSearch: vi.fn(), pinned: pinnedRead([pinned]) });
    expect(screen.getByTestId("session-sidebar-pinned-toggle")).toHaveTextContent(/^Pinned$/);
    update([], { ...view, pinned: pinnedRead([]) });
    expect(screen.queryByTestId("session-sidebar-pinned")).not.toBeInTheDocument();
    // While more pins exist beyond loaded pages, Load more stays available and the list is not empty.
    update([], {
      ...view,
      catalog: sessionListCatalogFixture(),
      pinned: { ...pinnedRead([], true), catalog: sessionListCatalogFixture({ hasMore: true }) },
    });
    expect(
      within(screen.getByTestId("session-sidebar-pinned")).getByRole("button", {
        name: "Load more",
      })
    ).toBeVisible();
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();

    // A pin carries its subtree: the child nests under its pin and the count names pins only.
    const pinnedChild: SessionPayload = {
      ...pinned,
      id: "pinned-child",
      name: "Launch copy",
      pinned_at: null,
      lineage: {
        spawn_role: "worker",
        parent_session_id: pinned.id,
        root_session_id: pinned.id,
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };
    update([], { ...view, pinned: pinnedRead([pinned, pinnedChild]) });
    expect(screen.getByTestId("session-sidebar-pinned-toggle")).toHaveTextContent("Pinned1");
    expect(
      within(screen.getByTestId("session-sidebar-pinned")).getByTestId(
        "session-sidebar-session-pinned-child"
      )
    ).toBeVisible();

    // While the pins are still being read, the list below is not declared empty yet.
    const settled = { ...view, catalog: sessionListCatalogFixture() };
    update([], { ...settled, pinned: pinnedRead([]) });
    expect(screen.getByText(/^No sessions/)).toBeVisible();
    update([], { ...settled, pinned: { ...pinnedRead([]), loading: true } });
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
  });

  it("Should pin a row from its button and unpin a pinned row from its menu", async () => {
    const user = userEvent.setup();
    const listed = { ...sessions[1]! };
    const pinnedListed = { ...listed, pinned_at: "2026-11-18T10:00:00Z" };
    mockJsonResponse({ session: pinnedListed });
    const { update } = renderList({
      sessions: [listed],
      view: { ...view, pinned: pinnedRead([pinned]) },
    });

    const pin = screen.getByTestId(`session-row-pin-${listed.id}`);
    expect(pin).toHaveAccessibleName(`Pin to top: ${listed.name}`);
    await user.click(pin);
    await expectFetchRequest({
      method: "POST",
      path: `/api/workspaces/${listed.workspace_id}/sessions/${listed.id}/pin?profile=${listed.profile_name}`,
    });
    await waitFor(() => expect(screen.getByText(`Pinned ${listed.name}.`)).toBeInTheDocument());
    // The list moves the row after the pin settles: focus follows it into Pinned, not the old row.
    update([], { ...view, pinned: pinnedRead([pinnedListed, pinned]) });
    await waitFor(() =>
      expect(
        within(screen.getByTestId("session-sidebar-pinned")).getByTestId(
          `session-sidebar-session-${listed.id}`
        )
      ).toHaveFocus()
    );

    vi.mocked(globalThis.fetch).mockClear();
    mockJsonResponse({ session: { ...pinned, pinned_at: null } });
    await user.click(screen.getByTestId("session-row-actions-pinned"));
    await user.click(await screen.findByTestId("session-row-unpin-pinned"));
    await expectFetchRequest({
      method: "DELETE",
      path: `/api/workspaces/${pinned.workspace_id}/sessions/pinned/pin?profile=${pinned.profile_name}`,
    });
    await waitFor(() => expect(screen.getByText("Unpinned Launch plan.")).toBeInTheDocument());
  });

  // Invariant: a focus the operator gives while a pinned row has not moved yet stays where it is.
  it("Should keep the operator's focus when they move it before the pinned row moves", async () => {
    const user = userEvent.setup();
    const listed = { ...sessions[1]! };
    const pinnedListed = { ...listed, pinned_at: "2026-11-18T10:00:00Z" };
    mockJsonResponse({ session: pinnedListed });
    const { update } = renderList({
      sessions: [listed],
      view: { ...view, pinned: pinnedRead([pinned]) },
    });

    await user.click(screen.getByTestId(`session-row-pin-${listed.id}`));
    await waitFor(() => expect(screen.getByText(`Pinned ${listed.name}.`)).toBeInTheDocument());
    const filter = screen.getByRole("searchbox", { name: "Search sessions" });
    await user.click(filter);
    update([], { ...view, pinned: pinnedRead([pinnedListed, pinned]) });

    await expect(
      within(screen.getByTestId("session-sidebar-pinned")).findByTestId(
        `session-sidebar-session-${listed.id}`
      )
    ).resolves.toBeInTheDocument();
    expect(filter).toHaveFocus();
  });

  // Invariant (#1859): pins reorder by Move up and Move down where the list reads one pair; the
  // rows a pin carries take no order verbs, and a search turns the verbs off.
  it("Should reorder pins from the row menu and leave carried rows unordered", async () => {
    const user = userEvent.setup();
    const reorder = vi.fn();
    const second: SessionPayload = { ...pinned, id: "pinned-2", name: "Release notes" };
    const carried: SessionPayload = {
      ...pinned,
      id: "carried",
      name: "Notes draft",
      pinned_at: null,
      lineage: {
        spawn_role: "worker",
        parent_session_id: second.id,
        root_session_id: second.id,
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };
    // A carried row whose pin is outside this read (archived, filtered) stands as a root but is
    // no pin, so it never joins the order the section sends.
    const orphan: SessionPayload = {
      ...carried,
      id: "orphan",
      name: "Stray worker",
      lineage: { ...carried.lineage!, parent_session_id: "gone", root_session_id: "gone" },
    };
    const { update } = renderList({
      sessions: [],
      view: { ...view, pinned: { ...pinnedRead([pinned, second, carried, orphan]), reorder } },
    });

    await user.click(screen.getByTestId("session-row-actions-pinned-2"));
    await openSubmenu(user, await screen.findByTestId("session-row-move-pinned-2"));
    await chooseItem(user, await screen.findByTestId("session-row-up-pinned-2"));
    expect(reorder).toHaveBeenCalledExactlyOnceWith(["pinned-2", "pinned"]);

    // With additional unchanged pins present, Move up sends only the swapped pair.
    reorder.mockClear();
    const third: SessionPayload = { ...pinned, id: "pinned-3", name: "Backlog triage" };
    update([], {
      ...view,
      pinned: { ...pinnedRead([pinned, second, third]), reorder },
    });
    await user.click(screen.getByTestId("session-row-actions-pinned-3"));
    await openSubmenu(user, await screen.findByTestId("session-row-move-pinned-3"));
    await chooseItem(user, await screen.findByTestId("session-row-up-pinned-3"));
    expect(reorder).toHaveBeenCalledExactlyOnceWith(["pinned-3", "pinned-2"]);

    // Dragging a pin past another reorders them; a carried row is no drag source.
    reorder.mockClear();
    update([], {
      ...view,
      pinned: { ...pinnedRead([pinned, second, carried, orphan]), reorder },
    });
    const row = (id: string) => screen.getByTestId(`session-sidebar-session-${id}`).parentElement!;
    for (const id of ["carried", "orphan"]) {
      fireEvent.dragStart(row(id));
      fireEvent.dragOver(row("pinned"));
      fireEvent.drop(row("pinned"));
    }
    expect(reorder).not.toHaveBeenCalled();
    fireEvent.dragStart(row("pinned"));
    fireEvent.dragOver(row("pinned-2"));
    fireEvent.drop(row("pinned-2"));
    expect(reorder).toHaveBeenCalledExactlyOnceWith(["pinned-2", "pinned"]);

    // A search can list a carried row as a root, so the section stops reordering meanwhile.
    reorder.mockClear();
    update([], {
      ...view,
      search: "notes",
      setSearch: vi.fn(),
      pinned: { ...pinnedRead([pinned, second]), reorder },
    });
    fireEvent.dragStart(row("pinned"));
    fireEvent.dragOver(row("pinned-2"));
    fireEvent.drop(row("pinned-2"));
    expect(reorder).not.toHaveBeenCalled();
  });

  it("Should offer no pin verb on a subagent row", async () => {
    const user = userEvent.setup();
    const subagent: SessionPayload = {
      ...sessions[1]!,
      id: "sub",
      lineage: {
        spawn_role: "subagent",
        parent_session_id: "gone",
        root_session_id: "gone",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };
    renderList({ sessions: [subagent], view: { ...view, pinned: pinnedRead([]) } });

    expect(screen.queryByTestId("session-row-pin-sub")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-row-actions-sub"));
    expect(await screen.findByRole("menu")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-pin-sub")).not.toBeInTheDocument();
  });

  // Invariant (computer-distribution D7): the computer of a remote subagent holds it as a root, so
  // it pins, unpins and takes a place among the pins as each other root does.
  it("Should pin, reorder and unpin a subagent whose parent runs on another computer", async () => {
    const user = userEvent.setup();
    const far = remoteRootSession();
    const pinnedFar = { ...far, pinned_at: "2026-11-18T10:00:00Z" };
    const pinPath = `/api/workspaces/${far.workspace_id}/sessions/far/pin?profile=${far.profile_name}`;
    const pathOf = (input: unknown) =>
      input instanceof Request ? new URL(input.url).pathname : String(input);
    // A row on another computer also reads the computer registry.
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      if (pathOf(input) === "/api/computers") {
        return Response.json({ ...DEFAULT_COMPUTERS_LIST, computers: [] });
      }
      if (!(input instanceof Request) || !pathOf(input).endsWith("/pin")) {
        return Response.json({ error: "not found" }, { status: 404 });
      }
      return Response.json({ session: input.method === "DELETE" ? far : pinnedFar });
    });
    const pinRequests = () =>
      vi.mocked(globalThis.fetch).mock.calls.flatMap(([input]) => {
        if (!(input instanceof Request) || !pathOf(input).endsWith("/pin")) return [];
        return [`${input.method} ${pathOf(input)}${new URL(input.url).search}`];
      });
    const { update } = renderList({
      sessions: [far],
      view: { ...view, pinned: pinnedRead([pinned]) },
    });
    await user.click(screen.getByTestId("session-row-pin-far"));
    await waitFor(() => expect(pinRequests()).toEqual([`POST ${pinPath}`]));

    const reorder = vi.fn();
    update([], { ...view, pinned: { ...pinnedRead([pinned, pinnedFar]), reorder } });
    await user.click(screen.getByTestId("session-row-actions-far"));
    await openSubmenu(user, await screen.findByTestId("session-row-move-far"));
    await chooseItem(user, await screen.findByTestId("session-row-up-far"));
    expect(reorder).toHaveBeenCalledExactlyOnceWith(["far", "pinned"]);

    await user.click(screen.getByTestId("session-row-actions-far"));
    await user.click(await screen.findByTestId("session-row-unpin-far"));
    await waitFor(() => expect(pinRequests()).toEqual([`POST ${pinPath}`, `DELETE ${pinPath}`]));
  });
});

// Invariant (#2136): a row in Pinned (the section and the Pinned shelf) carries a location line,
// project folder › project › session folder, with only the segments that apply and the full path
// in its tooltip and name (the separators live in the folder segments, never the project; the
// truncation order is measured in a real browser by `storybook-web.spec.ts`); the regular
// list uses the same line for its scoped project badge. The Pinned toolbar toggle switches to a shelf of pins alone and back, counting pins, and
// an empty shelf says how to pin. Owner: SessionList through its sidebar host.
describe("SessionList Pinned location and shelf", () => {
  const PROJECT = primarySessionFixture.workspace_id ?? "";
  const pinned: SessionPayload = {
    ...primarySessionFixture,
    id: "pinned",
    name: "Launch plan",
    archived_at: null,
    state: "stopped",
    pinned_at: "2026-11-18T09:00:00Z",
    folder_id: "sf-releases",
  };
  const pinnedRead = (rows: SessionPayload[], extra: Partial<MultiComputerPinnedRead> = {}) => ({
    sessions: rows,
    loading: false,
    failed: false,
    more: false,
    retry: vi.fn(),
    ...extra,
  });
  const allProjects = (overrides: Partial<SessionListViewModel>): SessionListViewModel => ({
    ...view,
    allProjects: true,
    badgeOf: session =>
      workspaceBadgeIdentity(session.workspace_id, new Map([[PROJECT, "compozy"]])),
    ...overrides,
  });
  const segments = (line: HTMLElement) =>
    [...line.querySelectorAll<HTMLElement>("[data-segment]")].map(segment => [
      segment.dataset.segment,
      segment.textContent,
    ]);

  beforeEach(() => {
    // The project's session folders and the profile's project folders, on any computer.
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: Request) => {
        const url = new URL(input.url);
        const json = (body: unknown, status = 200) =>
          new Response(JSON.stringify(body), {
            status,
            headers: { "content-type": "application/json" },
          });
        if (url.pathname.endsWith(`/api/workspaces/${PROJECT}/session-folders`)) {
          return json({
            folders: [
              {
                id: "sf-releases",
                name: "Releases",
                position: 0,
                profile_id: "default",
                session_count: 1,
                workspace_id: PROJECT,
                created_at: "2026-11-18T09:00:00Z",
                updated_at: "2026-11-18T09:00:00Z",
              },
            ],
          });
        }
        if (url.pathname.endsWith("/api/workspace-folders")) {
          return json({
            folders: [workspaceFolderFixture("wf-clients", "Clients")],
            placements: [{ workspace_id: PROJECT, folder_id: "wf-clients", position: 0 }],
          });
        }
        return json({ error: "not found" }, 404);
      })
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should give pinned and regular rows one location line and lead each tooltip with the full title and the path", async () => {
    const regular = { ...sessions[0]!, workspace_id: PROJECT, folder_id: "sf-releases" };
    renderList({ sessions: [regular], view: allProjects({ pinned: pinnedRead([pinned]) }) });

    const line = await screen.findByTestId("session-row-location-pinned");
    await waitFor(() =>
      expect(segments(line)).toEqual([
        ["workspace-folder", "Clients›"],
        ["project", "compozy"],
        ["session-folder", "›Releases"],
      ])
    );
    const target = screen.getByTestId("session-sidebar-session-pinned");
    expect(target.getAttribute("title")).toMatch(/^Launch plan\nClients › compozy › Releases\n/);
    expect(target).toHaveAccessibleName(/in Clients › compozy › Releases/);
    expect(within(line).getByTestId("session-row-project-pinned")).toHaveTextContent("compozy");
    const regularLine = screen.getByTestId(`session-row-location-${regular.id}`);
    expect(segments(regularLine)).toEqual([["project", "compozy"]]);
    expect(within(regularLine).getByTestId(`session-row-project-${regular.id}`)).toBeVisible();
    const regularTarget = screen.getByTestId(`session-sidebar-session-${regular.id}`);
    expect(regularTarget).toHaveAccessibleName(/in compozy/);
    expect(regularTarget.getAttribute("title")).toMatch(/^Running work\ncompozy\n/);
  });

  it("Should omit the segments that do not apply and keep a remote pin's computer", async () => {
    const remote: SessionPayload = {
      ...pinned,
      id: "remote",
      workspace_id: "ws_elsewhere",
      folder_id: undefined,
      computerId: "cmp_devbox",
    };
    const remoteView = (offline: boolean) =>
      allProjects({
        pinned: pinnedRead([remote], {
          computerBySessionId: new Map([
            [
              sessionRowKey({ computerId: "cmp_devbox", sessionId: "remote" }),
              {
                id: "cmp_devbox",
                name: "devbox",
                platform: "linux_x86_64",
                iconKind: "server",
                offline,
              },
            ],
          ]),
        }),
      });
    const { update } = renderList({ sessions: [], view: remoteView(false) });
    // Outside any project folder and session folder: the project alone, no separator.
    const line = await screen.findByTestId("session-row-location-remote");
    expect(segments(line)).toEqual([["project", "ws_elsewhere"]]);
    expect(within(screen.getByTestId("session-sidebar-pinned")).getByText("devbox")).toBeVisible();
    const target = screen.getByTestId("session-sidebar-session-remote");
    expect(target).toHaveAccessibleName(/on devbox/);
    expect(target.getAttribute("title")).toContain("devbox");

    update([], remoteView(true));
    const offlineTarget = screen.getByTestId("session-sidebar-session-remote");
    expect(offlineTarget).toHaveAccessibleName(/on devbox \(Offline\)/);
    expect(offlineTarget.getAttribute("title")).toContain("devbox (Offline)");
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(offlineTarget).toHaveAccessibleName(/devbox \(offline\)/);
      expect(offlineTarget.getAttribute("title")).toContain("devbox (offline)");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }

    // A project's own list implies the project: the session folder alone, or no line.
    update([], { ...view, pinned: pinnedRead([pinned]) });
    await waitFor(() =>
      expect(segments(screen.getByTestId("session-row-location-pinned"))).toEqual([
        ["session-folder", "Releases"],
      ])
    );
    update([], { ...view, pinned: pinnedRead([{ ...pinned, folder_id: undefined }]) });
    expect(screen.queryByTestId("session-row-location-pinned")).not.toBeInTheDocument();
  });

  // Grouped Pinned shelf (US-001, US-003): the shelf lists its rows through the list's body, in
  // the window Sort; the top tabs and pin reorder stay on the active list (BR-6, BR-9).
  it("IT-008/IT-012: Should list the Pinned shelf in the window sort with no top tabs and no reorder", async () => {
    const user = userEvent.setup();
    const setShelf = vi.fn();
    const second: SessionPayload = {
      ...pinned,
      id: "pinned-2",
      name: "Release notes",
      pinned_at: "2026-11-18T10:00:00Z",
    };
    const reorder = vi.fn();
    // Pin order puts the newest pin first; the window's Last activity puts `pinned` first.
    const pins = pinnedRead([second, pinned], { reorder });
    const rows = [pinned, second];
    const needsYou = { sessions: [sessions[0]!], loading: false, failed: false, more: false };
    const { update } = renderList({
      sessions,
      view: allProjects({ pinned: pins, needsYou, setShelf }),
    });

    const toggle = screen.getByTestId("session-sidebar-pinned-shelf");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("session-sidebar-pinned-shelf-count")).toHaveTextContent("2");
    // The active list keeps its Pinned tab (guard).
    expect(screen.getByTestId("session-sidebar-tab-pinned")).toBeInTheDocument();
    await user.click(toggle);
    expect(setShelf).toHaveBeenLastCalledWith("pinned");

    const shelf = allProjects({ pinned: pins, needsYou, setShelf, shelf: "pinned" });
    update(rows, shelf);
    expect(screen.getByTestId("session-sidebar-pinned-shelf")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    // The toolbar still counts the pins (BR-7).
    expect(screen.getByTestId("session-sidebar-pinned-shelf-count")).toHaveTextContent("2");
    // No top tab and no Pinned section: each pin is one row of the body, in the window's order.
    expect(screen.queryByTestId("session-sidebar-tab-needs-you")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-tab-pinned")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-pinned")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-session-running")).not.toBeInTheDocument();
    expect(screen.getAllByTestId("session-sidebar-session-pinned")).toHaveLength(1);
    expect(screen.getAllByTestId("session-sidebar-session-pinned-2")).toHaveLength(1);
    const listed = [
      ...document.querySelectorAll<HTMLElement>("[data-testid^='session-sidebar-session-pinned']"),
    ].map(row => row.dataset.testid);
    expect(listed).toEqual(["session-sidebar-session-pinned", "session-sidebar-session-pinned-2"]);
    // UT-003: the header counts the listed rows; the pin read is not added.
    expect(sessionListVisibleCount(shelf, pins, buildSessionListThreads(rows, ""), "")).toBe(2);
    // No pin reorder on the shelf.
    await user.click(screen.getByTestId("session-row-actions-pinned-2"));
    expect(await screen.findByTestId("session-row-rename-pinned-2")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-move-pinned-2")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-row-up-pinned-2")).not.toBeInTheDocument();
    expect(reorder).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");

    // Off returns to the active list; Archived replaces the shelf.
    await user.click(screen.getByTestId("session-sidebar-pinned-shelf"));
    expect(setShelf).toHaveBeenLastCalledWith("active");
    await user.click(screen.getByTestId("session-sidebar-archived"));
    expect(setShelf).toHaveBeenLastCalledWith("archive");
    update(sessions, allProjects({ pinned: undefined, setShelf, shelf: "archive" }));
    // A switch between shelves announces only the destination: Pinned turning off stays quiet.
    const announced = () =>
      [...document.querySelectorAll('[aria-live="polite"]')].map(region => region.textContent);
    expect(announced()).toContain("Archived sessions");
    expect(announced()).not.toContain("Active sessions");
    expect(screen.queryByTestId("session-sidebar-pinned-shelf-count")).not.toBeInTheDocument();
  });

  it("UT-003: Should count a grouped Pinned shelf's rows as Archived does, and add pins only on Active", () => {
    const pins = pinnedRead(["p1", "p2", "p3", "p4", "p5"].map(id => ({ ...pinned, id })));
    const counts = (all: number) => ({
      all,
      working: 0,
      needs_you: 0,
      idle: all,
      finished: 0,
      terminal_approvals: 0,
      instances_needing_attention: 0,
      board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
    });
    const groups = projectSessionGroups(
      {
        by_workspace: [
          { workspace_id: "ws-a", facets: counts(2) },
          { workspace_id: "ws-b", facets: counts(3) },
        ],
      },
      { workspaces: [], lens: { profile: "default" } },
      "en"
    );
    const grouped = allProjects({ groupBy: "project", groups, shelf: "pinned" });
    expect(sessionListVisibleCount(grouped, pins, [], "")).toBe(5);
    expect(sessionListVisibleCount(grouped, pins, [], "launch")).toBeNull();
    expect(sessionListVisibleCount({ ...grouped, shelf: "active" }, pins, [], "")).toBe(10);
  });

  it("IT-013: Should select a range of Pinned shelf rows in the window's order", () => {
    const rows = ["p-a", "p-b", "p-c"].map(id => ({ ...pinned, id, name: `Pin ${id}` }));
    // The pin read orders them otherwise; the selection follows the rows the shelf lists.
    renderList({
      sessions: rows,
      view: allProjects({ shelf: "pinned", pinned: pinnedRead([...rows].reverse()) }),
    });

    fireEvent.click(screen.getByTestId("session-sidebar-session-p-a"), { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-p-c"), { shiftKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("3 selected");
    expect(screen.getByTestId("session-sidebar-session-p-b")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  });

  it("IT-004: Should say how to pin on an empty Pinned shelf, with no group header", () => {
    renderList({
      sessions: [],
      view: {
        ...view,
        shelf: "pinned",
        pinned: pinnedRead([]),
        catalog: sessionListCatalogFixture(),
      },
    });

    const empty = screen.getByTestId("session-sidebar-pinned-empty");
    expect(empty).toHaveTextContent(/No pinned sessions/);
    expect(empty).toHaveTextContent("Choose Pin to top on a session to keep it here.");
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
    expect(
      document.querySelector("[data-testid^='session-sidebar-group-'][aria-expanded]")
    ).toBeNull();
  });
});

// Invariant (#1202): a row whose Needs you the daemon can clear offers Mark seen; a row
// that still waits on an answer keeps its badge and gets no such verb.
// Owner: SessionList row menu (shared with the Kanban card and the context menu).
describe("SessionList Mark seen", () => {
  it("Should offer Mark seen only while the daemon says the Needs you can be cleared", async () => {
    const user = userEvent.setup();
    const endedEarly: SessionPayload = {
      ...primarySessionFixture,
      id: "ended-early",
      name: "Ended early",
      badge: "needs-attention",
      attention: "ended_early",
      attention_dismissible: true,
      returned_from_later_at: "2026-10-30T09:00:00Z",
    };
    const asking: SessionPayload = {
      ...primarySessionFixture,
      id: "asking",
      name: "Asking",
      badge: "waiting-for-input",
      attention_dismissible: false,
    };
    const done: SessionPayload = {
      ...primarySessionFixture,
      id: "done",
      name: "Report ready",
      badge: "done",
      attention_dismissible: false,
    };
    const { actions } = renderList({ sessions: [endedEarly, asking, done] });
    const earlyStopRow = screen.getByTestId("session-sidebar-session-ended-early");
    expect(earlyStopRow.title).toContain("Stopped before delivering");
    expect(earlyStopRow.title).toContain("Back from Later");
    expect(screen.getByTestId("session-sidebar-session-done")).toHaveAttribute(
      "data-status",
      "done"
    );

    await user.click(screen.getByTestId("session-row-actions-ended-early"));
    const markSeen = await screen.findByTestId("session-row-mark-seen-ended-early");
    expect(markSeen).toHaveTextContent("Mark seen");
    await user.click(markSeen);
    expect(actions.onMarkSeen).toHaveBeenCalledExactlyOnceWith(endedEarly);

    await user.click(screen.getByTestId("session-row-actions-asking"));
    expect(await screen.findByTestId("session-row-rename-asking")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-mark-seen-asking")).not.toBeInTheDocument();

    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-row-actions-done"));
    expect(await screen.findByTestId("session-row-rename-done")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-mark-seen-done")).not.toBeInTheDocument();
  });
});

// Invariant: both row menus copy the session's CompozyOS ID and its shown title from Copy ▸, and
// the selection menu copies every selected ID, and say so.
describe("SessionList row copy actions", () => {
  it("Should copy the session ID from the … menu and the title from the context menu", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    const success = vi.spyOn(toast, "success");
    renderList();

    await user.click(screen.getByTestId("session-row-actions-running"));
    await openSubmenu(user, await screen.findByTestId("session-row-copy-running"));
    await chooseItem(user, await screen.findByTestId("session-row-copy-id-running"));
    expect(writeText).toHaveBeenLastCalledWith("running");
    await waitFor(() => expect(success).toHaveBeenLastCalledWith("Session ID copied"));

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-stopped"));
    const menu = await screen.findByRole("menu");
    await openSubmenu(user, within(menu).getByRole("menuitem", { name: "Copy" }));
    expect(await screen.findByRole("menuitem", { name: "Copy session ID" })).toBeInTheDocument();
    await chooseItem(user, screen.getByRole("menuitem", { name: "Copy title" }));
    expect(writeText).toHaveBeenLastCalledWith("Stopped work");
    await waitFor(() => expect(success).toHaveBeenLastCalledWith("Title copied"));
  });

  it("Should confirm a Portuguese title copy without translating the session title", async () => {
    const previous = getLocalePreference();
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    const success = vi.spyOn(toast, "success");
    try {
      setLocalePreference("pt-BR");
      renderList();
      fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-stopped"));
      const menu = await screen.findByRole("menu");
      await openSubmenu(user, within(menu).getByRole("menuitem", { name: "Copiar" }));
      await chooseItem(user, await screen.findByRole("menuitem", { name: "Copiar título" }));
      expect(writeText).toHaveBeenLastCalledWith("Stopped work");
      await waitFor(() => expect(success).toHaveBeenLastCalledWith("Título copiado"));
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should copy the session's branch name from Copy ▸", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    const success = vi.spyOn(toast, "success");
    renderList({ sessions: [{ ...sessions[0]!, branch: "feat/session-menus" }] });

    await user.click(screen.getByTestId("session-row-actions-running"));
    await openSubmenu(user, await screen.findByRole("menuitem", { name: "Copy" }));
    await chooseItem(user, await screen.findByRole("menuitem", { name: "Copy branch name" }));
    expect(writeText).toHaveBeenLastCalledWith("feat/session-menus");
    await waitFor(() => expect(success).toHaveBeenLastCalledWith("Branch name copied"));
  });

  // Invariant: row, toolbar and context menus share meaningful batch verbs; single-only
  // actions never leak into the selection. Owner/canonical suite: SessionList menu interaction.
  it.each(["toolbar", "context"])(
    "Should expose row action parity in the %s selection menu",
    async kind => {
      const user = userEvent.setup();
      const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
      const first = { ...sessions[0]!, attention_dismissible: true };
      const child = {
        ...sessions[1]!,
        lineage: {
          ...primarySessionFixture.lineage,
          kind: "provenance",
          parent_session_id: first.id,
          root_session_id: first.id,
        },
      } as SessionPayload;
      const { actions } = renderList({ sessions: [first, child] });
      fireEvent.click(screen.getByTestId(`session-sidebar-session-${first.id}`), { metaKey: true });
      fireEvent.click(screen.getByTestId(`session-sidebar-session-${child.id}`));
      const open = async () => {
        if (kind === "toolbar")
          await user.click(screen.getByTestId("session-sidebar-selection-more"));
        else fireEvent.contextMenu(screen.getByTestId(`session-sidebar-session-${first.id}`));
        return screen.findByRole("menu");
      };
      let menu = await open();
      expect(within(menu).queryByText("Rename session")).not.toBeInTheDocument();
      expect(within(menu).queryByText("Fork session…")).not.toBeInTheDocument();
      expect(within(menu).queryByText("Continue with another agent…")).not.toBeInTheDocument();
      await user.click(within(menu).getByRole("menuitem", { name: /^Mark seen/ }));
      expect(actions.onMarkSeenMany).toHaveBeenCalledWith([first, child]);
      menu = await open();
      await openSubmenu(user, within(menu).getByRole("menuitem", { name: "Move" }));
      await chooseItem(user, await screen.findByRole("menuitem", { name: /^Make top-level/ }));
      expect(actions.onMakeTopLevelMany).toHaveBeenCalledWith([first, child]);
      menu = await open();
      await openSubmenu(user, within(menu).getByRole("menuitem", { name: "Copy" }));
      await chooseItem(user, await screen.findByRole("menuitem", { name: "Copy titles" }));
      expect(writeText).toHaveBeenLastCalledWith("Running work\nStopped work");
    }
  );

  it("Should copy every selected session ID, one per line, from the selection menu", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    const success = vi.spyOn(toast, "success");
    renderList();
    fireEvent.click(screen.getByTestId("session-sidebar-session-running"), { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-other"));
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await openSubmenu(user, await screen.findByTestId("session-sidebar-selection-copy"));
    await chooseItem(user, await screen.findByTestId("session-sidebar-selection-copy-ids"));
    expect(writeText).toHaveBeenLastCalledWith("running\nother");
    await waitFor(() => expect(success).toHaveBeenLastCalledWith("Session IDs copied"));
  });

  it("Should copy every selected session ID from a selected row's context menu", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderList();
    fireEvent.click(screen.getByTestId("session-sidebar-session-running"), { metaKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-other"));
    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-running"));
    const menu = await screen.findByRole("menu");
    await openSubmenu(user, within(menu).getByRole("menuitem", { name: "Copy" }));
    await chooseItem(user, await screen.findByRole("menuitem", { name: "Copy session IDs" }));
    expect(writeText).toHaveBeenLastCalledWith("running\nother");
  });
});

// Invariant: every row, nested children included, names the runtime it is bound to in the
// runtime catalog's display names (wire ids only where the catalog has none), repaints when a
// re-read reports another runtime, shows no mark before the first bind, and adds no tab stop.
describe("SessionList provider marks", () => {
  const runtime = (provider: string, model?: string): SessionPayload["runtime"] => ({
    status: "ready",
    transition: "initial_bind",
    effective: { provider, ...(model ? { model } : {}) },
    selection_revision: 0,
  });
  const row = (id: string, patch: Partial<SessionPayload> = {}): SessionPayload => ({
    ...primarySessionFixture,
    id,
    name: `Session ${id}`,
    archived_at: null,
    state: "active",
    badge: "running",
    ...patch,
  });
  const rowButton = (id: string) => screen.getByTestId(`session-sidebar-session-${id}`);

  it("Should share runtime observers and skip session panels for ordinary rows", () => {
    const items = Array.from({ length: 24 }, (_, index) =>
      row(`ordinary-${index}`, { runtime: runtime("codex", "gpt-6.1-sol") })
    );
    const { queryClient } = renderList({ sessions: items });
    expect(rowButton("ordinary-23")).toBeInTheDocument();
    const cache = queryClient.getQueryCache();
    const subscriptions = (queryKey: readonly unknown[]) =>
      cache.find({ queryKey, exact: true })?.getObserversCount();
    expect(subscriptions(providerListOptions().queryKey)).toBe(1);
    expect(subscriptions(allModelsListOptions({ view: "all", includeStale: true }).queryKey)).toBe(
      1
    );
    expect(cache.findAll({ queryKey: sessionPanelKeys.all })).toHaveLength(0);
  });

  it("names root and nested rows and identifies an unselected runtime", () => {
    renderList({
      sessions: [
        row("root", { runtime: runtime("codex", "gpt-6.1-sol") }),
        row("child", {
          runtime: runtime("claude"),
          lineage: {
            parent_session_id: "root",
            root_session_id: "root",
            spawn_depth: 1,
            auto_stop_on_parent: false,
            notify_creator: true,
            spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
            permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
          },
        }),
        row("unbound", { runtime: { status: "unbound", selection_revision: 0 } }),
      ],
    });

    expect(rowButton("root")).toHaveAccessibleName(/Session root\s*Codex · GPT-6\.1 Sol/);
    const rootMark = screen.getByTestId("session-provider-mark-root");
    expect(rootMark).toHaveAttribute("data-kind", "codex");
    expect(rootMark).toHaveAttribute("aria-hidden", "true");
    expect(
      within(screen.getByTestId("session-sidebar-thread-root")).getByTestId(
        "session-provider-mark-child"
      )
    ).toHaveAttribute("data-kind", "claude");
    expect(rowButton("child")).toHaveAccessibleName(/Session child\s*Claude Code/);
    expect(screen.getByTestId("session-provider-mark-unbound")).toHaveAttribute(
      "data-kind",
      "unknown"
    );
    expect(rowButton("unbound")).toHaveAccessibleName(
      /Session unbound\s*Runtime not selected Frontend Engineer Agent/
    );
  });

  it.each(["released", "detached", "stopped"])(
    "shows the recorded runtime and the next message's selection for %s sessions",
    state => {
      renderList({
        sessions: [
          row(state, {
            state: state === "stopped" ? "stopped" : "active",
            runtime: {
              status: "unbound",
              selection_revision: 1,
              generation: 1,
              last_known: { provider: "codex", model: "gpt-6.1-sol" },
              selected: { provider: "claude" },
            },
          }),
        ],
      });
      expect(screen.getByTestId(`session-provider-mark-${state}`)).toHaveAttribute(
        "data-kind",
        "codex"
      );
      expect(rowButton(state)).toHaveAccessibleName(
        /Codex · GPT-6\.1 Sol, next message: Claude Code Frontend Engineer Agent/
      );
    }
  );

  it("uses the selected runtime before defaults and resolves never-bound defaults in the owner scope", async () => {
    const unbound = row("fresh", {
      workspace_id: "ws",
      profile_name: "marketing",
      runtime: { status: "unbound", selection_revision: 0 },
    });
    const { queryClient } = renderList({
      sessions: [
        unbound,
        row("selected", {
          runtime: {
            status: "unbound",
            selection_revision: 1,
            last_known: { provider: "codex", model: "gpt-5.6-sol" },
            selected: { provider: "claude", model: "claude-opus-5-5" },
          },
        }),
      ],
    });
    void act(() =>
      queryClient.setQueryData(agentsListOptions("ws", "marketing").queryKey, [
        {
          ...primaryAgentFixture,
          name: unbound.agent_name,
          effective_runtime: {
            provider: "codex",
            model: "gpt-6.1-sol",
            sources: { provider: "project_default", model: "provider_default" },
          },
        },
      ])
    );
    await waitFor(() => expect(rowButton("fresh")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol/));
    expect(rowButton("selected")).toHaveAccessibleName(/Claude Code · Claude Opus 5.5/);
  });

  it.each([undefined, "cmp_remote"] as const)(
    "Should keep User defaults and labels separate from the last project on computer %s",
    async computerId => {
      await rehydrateActiveWorkspaceStore();
      setActiveWorkspaceId("ws-project");
      focusUser();
      try {
        const { queryClient, update } = renderList({ sessions: [] });
        const fresh = row("fresh", {
          scope: "user",
          workspace_id: undefined,
          workspace_path: undefined,
          profile_name: "marketing",
          computerId,
          runtime: { status: "unbound", selection_revision: 0 },
        });
        if (computerId) seedRuntimeCatalog(queryClient, computerId);
        const agent = (label: string, provider: string, model: string) => ({
          ...primaryAgentFixture,
          name: fresh.agent_name,
          label,
          effective_runtime: {
            provider,
            model,
            sources: { provider: "project_default", model: "provider_default" },
          },
        });
        queryClient.setQueryData(
          agentsListOptions("ws-project", "marketing", computerId).queryKey,
          [agent("Project agent", "claude", "claude-opus-5-5")]
        );
        queryClient.setQueryData(agentsListOptions(null, "marketing", computerId).queryKey, [
          agent("User agent", "codex", "gpt-6.1-sol"),
        ]);
        update([
          fresh,
          { ...fresh, id: "project", scope: "workspace", workspace_id: "ws-project" },
        ]);
        expect(rowButton("fresh")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol User agent/);
        expect(rowButton("project")).toHaveAccessibleName(
          /Claude Code · Claude Opus 5\.5 Project agent/
        );
      } finally {
        act(() => clearActiveWorkspaceSelection());
      }
    }
  );

  // Invariant: every child retains its runtime and agent, even when they match its root.
  it("shows a child's runtime even when it repeats its root", () => {
    const lineage = (parent: string): SessionPayload["lineage"] => ({
      parent_session_id: parent,
      root_session_id: parent,
      spawn_depth: 1,
      auto_stop_on_parent: false,
      notify_creator: true,
      spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    });
    renderList({
      sessions: [
        row("root", { runtime: runtime("codex", "gpt-6.1-sol") }),
        row("same", { runtime: runtime("codex", "gpt-6.1-sol"), lineage: lineage("root") }),
        row("other", { runtime: runtime("claude"), lineage: lineage("root") }),
        row("model", { runtime: runtime("codex", "gpt-6.1-mini"), lineage: lineage("root") }),
      ],
    });

    expect(screen.getByTestId("session-provider-mark-same")).toHaveAttribute("data-kind", "codex");
    expect(rowButton("same")).toHaveAccessibleName(
      /Session same\s*Codex · GPT-6\.1 Sol Frontend Engineer Agent/
    );
    expect(screen.getByTestId("session-provider-mark-other")).toHaveAttribute(
      "data-kind",
      "claude"
    );
    expect(screen.getByTestId("session-provider-mark-model")).toHaveAttribute("data-kind", "codex");
  });

  // Invariant: the mark answers mouse hover with its runtime and, lifted above the
  // row's stretched target, still navigates to the row when clicked.
  it("opens the runtime tooltip on hover and navigates when the mark is clicked", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList({
      sessions: [row("root", { runtime: runtime("codex", "gpt-6.1-sol") })],
    });

    const mark = screen.getByTestId("session-provider-mark-root");
    expect(screen.queryByText("Codex · GPT-6.1 Sol")).not.toBeInTheDocument();
    await user.hover(mark);
    expect(await screen.findByText("Codex · GPT-6.1 Sol")).toBeInTheDocument();
    await user.click(mark);
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: "root" }));
  });

  // Invariant: the aggregate tags a thread's root with its owner and a child only
  // when the child belongs to another profile.
  it("tags a child with its owner only when it differs from its root's", () => {
    const lineage = (parent: string): SessionPayload["lineage"] => ({
      parent_session_id: parent,
      root_session_id: parent,
      spawn_depth: 1,
      auto_stop_on_parent: false,
      notify_creator: true,
      spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    });
    const owners = {
      default: { id: "default", name: "Personal", archived: false },
      design: { id: "design", name: "Design", archived: false },
    };
    renderList({
      sessions: [
        row("root"),
        row("mine", { lineage: lineage("root") }),
        row("theirs", { lineage: lineage("root"), profile_id: "design" }),
      ],
      view: {
        ...view,
        aggregate: true,
        ownerOf: session => (session.profile_id === "design" ? owners.design : owners.default),
      },
    });

    const tags = within(screen.getByTestId("session-sidebar-thread-root")).getAllByTestId(
      "profile-owner-tag"
    );
    expect(tags.map(tag => tag.getAttribute("aria-label"))).toEqual(["Personal", "Design"]);
  });

  it("keeps the wire ids and the neutral glyph for a runtime the catalog does not name", () => {
    const warn = vi.spyOn(console, "warn");
    renderList({ sessions: [row("custom", { runtime: runtime("acme-agent", "m-1") })] });

    expect(rowButton("custom")).toHaveAccessibleName(/acme-agent · m-1/);
    const mark = screen.getByTestId("session-provider-mark-custom");
    expect(mark).toHaveAttribute("data-kind", "acme-agent");
    expect(mark.querySelector("svg")).not.toBeNull();
    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it("repaints the mark when a re-read reports another runtime", () => {
    const before = row("switched", { runtime: runtime("codex", "gpt-6.1-sol") });
    const { update } = renderList({ sessions: [before] });
    expect(rowButton("switched")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol/);

    update([{ ...before, runtime: runtime("claude", "claude-opus-5-5") }]);

    expect(rowButton("switched")).toHaveAccessibleName(/Claude Code · Claude Opus 5\.5/);
    expect(screen.getByTestId("session-provider-mark-switched")).toHaveAttribute(
      "data-kind",
      "claude"
    );
  });

  // Invariant (#1290): the row names what runs now and, while a saved switch has not reached the
  // runtime, what the next message runs; a live same-provider change repaints without a marker.
  it("shows a pending switch beside the bound runtime until the runtime reports it", async () => {
    const user = userEvent.setup();
    const bound = {
      ...runtime("codex", "gpt-6.1-sol"),
      effective: { provider: "codex", model: "gpt-6.1-sol", reasoning_effort: "xhigh" },
      selection_revision: 2,
    };
    const pending = row("pending", {
      runtime: {
        ...bound,
        selected: { provider: "claude", model: "claude-opus-5-5", reasoning_effort: "medium" },
      },
    });
    const { update } = renderList({ sessions: [pending] });

    const line = rowButton("pending").parentElement!;
    expect(screen.getByTestId("session-provider-mark-pending")).toHaveAttribute(
      "data-kind",
      "codex"
    );
    expect(within(line).getByText("GPT-6.1 Sol xhigh")).toBeInTheDocument();
    expect(within(line).getByText("Claude Opus 5.5 medium")).toBeInTheDocument();
    expect(rowButton("pending")).toHaveAccessibleName(
      /Codex · GPT-6\.1 Sol xhigh, next message: Claude Code · Claude Opus 5\.5 medium/
    );
    await user.hover(screen.getByTestId("session-provider-mark-pending"));
    expect(
      await screen.findByText("Next message: Claude Code · Claude Opus 5.5 medium")
    ).toBeInTheDocument();

    // A cross-provider switch completes once the runtime reports the selected provider.
    update([
      {
        ...pending,
        runtime: {
          ...pending.runtime,
          effective: { provider: "claude", model: "claude-opus-5-5", reasoning_effort: "medium" },
        },
      },
    ]);
    expect(screen.getByTestId("session-provider-mark-pending")).toHaveAttribute(
      "data-kind",
      "claude"
    );
    expect(rowButton("pending")).toHaveAccessibleName(/Claude Code · Claude Opus 5\.5 medium/);
    expect(rowButton("pending")).not.toHaveAccessibleName(/next message/);

    // A same-provider effort change applies live: once the runtime reports it, no marker stays.
    const live = {
      ...bound,
      selection_revision: 3,
      selected: { provider: "codex", model: "gpt-6.1-sol", reasoning_effort: "high" },
    };
    update([{ ...pending, runtime: live }]);
    expect(within(line).queryByText("Claude Opus 5.5 medium")).not.toBeInTheDocument();
    expect(rowButton("pending")).toHaveAccessibleName(/next message: Codex · GPT-6\.1 Sol high/);
    update([
      {
        ...pending,
        runtime: { ...live, effective: { ...live.effective, reasoning_effort: "high" } },
      },
    ]);
    expect(rowButton("pending")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol high/);
    expect(rowButton("pending")).not.toHaveAccessibleName(/next message/);
    expect(within(line).queryByText("→", { exact: false })).not.toBeInTheDocument();
  });

  it("names the speed on both sides of a pending speed-only switch", () => {
    const bound = {
      ...runtime("codex", "gpt-6.1-sol"),
      effective: { provider: "codex", model: "gpt-6.1-sol", reasoning_effort: "xhigh" },
      selected: {
        provider: "codex",
        model: "gpt-6.1-sol",
        reasoning_effort: "xhigh",
        speed: "fast" as const,
      },
      selection_revision: 2,
    };
    renderList({
      sessions: [
        row("fast", { state: "stopped", runtime: bound }),
        row("bare-fast", {
          runtime: {
            ...runtime("claude"),
            effective: { provider: "claude", speed: "fast" },
            selected: { provider: "codex" },
            selection_revision: 2,
          },
        }),
      ],
    });
    const bare = rowButton("bare-fast").parentElement!;
    expect(within(bare).getByText("Claude Code Fast")).toBeInTheDocument();
    expect(within(bare).getByText("Codex")).toBeInTheDocument();

    const line = rowButton("fast").parentElement!;
    expect(within(line).getByText("GPT-6.1 Sol xhigh")).toBeInTheDocument();
    expect(within(line).getByText("GPT-6.1 Sol xhigh Fast")).toBeInTheDocument();
    expect(rowButton("fast")).toHaveAccessibleName(
      /Codex · GPT-6\.1 Sol xhigh, next message: Codex · GPT-6\.1 Sol xhigh Fast/
    );
  });

  it("draws a pending switch from a provider-only runtime and keeps a refused reset pending", () => {
    renderList({
      sessions: [
        row("bare", {
          runtime: {
            ...runtime("claude"),
            selected: { provider: "codex", model: "gpt-6.1-sol" },
            selection_revision: 2,
          },
        }),
        row("refused", {
          runtime: {
            ...runtime("codex", "gpt-6.1-sol"),
            selected: { provider: "codex" },
            failure: "set_config_option refused",
            selection_revision: 2,
          },
        }),
      ],
    });

    const bare = rowButton("bare").parentElement!;
    expect(within(bare).getByText("Claude Code")).toBeInTheDocument();
    expect(within(bare).getByText("GPT-6.1 Sol")).toBeInTheDocument();
    expect(rowButton("refused")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol, next message: Codex /);
  });

  it("announces no switch when a recovery failure leaves an unchanged runtime", () => {
    renderList({
      sessions: [
        row("recovering", {
          runtime: {
            ...runtime("codex", "gpt-6.1-sol"),
            status: "recovering",
            selected: { provider: "codex" },
            failure: "replacement runtime failed to start",
            selection_revision: 2,
          },
        }),
      ],
    });

    expect(rowButton("recovering")).toHaveAccessibleName(/Codex · GPT-6\.1 Sol/);
    expect(rowButton("recovering")).not.toHaveAccessibleName(/next message/);
  });

  it("reveals the runtime on keyboard focus, closes on Escape, and adds no tab stop", async () => {
    const user = userEvent.setup();
    renderList({ sessions: [row("keyed", { runtime: runtime("codex", "gpt-6.1-sol") })] });

    await user.click(screen.getByRole("searchbox", { name: "Search sessions" }));
    while (document.activeElement !== rowButton("keyed")) await user.tab();
    const tooltip = { selector: '[data-slot="tooltip-content"]' };
    expect(await screen.findByText("Codex · GPT-6.1 Sol", tooltip)).toBeInTheDocument();

    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByText("Codex · GPT-6.1 Sol", tooltip)).not.toBeInTheDocument()
    );

    // The next stop is the row's own selection checkbox: the glyph inside the row is not one.
    await user.tab();
    expect(document.activeElement).toBe(
      screen.getByRole("checkbox", { name: "Select Session keyed" })
    );
  });
});

describe("SessionList folders and manual order", () => {
  // Invariant: in a workspace list, folders group root sessions, the (+) menu and
  // context menus reach every layout verb, and drags resolve to the same verbs.
  const folderA = {
    id: "fa",
    name: "Alpha",
    workspace_id: "ws",
    profile_id: "default",
    position: 0,
    session_count: 1,
    created_at: "2026-10-17T00:00:00Z",
    updated_at: "2026-10-17T00:00:00Z",
  };
  const folderB = { ...folderA, id: "fb", name: "Beta", position: 1, session_count: 0 };
  const layoutRows = [
    { ...sessions[0]!, id: "r1", name: "Root one" },
    { ...sessions[1]!, id: "f1", name: "Filed one", folder_id: "fa" },
    { ...sessions[2]!, id: "r2", name: "Root two" },
  ];
  function fakeLayout(overrides: Partial<NonNullable<SessionListViewModel["layout"]>> = {}) {
    return {
      folders: [folderA, folderB],
      createFolder: vi.fn(async () => folderA),
      renameFolder: vi.fn(async () => undefined),
      deleteFolder: vi.fn(async () => undefined),
      moveFolder: vi.fn(),
      reorderFolders: vi.fn(),
      moveSession: vi.fn(),
      moveSessions: vi.fn(async () => undefined),
      reorderSessions: vi.fn(),
      ...overrides,
    };
  }
  function renderLayout(sort: SessionListViewModel["sort"] = "manual") {
    const layout = fakeLayout();
    const onNewSession = vi.fn();
    renderList({ sessions: layoutRows, view: { ...view, sort, layout }, onNewSession });
    return { layout, onNewSession };
  }

  // Invariant (#1923): the plain and folder bodies each mark their one scroll container, the
  // element whose scroll the session window rail resumes after a session switch remounts it.
  it.each(["plain", "folder"] as const)(
    "Should mark the %s list's one scroll container for the rail",
    body => {
      if (body === "plain") renderList({});
      else renderLayout();
      const rowId =
        body === "plain"
          ? `session-sidebar-session-${sessions[0]!.id}`
          : "session-sidebar-session-f1";
      const scroll = document.querySelectorAll("[data-session-list-scroll]");
      expect(scroll).toHaveLength(1);
      expect(scroll[0]).toContainElement(screen.getByTestId(rowId));
    }
  );

  // Invariant: a catalog refresh renders the rows that changed and leaves the others asleep, while
  // the handlers that the list keeps for them still reach the latest ones of its owners.
  it.each(["plain", "folder"] as const)(
    "Should render only the changed row when a refresh moves it in a %s list",
    body => {
      const before = fakeLayout();
      const after = fakeLayout();
      const viewWith = (layout: typeof before) =>
        body === "folder" ? { ...view, layout } : { ...view };
      const { onSelect, update } = renderList({ sessions: layoutRows, view: viewWith(before) });
      const [rootOne, filedOne, rootTwo] = layoutRows;
      const refresh = shareCatalogData(
        { sessions: layoutRows },
        { sessions: structuredClone([{ ...rootTwo!, name: "Renamed two" }, rootOne!, filedOne!]) }
      ) as { sessions: SessionPayload[] };

      renderedRows.length = 0;
      update(refresh.sessions, viewWith(after));
      expect(screen.getByText("Renamed two")).toBeInTheDocument();
      expect([...new Set(renderedRows)]).toEqual(["r2"]);

      fireEvent.click(screen.getByTestId("session-sidebar-session-r1"));
      expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: "r1" }));
      if (body === "plain") return;
      const header = screen.getByTestId("session-sidebar-folder-fb-header");
      fireEvent.dragStart(rowContainer("r1"));
      fireEvent.dragOver(header);
      fireEvent.drop(header);
      expect(after.moveSession).toHaveBeenCalledWith("r1", "fb");
      expect(before.moveSession).not.toHaveBeenCalled();
    }
  );

  // BR-11: folders and manual order live in one (workspace, profile) pair; a list
  // spanning pairs has no layout, so filed sessions render as plain rows.
  it("Should render filed sessions as plain rows where no single pair owns the list", async () => {
    const rows = [
      { ...layoutRows[0]!, profile_id: "default" },
      { ...layoutRows[1]!, profile_id: "other", profile_name: "other" },
    ];
    renderList({ sessions: rows, view: { ...view, aggregate: true, scopeLabel: null } });
    expect(screen.queryByTestId("session-sidebar-folder-fa")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-root")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-f1")).toBeVisible();
    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-f1"));
    // No folder layout and nothing else to move: the menu has no Move ▸ at all.
    const menu = await screen.findByRole("menu");
    expect(within(menu).queryByRole("menuitem", { name: "Move" })).not.toBeInTheDocument();
  });

  // Invariant: stale aggregate rows cannot navigate while a replacement search is in flight.
  it.each([true, false])(
    "Should gate aggregate selection while placeholder is %s",
    async placeholder => {
      const rows = [{ ...layoutRows[0]!, profile_id: "default", profile_name: "default" }];
      const { onSelect } = renderList({
        sessions: rows,
        view: {
          ...view,
          aggregate: true,
          catalog: sessionListCatalogFixture({ sessions: rows, placeholder, paging: placeholder }),
        },
      });
      const row = screen.getByTestId("session-sidebar-session-r1");
      await userEvent.setup().click(row);
      expect(onSelect).toHaveBeenCalledTimes(placeholder ? 0 : 1);
      if (placeholder) expect(row.closest("[aria-busy]")).toHaveAttribute("aria-busy", "true");
      else expect(row.closest("[aria-busy]")).toBeNull();
    }
  );

  it("Should select mixed-profile rows together in the aggregate", async () => {
    const rows = [
      { ...layoutRows[0]!, profile_id: "default" },
      { ...layoutRows[1]!, profile_id: "new-profile" },
    ];
    renderList({ sessions: rows, view: { ...view, aggregate: true } });
    const user = userEvent.setup();
    await user.click(screen.getByRole("checkbox", { name: "Select Root one" }));
    await user.click(screen.getByTestId("session-sidebar-session-f1"));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
  });

  // Invariant: where no single pair owns the list, New folder stays visible but
  // disabled with the reason, instead of silently missing.
  it("Should show New folder disabled with its reason in a flat aggregate", async () => {
    const user = userEvent.setup();
    const reason = "Folders live inside one project and profile. Group by project to add one.";
    renderList({
      sessions: [{ ...layoutRows[0]!, profile_id: "default" }],
      view: { ...view, aggregate: true, scopeLabel: null, newFolderUnavailable: reason },
    });
    await user.click(screen.getByTestId("session-sidebar-new"));
    const item = await screen.findByTestId("session-sidebar-new-folder");
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("session-sidebar-new-folder-unavailable")).toHaveTextContent(reason);
  });

  it("Should explain an aggregate empty search", async () => {
    const rows = [{ ...layoutRows[0]!, profile_id: "default" }];
    renderList({ sessions: rows, view: { ...view, aggregate: true, scopeLabel: null } });
    await userEvent
      .setup()
      .type(screen.getByRole("searchbox", { name: "Search sessions" }), "unmatched query");
    expect(screen.getByText("No sessions match “unmatched query”")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-session-r1")).not.toBeInTheDocument();
  });

  it("Should turn (+) into a New session / New folder menu and create a named folder", async () => {
    const user = userEvent.setup();
    const { layout, onNewSession } = renderLayout();
    await user.click(screen.getByTestId("session-sidebar-new"));
    const items = await screen.findAllByRole("menuitem");
    expect(items.map(item => item.textContent)).toEqual([
      "New session",
      "New folder",
      "Add always-on agentStays here and checks in on its own",
    ]);
    await user.click(screen.getByRole("menuitem", { name: "New session" }));
    expect(onNewSession).toHaveBeenCalledWith();
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());

    await user.click(screen.getByTestId("session-sidebar-new"));
    await user.click(await screen.findByRole("menuitem", { name: "New folder" }));
    await user.type(await screen.findByTestId("session-folder-name"), "  Research  ");
    await user.click(screen.getByTestId("session-folder-name-confirm"));
    expect(layout.createFolder).toHaveBeenCalledWith("Research");
  });

  it("Should group foldered sessions, count them, collapse, and start a session inside", async () => {
    const user = userEvent.setup();
    const { onNewSession } = renderLayout("created");
    const alpha = screen.getByTestId("session-sidebar-folder-fa");
    expect(within(alpha).getByTestId("session-sidebar-session-f1")).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-folder-fa-count")).toHaveTextContent("1");
    expect(screen.getByTestId("session-sidebar-folder-fb-count")).toHaveTextContent("0");
    const root = screen.getByTestId("session-sidebar-root");
    expect(
      within(root)
        .getAllByTestId(/^session-sidebar-session-/)
        .map(row => row.dataset.testid)
    ).toEqual(["session-sidebar-session-r1", "session-sidebar-session-r2"]);

    await user.click(screen.getByTestId("session-sidebar-folder-fb-new-session"));
    expect(onNewSession).toHaveBeenCalledWith({ folderId: "fb" });

    await user.click(screen.getByTestId("session-sidebar-folder-fa-toggle"));
    expect(screen.queryByTestId("session-sidebar-session-f1")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-folder-fa-toggle")).toHaveAttribute(
      "aria-expanded",
      "false"
    );
    await user.click(screen.getByTestId("session-sidebar-folder-fa-toggle"));
    expect(screen.getByTestId("session-sidebar-session-f1")).toBeInTheDocument();
  });

  // Invariant (#1926): a collapsed folder shows its members' running work in the leading
  // column, where the chevron sits at rest; an open folder shows its rows instead.
  it("Should lead a collapsed folder with its running signal", async () => {
    const user = userEvent.setup();
    const rows = layoutRows.map(session => ({
      ...session,
      state: "active" as const,
      badge: session.id === "f1" ? ("running" as const) : ("done" as const),
    }));
    renderList({ sessions: rows, view: { ...view, sort: "manual", layout: fakeLayout() } });
    const alpha = screen.getByTestId("session-sidebar-folder-fa-toggle");
    const working = { name: "1 session working" };
    expect(within(alpha).queryByRole("img", working)).not.toBeInTheDocument();

    await user.click(alpha);
    expect(alpha).toHaveAttribute("aria-expanded", "false");
    expect(
      within(alpha.firstElementChild as HTMLElement).getByRole("img", working)
    ).toBeInTheDocument();
    // Keyboard focus brings the chevron back; the running name stays announced on the toggle.
    act(() => alpha.focus());
    expect(alpha).toHaveFocus();
    expect(alpha).toHaveAccessibleName(/1 session working/);
    const beta = screen.getByTestId("session-sidebar-folder-fb-toggle");
    await user.click(beta);
    expect(within(beta).queryByRole("img")).not.toBeInTheDocument();

    // Folds persist across mounts. Expanding the folder returns the signal to its row.
    await user.click(beta);
    await user.click(alpha);
    expect(alpha).toHaveAttribute("aria-expanded", "true");
    expect(within(alpha).queryByRole("img", working)).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-f1")).toBeInTheDocument();
  });

  // Invariant (#1926): a collapsed paged folder loads its count only, so its leading
  // running glyph comes from the daemon's working count, not from rows it never loads.
  it("Should lead a collapsed paged folder with the daemon's working count", () => {
    const roots = layoutRows.filter(row => !row.folder_id);
    const countOnly = (total: number, working: number) => ({
      ...sessionListCatalogFixture({ total, working }),
      countOnly: true,
      showNavigation: false,
    });
    renderList({
      sessions: roots,
      view: {
        ...view,
        sort: "manual",
        layout: fakeLayout(),
        partitions: new Map([
          [
            "@root",
            {
              ...sessionListCatalogFixture({ sessions: roots, total: roots.length, working: 0 }),
              countOnly: false,
              showNavigation: false,
            },
          ],
          ["fa", countOnly(3, 2)],
          ["fb", countOnly(1, 0)],
        ]),
        folderOf: new Map(roots.map(row => [row.id, null])),
      },
    });

    const alpha = screen.getByTestId("session-sidebar-folder-fa-toggle");
    expect(alpha).toHaveAttribute("aria-expanded", "false");
    expect(
      within(alpha.firstElementChild as HTMLElement).getByRole("img", {
        name: "2 sessions working",
      })
    ).toBeInTheDocument();
    const beta = screen.getByTestId("session-sidebar-folder-fb-toggle");
    expect(beta).toHaveAttribute("aria-expanded", "false");
    expect(within(beta).queryByRole("img")).not.toBeInTheDocument();
  });

  // Invariant: "no match" comes from server totals, never loaded rows. A match in a collapsed
  // folder (its partition reads a count only) keeps the folder that reveals it.
  it("Should keep a collapsed folder that holds the only match out of the Filter empty state", () => {
    const page = (total: number, countOnly: boolean) => ({
      ...sessionListCatalogFixture({ total }),
      countOnly,
      showNavigation: false,
    });
    renderList({
      sessions: [],
      view: {
        ...view,
        filtering: true,
        sort: "manual",
        layout: fakeLayout(),
        partitions: new Map([
          ["@root", page(0, false)],
          ["fa", page(1, true)],
        ]),
        folderOf: new Map(),
      },
    });

    expect(screen.queryByTestId("session-sidebar-filter-empty")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-folder-fa-toggle")).toBeInTheDocument();
  });

  // Invariant (#1926): a collapsed folder's leading column follows the rows' precedence,
  // needs you over running, named for both, as project folders and groups do.
  it("Should lead a collapsed folder with needs-you over running, named for both", async () => {
    const user = userEvent.setup();
    const rows = [
      ...layoutRows.map(session => ({
        ...session,
        state: "active" as const,
        badge: session.id === "f1" ? ("running" as const) : ("done" as const),
      })),
      {
        ...layoutRows[1]!,
        id: "f2",
        name: "Filed two",
        state: "active" as const,
        badge: "waiting-for-input" as const,
      },
    ];
    renderList({ sessions: rows, view: { ...view, sort: "manual", layout: fakeLayout() } });
    const alpha = screen.getByTestId("session-sidebar-folder-fa-toggle");

    expect(alpha).toHaveAttribute("aria-expanded", "true");
    await user.click(alpha);
    expect(alpha).toHaveAttribute("aria-expanded", "false");
    const leading = alpha.firstElementChild as HTMLElement;
    const both = within(leading).getByRole("img", { name: "1 needs you, 1 session working" });
    expect(leading.querySelector("[data-slot='session-folder-needs-you']")).toContainElement(both);

    await user.click(alpha);
    expect(alpha).toHaveAttribute("aria-expanded", "true");
    expect(both).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-f2")).toBeInTheDocument();
  });

  // Invariant (#1926): a collapsed paged folder takes its needs-you glyph from the daemon's
  // needs-you count, since it never loads the rows that need you.
  it("Should lead a collapsed paged folder with the daemon's needs-you count", () => {
    const roots = layoutRows.filter(row => !row.folder_id);
    renderList({
      sessions: roots,
      view: {
        ...view,
        sort: "manual",
        layout: fakeLayout(),
        partitions: new Map([
          [
            "@root",
            {
              ...sessionListCatalogFixture({ sessions: roots, total: roots.length, working: 0 }),
              countOnly: false,
              showNavigation: false,
            },
          ],
          [
            "fa",
            {
              ...sessionListCatalogFixture({ total: 3, working: 0, needsYou: 2 }),
              countOnly: true,
              showNavigation: false,
            },
          ],
        ]),
        folderOf: new Map(roots.map(row => [row.id, null])),
      },
    });

    const alpha = screen.getByTestId("session-sidebar-folder-fa-toggle");
    expect(alpha).toHaveAttribute("aria-expanded", "false");
    expect(
      within(alpha.firstElementChild as HTMLElement).getByRole("img", { name: "2 need you" })
    ).toBeInTheDocument();
  });

  // Invariant: a header toggle takes tree disclosure keys — ArrowLeft collapses,
  // ArrowRight expands, each a no-op in its own state — and is a session-walk stop.
  it("Should collapse and expand a folder from its header with the arrow keys", async () => {
    const user = userEvent.setup();
    renderLayout("created");
    const toggle = screen.getByTestId("session-sidebar-folder-fa-toggle");
    expect(toggle).toHaveAttribute("data-sidebar-stop", "folder");
    toggle.focus();

    await user.keyboard("{ArrowRight}");
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    await user.keyboard("{ArrowLeft}");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId("session-sidebar-session-f1")).not.toBeInTheDocument();
    await user.keyboard("{ArrowLeft}");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.keyboard("{ArrowRight}");
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("session-sidebar-session-f1")).toHaveAttribute(
      "data-sidebar-stop",
      "session"
    );
  });

  // Invariant: right-click and `…` carry the row's verbs plus folder moves and Move up/down
  // under Move ▸, one tree on both entry points.
  it.each(["context", "dropdown"])(
    "Should offer the row actions plus folder moves and Move up/down from the %s menu",
    async host => {
      const user = userEvent.setup();
      const { layout } = renderLayout();
      const prefix = host === "context" ? "session-row-menu" : "session-row";
      const open = async (id: string) => {
        if (host === "context")
          fireEvent.contextMenu(screen.getByTestId(`session-sidebar-session-${id}`));
        else await user.click(screen.getByTestId(`session-row-actions-${id}`));
        return screen.findByRole("menu");
      };
      const menu = await open("f1");
      expect(within(menu).getByRole("menuitem", { name: "Rename session" })).toBeInTheDocument();
      expect(within(menu).getByRole("menuitem", { name: "Delete session" })).toBeInTheDocument();
      await openSubmenu(user, within(menu).getByTestId(`${prefix}-move-f1`));
      expect(await screen.findByTestId(`${prefix}-move-f1-fa`)).toHaveAttribute(
        "aria-disabled",
        "true"
      );
      await chooseItem(user, screen.getByRole("menuitem", { name: "Remove from folder" }));
      expect(layout.moveSession).toHaveBeenCalledWith("f1", null);

      const rootMenu = await open("r1");
      await openSubmenu(user, within(rootMenu).getByTestId(`${prefix}-move-r1`));
      expect(await screen.findByTestId(`${prefix}-up-r1`)).toHaveAttribute("aria-disabled", "true");
      await chooseItem(user, screen.getByTestId(`${prefix}-down-r1`));
      expect(layout.reorderSessions).toHaveBeenCalledWith(null, ["r2", "r1"]);
    }
  );

  it("Should say the folders failed to load and retry from the list", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    renderList({
      sessions: layoutRows,
      view: { ...view, sort: "manual", layoutError: { retry } },
    });
    expect(screen.getByText("Couldn’t load folders.")).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-root")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  // A reorder pins the listed rows ahead of every omitted member, so it needs the
  // whole container on screen.
  it.each([
    ["while more sessions remain unloaded", { hasMore: true }, {}],
    ["while a worktree narrows the list", {}, { worktreeId: "wt-1" }],
  ])("Should keep manual reorder off %s", async (_case, page, narrowed) => {
    const layout = fakeLayout();
    const catalog: NonNullable<SessionListViewModel["catalog"]> = {
      sessions: layoutRows,
      facets: undefined,
      total: undefined,
      working: undefined,
      needsYou: undefined,
      loading: false,
      placeholder: false,
      loadingMore: false,
      failed: false,
      loadMoreFailed: false,
      hasMore: false,
      paging: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
      ...page,
    };
    renderList({
      sessions: layoutRows,
      view: { ...view, sort: "manual", layout, catalog, ...narrowed },
    });
    const user = userEvent.setup();
    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-r1"));
    const menu = await screen.findByRole("menu");
    await user.click(within(menu).getByRole("menuitem", { name: "Move" }));
    expect(await screen.findByRole("menuitemradio", { name: "Beta" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Move up" })).not.toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Move down" })).not.toBeInTheDocument();

    const row = (id: string) => screen.getByTestId(`session-sidebar-session-${id}`).parentElement!;
    fireEvent.dragStart(row("r1"));
    fireEvent.dragOver(row("r2"));
    fireEvent.drop(row("r2"));
    expect(layout.reorderSessions).not.toHaveBeenCalled();
  });

  // Invariant (#1724): the root zone holding a folder list's rows never shrinks in its scroll
  // column. Its `min-h-6` (an empty root stays droppable) replaces the flex item's content
  // minimum, so without `shrink-0` a long page squeezed the zone and its rows spilled under the
  // paging row that follows it. jsdom has no layout, so the class is the guard; the
  // ArchivedPaged contract story shows the rendered geometry.
  it("Should keep the folder list's root zone from shrinking above the Load more row", () => {
    renderList({
      sessions: layoutRows,
      view: {
        ...view,
        shelf: "archive",
        layout: fakeLayout(),
        catalog: sessionListCatalogFixture({ sessions: layoutRows, hasMore: true }),
      },
    });
    const root = screen.getByTestId("session-sidebar-root");
    // Structure only: the Load more footer is the root zone's next sibling in the scroll column.
    expect(root.nextElementSibling).toContainElement(
      screen.getByRole("button", { name: "Load more" })
    );
    expect(root).toHaveClass("shrink-0");
  });

  it("Should open the row menu from the keyboard and move a session into a folder", async () => {
    // A keyboard-opened menu is driven by keys; the pointer check would only see its guard layer.
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const { layout } = renderLayout("created");
    screen.getByTestId("session-sidebar-session-r2").focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    const menu = await screen.findByRole("menu");
    expect(within(menu).queryByRole("menuitem", { name: "Move up" })).not.toBeInTheDocument();
    within(menu).getByRole("menuitem", { name: "Move" }).focus();
    await user.keyboard("{ArrowRight}");
    // Folders are a set of choices: each is announced as a radio item.
    const beta = await screen.findByRole("menuitemradio", { name: "Beta" });
    await waitFor(() =>
      expect(beta.closest('[role="menu"]')).toContainElement(document.activeElement as HTMLElement)
    );
    beta.focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(layout.moveSession).toHaveBeenCalledWith("r2", "fb"));
  });

  it("Should rename and delete a folder from its header menu", async () => {
    const user = userEvent.setup();
    const { layout } = renderLayout();
    fireEvent.contextMenu(screen.getByTestId("session-sidebar-folder-fa-toggle"));
    const menu = await screen.findByRole("menu");
    expect(
      within(menu)
        .getAllByRole("menuitem")
        .map(item => item.textContent)
    ).toEqual([
      "New session in folder",
      "Rename folder…",
      "Move folder up",
      "Move folder down",
      "Delete folder…",
    ]);
    await user.click(within(menu).getByRole("menuitem", { name: "Delete folder…" }));
    expect(await screen.findByText("Delete folder?")).toBeInTheDocument();
    expect(
      screen.getByText("Sessions in this folder move back to the list. No sessions are deleted.")
    ).toBeInTheDocument();
    await user.click(screen.getByTestId("session-folder-delete-confirm"));
    expect(layout.deleteFolder).toHaveBeenCalledWith("fa");

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-folder-fb-toggle"));
    await user.click(await screen.findByRole("menuitem", { name: "Rename folder…" }));
    const input = await screen.findByTestId("session-folder-name");
    await user.clear(input);
    await user.type(input, "Gamma");
    await user.click(screen.getByTestId("session-folder-name-confirm"));
    expect(layout.renameFolder).toHaveBeenCalledWith("fb", "Gamma");
  });

  function rowContainer(id: string) {
    return screen.getByTestId(`session-sidebar-session-${id}`).parentElement!;
  }

  // jsdom reports zero-size boxes, so every pointer lands on the target's lower half ("after").
  it("Should reorder root rows by drag in Manual sort with a drop indicator", () => {
    const { layout } = renderLayout();
    fireEvent.dragStart(rowContainer("r1"));
    expect(rowContainer("r1")).toHaveAttribute("data-dragging", "true");
    fireEvent.dragOver(rowContainer("r2"));
    expect(screen.getByTestId("session-sidebar-drop-after-r2")).toBeInTheDocument();
    fireEvent.drop(rowContainer("r2"));
    expect(layout.reorderSessions).toHaveBeenCalledWith(null, ["r2", "r1"]);
    expect(screen.queryByTestId("session-sidebar-drop-after-r2")).not.toBeInTheDocument();
  });

  // Invariant (computer-distribution D7): a remote subagent is a root of this computer, so Manual
  // sort orders it by menu and by drag. A subagent with a parent here has no position of its own.
  it("Should order a subagent whose parent runs on another computer in Manual sort", async () => {
    const user = userEvent.setup();
    const reorderSessions = vi.fn();
    const layout = fakeLayout({ reorderSessions });
    const far = remoteRootSession();
    const near = remoteRootSession({
      id: "near",
      name: "Near work",
      lineage: { ...far.lineage!, parent_session_id: "gone", root_session_id: "gone" },
      started_by: undefined,
    });
    renderList({
      sessions: [layoutRows[0]!, far, near],
      view: { ...view, sort: "manual", layout },
    });

    await user.click(screen.getByTestId("session-row-actions-far"));
    await openSubmenu(user, await screen.findByTestId("session-row-move-far"));
    await chooseItem(user, await screen.findByTestId("session-row-up-far"));
    expect(reorderSessions).toHaveBeenCalledExactlyOnceWith(null, ["far", "r1"]);

    reorderSessions.mockClear();
    fireEvent.dragStart(rowContainer("r1"));
    fireEvent.dragOver(rowContainer("far"));
    fireEvent.drop(rowContainer("far"));
    expect(reorderSessions).toHaveBeenCalledExactlyOnceWith(null, ["far", "r1"]);

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-near"));
    expect(await screen.findByRole("menu")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-menu-up-near")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-row-menu-move-near")).not.toBeInTheDocument();
  });

  it("Should move by drag into a folder and back out under any sort, but not reorder", () => {
    const { layout } = renderLayout("created");
    fireEvent.dragStart(rowContainer("r1"));
    fireEvent.dragOver(rowContainer("r2"));
    expect(screen.queryByTestId("session-sidebar-drop-after-r2")).not.toBeInTheDocument();
    const header = screen.getByTestId("session-sidebar-folder-fb-header");
    fireEvent.dragOver(header);
    expect(header).toHaveAttribute("data-drop", "into");
    fireEvent.drop(header);
    expect(layout.moveSession).toHaveBeenCalledWith("r1", "fb");

    fireEvent.dragStart(rowContainer("f1"));
    fireEvent.dragOver(screen.getByTestId("session-sidebar-root"));
    fireEvent.drop(screen.getByTestId("session-sidebar-root"));
    expect(layout.moveSession).toHaveBeenCalledWith("f1", null);
    expect(layout.reorderSessions).not.toHaveBeenCalled();
  });

  // Invariant: dropping a top-level row onto another row (its middle while rows
  // reorder, anywhere otherwise) adopts it as that row's child; a session that
  // already has a parent never offers the drop.
  it("Should adopt a top-level session by dropping it onto another row", () => {
    const onAdopt = vi.fn();
    const rows = [
      ...layoutRows.map(session => ({ ...session, lineage: undefined })),
      {
        ...layoutRows[0]!,
        id: "r3",
        name: "Has parent",
        lineage: { ...layoutRows[0]!.lineage!, parent_session_id: "elsewhere", kind: "provenance" },
      },
    ] as SessionPayload[];
    renderList({
      sessions: rows,
      view: { ...view, sort: "created", layout: fakeLayout() },
      actions: { onAdopt },
    });
    fireEvent.dragStart(rowContainer("r1"));
    fireEvent.dragOver(rowContainer("r2"));
    expect(rowContainer("r2")).toHaveAttribute("data-drop", "into");
    fireEvent.drop(rowContainer("r2"));
    expect(onAdopt).toHaveBeenCalledWith(
      expect.objectContaining({ id: "r1" }),
      expect.objectContaining({ id: "r2" })
    );
    expect(rowContainer("r2")).not.toHaveAttribute("data-drop");

    fireEvent.dragStart(rowContainer("r3"));
    fireEvent.dragOver(rowContainer("r2"));
    expect(rowContainer("r2")).not.toHaveAttribute("data-drop");
    fireEvent.drop(rowContainer("r2"));
    expect(onAdopt).toHaveBeenCalledTimes(1);
  });

  // Owning layer: session list interaction. Nesting is independent of folder layout;
  // nested user rows remain destinations, and keyboard and drag use the same adopt action.
  it.each([false, true])("Should nest onto a child with folder layout %s", withLayout => {
    const onAdopt = vi.fn();
    const parent = { ...layoutRows[0]!, lineage: undefined };
    const source = { ...layoutRows[1]!, lineage: undefined };
    const child = {
      ...layoutRows[2]!,
      id: "nest-child",
      name: "Nested destination",
      lineage: {
        ...layoutRows[0]!.lineage!,
        parent_session_id: parent.id,
        root_session_id: parent.id,
        spawn_depth: 1,
        kind: "provenance",
      },
    } as SessionPayload;
    renderList({
      sessions: [parent, source, child],
      view: { ...view, sort: "manual", layout: withLayout ? fakeLayout() : undefined },
      actions: { onAdopt },
    });
    fireEvent.dragStart(rowContainer(source.id));
    fireEvent.dragOver(rowContainer(child.id));
    expect(rowContainer(child.id)).toHaveAttribute("data-drop", "into");
    fireEvent.drop(rowContainer(child.id));
    expect(onAdopt).toHaveBeenCalledWith(source, child);
    // An ancestor cannot move beneath its own child.
    fireEvent.dragStart(rowContainer(parent.id));
    fireEvent.dragOver(rowContainer(child.id));
    expect(rowContainer(child.id)).not.toHaveAttribute("data-drop");
  });

  // Invariant: Move under… opens the shell's parent picker for the row's session; it is
  // offered on unarchived user sessions of hosts that can move lineage, and the picker
  // explains a continued or forked session's refusal instead of the menu hiding it.
  it("Should open the parent picker from the keyboard row menu", async () => {
    const user = userEvent.setup();
    const source = { ...layoutRows[0]!, lineage: undefined };
    const continued = {
      ...layoutRows[1]!,
      id: "continued",
      name: "Continued",
      lineage: { ...layoutRows[0]!.lineage!, parent_session_id: source.id, kind: "continue" },
    } as SessionPayload;
    renderList({ sessions: [source, continued], actions: { onAdopt: vi.fn() } });
    screen.getByTestId(`session-row-actions-${source.id}`).focus();
    await user.keyboard("{Enter}");
    // Move under… sits in Move ▸: open it from the keyboard.
    await openSubmenu(user, await screen.findByTestId(`session-row-move-${source.id}`));
    await chooseItem(user, await screen.findByTestId(`session-row-move-under-${source.id}`));
    expect(sessionParentPickerStore.getSnapshot().context.sessionId).toBe(source.id);
    sessionParentPickerStore.trigger.closed();

    await user.click(screen.getByTestId(`session-row-actions-${continued.id}`));
    await openSubmenu(user, await screen.findByTestId(`session-row-move-${continued.id}`));
    await chooseItem(user, await screen.findByTestId(`session-row-move-under-${continued.id}`));
    expect(sessionParentPickerStore.getSnapshot().context.sessionId).toBe(continued.id);
    sessionParentPickerStore.trigger.closed();
  });

  it("Should leave Move under out where the host cannot move lineage", async () => {
    const user = userEvent.setup();
    const source = { ...layoutRows[0]!, lineage: undefined };
    renderList({ sessions: [source] });
    await user.click(screen.getByTestId(`session-row-actions-${source.id}`));
    await screen.findByRole("menu");
    expect(screen.queryByTestId(`session-row-move-under-${source.id}`)).not.toBeInTheDocument();
  });

  it("Should offer Make top-level only on a nested provenance child", async () => {
    const user = userEvent.setup();
    const onMakeTopLevel = vi.fn();
    const parent = { ...layoutRows[0]!, lineage: undefined };
    const child = {
      ...layoutRows[2]!,
      id: "c-prov",
      name: "Nested child",
      lineage: {
        ...layoutRows[0]!.lineage!,
        parent_session_id: parent.id,
        root_session_id: parent.id,
        spawn_depth: 1,
        kind: "provenance",
      },
    } as SessionPayload;
    renderList({ sessions: [parent, child], actions: { onMakeTopLevel } });

    await user.click(screen.getByTestId("session-row-actions-r1"));
    expect(await screen.findByTestId("session-row-delete-r1")).toBeInTheDocument();
    // A top-level row has nothing to move here: no Move ▸, so no Make top-level.
    expect(screen.queryByTestId("session-row-move-r1")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-row-actions-c-prov"));
    await openSubmenu(user, await screen.findByTestId("session-row-move-c-prov"));
    await chooseItem(user, await screen.findByTestId("session-row-make-top-level-c-prov"));
    expect(onMakeTopLevel).toHaveBeenCalledWith(expect.objectContaining({ id: "c-prov" }));
  });

  it("Should offer Take over only on a stopped spawned worker", async () => {
    const user = userEvent.setup();
    const onMakeTopLevel = vi.fn();
    const parent = { ...layoutRows[0]!, lineage: undefined };
    const spawned = (id: string, overrides: Partial<SessionPayload>) =>
      ({
        ...layoutRows[2]!,
        id,
        name: id,
        type: "spawned",
        state: "stopped",
        lineage: {
          ...layoutRows[0]!.lineage!,
          parent_session_id: parent.id,
          root_session_id: parent.id,
          spawn_depth: 1,
          spawn_role: "worker",
          kind: "spawn",
        },
        ...overrides,
      }) as SessionPayload;
    const stoppedWorker = spawned("w-stopped", {});
    const runningWorker = spawned("w-running", { state: "active" });
    const subagent = spawned("w-subagent", {
      lineage: { ...stoppedWorker.lineage!, spawn_role: "subagent" },
    });
    renderList({
      sessions: [parent, stoppedWorker, runningWorker, subagent],
      actions: { onMakeTopLevel },
    });

    for (const id of ["w-running", "w-subagent"]) {
      await user.click(screen.getByTestId(`session-row-actions-${id}`));
      expect(await screen.findByTestId(`session-row-delete-${id}`)).toBeInTheDocument();
      // Take over is the only Move ▸ verb these rows could have: none, so no Move ▸.
      expect(screen.queryByTestId(`session-row-move-${id}`)).not.toBeInTheDocument();
      await user.keyboard("{Escape}");
    }
    await user.click(screen.getByTestId("session-row-actions-w-stopped"));
    expect(screen.queryByTestId("session-row-rename-w-stopped")).not.toBeInTheDocument();
    await openSubmenu(user, await screen.findByTestId("session-row-move-w-stopped"));
    await chooseItem(user, await screen.findByTestId("session-row-take-over-w-stopped"));
    expect(onMakeTopLevel).toHaveBeenCalledWith(expect.objectContaining({ id: "w-stopped" }));
  });

  // Invariant: a selection moves into a folder or the root through the bar's
  // Move ▸ Folder group or by dragging a selected row, as one layout write of
  // its thread roots in on-screen order; success ends the selection, a refusal
  // keeps it, and a selection that cannot move says why.
  const rowNames: Record<string, string> = {
    r1: "Root one",
    r2: "Root two",
    f1: "Filed one",
    c1: "Child one",
  };
  /** Enters selection with the first row's checkbox, then toggles the rest by click. */
  async function selectRows(...ids: string[]) {
    // Submenus open on top of their parent menu, whose guard layer the pointer check would hit.
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const [first, ...rest] = ids;
    await user.click(screen.getByRole("checkbox", { name: `Select ${rowNames[first!]}` }));
    for (const id of rest) await user.click(screen.getByTestId(`session-sidebar-session-${id}`));
    return user;
  }
  /**
   * Opens the selection bar's More menu and, from the keyboard, its Move
   * submenu; resolves once focus sits inside the submenu.
   */
  async function openMoveMenu(user: MenuUser) {
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await openSubmenu(user, await screen.findByTestId("session-sidebar-selection-move"));
  }
  /** Activates one submenu target from the keyboard, as the row menu suite does. */
  async function chooseMoveTarget(
    user: MenuUser,
    name: string,
    role: "menuitem" | "menuitemradio" = "menuitemradio"
  ) {
    await chooseItem(user, await screen.findByRole(role, { name }));
  }

  it("Should move the selection to a folder from the selection menu and end the selection", async () => {
    const { layout } = renderLayout("created");
    const user = await selectRows("r1", "f1");
    await openMoveMenu(user);
    const items = await screen.findAllByTestId(/^session-sidebar-selection-move-/);
    expect(items.map(item => item.textContent)).toEqual([
      "Alpha",
      "Beta",
      "Remove from folder",
      "New folder…",
    ]);
    await chooseMoveTarget(user, "Beta");

    await waitFor(() => expect(layout.moveSessions).toHaveBeenCalledWith(["f1", "r1"], "fb"));
    await waitFor(() =>
      expect(screen.queryByTestId("session-sidebar-selection-bar")).not.toBeInTheDocument()
    );
  });

  it("Should skip targets that change nothing and keep the selection when the move is refused", async () => {
    let refuse: (error: Error) => void = () => undefined;
    const layout = fakeLayout({
      moveSessions: vi.fn(
        () =>
          new Promise<void>((_resolve, reject) => {
            refuse = reject;
          })
      ),
    });
    renderList({ sessions: layoutRows, view: { ...view, layout } });
    const user = await selectRows("f1");
    await openMoveMenu(user);
    // The selection's shared folder is the current choice, so moving there is disabled.
    const alpha = await screen.findByRole("menuitemradio", { name: "Alpha" });
    expect(alpha).toHaveAttribute("aria-disabled", "true");
    expect(alpha).toBeChecked();
    await chooseMoveTarget(user, "Remove from folder", "menuitem");

    expect(layout.moveSessions).toHaveBeenCalledWith(["f1"], null);
    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-selection-more")).toBeDisabled()
    );
    await act(async () => refuse(new Error("layout changed concurrently")));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    expect(screen.getByTestId("session-sidebar-selection-more")).toBeEnabled();
  });

  it("Should create a folder around the selection and move it in", async () => {
    const { layout } = renderLayout("created");
    const user = await selectRows("r1", "r2");
    await openMoveMenu(user);
    await chooseMoveTarget(user, "New folder…", "menuitem");
    expect(await screen.findByText("The 2 sessions you selected move into it.")).toBeVisible();
    await user.type(screen.getByTestId("session-folder-name"), "Launch");
    await user.click(screen.getByRole("button", { name: "Create and move" }));

    expect(layout.createFolder).toHaveBeenCalledWith("Launch");
    await waitFor(() => expect(layout.moveSessions).toHaveBeenCalledWith(["r1", "r2"], "fa"));
    await waitFor(() =>
      expect(screen.queryByTestId("session-folder-name-dialog")).not.toBeInTheDocument()
    );
    expect(screen.queryByTestId("session-sidebar-selection-bar")).not.toBeInTheDocument();
  });

  // Invariant: the selection's Move under offers the unselected sessions a selected one can move
  // under, counts the selected sessions that can, and moves the selection under the chosen one.
  it("Should move the selection under a listed session from Move ▸ Move under", async () => {
    // Only a top-level session moves under another: these rows carry no parent lineage.
    const { actions } = renderList({
      sessions: layoutRows.map(row => ({ ...row, lineage: undefined })),
      view: { ...view, layout: fakeLayout() },
    });
    const user = await selectRows("r1", "f1");
    await openMoveMenu(user);
    const moveUnder = await screen.findByTestId("session-sidebar-selection-move-under");
    expect(moveUnder).toHaveTextContent("2 sessions");
    await openSubmenu(user, moveUnder);
    expect(screen.queryByTestId("session-sidebar-selection-move-under-r1")).not.toBeInTheDocument();
    await chooseItem(user, await screen.findByTestId("session-sidebar-selection-move-under-r2"));
    expect(actions.onMoveUnderMany).toHaveBeenCalledWith(
      [expect.objectContaining({ id: "r1" }), expect.objectContaining({ id: "f1" })],
      expect.objectContaining({ id: "r2" })
    );
  });

  it("Should say a selection of child rows moves with its parent", async () => {
    const child = {
      ...layoutRows[2]!,
      id: "c1",
      name: "Child one",
      lineage: {
        parent_session_id: "r1",
        root_session_id: "r1",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };
    const layout = fakeLayout();
    renderList({ sessions: [...layoutRows, child], view: { ...view, layout } });
    const user = await selectRows("c1");
    await openMoveMenu(user);

    // The reason takes focus, so keyboard and screen reader users hear it.
    expect(
      await screen.findByRole("menuitem", { name: "Child sessions move with their parent." })
    ).toHaveFocus();
    expect(screen.queryByRole("menuitemradio", { name: "Beta" })).not.toBeInTheDocument();
  });

  it("Should drag the selection onto a folder, and drag an unselected row alone", async () => {
    const { layout } = renderLayout("created");
    await selectRows("r1");
    fireEvent.dragStart(rowContainer("r2"));
    fireEvent.drop(screen.getByTestId("session-sidebar-folder-fb-header"));
    expect(layout.moveSession).toHaveBeenCalledWith("r2", "fb");
    expect(layout.moveSessions).not.toHaveBeenCalled();

    fireEvent.dragStart(rowContainer("r1"));
    expect(rowContainer("r1")).toHaveAttribute("data-dragging", "true");
    // Rows never take a dragged selection, so it lands on the folder around them.
    fireEvent.dragOver(rowContainer("f1"));
    expect(screen.getByTestId("session-sidebar-folder-fa-header")).toHaveAttribute(
      "data-drop",
      "into"
    );
    fireEvent.drop(rowContainer("f1"));
    await waitFor(() => expect(layout.moveSessions).toHaveBeenCalledWith(["r1"], "fa"));
    expect(layout.reorderSessions).not.toHaveBeenCalled();
  });

  it.each([
    ["another bulk operation starts", "busy"],
    ["a carried session leaves the list", "pruned"],
  ])("Should refuse a selection drop once %s mid-drag", async (_case, change) => {
    const layout = fakeLayout();
    const layoutView = { ...view, sort: "created" as const, layout };
    const { actions, update } = renderList({ sessions: layoutRows, view: layoutView });
    await selectRows("r1", "r2");
    fireEvent.dragStart(rowContainer("r1"));
    if (change === "busy") {
      (actions as { pendingAction: string | null }).pendingAction = "stop";
      update(layoutRows, layoutView);
    } else {
      update(
        layoutRows.filter(row => row.id !== "r2"),
        layoutView
      );
    }

    fireEvent.dragOver(screen.getByTestId("session-sidebar-folder-fb"));
    expect(screen.getByTestId("session-sidebar-folder-fb-header")).not.toHaveAttribute("data-drop");
    fireEvent.drop(screen.getByTestId("session-sidebar-folder-fb"));
    expect(layout.moveSessions).not.toHaveBeenCalled();
  });

  it("Should take a dragged selection back to the root, writing only its filed sessions", async () => {
    const { layout } = renderLayout("created");
    await selectRows("r2", "f1");
    fireEvent.dragStart(rowContainer("f1"));
    expect(rowContainer("r2")).toHaveAttribute("data-dragging", "true");
    fireEvent.dragOver(screen.getByTestId("session-sidebar-folder-fa"));
    expect(screen.getByTestId("session-sidebar-folder-fa-header")).toHaveAttribute(
      "data-drop",
      "into"
    );
    fireEvent.drop(screen.getByTestId("session-sidebar-root"));
    await waitFor(() => expect(layout.moveSessions).toHaveBeenCalledWith(["f1"], null));
  });

  it("Should reorder folders by dragging one header onto another", () => {
    const { layout } = renderLayout("created");
    fireEvent.dragStart(screen.getByTestId("session-sidebar-folder-fa-header"));
    fireEvent.dragOver(screen.getByTestId("session-sidebar-folder-fb-header"));
    expect(screen.getByTestId("session-sidebar-folder-fb-header")).toHaveAttribute(
      "data-drop",
      "after"
    );
    fireEvent.drop(screen.getByTestId("session-sidebar-folder-fb-header"));
    expect(layout.reorderFolders).toHaveBeenCalledWith(["fb", "fa"]);
  });
});

// Invariants (ADR-004): under All projects one flat query lists every row with its project
// (W-08); Group by renders facets-driven groups that read and page their own rows, read-only,
// and a collapsed header still signals needs-you (W-09); one failed group retries in place while
// a failed flat list states one list-level Retry (W-24); manual order is served only to a group
// whose own query is one pair (W-12). Session catalog I/O is the mocked boundary.
describe("SessionList breadth and Group by", () => {
  const NAMES = new Map([
    ["ws-alpha", "Alpha"],
    ["ws-beta", "Beta"],
  ]);
  const WORKSPACES = [
    { id: "ws-alpha", name: "Alpha" },
    { id: "ws-beta", name: "Beta" },
  ];
  const lineage = (parent: string) => ({
    parent_session_id: parent,
    root_session_id: parent,
    spawn_depth: 1,
    auto_stop_on_parent: false,
    notify_creator: false,
    spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
    permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
  });
  const row = (id: string, workspaceId: string, patch: Partial<SessionPayload> = {}) =>
    ({
      ...primarySessionFixture,
      id,
      name: `Session ${id}`,
      archived_at: null,
      state: "active",
      badge: "running",
      workspace_id: workspaceId,
      profile_id: "default",
      profile_name: "default",
      ...patch,
    }) as SessionPayload;
  const facet = (all: number, needsYou = 0) => ({
    terminal_approvals: 0,
    instances_needing_attention: 0,
    all,
    working: 0,
    needs_you: needsYou,
    finished: 0,
    idle: all - needsYou,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  });
  const ROWS = [
    row("a1", "ws-alpha"),
    row("a2", "ws-alpha", { profile_id: "p-work", profile_name: "work" }),
    row("b1", "ws-beta"),
    row("u1", ""),
  ];
  const PROFILES = [
    { id: "default", name: "default", color: "", icon: "", emoji: "", archived_at: null },
    { id: "p-work", name: "work", color: "", icon: "", emoji: "", archived_at: null },
  ];
  const FOLDER = {
    id: "fold-new",
    name: "",
    workspace_id: "ws-alpha",
    profile_id: "p-work",
    position: 0,
    session_count: 0,
    created_at: "2026-10-22T00:00:00Z",
    updated_at: "2026-10-22T00:00:00Z",
  };
  /** Facets the daemon would count for one read: its scope and lens narrow the rows. */
  function facetsFor(url: URL) {
    const selector = url.searchParams.get("workspace_id");
    const profile = url.searchParams.get("profile");
    const rows = ROWS.filter(
      session =>
        (!selector || session.workspace_id === (selector === "@user" ? "" : selector)) &&
        (!profile || session.profile_name === profile)
    );
    const count = (match: (session: SessionPayload) => boolean) => facet(rows.filter(match).length);
    return {
      facets: count(() => true),
      by_workspace: [...new Set(rows.map(session => session.workspace_id))].map(id => ({
        workspace_id: id,
        facets: count(session => session.workspace_id === id),
      })),
      by_profile: [...new Set(rows.map(session => session.profile_id))].map(id => ({
        profile_id: id,
        facets: count(session => session.profile_id === id),
      })),
    };
  }
  const badgeOf = (session: SessionPayload) => workspaceBadgeIdentity(session.workspace_id, NAMES);
  const projectGroups = () =>
    projectSessionGroups(
      {
        by_workspace: [
          { workspace_id: "ws-alpha", facets: facet(1) },
          { workspace_id: "ws-beta", facets: facet(4, 2) },
          { workspace_id: "", facets: facet(1) },
        ],
      },
      { workspaces: WORKSPACES, lens: { profile: "default" } },
      "en"
    );
  const grouped = (overrides: Partial<SessionListViewModel> = {}) =>
    sessionListViewFixture({
      ...view,
      storedGroupBy: "project",
      groupBy: "project",
      groupByOptions: ["none", "project"],
      groupFilters: { limit: 100 },
      badgeOf,
      groups: projectGroups(),
      ...overrides,
    });

  const failing = new Set<string>();
  /** Session folders the daemon lists, by the workspace id in the request path. */
  const listedFolders = new Map<string, unknown[]>();
  let fetcher: MockInstance<typeof globalThis.fetch>;
  beforeEach(() => {
    failing.clear();
    listedFolders.clear();
    fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL((input as Request).url);
      const json = (body: unknown, status = 200) =>
        new Response(JSON.stringify(body), {
          status,
          headers: { "content-type": "application/json" },
        });
      if (url.pathname.endsWith("/session-folders")) {
        if ((input as Request).method === "POST") {
          const body = (await (input as Request).json()) as { name: string };
          return json({ folder: { ...FOLDER, name: body.name } }, 201);
        }
        const workspaceId = url.pathname.split("/").at(-2) ?? "";
        return json({ folders: listedFolders.get(workspaceId) ?? [] });
      }
      if (url.pathname === "/api/profiles") return json(PROFILES);
      if (url.pathname === "/api/workspaces") {
        return json({
          workspaces: WORKSPACES.map(workspace => ({
            ...workspace,
            root_dir: `/projects/${workspace.id}`,
            archived_at: null,
          })),
        });
      }
      if (url.pathname === "/api/sessions/facets") return json(facetsFor(url));
      if (url.pathname === "/c/cmp_remote/api/workspaces/ws-alpha/sessions/a1/move") {
        return json({ folders: listedFolders.get("ws-alpha") ?? [] });
      }
      if (url.pathname !== "/api/sessions" && url.pathname !== "/c/cmp_remote/api/sessions") {
        return json({ error: "not found" }, 404);
      }
      const selector = url.searchParams.get("workspace_id");
      if (selector && failing.has(selector)) return json({ error: "unreachable" }, 503);
      const profile = url.searchParams.get("profile");
      const folder = url.searchParams.get("folder");
      const listed = ROWS.filter(
        session =>
          (!selector || session.workspace_id === (selector === "@user" ? "" : selector)) &&
          (!profile || session.profile_name === profile) &&
          (!folder || folder === "@root" || session.folder_id === folder)
      );
      return json({ sessions: listed, page: { has_more: false, limit: 100 } });
    });
  });
  afterEach(() => fetcher.mockRestore());

  function catalogReads() {
    return fetcher.mock.calls
      .map(([input]) => new URL((input as Request).url))
      .filter(url => url.pathname === "/api/sessions");
  }

  it("W-08: Should list All projects flat, naming each row's project before its agent", () => {
    const child = row("a1-child", "ws-alpha", { lineage: lineage("a1") });
    const { update } = renderList({
      sessions: [ROWS[0]!, child, ROWS[3]!],
      view: { ...view, badgeOf },
    });

    const alpha = screen.getByTestId("session-row-project-a1");
    expect(alpha).toHaveTextContent("Alpha");
    expect(screen.getByTestId("session-row-project-u1")).toHaveTextContent("User");
    expect(
      alpha.compareDocumentPosition(screen.getByTestId("session-provider-mark-a1")) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    // A child in its root's project repeats nothing.
    expect(screen.queryByTestId("session-row-project-a1-child")).not.toBeInTheDocument();
    expect(catalogReads()).toEqual([]);

    // A focused project names no project on its rows.
    update([ROWS[0]!, child, ROWS[3]!], view);
    expect(screen.queryByTestId("session-row-project-a1")).not.toBeInTheDocument();
  });

  // #952: Sort and Group by are two explicit controls; Group by exists only where a grouping applies.
  it("Should offer Group by in View options only where a grouping applies", async () => {
    const user = userEvent.setup();
    const setGroupBy = vi.fn();
    const flat = renderList({ view: { ...view, groupByOptions: ["none"], setGroupBy } });
    expect(screen.queryByRole("button", { name: /^(Sort|Group) by/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByRole("menuitemradio", { name: "Created" })).toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-group-by-none")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    flat.update(sessions, { ...view, groupByOptions: ["none", "project"], setGroupBy });
    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByTestId("session-sidebar-group-by-none")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.queryByTestId("session-sidebar-group-by-profile")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-sidebar-group-by-project"));
    expect(setGroupBy).toHaveBeenCalledWith("project");
  });

  // #1924 (T-09): View options archives the list's stopped threads in its own scope.
  it.each([
    {
      name: "Archive stopped in all projects",
      scope: { allProjects: true },
      body: { all_workspaces: true, dry_run: false },
    },
    {
      name: "Archive stopped",
      scope: { focusedWorkspaceId: "ws-alpha" },
      body: { workspace_id: "ws-alpha", dry_run: false },
    },
  ])("Should offer $name in View options for the list's scope", async ({ name, scope, body }) => {
    const user = userEvent.setup();
    let answer!: (response: Response) => void;
    const reads = globalThis.fetch;
    // The run is held open so the item reads as in flight; every other read answers as before.
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input, init) =>
        new URL((input as Request).url).pathname === "/api/sessions/archive-stopped"
          ? new Promise(resolve => (answer = resolve))
          : reads(input, init)
      )
    );
    try {
      renderList({ view: { ...view, ...scope } });
      await user.click(screen.getByRole("button", { name: "View options" }));
      await user.click(await screen.findByRole("menuitem", { name }));

      const sent = await waitFor(() => {
        const request = vi
          .mocked(globalThis.fetch)
          .mock.calls.map(([input]) => input as Request)
          .find(input => new URL(input.url).pathname === "/api/sessions/archive-stopped");
        expect(request).toBeDefined();
        return request!;
      });
      expect(new URL(sent.url).search).toBe("?profile=default");
      expect(sent.method).toBe("POST");
      expect(await sent.clone().json()).toEqual(body);
      await user.click(screen.getByRole("button", { name: "View options" }));
      expect(await screen.findByRole("menuitem", { name })).toHaveAttribute(
        "aria-disabled",
        "true"
      );
      answer(Response.json({ archived: [], skip_counts: {}, failures: [] }));
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it.each<{ case: string; patch: Partial<SessionListViewModel> }>([
    { case: "the archive shelf", patch: { allProjects: true, shelf: "archive" } },
    { case: "All profiles", patch: { allProjects: true, aggregate: true, scopeLabel: null } },
    { case: "the User scope", patch: { allProjects: false, focusedWorkspaceId: "@user" } },
  ])("Should not offer Archive stopped on $case", async ({ patch }) => {
    const user = userEvent.setup();
    renderList({ view: { ...view, ...patch } });
    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByRole("menuitemradio", { name: "Created" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /^Archive stopped/ })).not.toBeInTheDocument();
  });

  // #1846: the toolbar's fold control is a menu; its name and checked item say the current depth.
  it.each([
    { foldAll: null, name: "Expand or collapse", checked: "nothing", pick: "Expand groups" },
    { foldAll: "groups", name: "Groups expanded", checked: "Expand groups", pick: "Expand all" },
    { foldAll: "expanded", name: "All expanded", checked: "Expand all", pick: "Collapse all" },
    { foldAll: "collapsed", name: "All collapsed", checked: "Collapse all", pick: "Expand groups" },
  ] as const)(
    "Should mark $checked and offer every depth while foldAll is $foldAll",
    async ({ foldAll, name, checked, pick }) => {
      const user = userEvent.setup();
      const setFoldAll = vi.fn();
      renderList({ view: { ...view, foldAll, setFoldAll } });
      await user.click(screen.getByRole("button", { name }));
      const items = await screen.findAllByRole("menuitemradio");
      expect(items.map(item => item.textContent)).toEqual([
        "Expand groups",
        "Expand all",
        "Collapse all",
      ]);
      expect(
        items.filter(item => item.getAttribute("aria-checked") === "true").map(i => i.textContent)
      ).toEqual(checked === "nothing" ? [] : [checked]);
      await user.click(screen.getByRole("menuitemradio", { name: pick }));
      expect(setFoldAll).toHaveBeenCalledWith(
        { "Expand groups": "groups", "Expand all": "expanded", "Collapse all": "collapsed" }[pick]
      );
    }
  );

  // #1846: the fold menu works from the keyboard alone.
  it("Should open the fold menu with Enter or Space, move with arrows, pick with Enter and close on Escape", async () => {
    const user = userEvent.setup();
    const setFoldAll = vi.fn();
    renderList({ view: { ...view, foldAll: "collapsed", setFoldAll } });
    const trigger = screen.getByRole("button", { name: "All collapsed" });
    act(() => trigger.focus());
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("menu")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(setFoldAll).not.toHaveBeenCalled();

    await user.keyboard(" ");
    await screen.findByRole("menu");
    await waitFor(() =>
      expect(screen.getByRole("menuitemradio", { name: "Expand groups" })).toHaveFocus()
    );
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitemradio", { name: "Expand all" })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(setFoldAll).toHaveBeenCalledWith("expanded");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  // The filter belongs to the board: the List has no such control, and showing children marks
  // the trigger because hiding them is the default.
  it.each([
    { hideChildren: true, marked: false, next: false },
    { hideChildren: false, marked: true, next: true },
  ])(
    "Should offer Hide child sessions where a surface filters them (hide: $hideChildren)",
    async ({ hideChildren, marked, next }) => {
      const user = userEvent.setup();
      const onHideChildrenChange = vi.fn();
      render(
        <SessionViewOptionsMenu
          groupBy="none"
          groupByOptions={["none"]}
          hideChildren={hideChildren}
          onGroupByChange={vi.fn()}
          onHideChildrenChange={onHideChildrenChange}
          onShowEmptyProjectsChange={vi.fn()}
          onSortChange={vi.fn()}
          showEmptyProjects={false}
          sort="created"
          testId="board"
        />
      );
      const trigger = screen.getByRole("button", { name: "View options" });
      expect(trigger.classList.contains("text-brand-strong")).toBe(marked);
      await user.click(trigger);
      const filter = await screen.findByRole("menuitemcheckbox", { name: "Hide child sessions" });
      expect(filter).toHaveAttribute("aria-checked", String(hideChildren));
      await user.click(filter);
      expect(onHideChildrenChange).toHaveBeenCalledWith(next);
    }
  );

  // #1486: project grouping is the default where the breadth offers it, so only a grouping that
  // differs from the default for the current options marks the trigger.
  it.each([
    { groupByOptions: ["none", "project"], groupBy: "project", marked: false },
    { groupByOptions: ["none", "project"], groupBy: "none", marked: true },
    { groupByOptions: ["none", "profile"], groupBy: "profile", marked: true },
    { groupByOptions: ["none"], groupBy: "none", marked: false },
  ] as const)(
    "Should mark the trigger for $groupBy grouping only when it differs from the default ($groupByOptions)",
    ({ groupByOptions, groupBy, marked }) => {
      render(
        <SessionViewOptionsMenu
          groupBy={groupBy}
          groupByOptions={groupByOptions}
          onGroupByChange={vi.fn()}
          onShowEmptyProjectsChange={vi.fn()}
          onSortChange={vi.fn()}
          showEmptyProjects={false}
          sort="created"
          testId="session-sidebar"
        />
      );
      const trigger = screen.getByRole("button", { name: "View options" });
      expect(trigger.classList.contains("text-brand-strong")).toBe(marked);
    }
  );

  it("Should leave Hide child sessions out of the List's View options", async () => {
    const user = userEvent.setup();
    renderList({ view });
    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByRole("menuitemradio", { name: "Created" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitemcheckbox", { name: "Hide child sessions" })).toBeNull();
  });

  // #1355: automation runs stay out of the list until the Filter shows them. The toggle left View
  // options for the Filter, whose trigger and chips say it applies.
  it("Should offer Automation runs in the Filter, not in View options", async () => {
    const user = userEvent.setup();
    const setListFilters = vi.fn();
    const listFilters = { ...DEFAULT_SESSION_LIST_FILTERS, automation: true };
    renderList({ view: { ...view, listFilters, setListFilters } });

    const trigger = screen.getByRole("button", { name: "Filter, 1 applied" });
    expect(trigger.classList.contains("text-brand-strong")).toBe(true);
    const chips = screen.getByTestId("session-sidebar-filter-chips");
    expect(chips).toHaveTextContent("Automation runs");

    await user.click(within(chips).getByRole("button", { name: "Clear" }));
    expect(setListFilters).toHaveBeenCalledWith(DEFAULT_SESSION_LIST_FILTERS);

    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByRole("menuitemradio", { name: "Created" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitemcheckbox", { name: /automation runs/i })).toBeNull();
  });

  it("Should show no chips and a quiet Filter trigger while no filter applies", () => {
    renderList({ view });
    expect(screen.getByRole("button", { name: "Filter" })).not.toHaveClass("text-brand-strong");
    expect(screen.queryByTestId("session-sidebar-filter-chips")).not.toBeInTheDocument();
  });

  it("Should offer Clear filters when the applied filters match no session", async () => {
    const user = userEvent.setup();
    const setListFilters = vi.fn();
    const listFilters = {
      ...DEFAULT_SESSION_LIST_FILTERS,
      type: { match: "is" as const, values: ["subagent"] },
    };
    renderList({
      sessions: [],
      view: {
        ...view,
        listFilters,
        setListFilters,
        filtering: true,
        catalog: sessionListCatalogFixture({ total: 0 }),
      },
    });

    const empty = await screen.findByTestId("session-sidebar-filter-empty");
    expect(empty).toHaveTextContent("No sessions match these filters");
    await user.click(within(empty).getByRole("button", { name: "Clear filters" }));
    expect(setListFilters).toHaveBeenCalledWith(DEFAULT_SESSION_LIST_FILTERS);
  });

  // Invariant: a list over remote computers claims "no match" only once every computer in view
  // answered zero; a computer still connecting or failed never reads as zero.
  // CodeRabbit round 1: on the Pinned and Always-on shelves the header counts every computer in view
  // from its served totals, and shows no count until each answers or while a text narrows the list.
  it("Should count every computer in view in the header on the Pinned and Always-on shelves", () => {
    const source = (read: string, all?: number) =>
      ({
        read,
        facets: all === undefined ? undefined : { facets: { all } },
      }) as unknown as ComputerSessionsSource;
    const multi = (sources: ComputerSessionsSource[]) =>
      ({ multiComputerVisible: true, computerSources: { sources } }) as unknown as Parameters<
        typeof sessionListHeaderCount
      >[4]["multi"];
    const pinnedShelf = { ...view, shelf: "pinned" as const };
    const local = buildSessionListThreads([sessions[0]!], "");

    const both = { multi: multi([source("ok", 1), source("ok", 2)]), scoped: null };
    expect(sessionListHeaderCount(pinnedShelf, undefined, local, "", both)).toBe(3);
    const loading = { multi: multi([source("ok", 1), source("connecting")]), scoped: null };
    expect(sessionListHeaderCount(pinnedShelf, undefined, local, "", loading)).toBeNull();
    expect(sessionListHeaderCount(pinnedShelf, undefined, local, "launch", both)).toBeNull();
    const scoped = { multi: null, scoped: source("ok", 4) };
    expect(sessionListHeaderCount(pinnedShelf, undefined, local, "", scoped)).toBe(4);
    // One local computer, or the active list, counts the rows it shows.
    expect(
      sessionListHeaderCount(pinnedShelf, undefined, local, "", { multi: null, scoped: null })
    ).toBe(1);
    expect(sessionListHeaderCount(view, undefined, local, "", both)).toBe(1);
    expect(sessionListHeaderCount({ ...view, shelf: "archive" }, undefined, local, "", both)).toBe(
      1
    );
  });

  // CodeRabbit round 3: under a label Group by the list's catalog is a one-row head read, so the
  // header never counts its loaded rows nor sums the sections.
  it("Should count a label-grouped Pinned shelf from its head total and show no Always-on count", () => {
    const labelView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };
    const head = sessionListCatalogFixture({ sessions: [sessions[0]!], total: 3 });
    const local = buildSessionListThreads([sessions[0]!], "");
    const alone = { multi: null, scoped: null };
    const pinnedShelf = { ...view, shelf: "pinned" as const, labelView, catalog: head };

    expect(sessionListHeaderCount(pinnedShelf, undefined, local, "", alone)).toBe(3);
    const loading = { ...pinnedShelf, catalog: { ...head, loading: true } };
    expect(sessionListHeaderCount(loading, undefined, local, "", alone)).toBeNull();
    expect(
      sessionListHeaderCount({ ...pinnedShelf, shelf: "always_on" }, undefined, local, "", alone)
    ).toBeNull();
    // Without a label Group by the shelf counts the rows it lists.
    expect(
      sessionListHeaderCount({ ...pinnedShelf, labelView: undefined }, undefined, local, "", alone)
    ).toBe(1);
  });

  // CodeRabbit full review: a collapsed folder partition keeps its total but lists no rows, so the
  // shelf header counts the partitions' totals and never changes when a folder opens.
  it("Should count a foldered Pinned shelf from its partitions' totals, folded or not", () => {
    const part = (total: number, overrides = {}) => ({
      ...sessionListCatalogFixture({ total, ...overrides }),
      countOnly: false,
      showNavigation: false,
    });
    const alone = { multi: null, scoped: null };
    const shelf = (partitions: Map<string, ReturnType<typeof part>>) => ({
      ...view,
      shelf: "pinned" as const,
      partitions,
    });
    const shown = buildSessionListThreads([sessions[0]!], "");

    // The open root lists its row; the folded Releases folder lists none and holds 2.
    const folded = new Map([
      ["root", part(1)],
      ["sf-releases", part(2, { countOnly: true })],
    ]);
    expect(sessionListHeaderCount(shelf(folded), undefined, shown, "", alone)).toBe(3);
    const loading = new Map([...folded, ["sf-releases", part(2, { loading: true })]]);
    expect(sessionListHeaderCount(shelf(loading), undefined, shown, "", alone)).toBeNull();
    // The active list keeps counting what it shows.
    expect(
      sessionListHeaderCount({ ...shelf(folded), shelf: "active" }, undefined, shown, "", alone)
    ).toBe(1);
    // Always-on counts its partitions too, unless a label filter makes them page threads, which
    // fold nested mains the shelf lists as rows of their own.
    const alwaysOn = { ...shelf(folded), shelf: "always_on" as const };
    expect(sessionListHeaderCount(alwaysOn, undefined, shown, "", alone)).toBe(3);
    const urgent = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-urgent" };
    const filtered = {
      ...alwaysOn,
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [urgent] },
    };
    expect(sessionListHeaderCount(filtered, undefined, shown, "", alone)).toBeNull();
  });

  it("Should count every computer in view before the Filter claims no match", () => {
    const source = (read: string, all?: number) =>
      ({
        read,
        facets: all === undefined ? undefined : { facets: { all } },
      }) as unknown as ComputerSessionsSource;
    const multi = (sources: ComputerSessionsSource[]) =>
      ({ multiComputerVisible: true, computerSources: { sources } }) as unknown as Parameters<
        typeof listMatchCount
      >[2];

    expect(listMatchCount(view, undefined, multi([source("ok", 0), source("ok", 0)]), null)).toBe(
      0
    );
    expect(listMatchCount(view, undefined, multi([source("ok", 0), source("ok", 2)]), null)).toBe(
      2
    );
    expect(
      listMatchCount(view, undefined, multi([source("ok", 0), source("connecting")]), null)
    ).toBeUndefined();
    expect(listMatchCount(view, undefined, null, source("ok", 0))).toBe(0);
    expect(listMatchCount(view, undefined, null, source("failed", 0))).toBeUndefined();
  });

  // Invariant: the local list claims "no match" only from reads that answered the current
  // filters. A previous search's rows and a pin read still loading or failed never read as zero.
  it("Should wait for the current reads before the local Filter claims no match", () => {
    const pins = (patch: Partial<NonNullable<SessionListViewModel["pinned"]>> = {}) => ({
      sessions: [],
      loading: false,
      failed: false,
      more: false,
      retry: () => undefined,
      ...patch,
    });
    const local = (catalog: Partial<NonNullable<SessionListViewModel["catalog"]>>) => ({
      ...view,
      groupBy: "none" as const,
      partitions: undefined,
      catalog: sessionListCatalogFixture({ total: 0, ...catalog }),
    });

    expect(listMatchCount(local({}), pins(), null, null)).toBe(0);
    expect(listMatchCount(local({ placeholder: true }), pins(), null, null)).toBeUndefined();
    expect(listMatchCount(local({}), pins({ loading: true }), null, null)).toBeUndefined();
    expect(listMatchCount(local({}), pins({ failed: true }), null, null)).toBeUndefined();
  });

  // The archive reads whole threads: a parent that is not archived holds its archived children as
  // a quiet context row, and the thread starts folded. A Filter opens the threads it matched into.
  it.each([
    { case: "the archive", patch: { shelf: "archive" }, open: false, note: "Not archived" },
    { case: "a filtered list", patch: { filtering: true }, open: true, note: null },
  ] as const)("Should show a context parent in $case", ({ patch, open, note }) => {
    const parent = { ...row("parent", "ws-alpha"), listContext: true as const };
    const child = row("child", "ws-alpha", {
      lineage: lineage("parent"),
      archived_at: "2026-12-01T00:00:00Z",
      state: "stopped",
    });
    renderList({ sessions: [parent, child], view: { ...view, ...patch } });

    const parentRow = screen.getByTestId("session-sidebar-session-parent");
    expect(parentRow.closest("[data-slot=session-list-row]")).toHaveClass("opacity-70");
    if (note) expect(parentRow).toHaveTextContent(note);
    expect(screen.getByTestId("session-sidebar-thread-toggle-parent")).toHaveAttribute(
      "aria-expanded",
      String(open)
    );
    if (open) expect(screen.getByTestId("session-sidebar-session-child")).toBeVisible();
    else expect(screen.queryByTestId("session-sidebar-session-child")).not.toBeInTheDocument();
  });

  // #1085: "Show empty projects" belongs to project grouping and reports the operator's choice.
  it.each([
    { checked: false, next: true },
    { checked: true, next: false },
  ])(
    "Should offer Show empty projects only while grouped by project (checked: $checked)",
    async ({ checked, next }) => {
      // The first menu's close leaves its pointer lock for a frame; the reopen does not wait on it.
      const user = userEvent.setup({ pointerEventsCheck: 0 });
      const setShowEmptyProjects = vi.fn();
      const list = renderList({
        sessions: [],
        view: grouped({ showEmptyProjects: checked, setShowEmptyProjects }),
      });
      await user.click(screen.getByRole("button", { name: "View options" }));
      const toggle = await screen.findByRole("menuitemcheckbox", { name: "Show empty projects" });
      expect(toggle).toHaveAttribute("aria-checked", String(checked));
      await user.click(toggle);
      expect(setShowEmptyProjects).toHaveBeenCalledWith(next);
      await user.keyboard("{Escape}");

      list.update(
        [],
        grouped({ groupBy: "none", storedGroupBy: "none", groups: [], setShowEmptyProjects })
      );
      await user.click(screen.getByRole("button", { name: "View options" }));
      expect(await screen.findByRole("menuitemradio", { name: "Project" })).toBeInTheDocument();
      expect(screen.queryByRole("menuitemcheckbox", { name: "Show empty projects" })).toBeNull();
    }
  );

  // #1085: an empty project skips its page but keeps its session folders, so a folder made
  // from its + shows at once.
  it("Should keep an empty project's session folders while skipping its page", async () => {
    listedFolders.set("ws-gamma", [
      {
        ...FOLDER,
        id: "fold-ideas",
        name: "Ideas",
        workspace_id: "ws-gamma",
        profile_id: "default",
      },
    ]);
    const empty = projectSessionGroup(
      "ws-gamma",
      { all: 0, working: 0, needs_you: 0 },
      { workspaces: [{ id: "ws-gamma", name: "Gamma" }], lens: { profile: "default" } },
      "en"
    );
    renderList({ sessions: [], view: grouped({ groups: [empty], showEmptyProjects: true }) });

    expect(await screen.findByText("Ideas")).toBeVisible();
    expect(catalogReads().map(url => url.searchParams.get("workspace_id"))).not.toContain(
      "ws-gamma"
    );
  });

  // #1085: a project whose sessions all left the view drops its cached rows: its page read
  // stops refreshing at a zero count, so those rows could be archived or deleted.
  it("Should drop a project's cached rows once its count reaches zero", async () => {
    const alpha = (total: number) =>
      projectSessionGroup(
        "ws-alpha",
        { all: total, working: 0, needs_you: 0 },
        { workspaces: WORKSPACES, lens: { profile: "default" } },
        "en"
      );
    const list = renderList({ sessions: [], view: grouped({ groups: [alpha(1)] }) });
    expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();

    list.update([], grouped({ groups: [alpha(0)], showEmptyProjects: true }));
    expect(await screen.findByText("No sessions in Alpha yet.")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-session-a1")).not.toBeInTheDocument();
  });

  it("Should name the project, never the profile, in an empty project group", async () => {
    const empty = projectSessionGroup(
      "ws-gamma",
      { all: 0, working: 0, needs_you: 0 },
      { workspaces: [{ id: "ws-gamma", name: "Gamma" }], lens: { profile: "default" } },
      "en"
    );
    renderList({ sessions: [], view: grouped({ groups: [empty], showEmptyProjects: true }) });

    const note = await screen.findByText("No sessions in Gamma yet.");
    expect(note).toBeVisible();
    // A quiet one-line note inside the group, not the list's full empty-state block.
    expect(note.closest("[data-slot='empty']")).toBeNull();
    // An empty project reads no page of its own.
    expect(catalogReads().map(url => url.searchParams.get("workspace_id"))).not.toContain(
      "ws-gamma"
    );
    expect(screen.getByTestId("session-sidebar-group-project:ws-gamma")).toHaveTextContent("0");
    expect(screen.queryByText(/in default/)).not.toBeInTheDocument();
  });

  it("W-09: Should group by project from facets, each open group reading its own rows", async () => {
    const user = userEvent.setup();
    const toggleGroup = vi.fn();
    renderList({
      sessions: [],
      view: grouped({ collapsedGroupKeys: new Set(["project:ws-beta"]), toggleGroup }),
    });

    expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
    expect(await screen.findByTestId("session-sidebar-session-u1")).toBeVisible();
    const headers = [
      ...document.querySelectorAll<HTMLElement>(
        "[data-testid^='session-sidebar-group-'][aria-expanded]:not([aria-haspopup])"
      ),
    ];
    expect(headers.map(header => header.dataset.testid)).toEqual([
      "session-sidebar-group-user",
      "session-sidebar-group-project:ws-alpha",
      "session-sidebar-group-project:ws-beta",
    ]);
    const beta = screen.getByTestId("session-sidebar-group-project:ws-beta");
    expect(beta).toHaveAttribute("aria-expanded", "false");
    expect(beta).toHaveTextContent("4");
    expect(within(beta).getByRole("img", { name: "2 need you" })).toBeInTheDocument();
    // A collapsed group reads nothing; rows inside a project group repeat no project.
    expect(
      catalogReads()
        .map(url => url.searchParams.get("workspace_id"))
        .sort()
    ).toEqual(["@user", "ws-alpha"]);
    expect(screen.queryByTestId("session-row-project-a1")).not.toBeInTheDocument();

    await user.click(beta);
    expect(toggleGroup).toHaveBeenCalledWith("project:ws-beta");
  });

  // Invariant (#1926): a collapsed group's leading column carries one glyph with the rows'
  // precedence, needs you over running, named for both; the right keeps no needs-you dot.
  it("Should lead a collapsed group with needs-you over running, named for both", async () => {
    const groups = projectSessionGroups(
      {
        by_workspace: [
          { workspace_id: "ws-alpha", facets: { ...facet(1), working: 1 } },
          { workspace_id: "ws-beta", facets: { ...facet(4, 2), working: 3 } },
        ],
      },
      { workspaces: WORKSPACES, lens: { profile: "default" } },
      "en"
    );
    renderList({
      sessions: [],
      view: grouped({
        groups,
        collapsedGroupKeys: new Set(["project:ws-alpha", "project:ws-beta"]),
      }),
    });

    const beta = await screen.findByTestId("session-sidebar-group-project:ws-beta");
    const leading = beta.firstElementChild as HTMLElement;
    const both = within(leading).getByRole("img", { name: "2 need you, 3 sessions working" });
    expect(leading.querySelector("[data-slot='session-group-needs-you']")).toContainElement(both);
    expect(beta.querySelectorAll("[data-slot^='session-group-']")).toHaveLength(1);
    expect(within(beta).queryByRole("img", { name: "2 need you" })).not.toBeInTheDocument();
    const alpha = screen.getByTestId("session-sidebar-group-project:ws-alpha");
    expect(
      within(alpha.firstElementChild as HTMLElement).getByRole("img", {
        name: "1 session working",
      })
    ).toBeInTheDocument();
  });

  // Invariant: group headers take the same disclosure keys as folder headers.
  it("Should expand a collapsed group with ArrowRight and collapse an open one with ArrowLeft", async () => {
    const user = userEvent.setup();
    const toggleGroup = vi.fn();
    renderList({
      sessions: [],
      view: grouped({ collapsedGroupKeys: new Set(["project:ws-beta"]), toggleGroup }),
    });
    const alpha = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    const beta = screen.getByTestId("session-sidebar-group-project:ws-beta");
    expect(beta).toHaveAttribute("data-sidebar-stop", "group");

    beta.focus();
    await user.keyboard("{ArrowLeft}");
    expect(toggleGroup).not.toHaveBeenCalled();
    await user.keyboard("{ArrowRight}");
    expect(toggleGroup).toHaveBeenCalledExactlyOnceWith("project:ws-beta");

    toggleGroup.mockClear();
    alpha.focus();
    await user.keyboard("{ArrowRight}");
    expect(toggleGroup).not.toHaveBeenCalled();
    await user.keyboard("{ArrowLeft}");
    expect(toggleGroup).toHaveBeenCalledExactlyOnceWith("project:ws-alpha");
  });

  it("W-24: Should retry one failed group in place while the other groups render", async () => {
    failing.add("ws-alpha");
    renderList({ sessions: [], view: grouped() });

    const retry = await screen.findByTestId("session-sidebar-group-project:ws-alpha-retry");
    expect(await screen.findByTestId("session-sidebar-session-b1")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-session-u1")).toBeVisible();
    expect(screen.getAllByRole("button", { name: /Retry/ })).toHaveLength(1);

    failing.delete("ws-alpha");
    await userEvent.setup().click(retry);
    expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-group-project:ws-alpha-retry")).toBeNull();
  });

  it("W-24: Should state one list-level error with one Retry when the flat list fails", async () => {
    const retry = vi.fn();
    renderList({
      sessions: [],
      view: { ...view, badgeOf, catalog: sessionListCatalogFixture({ failed: true, retry }) },
    });
    expect(screen.getByText("Couldn’t load sessions.")).toBeVisible();
    // A list that nobody could read is not an empty one.
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
    const buttons = screen.getAllByRole("button", { name: /Retry/ });
    expect(buttons).toHaveLength(1);
    await userEvent.setup().click(buttons[0]!);
    expect(retry).toHaveBeenCalledOnce();
  });

  it.each([
    ["one project", { kind: "project", workspaceId: "ws-alpha" }, ["ws-alpha"]],
    ["All projects", { kind: "all" }, ["@user", "ws-alpha", "ws-beta"]],
  ] as const)(
    "W-12: Should read a profile group in %s in manual order, one project pair at a time",
    async (_case, scope: DataScope, workspaces) => {
      const owner = { id: "default", name: "default", archived: false };
      const groups = profileSessionGroups(
        { by_profile: [{ profile_id: "default", facets: facet(1) }] },
        { profiles: [owner], scope }
      );
      renderList({
        sessions: [],
        view: grouped({
          sort: "manual",
          aggregate: true,
          scopeLabel: null,
          storedGroupBy: "profile",
          groupBy: "profile",
          groups,
        }),
      });
      // A profile group spanning projects splits into one group per project pair.
      await waitFor(() => expect(catalogReads()).toHaveLength(workspaces.length));
      const reads = catalogReads();
      expect(reads.map(url => url.searchParams.get("workspace_id")).sort()).toEqual(workspaces);
      expect(reads.every(url => url.searchParams.get("sort") === "manual")).toBe(true);
      expect(reads.every(url => url.searchParams.get("profile") === "default")).toBe(true);
      expect(screen.queryByTestId("session-sidebar-sort-note")).not.toBeInTheDocument();
    }
  );

  // Invariant: under All projects and All profiles, a project group splits into one
  // subgroup per profile — each one (workspace, profile) pair that owns folders and order.
  it("Should split a project group under All profiles into profile pairs", async () => {
    const groups = projectSessionGroups(
      { by_workspace: [{ workspace_id: "ws-alpha", facets: facet(2) }] },
      { workspaces: WORKSPACES, lens: { all_profiles: true } },
      "en"
    );
    expect(groups[0]!.pair).toBeNull();
    renderList({
      sessions: [],
      view: grouped({ sort: "manual", aggregate: true, scopeLabel: null, groups }),
    });

    expect(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha/profile:default")
    ).toBeVisible();
    expect(
      screen.getByTestId("session-sidebar-group-project:ws-alpha/profile:p-work")
    ).toBeVisible();
    expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
    expect(await screen.findByTestId("session-sidebar-session-a2")).toBeVisible();
    const reads = catalogReads();
    expect(reads.map(url => url.searchParams.get("profile")).sort()).toEqual(["default", "work"]);
    expect(reads.every(url => url.searchParams.get("sort") === "manual")).toBe(true);
  });

  // Invariant: a group header's + opens New session in the group's project (and
  // profile, when the group settles one), as a sibling of the collapse toggle.
  it("Should start a session from a group header + in that group's project and profile", async () => {
    const user = userEvent.setup();
    const onNewSession = vi.fn();
    const toggleGroup = vi.fn();
    renderList({ sessions: [], onNewSession, view: grouped({ toggleGroup }) });

    const header = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    expect(within(header).queryByRole("button", { name: /New session/ })).toBeNull();
    await user.click(screen.getByTestId("session-sidebar-group-project:ws-alpha-new"));
    await user.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-new-session")
    );
    expect(onNewSession).toHaveBeenCalledWith({ workspaceId: "ws-alpha", profile: "default" });
    expect(toggleGroup).not.toHaveBeenCalled();
  });

  // Invariant: a project header's right-click carries its + verbs under New ▸, and New session
  // starts in the same project and profile as the + (one project menu on every surface).
  it("Should start a session from a group header's New submenu like its +", async () => {
    const user = userEvent.setup();
    const onNewSession = vi.fn();
    renderList({ sessions: [], onNewSession, view: grouped() });

    const toggle = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    await waitFor(() => {
      fireEvent.contextMenu(toggle);
      expect(screen.getByRole("menuitem", { name: "New" })).toBeVisible();
    });
    await user.hover(screen.getByTestId("session-sidebar-group-project:ws-alpha-menu-new"));
    // The submenu opens on hover; its item is pressed directly once it mounts.
    fireEvent.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-menu-new-session")
    );
    expect(onNewSession).toHaveBeenCalledWith({ workspaceId: "ws-alpha", profile: "default" });
  });

  // Invariant: the toolbar + offers Add always-on agent in any grouping, and a list spanning
  // several projects asks where the agent lives first (#1181).
  it("Should offer Add always-on agent from the toolbar + of a grouped All projects list", async () => {
    const user = userEvent.setup();
    renderList({ sessions: [], view: grouped() });

    await user.click(screen.getByTestId("session-sidebar-new"));
    await user.click(await screen.findByTestId("session-sidebar-add-always-on"));

    for (const place of ["User", "Alpha", "Beta"]) {
      expect(await screen.findByRole("option", { name: new RegExp(place) })).toBeInTheDocument();
    }
  });

  it("Should ask which profile a group + New folder belongs to under All profiles", async () => {
    const user = userEvent.setup();
    const groups = projectSessionGroups(
      { by_workspace: [{ workspace_id: "ws-alpha", facets: facet(2) }] },
      { workspaces: WORKSPACES, lens: { all_profiles: true } },
      "en"
    );
    renderList({ sessions: [], view: grouped({ aggregate: true, scopeLabel: null, groups }) });

    await user.click(await screen.findByTestId("session-sidebar-group-project:ws-alpha-new"));
    await user.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-new-folder")
    );
    const picker = await screen.findByTestId(
      "session-sidebar-group-project:ws-alpha-folder-profile"
    );
    await user.click(picker);
    await user.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-folder-profile-item-work")
    );
    await user.type(await screen.findByTestId("session-folder-name"), "Research");
    await user.click(screen.getByTestId("session-folder-name-confirm"));

    await waitFor(() => {
      const create = fetcher.mock.calls
        .map(([input]) => input as Request)
        .find(request => request.method === "POST");
      expect(create).toBeDefined();
      const url = new URL(create!.url);
      expect(url.pathname).toBe("/api/workspaces/ws-alpha/session-folders");
      expect(url.searchParams.get("profile")).toBe("work");
    });
  });

  // #1029: a project group header is a project surface: right-click and Shift+F10 open the
  // project's own actions and confirm; the User group stands for no project and has none.
  it("Should open the project's actions from its group header", async () => {
    const user = userEvent.setup();
    renderList({ sessions: [], view: grouped() });

    const toggle = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    // The header's trigger is inert until the project catalog answers.
    await waitFor(() => {
      fireEvent.contextMenu(toggle);
      expect(screen.getByRole("menuitem", { name: "Archive project" })).toBeVisible();
    });
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());

    toggle.focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    await user.click(await screen.findByRole("menuitem", { name: "Remove project" }));
    expect(await screen.findByRole("dialog", { name: "Remove Alpha?" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Remove Alpha?" })).not.toBeInTheDocument()
    );

    // No project behind the User group: the click falls through and no project menu opens.
    expect(fireEvent.contextMenu(screen.getByTestId("session-sidebar-group-user"))).toBe(true);
    expect(screen.queryByRole("menuitem", { name: "Archive project" })).not.toBeInTheDocument();
  });

  it("Should drag a remote group row into a folder on the same computer", async () => {
    listedFolders.set("ws-alpha", [{ ...FOLDER, name: "Remote folder", profile_id: "default" }]);
    const remote = projectSessionGroup(
      "ws-alpha",
      facet(1),
      {
        workspaces: WORKSPACES,
        lens: { profile: "default" },
        computerId: "cmp_remote",
      },
      "en"
    );
    renderList({ sessions: [], view: grouped({ groups: [remote] }) });

    const source = await screen.findByTestId("session-sidebar-session-a1");
    const folder = await screen.findByTestId("session-sidebar-folder-fold-new-header");
    fireEvent.dragStart(source.parentElement!);
    fireEvent.dragOver(folder);
    expect(folder).toHaveAttribute("data-drop", "into");
    fireEvent.drop(folder);

    await waitFor(() =>
      expect(
        fetcher.mock.calls
          .map(([input]) => input as Request)
          .some(
            request =>
              request.method === "POST" &&
              new URL(request.url).pathname ===
                "/c/cmp_remote/api/workspaces/ws-alpha/sessions/a1/move"
          )
      ).toBe(true)
    );
  });

  it("Should omit controller project mutations from a synthesized empty remote project header", async () => {
    const groups = projectGroupsForView(
      [],
      {
        showEmpty: true,
        workspaces: WORKSPACES,
        lens: { profile: "default" },
        computerId: "cmp_remote",
      },
      "en"
    );
    renderList({ sessions: [], view: grouped({ groups }) });

    const toggle = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    await waitFor(() => {
      fireEvent.contextMenu(toggle);
      expect(screen.getByRole("menuitem", { name: "New" })).toBeVisible();
    });
    expect(screen.queryByRole("menuitem", { name: "Archive project" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Remove project" })).toBeNull();
  });

  // US-002.AC-4: the project context menu opens that project's Files window.
  it("Should open the project's Files window from its group header", async () => {
    const user = userEvent.setup();
    const userOpen = vi.fn(async () => "w-files");
    const shell = {
      manager: { getState: () => ({ windows: {}, focusedId: null }) },
      coordinator: { userOpen },
    } as unknown as OsShellHandle;
    renderList({ sessions: [], view: grouped(), shell });

    const toggle = await screen.findByTestId("session-sidebar-group-project:ws-alpha");
    await waitFor(() => {
      fireEvent.contextMenu(toggle);
      expect(screen.getByRole("menuitem", { name: "Open files" })).toBeVisible();
    });
    await user.click(screen.getByRole("menuitem", { name: "Open files" }));
    expect(userOpen).toHaveBeenCalledWith({
      app: "files",
      instanceKey: "ws-alpha",
      route: { pathname: "/files/ws-alpha", search: {} },
    });
  });

  // A profile group inside a project stands for a profile, not the project: no project menu.
  it("Should keep project actions off a profile group header", async () => {
    const groups = profileSessionGroups(
      { by_profile: [{ profile_id: "p-work", facets: facet(1) }] },
      {
        profiles: [{ id: "p-work", name: "work", archived: false }],
        scope: { kind: "project", workspaceId: "ws-alpha" },
      }
    );
    const { queryClient } = renderList({
      sessions: [],
      view: grouped({ storedGroupBy: "profile", groupBy: "profile", groups }),
    });

    const header = await screen.findByTestId("session-sidebar-group-profile:p-work");
    // A populated catalog makes the negative assertion exercise the group-kind guard.
    await waitFor(() =>
      expect(queryClient.getQueryData(workspacesListOptions().queryKey)).toMatchObject(WORKSPACES)
    );
    expect(fireEvent.contextMenu(header)).toBe(true);
    expect(screen.queryByRole("menuitem", { name: "Archive project" })).not.toBeInTheDocument();
  });

  // Invariant: a grouped list keeps one selection across its groups; lifecycle verbs
  // route by owner, while a folder move needs the selection inside one pair.
  it("Should select across groups, run bulk verbs, and refuse a cross-pair folder move", async () => {
    const user = userEvent.setup();
    const { actions } = renderList({ sessions: [], view: grouped() });

    await user.click(await screen.findByRole("checkbox", { name: "Select Session a1" }));
    await user.click(await screen.findByRole("checkbox", { name: "Select Session b1" }));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await user.click(await screen.findByTestId("session-sidebar-selection-stop"));
    expect(actions.onStopMany).toHaveBeenCalledWith([
      expect.objectContaining({ id: "a1" }),
      expect.objectContaining({ id: "b1" }),
    ]);
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    await user.click(screen.getByTestId("session-sidebar-selection-more"));
    await openSubmenu(user, await screen.findByTestId("session-sidebar-selection-move"));
    expect(await screen.findByTestId("session-sidebar-selection-move-blocked")).toHaveTextContent(
      "Select sessions from one project and profile to move them."
    );
  });

  // Invariant (#1044): under All projects by project, one profile's project folders sit
  // above the root, hold projects only, and a folder never lands on or in a project.
  const PROJECT_FOLDER = workspaceFolderFixture("wf-1", "Clients");
  function projectFoldered(
    placements: WorkspacePlacementPayload[] = [],
    options: { hideEmptyFolders?: boolean } = {}
  ) {
    const layout = {
      folders: [PROJECT_FOLDER],
      placements,
      createFolder: vi.fn().mockResolvedValue(PROJECT_FOLDER),
      renameFolder: vi.fn().mockResolvedValue(undefined),
      deleteFolder: vi.fn().mockResolvedValue(undefined),
      moveFolder: vi.fn(),
      reorderFolders: vi.fn(),
      moveWorkspace: vi.fn(),
      reorderWorkspaces: vi.fn(),
    };
    const tree = buildProjectGroupTree(projectGroups(), layout, options);
    return {
      layout,
      view: grouped({
        groups: projectGroupTreeGroups(tree),
        projectFolders: { layout, tree },
        newFolderUnavailable: null,
      }),
    };
  }
  function groupHeaders() {
    return [
      ...document.querySelectorAll<HTMLElement>(
        "[data-testid^='session-sidebar-group-'][aria-expanded]:not([aria-haspopup])"
      ),
    ].map(header => header.dataset.testid);
  }

  it("Should hang a foldered project on the folder's rail above the root projects", async () => {
    const { view: foldered } = projectFoldered([
      { workspace_id: "ws-beta", folder_id: "wf-1", position: 0 },
      { workspace_id: "@user", position: 0 },
    ]);
    renderList({ sessions: [], view: foldered });

    const folder = await screen.findByTestId("session-sidebar-project-folder-wf-1");
    expect(within(folder).getByTestId("session-sidebar-group-project:ws-beta")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-project-folder-wf-1-count")).toHaveTextContent("1");
    expect(
      within(folder)
        .getByTestId("session-sidebar-group-project:ws-beta-header")
        .closest("[data-slot='project-folder-member']")
    ).not.toBeNull();
    // User always sits first in Group by: Project, followed by project folders and root projects.
    expect(groupHeaders()).toEqual([
      "session-sidebar-group-user",
      "session-sidebar-group-project:ws-beta",
      "session-sidebar-group-project:ws-alpha",
    ]);
    // A project folder starts no session of its own.
    fireEvent.contextMenu(screen.getByTestId("session-sidebar-project-folder-wf-1-header"));
    expect(
      await screen.findByTestId("session-sidebar-project-folder-wf-1-menu-rename")
    ).toBeVisible();
    expect(
      screen.queryByTestId("session-sidebar-project-folder-wf-1-menu-new-session")
    ).not.toBeInTheDocument();
  });

  // Invariant (#1926): a collapsed project folder leads with its projects' needs-you glyph,
  // the rows' precedence over running, in the chevron's place.
  it("Should lead a collapsed project folder with its projects' needs-you signal", async () => {
    const user = userEvent.setup();
    const { view: foldered } = projectFoldered([
      { workspace_id: "ws-beta", folder_id: "wf-1", position: 0 },
    ]);
    renderList({ sessions: [], view: foldered });
    const toggle = await screen.findByTestId("session-sidebar-project-folder-wf-1-toggle");
    expect(within(toggle).queryByRole("img", { name: "2 need you" })).not.toBeInTheDocument();

    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(
      within(toggle.firstElementChild as HTMLElement).getByRole("img", { name: "2 need you" })
    ).toBeInTheDocument();
    // Folder folds persist in the sidebar state; reopen so later cases start expanded.
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
  });

  it("Should create a project folder from the list's New folder", async () => {
    const user = userEvent.setup();
    const { layout, view: foldered } = projectFoldered();
    renderList({ sessions: [], view: foldered });
    await user.click(screen.getByTestId("session-sidebar-new"));
    await user.click(await screen.findByRole("menuitem", { name: "New folder" }));
    await user.type(await screen.findByTestId("session-folder-name"), "Clients");
    await user.click(screen.getByTestId("session-folder-name-confirm"));
    expect(layout.createFolder).toHaveBeenCalledWith("Clients");
  });

  // jsdom reports zero-size boxes, so every pointer lands on the target's lower half ("after").
  it("Should drag projects into, within, and out of a folder, and never a folder into a project", async () => {
    // Unplaced `@user` sorts first in Group by: Project, so place `ws-alpha` first in root to test reordering it after `@user`.
    const { layout, view: foldered } = projectFoldered([
      { workspace_id: "ws-beta", folder_id: "wf-1", position: 0 },
      { workspace_id: "ws-alpha", position: 0 },
    ]);
    renderList({ sessions: [], view: foldered });
    const header = (key: string) => screen.getByTestId(`session-sidebar-group-${key}-header`);
    const folderHeader = await screen.findByTestId("session-sidebar-project-folder-wf-1-header");

    fireEvent.dragStart(header("project:ws-alpha"));
    fireEvent.dragOver(folderHeader);
    expect(folderHeader).toHaveAttribute("data-drop", "into");
    fireEvent.drop(folderHeader);
    expect(layout.moveWorkspace).toHaveBeenCalledWith("ws-alpha", "wf-1");

    fireEvent.dragStart(header("project:ws-alpha"));
    fireEvent.dragOver(header("user"));
    expect(header("user")).toHaveAttribute("data-drop", "after");
    fireEvent.drop(header("user"));
    expect(layout.reorderWorkspaces).toHaveBeenCalledWith(null, ["@user", "ws-alpha"]);

    fireEvent.dragStart(header("project:ws-beta"));
    const root = screen.getByTestId("session-sidebar-project-root");
    fireEvent.dragOver(root);
    expect(root).toHaveAttribute("data-drop", "into");
    fireEvent.drop(root);
    expect(layout.moveWorkspace).toHaveBeenCalledWith("ws-beta", null);

    // A folder offers no drop on a project, and lands nowhere it is let go of there.
    fireEvent.dragStart(folderHeader);
    fireEvent.dragOver(header("project:ws-alpha"));
    expect(header("project:ws-alpha")).not.toHaveAttribute("data-drop");
    fireEvent.drop(header("project:ws-alpha"));
    fireEvent.dragOver(root);
    expect(root).not.toHaveAttribute("data-drop");
    expect(layout.reorderFolders).not.toHaveBeenCalled();
    expect(layout.reorderWorkspaces).toHaveBeenCalledTimes(1);
  });

  it("Should move a project between folders from its header menu", async () => {
    const user = userEvent.setup();
    const { layout, view: foldered } = projectFoldered([
      { workspace_id: "ws-beta", folder_id: "wf-1", position: 0 },
    ]);
    renderList({ sessions: [], view: foldered });
    fireEvent.contextMenu(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-header")
    );
    await user.hover(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-arrange-move-to")
    );
    // The submenu opens on hover; its item is pressed directly once it mounts.
    fireEvent.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-arrange-move-to-wf-1")
    );
    expect(layout.moveWorkspace).toHaveBeenCalledWith("ws-alpha", "wf-1");

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-group-project:ws-beta-header"));
    // Move out of folder sits with the folder choices under Move ▸.
    await user.hover(
      await screen.findByTestId("session-sidebar-group-project:ws-beta-arrange-move-to")
    );
    fireEvent.click(
      await screen.findByTestId("session-sidebar-group-project:ws-beta-arrange-move-out")
    );
    expect(layout.moveWorkspace).toHaveBeenCalledWith("ws-beta", null);
  });

  // #1085: a folder hidden because its projects are empty still takes a project from the menu.
  it("Should offer a hidden empty folder as a move target", async () => {
    const user = userEvent.setup();
    const { layout, view: foldered } = projectFoldered(
      [{ workspace_id: "ws-gamma", folder_id: "wf-1", position: 0 }],
      { hideEmptyFolders: true }
    );
    renderList({ sessions: [], view: foldered });
    expect(screen.queryByTestId("session-sidebar-project-folder-wf-1")).not.toBeInTheDocument();
    fireEvent.contextMenu(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-header")
    );
    await user.hover(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-arrange-move-to")
    );
    fireEvent.click(
      await screen.findByTestId("session-sidebar-group-project:ws-alpha-arrange-move-to-wf-1")
    );
    expect(layout.moveWorkspace).toHaveBeenCalledWith("ws-alpha", "wf-1");
  });

  // Invariant (#1044): the footer states the scope's exact facet totals, only the
  // non-zero ones, and stays out of the way when there is nothing to count.
  it("Should total the scope's sessions by state in a quiet footer", () => {
    const { update } = renderList({
      sessions: [],
      view: grouped({ totals: { needsYou: 1, working: 3, idle: 0 } }),
    });
    const footer = screen.getByTestId("session-sidebar-totals");
    expect(footer).toHaveTextContent("1 needs you3 working");
    expect(screen.queryByTestId("session-sidebar-totals-idle")).not.toBeInTheDocument();
    expect(within(footer).queryByRole("button")).not.toBeInTheDocument();

    update([], grouped({ totals: { needsYou: 0, working: 0, idle: 0 } }));
    expect(screen.queryByTestId("session-sidebar-totals")).not.toBeInTheDocument();
  });

  it("Should keep the session count and its label in agreement across language changes", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("en");
      const { update } = renderList({
        sessions: [],
        view: grouped({ totals: { needsYou: 2, working: 0, idle: 1 } }),
      });
      expect(screen.getByTestId("session-sidebar-totals-needsYou")).toHaveTextContent("2 need you");
      const idle = screen.getByTestId("session-sidebar-totals-idle");
      expect(idle).toHaveTextContent(/^1 idle$/u);
      act(() => setLocalePreference("pt-BR"));
      expect(idle).toHaveTextContent(/^1 ociosa$/u);
      expect(screen.getByTestId("session-sidebar-totals-needsYou")).toHaveTextContent(
        "2 precisam de você"
      );
      update([], grouped({ totals: { needsYou: 1, working: 0, idle: 1_200 } }));
      expect(screen.getByTestId("session-sidebar-totals-needsYou")).toHaveTextContent(
        "1 precisa de você"
      );
      expect(screen.getByTestId("session-sidebar-totals-idle")).toHaveTextContent(
        /^1\.200 ociosas$/u
      );
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  // Invariant: a text keeps only the groups that hold a match, counts those matches in the header,
  // and marks the archived and the Later rows that it finds.
  it("Should keep the groups that match a text and mark their archived and Later rows", async () => {
    const matches = [
      row("raise", "ws-alpha", {
        name: "Raise the gateway timeout",
        later: { parked_at: "2026-10-30T09:00:00Z", pending_messages: 0 },
      }),
      row("runbook", "ws-alpha", {
        name: "Runbook: gateway timeouts",
        state: "stopped",
        archived_at: "2026-10-28T09:00:00Z",
      }),
    ];
    const reads = fetcher.getMockImplementation()!;
    fetcher.mockImplementation(async (input, init) => {
      const url = new URL((input as Request).url);
      if (url.pathname !== "/api/sessions") return reads(input, init);
      const found = url.searchParams.get("workspace_id") === "ws-alpha" ? matches : [];
      return Response.json({
        sessions: found,
        page: { has_more: false, limit: 100, total: found.length },
      });
    });
    renderList({
      sessions: [],
      view: grouped({
        search: "gateway",
        setSearch: vi.fn(),
        groupFilters: { q: "gateway", archive: "include", later: "include", limit: 100 },
      }),
    });

    await waitFor(() =>
      expect(screen.queryByTestId("session-sidebar-group-project:ws-beta")).not.toBeInTheDocument()
    );
    expect(screen.queryByTestId("session-sidebar-group-user")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-group-project:ws-alpha")).toHaveTextContent("2");
    await screen.findByTestId("session-sidebar-session-runbook");
    const rowOf = (id: string) =>
      within(
        screen
          .getByTestId(`session-sidebar-session-${id}`)
          .closest<HTMLElement>("[data-slot=session-list-row]")!
      );
    expect(rowOf("runbook").getByText("Archived")).toBeVisible();
    expect(rowOf("raise").getByText("Later")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Search all sessions" })).not.toBeInTheDocument();
  });

  it("Should name the text once when no group holds a match", async () => {
    const reads = fetcher.getMockImplementation()!;
    fetcher.mockImplementation(async (input, init) =>
      new URL((input as Request).url).pathname === "/api/sessions"
        ? Response.json({ sessions: [], page: { has_more: false, limit: 100, total: 0 } })
        : reads(input, init)
    );
    renderList({
      sessions: [],
      view: grouped({
        search: "kubernetes",
        setSearch: vi.fn(),
        groupFilters: { q: "kubernetes", archive: "include", later: "include", limit: 100 },
      }),
    });

    expect(await screen.findByText("No sessions match “kubernetes”")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-group-project:ws-alpha")).not.toBeInTheDocument();
  });

  // Grouped Pinned and Always-on shelves (US-001, US-002): both shelves render through the same
  // grouped body as Archived, each group reading its rows with the shelf's filters.
  describe("Grouped Pinned and Always-on shelves", () => {
    // The label case sets the window's destination and profile; every case leaves them clear.
    afterEach(() => {
      clearActiveWorkspaceSelection();
      resetProfileViews();
    });
    const headerIds = () =>
      [
        ...document.querySelectorAll<HTMLElement>(
          "[data-testid^='session-sidebar-group-'][aria-expanded]:not([aria-haspopup])"
        ),
      ].map(header => header.dataset.testid);
    const shelfFilters = {
      pinned: { limit: 100, pinned: "only" as const },
      always_on: { limit: 100, kind: ["always_on" as const], exclude_instance_main: false },
    };

    it("IT-001/IT-012: Should list Pinned shelf rows under one header per project that holds pins", async () => {
      const groups = projectSessionGroups(
        {
          by_workspace: [
            { workspace_id: "ws-alpha", facets: facet(2) },
            { workspace_id: "ws-beta", facets: facet(1) },
          ],
        },
        { workspaces: WORKSPACES, lens: { profile: "default" } },
        "en"
      );
      renderList({
        sessions: [],
        view: grouped({
          shelf: "pinned",
          groups,
          groupFilters: shelfFilters.pinned,
          // The toolbar's pin read and a Needs-you read stay alive off Active (BR-9).
          pinned: {
            sessions: [ROWS[0]!],
            loading: false,
            failed: false,
            more: false,
            retry: vi.fn(),
          },
          needsYou: { sessions: [ROWS[2]!], loading: false, failed: false, more: false },
        }),
      });

      expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
      expect(await screen.findByTestId("session-sidebar-session-b1")).toBeVisible();
      // A project without pins has no header.
      expect(headerIds()).toEqual([
        "session-sidebar-group-project:ws-alpha",
        "session-sidebar-group-project:ws-beta",
      ]);
      expect(screen.getByTestId("session-sidebar-group-project:ws-alpha")).toHaveTextContent("2");
      expect(screen.getByTestId("session-sidebar-group-project:ws-beta")).toHaveTextContent("1");
      // Every group reads its own rows with the shelf's filter, never in Pinned order.
      const reads = catalogReads();
      expect(reads.map(url => url.searchParams.get("workspace_id")).sort()).toEqual([
        "ws-alpha",
        "ws-beta",
      ]);
      expect(reads.every(url => url.searchParams.get("pinned") === "only")).toBe(true);
      expect(reads.some(url => url.searchParams.get("sort") === "pinned")).toBe(false);
      expect(screen.queryByTestId("session-sidebar-pinned")).not.toBeInTheDocument();
      // IT-012, grouped: no top tab, and each pin is listed once, in its group.
      expect(screen.queryByTestId("session-sidebar-tab-needs-you")).not.toBeInTheDocument();
      expect(screen.queryByTestId("session-sidebar-tab-pinned")).not.toBeInTheDocument();
      expect(screen.getAllByTestId("session-sidebar-session-a1")).toHaveLength(1);
      expect(screen.getAllByTestId("session-sidebar-session-b1")).toHaveLength(1);
    });

    it.each(["pinned", "always_on"] as const)(
      "IT-002: Should follow the list's Group by on the %s shelf",
      async shelf => {
        const filters = shelfFilters[shelf];
        // Group by None: no headers.
        const { update } = renderList({
          sessions: [ROWS[0]!, ROWS[2]!],
          view: grouped({
            shelf,
            groupFilters: filters,
            groupBy: "none",
            storedGroupBy: "none",
            groups: [],
          }),
        });
        expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
        expect(headerIds()).toEqual([]);

        // A stored Group by Project inside one project renders flat.
        update(
          [ROWS[0]!],
          grouped({
            shelf,
            groupFilters: filters,
            allProjects: false,
            storedGroupBy: "project",
            groupBy: "none",
            groupByOptions: ["none"],
            groups: [],
          })
        );
        expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
        expect(headerIds()).toEqual([]);

        // All profiles and Group by Profile: one header per profile.
        const owner = (id: string, name: string) => ({ id, name, archived: false });
        const profiles = profileSessionGroups(
          {
            by_profile: [
              { profile_id: "default", facets: facet(1) },
              { profile_id: "p-work", facets: facet(1) },
            ],
          },
          {
            profiles: [owner("default", "default"), owner("p-work", "work")],
            scope: { kind: "project", workspaceId: "ws-alpha" },
          }
        );
        update(
          [],
          grouped({
            shelf,
            groupFilters: filters,
            aggregate: true,
            scopeLabel: null,
            storedGroupBy: "profile",
            groupBy: "profile",
            groups: profiles,
          })
        );
        await waitFor(() => expect(headerIds()).toHaveLength(2));
        await waitFor(() => expect(catalogReads().length).toBeGreaterThan(0));
        for (const url of catalogReads()) {
          if (shelf === "pinned") expect(url.searchParams.get("pinned")).toBe("only");
          else expect(url.searchParams.getAll("kind")).toEqual(["always_on"]);
        }
      }
    );

    const LABEL_REF = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };
    const labelCatalog = (computerId: string, computerName: string) => ({
      computerId,
      computerName,
      profileId: "default",
      profileName: "default",
      revision: "c3",
      status: "ok" as const,
      canManage: true,
      groups: [
        {
          id: "lg-prio",
          name: "Priority",
          name_key: "priority",
          mode: "single" as const,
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
      ],
    });
    const labelSourcesOf = (
      catalogs: ReturnType<typeof labelCatalog>[]
    ): NonNullable<SessionListViewModel["labelSources"]> => ({
      sources: catalogs,
      facets: buildSharedLabelFacets(catalogs),
      bySourceKey: new Map(
        catalogs.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
      ),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    });

    it.each(["pinned", "always_on"] as const)(
      "IT-002: Should list the %s shelf in the label's sections under Group by a label",
      async shelf => {
        // The label body reads under the window's destination and profile, as on Archived.
        await Promise.all([rehydrateActiveWorkspaceStore(), rehydrateProfileViewStore()]);
        setActiveWorkspaceId("ws-alpha");
        setProfileView({ kind: "profile", profile: "default" });
        const reads = fetcher.getMockImplementation()!;
        fetcher.mockImplementation(async (input, init) => {
          const url = new URL((input as Request).url);
          if (url.pathname !== "/api/sessions") return reads(input, init);
          const params = url.searchParams;
          // The daemon refuses pins with the thread view or a label sort
          // (internal/store/session_label_query.go).
          const threads = params.get("label_view") === "threads";
          if (params.get("pinned") === "only" && (threads || params.get("sort") === "label")) {
            return Response.json({ error: "incompatible label_view" }, { status: 400 });
          }
          // A label read answers in the label contract: the unit it was asked for, label roots,
          // and the catalog revision it was asked for.
          return Response.json({
            sessions: [{ ...ROWS[0], label_root_id: "a1" }],
            page: {
              has_more: false,
              limit: 50,
              total: 1,
              working: 0,
              needs_you: 0,
              ...(threads ? { unit: "thread" } : {}),
            },
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
          });
        });
        const { queryClient } = renderList({
          sessions: [],
          view: grouped({
            shelf,
            groupFilters: {
              ...shelfFilters[shelf],
              include_labels: true,
              label_group_by: "lg-prio",
              label_catalog_revision: "c3",
              label_view: "threads",
            },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: LABEL_REF },
            labelSources: labelSourcesOf([labelCatalog(LOCAL_COMPUTER_ID, "This computer")]),
          }),
        });

        await act(async () => {
          queryClient.setQueryData(
            workspacesListOptions().queryKey,
            WORKSPACES.map(workspace => ({
              ...workspace,
              root_dir: `/projects/${workspace.id}`,
              archived_at: null,
            })) as never
          );
        });

        expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
        expect(document.querySelector("[data-group-by='label:priority']")).not.toBeNull();
        // The label's sections replace the project headers, as on Archived.
        expect(
          document.querySelector("[data-testid^='session-sidebar-group-project:']")
        ).toBeNull();
        expect(catalogReads().length).toBeGreaterThan(0);
        for (const url of catalogReads()) {
          if (shelf === "pinned") {
            expect(url.searchParams.get("pinned")).toBe("only");
            // Grouped Pinned reads page rows: the daemon refuses the thread view with pins.
            expect(url.searchParams.get("label_view")).toBe("rows");
          } else expect(url.searchParams.getAll("kind")).toEqual(["always_on"]);
        }
      }
    );

    // Operator decision Q3a: the daemon refuses a label sort with pins, so the Pinned shelf hides
    // label Sort; every other shelf keeps it.
    it.each([
      ["pinned", false],
      ["always_on", true],
    ] as const)("Should offer label Sort on the %s shelf: %s", async (shelf, offered) => {
      const user = userEvent.setup();
      renderList({
        sessions: [],
        view: grouped({
          shelf,
          groupFilters: shelfFilters[shelf],
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
          setLabelView: vi.fn(),
          labelSources: labelSourcesOf([labelCatalog(LOCAL_COMPUTER_ID, "This computer")]),
        }),
      });

      await user.click(screen.getByRole("button", { name: "View options" }));
      expect(await screen.findByRole("menuitemradio", { name: "Created" })).toBeInTheDocument();
      expect(screen.queryByTestId("session-sidebar-sort-labels") !== null).toBe(offered);
    });

    /** Two computers in view: the body the list mounts for Computers Separate or Together. */
    function renderComputers(
      shelf: "pinned" | "always_on",
      computersLayout: "separate" | "together"
    ) {
      const source = (key: string, name: string): ComputerSessionsSource => {
        const isLocal = key === LOCAL_COMPUTER_ID;
        return {
          key: key as ComputerSessionsSource["key"],
          isLocal,
          name,
          computer: isLocal
            ? LOCAL_COMPUTER
            : makeComputerFixture({ id: key, name, status: "connected" }),
          read: "ok",
          detail: isLocal ? "This computer" : "via LAN",
          canOperate: true,
          canCreate: true,
          facets: undefined,
          count: 1,
          needsYou: 0,
          working: 0,
          laterCount: 0,
          workspaces: WORKSPACES as never,
          workspacesLoading: false,
          workspacesError: false,
          matchedWorkspaceIds: null,
          retry: vi.fn(),
        };
      };
      const sessionActions = sessionLifecycleActionsFixture();
      const shelfView = grouped({
        shelf,
        groupFilters: shelfFilters[shelf],
        groupBy: "none",
        storedGroupBy: "none",
        groups: [],
        allProjects: true,
      });
      function Harness() {
        const { bulk, groupSelection } = useSessionListSelection({
          grouped: true,
          selectionKey: `it-002-${shelf}-${computersLayout}`,
          shelf,
          sessions: [],
          visibleThreads: [],
          collapsedThreads: new Set<string>(),
          sessionActions,
        });
        return (
          <SessionListMultiComputerBody
            bulk={bulk}
            collapsedThreads={new Set<string>()}
            computersLayout={computersLayout}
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
            sources={[source(LOCAL_COMPUTER_ID, "This computer"), source("cmp_remote", "devbox")]}
            subagentThreads={{ has: () => false }}
            testIdPrefix="session-sidebar"
            view={shelfView}
          />
        );
      }
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      render(
        <QueryClientProvider client={client}>
          <UIProvider reducedMotion="never" skipAnimations>
            <Harness />
          </UIProvider>
        </QueryClientProvider>
      );
    }
    const remoteReads = () =>
      fetcher.mock.calls
        .map(([input]) => new URL((input as Request).url))
        .filter(url => url.pathname === "/c/cmp_remote/api/sessions");

    it.each(["pinned", "always_on"] as const)(
      "IT-002: Should give each computer its own section on the %s shelf under Computers Separate",
      async shelf => {
        renderComputers(shelf, "separate");

        expect(await screen.findByTestId("session-sidebar-computer-local")).toBeInTheDocument();
        expect(screen.getByTestId("session-sidebar-computer-cmp_remote")).toBeInTheDocument();
        expect(screen.queryByTestId("session-sidebar-together-flat")).not.toBeInTheDocument();
      }
    );

    it.each(["pinned", "always_on"] as const)(
      "IT-002: Should merge every computer into one list on the %s shelf under Computers Together",
      async shelf => {
        renderComputers(shelf, "together");

        expect(await screen.findByTestId("session-sidebar-together-flat")).toBeInTheDocument();
        expect(screen.queryByTestId("session-sidebar-computer-cmp_remote")).not.toBeInTheDocument();
        // The second computer's read carries the shelf's population.
        await waitFor(() => expect(remoteReads().length).toBeGreaterThan(0));
        for (const url of remoteReads()) {
          if (shelf === "pinned") expect(url.searchParams.get("pinned")).toBe("only");
          else {
            expect(url.searchParams.getAll("kind")).toEqual(["always_on"]);
            expect(url.searchParams.get("kind_match")).toBeNull();
          }
        }
      }
    );

    it("IT-003: Should list a pin inside its folder and leave out a folder without pins", async () => {
      const folder = (id: string, name: string) => ({
        id,
        name,
        position: 0,
        profile_id: "default",
        session_count: 1,
        workspace_id: "ws-alpha",
        created_at: "2026-11-18T09:00:00Z",
        updated_at: "2026-11-18T09:00:00Z",
      });
      const pin = row("pin-in-folder", "ws-alpha", {
        folder_id: "sf-releases",
        pinned_at: "2026-11-18T09:00:00Z",
      });
      renderList({
        sessions: [pin],
        view: sessionListViewFixture({
          ...view,
          shelf: "pinned",
          groupFilters: shelfFilters.pinned,
          layout: {
            folders: [folder("sf-releases", "Releases"), folder("sf-empty", "Drafts")],
            createFolder: vi.fn(),
            renameFolder: vi.fn(async () => undefined),
            deleteFolder: vi.fn(async () => undefined),
            moveFolder: vi.fn(),
            reorderFolders: vi.fn(),
            moveSession: vi.fn(),
            moveSessions: vi.fn(async () => undefined),
            reorderSessions: vi.fn(),
          },
        }),
      });

      const releases = await screen.findByTestId("session-sidebar-folder-sf-releases");
      expect(within(releases).getByTestId("session-sidebar-session-pin-in-folder")).toBeVisible();
      expect(screen.queryByTestId("session-sidebar-folder-sf-empty")).not.toBeInTheDocument();
    });
  });

  // US-004 (BR-3): the Pinned and Always-on shelves give each row its location line only while no
  // group header already says where it lives; a segment its container shows is not repeated.
  describe("Location line on the Pinned and Always-on shelves", () => {
    const RELEASES = { ...FOLDER, id: "sf-releases", name: "Releases", profile_id: "default" };
    const shelfFilters = {
      pinned: { limit: 100, pinned: "only" as const },
      always_on: { limit: 100, kind: ["always_on" as const], exclude_instance_main: false },
    };
    const segments = (id: string) =>
      [
        ...screen
          .getByTestId(`session-row-location-${id}`)
          .querySelectorAll<HTMLElement>("[data-segment]"),
      ].map(segment => [segment.dataset.segment, segment.textContent]);
    const pin = (id: string, workspaceId: string, patch: Partial<SessionPayload> = {}) =>
      row(id, workspaceId, { pinned_at: "2026-11-18T09:00:00Z", ...patch });
    const layout = {
      folders: [{ ...RELEASES, workspace_id: "ws-alpha" }],
      createFolder: vi.fn(),
      renameFolder: vi.fn(async () => undefined),
      deleteFolder: vi.fn(async () => undefined),
      moveFolder: vi.fn(),
      reorderFolders: vi.fn(),
      moveSession: vi.fn(),
      moveSessions: vi.fn(async () => undefined),
      reorderSessions: vi.fn(),
    };

    it("IT-009: Should show each Pinned shelf row's project in its location line under Group by None", async () => {
      listedFolders.set("ws-alpha", [RELEASES]);
      const rows = [pin("a1", "ws-alpha", { folder_id: "sf-releases" }), pin("b1", "ws-beta")];
      const flat = (shelf: "pinned" | "active") =>
        grouped({
          shelf,
          allProjects: true,
          groupFilters: shelf === "pinned" ? shelfFilters.pinned : { limit: 100 },
          groupBy: "none",
          storedGroupBy: "none",
          groups: [],
        });
      const { update } = renderList({ sessions: rows, view: flat("pinned") });

      await waitFor(() =>
        expect(segments("a1")).toEqual([
          ["project", "Alpha"],
          ["session-folder", "›Releases"],
        ])
      );
      expect(segments("b1")).toEqual([["project", "Beta"]]);

      // The active list keeps its project badge alone: the line belongs to the two shelves.
      const unpinned = rows.map(session => ({ ...session, pinned_at: null }));
      update(unpinned, flat("active"));
      await waitFor(() => expect(segments("a1")).toEqual([["project", "Alpha"]]));
    });

    it.each(["pinned", "always_on"] as const)(
      "IT-010: Should show no location line on the grouped %s shelf",
      async shelf => {
        listedFolders.set("ws-alpha", [RELEASES]);
        renderList({
          sessions: [],
          view: grouped({ shelf, allProjects: true, groupFilters: shelfFilters[shelf] }),
        });

        expect(await screen.findByTestId("session-sidebar-session-a1")).toBeVisible();
        expect(await screen.findByTestId("session-sidebar-session-b1")).toBeVisible();
        expect(screen.queryByTestId("session-row-location-a1")).not.toBeInTheDocument();
        expect(screen.queryByTestId("session-row-location-b1")).not.toBeInTheDocument();
      }
    );

    it("IT-010: Should drop the folder segment a pin's folder section already shows", async () => {
      listedFolders.set("ws-alpha", [RELEASES]);
      const inFolder = pin("pin-in-folder", "ws-alpha", { folder_id: "sf-releases" });
      const single = (withFolders: boolean) =>
        sessionListViewFixture({
          ...view,
          shelf: "pinned",
          groupFilters: shelfFilters.pinned,
          ...(withFolders ? { layout } : {}),
        });
      // Without folder sections, one project's list shows the session folder alone.
      const { update } = renderList({ sessions: [inFolder], view: single(false) });
      await waitFor(() =>
        expect(segments("pin-in-folder")).toEqual([["session-folder", "Releases"]])
      );

      // Inside its folder section nothing remains, so the row has no line.
      update([inFolder], single(true));
      const releases = await screen.findByTestId("session-sidebar-folder-sf-releases");
      expect(within(releases).getByTestId("session-sidebar-session-pin-in-folder")).toBeVisible();
      expect(screen.queryByTestId("session-row-location-pin-in-folder")).not.toBeInTheDocument();
    });
  });
});

// Invariant: a rail that has not answered yet says so with row-shaped placeholders under one busy
// status. It never poses as an empty list, and a refetch over rows it already has never swaps them
// for placeholders. Owner: SessionList through its sidebar host (the canonical suite above).
describe("SessionList search field", () => {
  const field = () => screen.getByRole("searchbox", { name: "Search sessions" });

  // Invariant: a search on a shelf stays there, and its last row carries the text to every session.
  it.each([
    { shelf: "archive", none: "No archived sessions match “audit”" },
    { shelf: "later", none: "No sessions in Later match “audit”" },
  ] as const)("Should leave the $shelf shelf with its text", async ({ shelf, none }) => {
    const user = userEvent.setup();
    const setShelf = vi.fn();
    const setSearch = vi.fn();
    renderList({ sessions: [], view: { ...view, shelf, search: "audit", setSearch, setShelf } });

    expect(screen.getByText(none)).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Search all sessions" }));
    expect(setShelf).toHaveBeenCalledExactlyOnceWith("active");
    expect(setSearch).not.toHaveBeenCalled();
    expect(field()).toHaveFocus();
  });

  it("Should move from the field to the first result and clear the text with Escape", async () => {
    const user = userEvent.setup();
    renderList();

    await user.type(field(), "Stopped");
    await user.keyboard("{ArrowDown}");
    expect(screen.getByTestId("session-sidebar-session-stopped")).toHaveFocus();

    await user.click(field());
    await user.keyboard("{Escape}");
    expect(field()).toHaveValue("");
    expect(screen.getByTestId("session-sidebar-session-running")).toBeVisible();
  });

  it("Should return the list to its place when the text is cleared", () => {
    renderList();
    const scroller = () => document.querySelector<HTMLElement>("[data-session-list-scroll]")!;
    scroller().scrollTop = 240;

    fireEvent.change(field(), { target: { value: "Stopped" } });
    expect(scroller().scrollTop).toBe(0);
    fireEvent.change(field(), { target: { value: "" } });
    expect(scroller().scrollTop).toBe(240);
  });

  // Invariant: a session where only a message has the text comes after the title matches, once, and
  // the list says "no match" only when neither a title nor a message has it.
  describe("in the messages", () => {
    const corpus = [
      { session: sessions[1]!, messages: [] },
      {
        session: { ...sessions[2]!, id: "spoken", name: "Nightly review" },
        messages: [
          {
            sequence: 7,
            author: "operator" as const,
            at: "2026-10-28T09:00:00Z",
            text: "The gateway stopped at night",
          },
        ],
      },
    ];
    let answer: Promise<void>;
    let truncated = { sessions: false, messages: false, targets: false };
    let fetcher: MockInstance<typeof globalThis.fetch>;
    beforeEach(() => {
      answer = Promise.resolve();
      truncated = { sessions: false, messages: false, targets: false };
      fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL((input as Request).url);
        if (url.pathname !== "/api/sessions/search") {
          return Response.json({ error: "not found" }, { status: 404 });
        }
        await answer;
        const found = searchSessionFixtures(corpus, url.searchParams.get("q") ?? "");
        return Response.json({ ...found, truncated });
      });
    });
    afterEach(() => {
      fetcher.mockRestore();
      resetProfileViews();
    });

    const searching = (
      search: string,
      overrides: Partial<SessionListViewModel> = {}
    ): SessionListViewModel => ({
      ...view,
      search,
      setSearch: vi.fn(),
      groupFilters: { q: search },
      messageScopes: [{ all_workspaces: true }],
      ...overrides,
    });
    const filteredOut = (search: string) =>
      searching(search, {
        listFilters: {
          ...DEFAULT_SESSION_LIST_FILTERS,
          agent: { match: "is" as const, values: ["reviewer"] },
        },
        filtering: true,
        catalog: sessionListCatalogFixture({ total: 0 }),
      });

    it("Should go from the title matches into the messages with the arrows and open at the message", async () => {
      const user = userEvent.setup();
      const setSearch = vi.fn();
      const { onSelect } = renderList({
        sessions: [sessions[1]!],
        view: searching("stopped", { setSearch }),
      });

      const group = await screen.findByRole("region", { name: "In messages" });
      const result = within(group).getByRole("button", { name: /Nightly review/ });
      expect(result).toHaveTextContent("The gateway stopped at night");
      expect(within(group).queryByText("Stopped work")).not.toBeInTheDocument();

      await user.click(field());
      await user.keyboard("{ArrowDown}");
      expect(screen.getByTestId("session-sidebar-session-stopped")).toHaveFocus();
      await user.keyboard("{ArrowDown}");
      expect(result).toHaveFocus();
      await user.keyboard("{Enter}");
      expect(onSelect).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "spoken" }));
      expect(sessionFindRequestStore.getSnapshot().context.request).toMatchObject({
        session: sessionRowKey({ sessionId: "spoken" }),
        sequence: 7,
      });

      await user.keyboard("{Escape}");
      expect(setSearch).toHaveBeenCalledExactlyOnceWith("");
      expect(field()).toHaveFocus();
    });

    it("Should keep the message rows when the filters leave no title match", async () => {
      renderList({ sessions: [], view: filteredOut("gateway") });

      expect(await screen.findByRole("region", { name: "In messages" })).toBeVisible();
      expect(screen.queryByTestId("session-sidebar-filter-empty")).not.toBeInTheDocument();
    });

    // Invariant: a match stays in the list. A limited answer hides a message row only when the list
    // has a row of the same session on screen, whatever the titles say.
    it.each([
      {
        name: "with a filter that no title can pass",
        count: "2+",
        search: "from:me stopped",
        listed: [],
        truncated: { sessions: false, messages: true, targets: false },
        rows: [/Stopped work/, /Stopped gateway/],
      },
      {
        name: "with more titles than the answer has",
        count: "1",
        search: "stopped",
        listed: [sessions[1]!],
        truncated: { sessions: true, messages: false, targets: false },
        rows: [/Stopped gateway/],
      },
    ])(
      "Should keep each message row of a limited answer $name",
      async ({ count, search, listed, truncated, rows }) => {
        const said = [{ ...corpus[1]!.messages[0]!, text: "The gateway stopped at night" }];
        const answered = searchSessionFixtures(
          [
            { session: sessions[1]!, messages: said },
            {
              session: { ...sessions[2]!, id: "unloaded", name: "Stopped gateway" },
              messages: said,
            },
          ],
          "from:me stopped"
        );
        const filters = search.includes(":") ? answered.query.filters : [];
        fetcher.mockImplementation(async input =>
          new URL((input as Request).url).pathname === "/api/sessions/search"
            ? Response.json({ ...answered, query: { ...answered.query, filters }, truncated })
            : Response.json({ error: "not found" }, { status: 404 })
        );
        renderList({ sessions: listed, view: searching(search) });

        const group = await screen.findByRole("region", { name: "In messages" });
        // Only a cut of this group makes its count open.
        expect(within(group).getByText(count)).toBeVisible();
        const results = within(group).getAllByRole("button", { name: /Stopped (work|gateway)/ });
        expect(results).toHaveLength(rows.length);
        for (const [index, title] of rows.entries())
          expect(results[index]).toHaveTextContent(title);
      }
    );

    // Invariant: a file or a command alone is a search too, so its sessions are results of the list.
    it("Should show the sessions that used a file and open one at its last use", async () => {
      const user = userEvent.setup();
      const used = {
        sequence: 41,
        kind: "file" as const,
        action: "edit" as const,
        target: "packages/ui/src/tokens.css",
        uses: 6,
        at: "2026-10-28T09:00:00Z",
      };
      fetcher.mockImplementation(async input =>
        new URL((input as Request).url).pathname === "/api/sessions/search"
          ? Response.json(
              searchSessionFixtures([{ ...corpus[1]!, targets: [used] }], "file:tokens.css")
            )
          : Response.json({ error: "not found" }, { status: 404 })
      );
      const { onSelect } = renderList({ sessions: [], view: filteredOut("file:tokens.css") });

      const group = await screen.findByRole("region", { name: "Files and commands" });
      const result = within(group).getByRole("button", { name: /Nightly review/ });
      expect(result).toHaveTextContent("packages/ui/src/tokens.css");
      expect(result).toHaveTextContent("Changed 6 times");
      expect(screen.getByText("1 result")).toBeInTheDocument();
      expect(screen.queryByTestId("session-sidebar-filter-empty")).not.toBeInTheDocument();

      await user.click(result);
      expect(onSelect).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "spoken" }));
      expect(sessionFindRequestStore.getSnapshot().context.request).toMatchObject({
        session: sessionRowKey({ sessionId: "spoken" }),
        sequence: 41,
        text: "",
      });
    });

    it("Should not blame the index when the search refuses a text", async () => {
      fetcher.mockImplementation(async input =>
        new URL((input as Request).url).pathname === "/api/sessions/search"
          ? Response.json({ error: "use a search of 512 bytes or less" }, { status: 400 })
          : Response.json({ error: "not found" }, { status: 404 })
      );
      renderList({ sessions: [], view: filteredOut("gateway ".repeat(80)) });

      expect(
        await screen.findByText("Search can't use this text. Try a shorter one.")
      ).toBeVisible();
      expect(screen.queryByText(/Message search isn't available/)).not.toBeInTheDocument();
      expect(screen.queryByText(/^No sessions match/)).not.toBeInTheDocument();
    });

    // Invariant: the count that the list announces is exact, or the limit comes with it.
    it.each([
      {
        name: "a cut search without results",
        group: "messages",
        shown: () => renderList({ sessions: [], view: filteredOut("ci") }),
        count: "",
      },
      {
        name: "more titles than the answer has, without a filter",
        group: "sessions",
        shown: () => renderList({ sessions: [sessions[1]!], view: searching("stopped work") }),
        count: "1 result",
      },
    ])("Should say that $name did not read everything", async ({ group, shown, count }) => {
      truncated = { ...truncated, [group]: true };
      shown();

      const limit = "The search didn't read everything. Try a longer word or add a filter.";
      // One is the note on screen, and one is in the region that a screen reader reads.
      await waitFor(() => expect(screen.getAllByText(limit)).toHaveLength(2));
      expect(document.querySelector("[data-slot='session-list-search-count']")).toHaveTextContent(
        `${count}${limit}`
      );
      expect(screen.queryByTestId("session-sidebar-filter-empty") !== null).toBe(count === "");
    });

    // Invariant: the route refuses a text that only has filters, so the list never sends one. It
    // names the first bad value, or it asks for a word. The index has no part in it.
    it.each([
      { search: "project:nope ", says: "No project named “nope”", bad: true },
      {
        search: "before:yesterdayish project:nope ",
        says: "“yesterdayish” isn't a date. Use before:2026-12-31 or before:7d.",
        bad: true,
      },
      {
        search: "project:alpha from:nobody ",
        says: "“nobody” isn't an author. Use from:me or from:agent.",
        bad: true,
      },
      {
        search: "project:alpha is:archived ",
        says: "Add a word to search, or use file: or cmd:.",
        bad: false,
      },
      {
        search: "project:alpha before:2026-1",
        says: "Add a word to search, or use file: or cmd:.",
        bad: false,
      },
    ])("Should answer $search without a search", async ({ search, says, bad }) => {
      fetcher.mockImplementation(async input =>
        new URL((input as Request).url).pathname === "/api/sessions/search"
          ? Response.json({ error: "add a word to search" }, { status: 400 })
          : Response.json({ error: "not found" }, { status: 404 })
      );
      renderList({
        sessions: [],
        view: { ...filteredOut(search), workspaces: [{ id: "ws_alpha", name: "Alpha" }] },
      });

      expect(await screen.findByText(says)).toBeVisible();
      const paths = fetcher.mock.calls.map(([input]) => new URL((input as Request).url).pathname);
      expect(paths).not.toContain("/api/sessions/search");
      expect(screen.queryByText(/Message search isn't available/)).not.toBeInTheDocument();
      expect(screen.queryAllByText(/^No project named/)).toHaveLength(
        says.startsWith("No project") ? 1 : 0
      );
      expect(screen.queryAllByText(/^No sessions match/)).toHaveLength(bad ? 1 : 0);
    });

    it("Should wait for the messages before it says that nothing matches", async () => {
      let send = () => {};
      answer = new Promise(resolve => {
        send = resolve;
      });
      renderList({ sessions: [], view: filteredOut("kubernetes") });

      await waitFor(() => {
        const paths = fetcher.mock.calls.map(([input]) => new URL((input as Request).url).pathname);
        expect(paths).toContain("/api/sessions/search");
      });
      expect(screen.queryByTestId("session-sidebar-filter-empty")).not.toBeInTheDocument();
      send();
      const empty = await screen.findByTestId("session-sidebar-filter-empty");
      expect(empty).toHaveTextContent("No sessions match “kubernetes”");
      expect(within(empty).getByRole("button", { name: "Clear filters" })).toBeVisible();
    });

    // Invariant: the messages never come from a session that the shelf or a filter excludes, so
    // each request has them all, and there is no request while a label cannot be read.
    it.each([
      { shelf: "active", archive: "include", later: "include" },
      { shelf: "archive", archive: "only", later: "exclude" },
      { shelf: "later", archive: "exclude", later: "only" },
    ] as const)(
      "Should ask only for the filtered sessions of the $shelf shelf",
      async ({ shelf, archive, later }) => {
        const scopeId = `message-filters-${shelf}`;
        const requests: URLSearchParams[] = [];
        let labelsAnswer = false;
        fetcher.mockImplementation(async input => {
          const url = new URL(
            input instanceof Request ? input.url : String(input),
            "http://localhost"
          );
          if (url.pathname === "/api/sessions/search") {
            requests.push(url.searchParams);
            return Response.json(searchSessionFixtures(corpus, "gateway"));
          }
          if (url.pathname === "/api/session-labels" && labelsAnswer) {
            return Response.json({
              revision: "c2",
              groups: [],
              labels: [
                {
                  id: "lbl_urgent",
                  name: "Urgent",
                  name_key: "urgent",
                  color: "#EF4444",
                  group_id: null,
                  position: 0,
                  archived: false,
                },
              ],
            });
          }
          if (url.pathname === "/api/sessions") {
            return Response.json({
              sessions: [],
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 100, total: 0 },
            });
          }
          return Response.json({ error: "unavailable" }, { status: 503 });
        });
        setProfileView({ kind: "profile", profile: "default" });
        sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf });
        sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
        sessionSidebarStore.trigger.filtersChanged({
          scopeId,
          filters: {
            ...DEFAULT_SESSION_LIST_FILTERS,
            agent: { match: "is", values: ["reviewer"] },
          },
        });
        sessionSidebarStore.trigger.labelViewChanged({
          scopeId,
          viewKey: sessionLabelViewKey("all", "default"),
          view: {
            ...DEFAULT_SESSION_LABEL_VIEW_STATE,
            include: [{ computerId: "local", profileId: "default", id: "lbl_urgent" }],
          },
        });
        const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        function WindowList() {
          const windowView = useSessionListView({ scope: { kind: "all" }, search: "gateway" });
          return (
            <SessionSidebar
              open
              sessions={windowView.catalog?.sessions ?? []}
              disconnected={false}
              collapsedThreadIds={[]}
              subagentThreadIds={[]}
              view={windowView}
              onThreadBranchChange={vi.fn()}
              onSelectSession={vi.fn()}
              onNewSession={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
            />
          );
        }
        render(
          <QueryClientProvider client={queryClient}>
            <AgentIdentityProvider>
              <WindowScopeContext value={scopeId}>
                <WindowList />
              </WindowScopeContext>
            </AgentIdentityProvider>
          </QueryClientProvider>
        );

        const labelCatalog = sessionLabelCatalogOptions("default");
        await waitFor(() =>
          expect(queryClient.getQueryState(labelCatalog.queryKey)?.status).toBe("error")
        );
        expect(requests).toEqual([]);

        labelsAnswer = true;
        await act(() => queryClient.refetchQueries({ queryKey: labelCatalog.queryKey }));
        expect(await screen.findByRole("region", { name: "In messages" })).toBeVisible();
        expect(requests).not.toHaveLength(0);
        for (const request of requests) {
          expect(Object.fromEntries(request)).toMatchObject({
            q: "gateway",
            profile: "default",
            agents: "reviewer",
            label: "lbl_urgent",
            label_catalog_revision: "c2",
            archive,
            later,
          });
        }
      }
    );
  });
});

describe("SessionList loading", () => {
  const loadingView = (overrides: Partial<SessionListViewModel> = {}) => ({
    ...view,
    catalog: sessionListCatalogFixture({ loading: true }),
    ...overrides,
  });

  it("Should hold the rail's place with placeholder rows until the first page lands", () => {
    const { update } = renderList({ sessions: [], view: loadingView() });

    const region = screen.getByTestId("session-list-skeleton");
    expect(region).toHaveAttribute("role", "status");
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(region).toHaveTextContent("Loading sessions");
    expect(
      region.querySelectorAll('[data-slot="session-list-row-skeleton"]').length
    ).toBeGreaterThan(3);
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
    // The rail's own controls are real and already usable while its rows load.
    expect(screen.getByRole("searchbox", { name: "Search sessions" })).toBeEnabled();
    expect(screen.getByTestId("session-sidebar-new")).toBeEnabled();

    update(sessions, { ...view, catalog: sessionListCatalogFixture({ sessions }) });

    expect(screen.queryByTestId("session-list-skeleton")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-session-running")).toBeVisible();
  });

  it("Should say a settled empty list is empty once nothing is loading", () => {
    renderList({ sessions: [], view: { ...view, catalog: sessionListCatalogFixture() } });

    expect(screen.queryByTestId("session-list-skeleton")).not.toBeInTheDocument();
    expect(screen.getByText(/^No sessions/)).toBeVisible();
  });

  it("Should keep the rows it has while a loaded page refetches or loads more, and keep them clickable unless stale", async () => {
    const user = userEvent.setup();
    const { onSelect, update } = renderList({
      sessions,
      view: {
        ...view,
        catalog: sessionListCatalogFixture({
          sessions,
          paging: true,
          loadingMore: true,
          placeholder: false,
          hasMore: true,
        }),
      },
    });

    expect(screen.queryByTestId("session-list-skeleton")).not.toBeInTheDocument();
    expect(screen.getByText("Loading sessions…")).toHaveAttribute("role", "status");
    const row = screen.getByTestId("session-sidebar-session-running");
    expect(row).toBeVisible();
    await user.click(row);
    expect(onSelect).toHaveBeenCalledTimes(1);

    // Stale search placeholder still blocks row selection until the new query lands.
    onSelect.mockClear();
    update(sessions, {
      ...view,
      catalog: sessionListCatalogFixture({ sessions, paging: true, placeholder: true }),
    });
    await user.click(screen.getByTestId("session-sidebar-session-running"));
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("Should hold grouped lists' place with header and row placeholders while their facets load", () => {
    renderList({
      sessions: [],
      view: sessionListViewFixture({
        ...view,
        storedGroupBy: "project",
        groupBy: "project",
        groupByOptions: ["none", "project"],
        groupsLoading: true,
      }),
    });

    const region = screen.getByTestId("session-list-groups-skeleton");
    expect(region).toHaveAttribute("role", "status");
    expect(region).toHaveTextContent("Loading sessions");
    expect(
      region.querySelectorAll('[data-slot="session-list-row-skeleton"]').length
    ).toBeGreaterThan(0);
    expect(screen.queryByText(/^No sessions/)).not.toBeInTheDocument();
  });

  // UT-001: Root picker search, single select/replace/clear, multiple toggles, create success then
  // failed apply offers saved definition for retry without changing root, and child row has no editor.
  it("Should edit root labels via picker, offer retry on create-then-apply failure, and omit label editor on child rows (UT-001)", async () => {
    const user = userEvent.setup();
    const groups = [
      {
        id: "g-prio",
        name: "Priority",
        name_key: "priority",
        mode: "single" as const,
        position: 0,
      },
      { id: "g-area", name: "Area", name_key: "area", mode: "multiple" as const, position: 1 },
    ];
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });
    let catalogLabels: Array<{
      id: string;
      name: string;
      name_key: string;
      color: string;
      group_id: string | null;
      position: number;
      archived: boolean;
    }> = [
      {
        id: "l-urgent",
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: "g-prio",
        position: 0,
        archived: false,
      },
      {
        id: "l-high",
        name: "High",
        name_key: "high",
        color: "#F97316",
        group_id: "g-prio",
        position: 1,
        archived: false,
      },
      {
        id: "l-web",
        name: "Web",
        name_key: "web",
        color: "#3B82F6",
        group_id: "g-area",
        position: 0,
        archived: false,
      },
      {
        id: "l-api",
        name: "API",
        name_key: "api",
        color: "#06B6D4",
        group_id: "g-area",
        position: 1,
        archived: false,
      },
    ];
    let catalogRev = "c1";
    let rootRev = "r1";
    let rootLabelIds = ["l-urgent"];
    let failNextApply = false;
    const patchBodies: unknown[] = [];

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/session-labels") && method === "GET") {
        return jsonResp({ revision: catalogRev, groups, labels: catalogLabels });
      }
      if (url.includes("/api/session-labels/edits") && method === "POST") {
        const created = {
          id: "l-release",
          name: "Release",
          name_key: "release",
          color: "#22C55E",
          group_id: null,
          position: 0,
          archived: false,
        };
        catalogLabels = [...catalogLabels, created];
        catalogRev = "c2";
        return jsonResp({
          revision: catalogRev,
          groups,
          labels: catalogLabels,
          label: created,
        });
      }
      if (url.includes("/labels") && method === "GET") {
        return jsonResp({
          root_id: "root-1",
          revision: rootRev,
          catalog_revision: catalogRev,
          label_ids: rootLabelIds,
        });
      }
      if (url.includes("/labels") && method === "PATCH") {
        const parsed = JSON.parse(String(init?.body ?? "{}")) as {
          add?: string[];
          remove?: string[];
          clear_group?: string;
        };
        patchBodies.push(parsed);
        if (failNextApply) {
          failNextApply = false;
          return jsonResp(
            { code: "session_label_stale", error: "Root changed concurrently." },
            409
          );
        }
        const next = new Set(rootLabelIds);
        if (parsed.clear_group) {
          for (const l of catalogLabels) if (l.group_id === parsed.clear_group) next.delete(l.id);
        }
        for (const id of parsed.remove ?? []) next.delete(id);
        for (const id of parsed.add ?? []) {
          const added = catalogLabels.find(l => l.id === id);
          if (added?.group_id === "g-prio") {
            for (const l of catalogLabels) if (l.group_id === "g-prio") next.delete(l.id);
          }
          next.add(id);
        }
        rootLabelIds = [...next];
        rootRev = `r${Number(rootRev.slice(1)) + 1}`;
        return jsonResp({
          root_id: "root-1",
          revision: rootRev,
          catalog_revision: catalogRev,
          label_ids: rootLabelIds,
        });
      }
      return jsonResp({});
    });

    const rootSession: SessionPayload = {
      ...primarySessionFixture,
      id: "root-1",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-1",
      label_revision: "r1",
      session_labels: [catalogLabels[0]!],
    };
    const childSession: SessionPayload = {
      ...primarySessionFixture,
      id: "child-1",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-1",
      lineage: { parent_session_id: "root-1" } as SessionPayload["lineage"],
    };

    // Child row gets no Labels item in its menu tree; root row does.
    const menuActions = {
      pendingAction: null,
      onRename: vi.fn(),
      onStop: vi.fn(),
      onArchive: vi.fn(),
      onUnarchive: vi.fn(),
      onDelete: vi.fn(),
    };
    const rootTree = sessionMenuTree({
      session: rootSession,
      actions: menuActions,
      testIdPrefix: "session-row",
      onCopy: vi.fn(),
      onLabels: vi.fn(),
    });
    const childTree = sessionMenuTree({
      session: childSession,
      actions: menuActions,
      testIdPrefix: "session-row",
      onCopy: vi.fn(),
      onLabels: vi.fn(),
    });
    expect(rootTree.some(node => node.kind === "item" && node.id === "labels")).toBe(true);
    expect(childTree.some(node => node.kind === "item" && node.id === "labels")).toBe(false);

    // Render picker directly against the live QueryClient + fetch handlers.
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const onOpenChange = vi.fn();
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelPicker open onOpenChange={onOpenChange} targets={[rootSession]} />
        </UIProvider>
      </QueryClientProvider>
    );

    // Replace Single value (Urgent -> High), then toggle Multiple values (Web + API).
    await user.click(await screen.findByText("High"));
    await waitFor(() => expect(rootLabelIds).toContain("l-high"));
    await user.click(screen.getByText("Web"));
    await waitFor(() => expect(rootLabelIds).toContain("l-web"));
    await user.click(screen.getByText("API"));
    await waitFor(() => expect(rootLabelIds).toContain("l-api"));

    // Clear Single value.
    await user.click(screen.getByRole("button", { name: /Clear Priority/i }));
    await waitFor(() => expect(rootLabelIds).not.toContain("l-high"));

    // Quick-create succeeds on catalog, then fails on root apply -> offers Retry without losing created label.
    failNextApply = true;
    const search = screen.getByRole("searchbox", { name: /Search labels/i });
    await user.type(search, "Release");
    await user.click(await screen.findByRole("button", { name: /Create .Release./i }));
    await user.click(screen.getByRole("button", { name: /Create and apply/i }));
    expect(
      await screen.findByText(/Release was created, but could not be applied/i)
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^Retry$/i }));
    await waitFor(() => expect(rootLabelIds).toContain("l-release"));

    fetchMock.mockRestore();
    qc.clear();
  });

  // Invariant (computer-distribution D8): a subagent whose parent runs on another computer has no
  // label root, so its menu and a selection of it alone have no Labels, and a mixed selection
  // sends only the sessions that own labels to the picker.
  it("Should offer no labels for a subagent without a label root", async () => {
    const user = userEvent.setup();
    const openLabels = vi.fn();
    const far = remoteRootSession({ label_root_id: undefined, session_labels: undefined });
    const root: SessionPayload = {
      ...sessions[1]!,
      id: "labeled",
      name: "Labeled work",
      lineage: undefined,
      label_root_id: "labeled",
      session_labels: [],
    };
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () => new Response("not found", { status: 404 }));
    renderList({ sessions: [far, root], openLabels });

    fireEvent.contextMenu(screen.getByTestId("session-sidebar-session-far"));
    expect(await screen.findByTestId("session-row-menu-rename-far")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-menu-labels-far")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());

    await user.click(screen.getByRole("checkbox", { name: "Select Far work" }));
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
    expect(screen.queryByTestId("session-sidebar-selection-labels")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("session-sidebar-session-labeled"));
    await user.click(screen.getByTestId("session-sidebar-selection-labels"));
    expect(openLabels).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        targets: [expect.objectContaining({ id: "labeled" })],
        skippedCount: 1,
      })
    );
    const requested = fetchMock.mock.calls.map(([input]) =>
      input instanceof Request ? input.url : String(input)
    );
    expect(requested.filter(url => url.includes("/sessions/far/labels"))).toEqual([]);
    fetchMock.mockRestore();
  });

  it("Should find a label without its accents and pick the spelling that was typed", async () => {
    const user = userEvent.setup();
    const label = (id: string, name: string, position: number) => ({
      id,
      name,
      name_key: name.toLowerCase(),
      color: "#10B981",
      group_id: null,
      position,
      archived: false,
    });
    const catalog = {
      revision: "c1",
      groups: [],
      labels: [label("l-accent", "Revisão", 0), label("l-plain", "Revisao", 1)],
    };
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = input instanceof Request ? input.url : String(input);
      return new Response(JSON.stringify(url.includes("/api/session-labels") ? catalog : {}), {
        headers: { "content-type": "application/json" },
      });
    });
    const targets = ["root-1", "root-2"].map(id => ({
      ...primarySessionFixture,
      id,
      profile_name: "default",
      label_root_id: id,
      session_labels: [],
    }));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelPicker open onOpenChange={vi.fn()} targets={targets} />
        </UIProvider>
      </QueryClientProvider>
    );
    const box = (name: string) =>
      within(screen.getByText(name).closest("label")!).getByRole("checkbox");
    const search = await screen.findByRole("searchbox", { name: /Search labels/i });
    await screen.findByText("Revisão");
    await user.type(search, "revisao");

    // An input method sends this Enter to accept its word, so it must not pick a label.
    fireEvent.keyDown(search, { key: "Enter", keyCode: 229 });
    expect(box("Revisao")).not.toBeChecked();

    fireEvent.keyDown(search, { key: "Enter" });
    expect(box("Revisao")).toBeChecked();
    expect(box("Revisão")).not.toBeChecked();

    fetchMock.mockRestore();
    qc.clear();
  });

  // UT-005: Bulk picker skips non-root descendants, refuses mixed-owner application, and retries only failed root.
  it("Should skip descendants, refuse mixed-owner bulk edits, and retry only failed roots (UT-005)", async () => {
    const user = userEvent.setup();
    const groups = [
      {
        id: "g-prio",
        name: "Priority",
        name_key: "priority",
        mode: "single" as const,
        position: 0,
      },
    ];
    const catalogLabels = [
      {
        id: "l-urgent",
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: "g-prio",
        position: 0,
        archived: false,
      },
    ];
    let failRoot2Once = true;
    const patchedIds: string[] = [];
    const rootStateById = new Map<string, { revision: string; labelIds: string[] }>([
      ["root-1", { revision: "r1", labelIds: [] }],
      ["root-2", { revision: "r1", labelIds: [] }],
    ]);

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/session-labels") && method === "GET") {
        return jsonResp({ revision: "c1", groups, labels: catalogLabels });
      }
      if (url.includes("/labels") && method === "GET") {
        const match = /\/sessions\/([^/]+)\/labels/.exec(url);
        const sid = match?.[1] ?? "";
        const state = rootStateById.get(sid) ?? { revision: "r1", labelIds: [] };
        return jsonResp({
          root_id: sid,
          revision: state.revision,
          catalog_revision: "c1",
          label_ids: state.labelIds,
        });
      }
      if (url.includes("/labels") && method === "PATCH") {
        const match = /\/sessions\/([^/]+)\/labels/.exec(url);
        const sid = match?.[1] ?? "";
        patchedIds.push(sid);
        if (sid === "root-2" && failRoot2Once) {
          failRoot2Once = false;
          return jsonResp({ code: "session_label_stale", error: "Stale revision" }, 409);
        }
        rootStateById.set(sid, { revision: "r2", labelIds: ["l-urgent"] });
        return jsonResp({
          root_id: sid,
          revision: "r2",
          catalog_revision: "c1",
          label_ids: ["l-urgent"],
        });
      }
      return jsonResp({});
    });

    const root1: SessionPayload = {
      ...primarySessionFixture,
      id: "root-1",
      name: "Root One",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-1",
      label_revision: "r1",
      session_labels: [],
    };
    const root2: SessionPayload = {
      ...primarySessionFixture,
      id: "root-2",
      name: "Root Two",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-2",
      label_revision: "r1",
      session_labels: [],
    };
    const remoteRoot: SessionPayload = {
      ...primarySessionFixture,
      id: "root-remote",
      computerId: "cmp_omarchy",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-remote",
      session_labels: [],
    };

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    // Mixed owners refuse bulk apply.
    const { unmount } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelPicker open onOpenChange={vi.fn()} targets={[root1, remoteRoot]} />
        </UIProvider>
      </QueryClientProvider>
    );
    expect(
      await screen.findByText(
        /Select sessions from one computer and profile to edit labels together/i
      )
    ).toBeInTheDocument();
    unmount();

    // Same-owner bulk apply with 1 skipped child and 1 partial failure -> retry only failed root-2.
    const onOpenChange = vi.fn();
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelPickerContext value={vi.fn()}>
            <SessionLabelPicker
              open
              onOpenChange={onOpenChange}
              targets={[root1, root2]}
              skippedCount={1}
            />
          </SessionLabelPickerContext>
        </UIProvider>
      </QueryClientProvider>
    );
    expect(await screen.findByText(/1 child skipped/i)).toBeInTheDocument();
    await user.click(await screen.findByText("Urgent"));
    await user.click(screen.getByRole("button", { name: /Apply to 2 sessions/i }));
    expect(await screen.findByText(/Root Two/i)).toBeInTheDocument();
    expect(patchedIds).toEqual(["root-1", "root-2"]);

    patchedIds.length = 0;
    await user.click(screen.getByRole("button", { name: /Retry failed/i }));
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(patchedIds).toEqual(["root-2"]);

    fetchMock.mockRestore();
    qc.clear();
  });

  it("Should open root picker via Shift+F10 context menu and return focus to initiating control on Escape via production SessionLabelPickerHost (UT-001)", async () => {
    const user = userEvent.setup();
    const root: SessionPayload = {
      ...primarySessionFixture,
      id: "root-kb",
      name: "Keyboard root",
      workspace_id: "ws-1",
      profile_name: "default",
      label_root_id: "root-kb",
      label_revision: "r1",
      session_labels: [],
    };
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    qc.setQueryData(computerRegistryKeys.list(), { computers: [] });
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/session-labels")) {
        return new Response(
          JSON.stringify({
            revision: "c1",
            groups: [
              { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
            ],
            labels: [
              {
                id: "l-high",
                name: "High",
                name_key: "high",
                color: "#F97316",
                group_id: "g-prio",
                position: 0,
                archived: false,
              },
            ],
          }),
          { status: 200, headers: { "content-type": "application/json" } }
        );
      }
      if (url.includes("/api/computers")) {
        return new Response(JSON.stringify(DEFAULT_COMPUTERS_LIST), {
          status: 200,
          headers: { "content-type": "application/json" },
        });
      }
      return new Response("{}", { status: 200, headers: { "content-type": "application/json" } });
    });

    const rootRoute = createRootRoute({
      component: () => (
        <SessionLabelPickerHost>
          <SessionSidebar
            open
            sessions={[root]}
            collapsedThreadIds={[]}
            subagentThreadIds={[]}
            onThreadBranchChange={vi.fn()}
            disconnected={false}
            view={view}
            onSelectSession={vi.fn()}
            onNewSession={vi.fn()}
            sessionActions={{
              pendingAction: null,
              pendingSessionIds: [],
              onStop: vi.fn(),
              onRename: vi.fn(),
              onArchive: vi.fn(),
              onUnarchive: vi.fn(),
              onDelete: vi.fn(),
              onStopMany: vi.fn(),
              onArchiveMany: vi.fn(),
              onUnarchiveMany: vi.fn(),
              onMoveToLater: vi.fn(),
              onMoveToLaterMany: vi.fn(),
              onBackFromLater: vi.fn(),
              onBackFromLaterMany: vi.fn(),
              onMarkSeen: vi.fn(),
              onMarkSeenMany: vi.fn(),
              onMakeTopLevelMany: vi.fn(),
              onMoveUnderMany: vi.fn(),
              onDeleteMany: vi.fn(),
            }}
          />
        </SessionLabelPickerHost>
      ),
    });
    const catchAll = createRoute({ getParentRoute: () => rootRoute, path: "$" });
    const router = createRouter({
      routeTree: rootRoute.addChildren([catchAll]),
      history: createMemoryHistory({ initialEntries: ["/"] }),
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <RouterProvider router={router} />
        </UIProvider>
      </QueryClientProvider>
    );

    const rowBtn = await screen.findByTestId("session-sidebar-session-root-kb");
    rowBtn.focus();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    const labelsItem = await screen.findByRole("menuitem", { name: /^Labels…$/i });
    await user.click(labelsItem);

    // Picker opens through real SessionLabelPickerHost and displays catalog search + High label.
    expect(await screen.findByTestId("session-label-picker")).toBeInTheDocument();
    expect(await screen.findByText("High")).toBeInTheDocument();

    // Pressing Escape closes the picker and production focus handling restores focus to the row control.
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId("session-label-picker")).not.toBeInTheDocument()
    );
    await waitFor(() =>
      expect(document.activeElement).toBe(screen.getByTestId("session-row-actions-root-kb"))
    );

    fetchMock.mockRestore();
    qc.clear();
  });
});

describe("Always-on unified session list (IT-006)", () => {
  afterEach(() => {
    mockListAgentInstances.mockReset().mockResolvedValue([]);
    mockEnsureAgentInstanceMain.mockReset();
    mockUnarchiveAgentInstance.mockReset();
    vi.restoreAllMocks();
  });

  function alwaysOnSession(
    id: string,
    overrides: Partial<SessionPayload> = {},
    summaryOverrides: Partial<NonNullable<SessionPayload["instance_summary"]>> = {}
  ): SessionPayload {
    return {
      ...primarySessionFixture,
      id,
      name: "Release Captain",
      agent_name: "release-captain",
      runtime: sessionRuntimeWithModel("claude"),
      instance_id: `ainst-${id}`,
      instance_summary: {
        active_schedules_count: 2,
        checks_enabled: true,
        daily_budget_exceeded: false,
        instance_id: `ainst-${id}`,
        last_check_at: "2026-12-18T00:00:00Z",
        last_check_status: "ok",
        next_wake_at: "2026-12-18T08:00:00Z",
        pause_reason: "",
        pending_proposals_count: 2,
        pending_skill_reviews_count: 0,
        state: "active",
        unread_failures_count: 0,
        ...summaryOverrides,
      },
      ...overrides,
    };
  }

  it("Should render always-on mains inline with 24px AgentMark, plain status, no legacy strip, and zero nested buttons", () => {
    const ao = alwaysOnSession("ao-1", { board_column: "needs_you" });
    const regular: SessionPayload = {
      ...primarySessionFixture,
      id: "reg-1",
      name: "Fix sidebar layout",
      instance_id: undefined,
      instance_summary: null,
    };
    renderList({ sessions: [ao, regular] });

    expect(screen.queryByTestId("always-on-row")).toBeNull();
    const rowButton = screen.getByTestId("session-sidebar-session-ao-1");
    expect(rowButton).toHaveAttribute("data-always-on-row", "release-captain");
    expect(screen.getByTestId("always-on-avatar-cell-ao-1")).toBeInTheDocument();
    expect(screen.getByTestId("always-on-line2-ao-1")).toHaveTextContent("2 need you");
    // Raw provider/model stays out of the row at rest (lives in hover card).
    expect(rowButton).not.toHaveTextContent("claude-opus-5-5");
    expect(rowButton).not.toHaveTextContent("Claude Opus");
    // Zero nested interactive <button> inside <button>.
    expect(rowButton.querySelector("button")).toBeNull();
  });

  it("Should mark only the rows of the tab when the project also holds hidden sessions", async () => {
    const mark = vi.spyOn(seenApi, "markSessionsSeen").mockResolvedValue({
      dry_run: false,
      matched: 1,
      marked: 1,
      acknowledged: 1,
      skipped: 0,
      unchanged: 0,
      failures: [],
      skip_counts: {},
    });
    const row = { ...primarySessionFixture, id: "pending", attention_acknowledgeable: true };
    const page = vi.spyOn(catalogApi, "fetchSessionCatalogPage").mockResolvedValue({
      sessions: [row],
      page: { has_more: false, next_cursor: "", limit: 100 },
    });
    const filters = { workspace_id: "ws_alpha", profile: "design", exclude_automation: true };
    const view = sessionListViewFixture({
      sort: "last_activity",
      focusedWorkspaceId: "ws_alpha",
      needsYou: { sessions: [row], more: true, loading: false, filters },
    });
    try {
      renderList({ sessions: [row], view });
      fireEvent.click(screen.getByRole("button", { name: "Mark all seen" }));
      await waitFor(() =>
        expect(mark).toHaveBeenCalledExactlyOnceWith(
          { session_ids: ["pending"] },
          row.profile_name,
          view.computerId
        )
      );
      expect(page.mock.calls[0]?.[0]).toMatchObject(filters);
    } finally {
      page.mockRestore();
      mark.mockRestore();
    }
  });

  it("Should collect all matching pages before it marks each profile separately", async () => {
    const first = {
      ...primarySessionFixture,
      id: "first",
      profile_name: "design",
      attention_acknowledgeable: true,
    };
    const next = { ...first, id: "next", profile_name: "engineering" };
    const page = vi
      .spyOn(catalogApi, "fetchSessionCatalogPage")
      .mockResolvedValueOnce({
        sessions: [first],
        page: { has_more: true, next_cursor: "second", limit: 100 },
      })
      .mockResolvedValueOnce({
        sessions: [next],
        page: { has_more: false, next_cursor: "", limit: 100 },
      });
    const mark = vi.spyOn(seenApi, "markSessionsSeen").mockResolvedValue({
      dry_run: false,
      matched: 1,
      marked: 1,
      acknowledged: 1,
      skipped: 0,
      unchanged: 0,
      failures: [],
      skip_counts: {},
    });
    const view = sessionListViewFixture({
      aggregate: true,
      sort: "last_activity",
      needsYou: {
        sessions: [first],
        more: true,
        loading: false,
        filters: {
          all_workspaces: true,
          all_profiles: true,
          q: "release",
          board_column: ["needs_you"],
        },
      },
    });
    try {
      renderList({ sessions: [first], view });
      fireEvent.click(screen.getByRole("button", { name: "Mark all seen" }));
      await waitFor(() => expect(mark).toHaveBeenCalledTimes(2));
      expect(page.mock.calls[1]?.[0]).toMatchObject({
        cursor: "second",
        q: "release",
        board_column: ["needs_you"],
      });
      expect(page.mock.invocationCallOrder[1]).toBeLessThan(mark.mock.invocationCallOrder[0]!);
      expect(mark.mock.calls).toEqual([
        [{ session_ids: ["first"] }, "design", view.computerId],
        [{ session_ids: ["next"] }, "engineering", view.computerId],
      ]);
    } finally {
      page.mockRestore();
      mark.mockRestore();
    }
  });

  it("Should include the expanded priority tab and body in one selection", () => {
    const asking = { ...primarySessionFixture, id: "asking", attention_acknowledgeable: true };
    const listed = { ...primarySessionFixture, id: "listed" };
    const pin = { ...primarySessionFixture, id: "pin", pinned_at: "2026-10-30T09:00:00Z" };
    renderList({
      sessions: [asking, listed],
      view: sessionListViewFixture({
        sort: "last_activity",
        needsYou: { sessions: [asking], more: false, loading: false },
        pinned: { sessions: [pin], more: false, loading: false, failed: false, retry: vi.fn() },
      }),
    });
    const first = screen.getByTestId("session-sidebar-session-asking");
    fireEvent.click(first, { ctrlKey: true });
    fireEvent.click(screen.getByTestId("session-sidebar-session-listed"), { shiftKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("2 selected");
    fireEvent.keyDown(first, { key: "Escape" });
    fireEvent.click(screen.getByTestId("session-sidebar-tab-pinned"));
    fireEvent.click(screen.getByTestId("session-sidebar-session-pin"), { ctrlKey: true });
    expect(screen.getByTestId("session-sidebar-selection-count")).toHaveTextContent("1 selected");
  });
  it("Should switch mutually exclusive Needs you | Pinned tabs, deduplicate lower rows, and suppress Needs you under Attention sort", async () => {
    const user = userEvent.setup();
    const needsRow = alwaysOnSession("ao-needs", { board_column: "needs_you" });
    const pinnedRow: SessionPayload = {
      ...primarySessionFixture,
      id: "pin-1",
      name: "Pinned task",
      pinned_at: "2026-12-18T00:00:00Z",
    };
    const quietRow: SessionPayload = {
      ...primarySessionFixture,
      id: "quiet-1",
      name: "Quiet task",
    };

    const { update } = renderList({
      sessions: [needsRow, quietRow],
      view: sessionListViewFixture({
        sort: "last_activity",
        needsYou: { sessions: [needsRow], loading: false, more: false },
        pinned: {
          sessions: [pinnedRow],
          loading: false,
          more: false,
          failed: false,
          retry: vi.fn(),
        },
      }),
    });

    const tabs = screen.getByRole("group", { name: "Priority views" });
    expect(within(tabs).getByRole("button", { name: /Needs you/i })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(within(tabs).getByRole("button", { name: /Pinned/i })).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    expect(screen.getByRole("button", { name: "Mark all seen" })).toBeEnabled();
    // Deduplicated: ao-needs renders once (inside the Needs you tab, not duplicated in lower body).
    expect(screen.getAllByTestId("session-sidebar-session-ao-needs")).toHaveLength(1);
    expect(screen.getByTestId("session-sidebar-session-quiet-1")).toBeInTheDocument();

    // Switching to Pinned hides Needs you rows and shows Pinned rows.
    await user.click(within(tabs).getByRole("button", { name: /Pinned/i }));
    expect(within(tabs).getByRole("button", { name: /Pinned/i })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByTestId("session-sidebar-session-pin-1")).toBeInTheDocument();

    expect(screen.queryByRole("button", { name: "Mark all seen" })).toBeNull();
    // Sort by: Attention first suppresses the Needs you tab, leaving Pinned alone.
    update(
      [needsRow, quietRow],
      sessionListViewFixture({
        sort: "attention",
        needsYou: { sessions: [needsRow], loading: false, more: false },
        pinned: {
          sessions: [pinnedRow],
          loading: false,
          more: false,
          failed: false,
          retry: vi.fn(),
        },
      })
    );
    expect(screen.queryByTestId("session-sidebar-priority-tabs")).toBeNull();
    expect(screen.getByTestId("session-sidebar-pinned")).toBeInTheDocument();
  });

  // The folder list renders the lower rows too: a lone Needs you row stays out of it, a Needs you
  // root stays there only as context for the children the tab omits, and a quiet root stays a
  // thread when the tab shows its only child (a swarm lead with a member that asks).
  it("Should keep a lone Needs you row out of the folder list and a Needs you root as context", () => {
    const needsRow: SessionPayload = {
      ...primarySessionFixture,
      id: "needs-parent",
      name: "Needs parent",
      board_column: "needs_you",
    };
    const loneRow: SessionPayload = {
      ...primarySessionFixture,
      id: "lone-needs",
      name: "Lone needs",
      board_column: "needs_you",
    };
    const quietChild: SessionPayload = {
      ...primarySessionFixture,
      id: "quiet-child",
      name: "Quiet child",
      tree_parent_session_id: "needs-parent",
    };
    const quietLead: SessionPayload = {
      ...primarySessionFixture,
      id: "quiet-lead",
      name: "Quiet lead",
    };
    const askingMember: SessionPayload = {
      ...primarySessionFixture,
      id: "asking-member",
      name: "Asking member",
      board_column: "needs_you",
      tree_parent_session_id: "quiet-lead",
    };
    renderList({
      sessions: [needsRow, quietChild, loneRow, quietLead, askingMember],
      view: sessionListViewFixture({
        sort: "last_activity",
        needsYou: { sessions: [needsRow, loneRow, askingMember], loading: false, more: false },
        layout: {
          folders: [],
          createFolder: vi.fn(),
          renameFolder: vi.fn(async () => undefined),
          deleteFolder: vi.fn(async () => undefined),
          moveFolder: vi.fn(),
          reorderFolders: vi.fn(),
          moveSession: vi.fn(),
          moveSessions: vi.fn(async () => undefined),
          reorderSessions: vi.fn(),
        },
      }),
    });

    expect(screen.getAllByTestId("session-sidebar-session-lone-needs")).toHaveLength(1);
    expect(
      within(screen.getByTestId("session-sidebar-needs-you")).getByTestId(
        "session-sidebar-session-lone-needs"
      )
    ).toBeInTheDocument();
    const root = screen.getByTestId("session-sidebar-root");
    expect(within(root).getByTestId("session-sidebar-thread-needs-parent")).toBeInTheDocument();
    expect(within(root).getByTestId("session-sidebar-session-quiet-child")).toBeInTheDocument();
    const leadThread = within(root).getByTestId("session-sidebar-thread-quiet-lead");
    expect(
      within(leadThread).getByTestId("session-sidebar-session-quiet-lead")
    ).toBeInTheDocument();
    expect(screen.getAllByTestId("session-sidebar-session-asking-member")).toHaveLength(1);
    expect(
      within(screen.getByTestId("session-sidebar-needs-you")).getByTestId(
        "session-sidebar-session-asking-member"
      )
    ).toBeInTheDocument();
  });

  it("Should render archived always-on agents with inline Restore and surface 409 agent_instance_conflict errors", async () => {
    const user = userEvent.setup();
    const errorToast = vi.spyOn(toast, "error").mockImplementation(() => "");
    const archivedAo = alwaysOnSession(
      "ao-arch",
      { archived_at: "2026-12-18T00:00:00Z", state: "stopped" },
      { state: "archived", pending_proposals_count: 0 }
    );

    mockUnarchiveAgentInstance.mockResolvedValueOnce(
      agentInstanceFixture({ id: "ainst-ao-arch", state: "paused" })
    );

    renderList({
      sessions: [archivedAo],
      view: sessionListViewFixture({ shelf: "archive" }),
    });

    expect(screen.getByTestId("always-on-line2-ao-arch")).toHaveTextContent("Archived · read-only");
    const restoreBtn = screen.getByTestId("always-on-restore-ao-arch");
    await user.click(restoreBtn);
    await waitFor(() =>
      expect(mockUnarchiveAgentInstance).toHaveBeenCalledWith({
        id: "ainst-ao-arch",
        profile_name: "default",
      })
    );

    // 409 conflict surfaces the server conflict message via toast.
    mockUnarchiveAgentInstance.mockRejectedValueOnce(
      new AgentInstanceApiError(
        "Another active Release Captain already exists in this scope.",
        409,
        "agent_instance_conflict"
      )
    );
    await user.click(restoreBtn);
    await waitFor(() =>
      expect(errorToast).toHaveBeenCalledWith(
        "Another active Release Captain already exists in this scope."
      )
    );
  });

  it("Should show conditional missing-main recovery bar and open the created main session via ensure-main", async () => {
    const user = userEvent.setup();
    const missing = agentInstanceFixture({
      id: "ainst-missing",
      label: "Inbox Watcher",
      agent_name: "inbox-watcher",
      workspace_id: "",
      scope: "@user",
      state: "active",
      main_session_id: "",
    });
    mockListAgentInstances.mockResolvedValue([missing]);
    mockEnsureAgentInstanceMain.mockResolvedValueOnce({
      ...missing,
      main_session_id: "sess-created-main",
    });

    const { onSelect } = renderList({
      sessions: [],
      view: sessionListViewFixture({ shelf: "active", allProjects: true }),
    });

    const startBtn = await screen.findByTestId("missing-main-start-ainst-missing");
    expect(screen.getByTestId("missing-main-recovery-ainst-missing")).toHaveTextContent(
      "Inbox Watcher"
    );
    await user.click(startBtn);

    await waitFor(() =>
      expect(mockEnsureAgentInstanceMain).toHaveBeenCalledWith(
        expect.objectContaining({ id: "ainst-missing" })
      )
    );
    await waitFor(() =>
      expect(onSelect).toHaveBeenCalledWith(
        expect.objectContaining({ id: "sess-created-main", agent_name: "inbox-watcher" })
      )
    );
  });
});

// Invariant: the archive cleanup dialog, with its date picker and calendar locales, loads on the
// first open and not with the session list.
// Owning layer: the session list. Canonical suite: this file.
describe("ArchivedCleanup", () => {
  beforeEach(() => {
    // The counts and the last run stay in flight: only the dialog's own load matters here.
    vi.stubGlobal(
      "fetch",
      vi.fn(() => new Promise<Response>(() => {}))
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should load the cleanup dialog on the first open", async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ArchivedCleanup
          view={{ ...view, shelf: "archive", archivedCount: 3, allProjects: true }}
          testIdPrefix="session-sidebar"
        />
      </QueryClientProvider>
    );
    const open = screen.getByTestId("session-sidebar-archived-cleanup-open");
    expect(archivedCleanupDialog.loads).toBe(0);

    fireEvent.click(open);
    expect(await screen.findByTestId("archived-cleanup-confirm")).toBeInTheDocument();
    expect(archivedCleanupDialog.loads).toBe(1);
  });
});

// #2471 US-003/US-004/US-006: under Drawer a project header carries a toggle for its always-on
// agents (count and signal from the instance read), the project's rows hold no agent, and the open
// block reads `instance_threads=only`. Only the toggle moves a drawer; a closed one keeps a
// needs-you request and the open session visible.
describe("Always-on drawer (#2471)", () => {
  const WORKSPACES = [{ id: "ws-alpha", name: "Alpha" }];
  const facet = (all: number) => ({
    terminal_approvals: 0,
    instances_needing_attention: 0,
    all,
    working: 0,
    needs_you: 0,
    finished: 0,
    idle: all,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  });
  const groups = () =>
    projectSessionGroups(
      { by_workspace: [{ workspace_id: "ws-alpha", facets: facet(1) }] },
      { workspaces: WORKSPACES, lens: { profile: "default" } },
      "en"
    );
  const agents = (
    count: number,
    patch: (index: number) => Partial<AgentInstancePayload> = () => ({})
  ) =>
    Array.from({ length: count }, (_, index) =>
      agentInstanceFixture({
        id: `ainst-${index}`,
        main_session_id: `sess-main-${index}`,
        workspace_id: "ws-alpha",
        ...patch(index),
      })
    );
  const row = (id: string, patch: Partial<SessionPayload> = {}) =>
    ({
      ...primarySessionFixture,
      id,
      name: `Session ${id}`,
      archived_at: null,
      state: "active",
      workspace_id: "ws-alpha",
      profile_id: "default",
      profile_name: "default",
      ...patch,
    }) as SessionPayload;
  const MAIN = row("sess-main-0", { name: "Triage main", instance_id: "ainst-0" });
  const OWN = row("own-1", { name: "My own work" });
  const DRAWER_PROFILES = ["default", "marketing"].map(name => ({
    id: name,
    name,
    color: "",
    icon: "",
    emoji: "",
    archived_at: null,
  }));

  let opened: Set<string>;
  let onlyStatus: number;
  let details: Record<string, SessionPayload>;
  let fetcher: MockInstance<typeof globalThis.fetch>;
  const toggle = vi.fn<(key: string) => void>();

  function drawerView(overrides: Partial<SessionListViewModel> = {}) {
    return sessionListViewFixture({
      ...view,
      storedGroupBy: "project",
      groupBy: "project",
      groupByOptions: ["none", "project"],
      groupFilters: { limit: 100, instance_threads: "exclude" },
      groups: groups(),
      alwaysOn: "drawer",
      alwaysOnPlacement: "drawer",
      placementParams: { instance_threads: "exclude" },
      alwaysOnDrawers: { isOpen: key => opened.has(key), toggle },
      ...overrides,
    });
  }

  function catalogReads() {
    return fetcher.mock.calls
      .map(([input]) => new URL((input as Request).url))
      .filter(url => url.pathname === "/api/sessions");
  }

  beforeEach(() => {
    opened = new Set();
    onlyStatus = 200;
    details = {};
    mockUnreadAgentProfiles.profiles = [];
    toggle.mockReset();
    fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL((input as Request).url);
      const json = (body: unknown, status = 200) =>
        new Response(JSON.stringify(body), {
          status,
          headers: { "content-type": "application/json" },
        });
      if (url.pathname.endsWith("/session-folders")) return json({ folders: [] });
      if (url.pathname === "/api/workspaces") return json({ workspaces: [] });
      if (url.pathname === "/api/profiles") return json(DRAWER_PROFILES);
      const detail = details[url.pathname.replace("/api/sessions/", "")];
      if (detail) return json({ session: detail });
      if (url.pathname !== "/api/sessions") return json({ error: "not found" }, 404);
      const mode = url.searchParams.get("instance_threads");
      if (mode === "only" && onlyStatus !== 200) return json({ error: "down" }, onlyStatus);
      return json({
        sessions: mode === "only" ? [MAIN] : [OWN],
        page: { has_more: false, limit: 100 },
        ...(mode ? { instance_threads: mode } : {}),
      });
    });
  });

  afterEach(() => {
    fetcher.mockRestore();
    mockListAgentInstances.mockReset().mockResolvedValue([]);
    resetProfileViews();
  });

  it("UT-020/UT-022/UT-034: Should place the toggle after the group toggle and open a block of agent rows above the project's own", async () => {
    mockListAgentInstances.mockResolvedValue(agents(4));
    const user = userEvent.setup();
    const { update } = renderList({ sessions: [], view: drawerView() });

    const drawer = await screen.findByRole("button", {
      name: "Always-on agents, 4, collapsed",
    });
    expect(drawer).toHaveAttribute("aria-expanded", "false");
    expect(drawer.previousElementSibling).toBe(
      screen.getByTestId("session-sidebar-group-project:ws-alpha")
    );
    expect(drawer.nextElementSibling).not.toBeNull();
    expect(await screen.findByText("My own work")).toBeInTheDocument();
    expect(screen.queryByText("Triage main")).not.toBeInTheDocument();
    // The project's rows read without instance threads.
    expect(
      catalogReads().every(url => url.searchParams.get("instance_threads") === "exclude")
    ).toBe(true);

    await user.click(drawer);
    expect(toggle).toHaveBeenCalledWith("project:ws-alpha");

    opened.add("project:ws-alpha");
    update([], drawerView());
    const block = await screen.findByTestId(
      "session-sidebar-group-project:ws-alpha-always-on-drawer-block"
    );
    expect(await within(block).findByText("Triage main")).toBeInTheDocument();
    expect(catalogReads().some(url => url.searchParams.get("instance_threads") === "only")).toBe(
      true
    );
    const openToggle = screen.getByRole("button", { name: "Always-on agents, 4, expanded" });
    expect(openToggle).toHaveAttribute("aria-expanded", "true");
    expect(openToggle).toHaveAttribute("aria-controls", block.id);
    expect(openToggle).not.toHaveAttribute("aria-current");
    // The block sits above the project's own rows.
    expect(
      block.compareDocumentPosition(screen.getByText("My own work")) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  it("Should page the open drawer with Load more past its first page", async () => {
    const user = userEvent.setup();
    mockListAgentInstances.mockResolvedValue(agents(11));
    const mains = Array.from({ length: 11 }, (_, index) =>
      row(`sess-main-${index}`, { name: `Agent main ${index}`, instance_id: `ainst-${index}` })
    );
    const base = fetcher.getMockImplementation()!;
    fetcher.mockImplementation(async (input, init) => {
      const url = new URL((input as Request).url);
      if (url.pathname !== "/api/sessions" || url.searchParams.get("instance_threads") !== "only") {
        return base(input, init);
      }
      const second = url.searchParams.get("cursor") === "page-2";
      return new Response(
        JSON.stringify({
          sessions: second ? mains.slice(10) : mains.slice(0, 10),
          page: second
            ? { has_more: false, limit: 100 }
            : { has_more: true, limit: 100, next_cursor: "page-2" },
          instance_threads: "only",
        }),
        { headers: { "content-type": "application/json" } }
      );
    });
    opened.add("project:ws-alpha");
    renderList({ sessions: [], view: drawerView() });

    const block = await screen.findByTestId(
      "session-sidebar-group-project:ws-alpha-always-on-drawer-block"
    );
    expect(await within(block).findByText("Agent main 9")).toBeInTheDocument();
    expect(within(block).queryByText("Agent main 10")).not.toBeInTheDocument();
    await user.click(within(block).getByRole("button", { name: "Load more" }));
    expect(await within(block).findByText("Agent main 10")).toBeInTheDocument();
    expect(within(block).queryByRole("button", { name: "Load more" })).not.toBeInTheDocument();
  });

  it("UT-025: Should keep the toggle, with its signal, and hide the block while the project group is collapsed", async () => {
    mockListAgentInstances.mockResolvedValue(
      agents(2, index => (index === 0 ? { needs_attention: true } : {}))
    );
    opened.add("project:ws-alpha");
    const toggleGroup = vi.fn<(key: string) => void>();
    const user = userEvent.setup();
    renderList({
      sessions: [],
      view: drawerView({ collapsedGroupKeys: new Set(["project:ws-alpha"]), toggleGroup }),
    });

    // The rows are hidden, so the toggle reads closed and keeps the signal (US-003 AC-6).
    const drawer = await screen.findByRole("button", {
      name: "Always-on agents, 2, collapsed, 1 needs you",
    });
    expect(drawer).toHaveAttribute("aria-expanded", "false");
    expect(drawer.querySelector('[data-slot="always-on-drawer-needs-you"]')).not.toBeNull();
    expect(
      screen.queryByTestId("session-sidebar-group-project:ws-alpha-always-on-drawer-block")
    ).not.toBeInTheDocument();
    // Opening it shows its rows: the group expands, and the remembered open flag stays.
    await user.click(drawer);
    expect(toggleGroup).toHaveBeenCalledWith("project:ws-alpha");
    expect(toggle).not.toHaveBeenCalled();
  });

  it("Should open a closed drawer and expand its collapsed group from the toggle", async () => {
    mockListAgentInstances.mockResolvedValue(agents(2));
    const toggleGroup = vi.fn<(key: string) => void>();
    const user = userEvent.setup();
    renderList({
      sessions: [],
      view: drawerView({ collapsedGroupKeys: new Set(["project:ws-alpha"]), toggleGroup }),
    });

    await user.click(await screen.findByRole("button", { name: "Always-on agents, 2, collapsed" }));
    expect(toggle).toHaveBeenCalledWith("project:ws-alpha");
    expect(toggleGroup).toHaveBeenCalledWith("project:ws-alpha");
  });

  it("Should say the agents failed to load, and retry, instead of dropping the drawer", async () => {
    const pending: ((reason: Error) => void)[] = [];
    mockListAgentInstances.mockImplementation(
      () => new Promise((_resolve, reject) => pending.push(reject))
    );
    const user = userEvent.setup();
    renderList({ sessions: [], view: drawerView() });

    // The status region is mounted, and empty, before the read settles, so the failure only fills
    // its text and screen readers announce it.
    const prefix = "session-sidebar-group-project:ws-alpha-always-on-drawer-read";
    const status = await screen.findByTestId(`${prefix}-status`);
    expect(status).toHaveAttribute("role", "status");
    expect(status).toBeEmptyDOMElement();
    expect(screen.queryByTestId(`${prefix}-retry`)).not.toBeInTheDocument();

    await act(async () => pending.forEach(reject => reject(new Error("down"))));
    await waitFor(() => expect(status).toHaveTextContent("Couldn’t load always-on agents"));
    expect(screen.getByTestId(`${prefix}-status`)).toBe(status);
    expect(screen.queryByRole("button", { name: /^Always-on agents, / })).not.toBeInTheDocument();
    // Retry sits beside the region, not inside it.
    const retry = screen.getByTestId(`${prefix}-retry`);
    expect(status).not.toContainElement(retry);
    let recover: (rows: AgentInstancePayload[]) => void = () => undefined;
    mockListAgentInstances
      .mockReset()
      .mockImplementation(() => new Promise(resolve => (recover = resolve)));
    await user.click(retry);
    await waitFor(() => expect(mockListAgentInstances).toHaveBeenCalled());
    // While the reread runs, Retry stays mounted and focused, and the status keeps its text.
    expect(retry).toBeInTheDocument();
    expect(retry).toHaveFocus();
    expect(status).toHaveTextContent("Couldn’t load always-on agents");
    await act(async () => recover(agents(2)));
    expect(
      await screen.findByRole("button", { name: "Always-on agents, 2, collapsed" })
    ).toBeInTheDocument();
    // Recovered: the region stays mounted and empties again.
    expect(status).toBeEmptyDOMElement();
  });

  it("Should report a profile the read could not reach beside the agents it did, and reread [#2471]", async () => {
    mockListAgentInstances.mockResolvedValue(agents(2));
    mockUnreadAgentProfiles.profiles = ["default"];
    const user = userEvent.setup();
    renderList({ sessions: [], view: drawerView() });

    const prefix = "session-sidebar-group-project:ws-alpha-always-on-drawer-read";
    // The agents the read reached keep their toggle, and the gap is said with a Retry beside it.
    expect(
      await screen.findByRole("button", { name: "Always-on agents, 2, collapsed" })
    ).toBeInTheDocument();
    const status = screen.getByTestId(`${prefix}-status`);
    expect(status).toHaveTextContent("Couldn’t load always-on agents");

    const reads = mockListAgentInstances.mock.calls.length;
    mockUnreadAgentProfiles.profiles = [];
    await user.click(screen.getByTestId(`${prefix}-retry`));
    await waitFor(() => expect(mockListAgentInstances.mock.calls.length).toBeGreaterThan(reads));
    await waitFor(() => expect(status).toBeEmptyDOMElement());
    expect(
      screen.getByRole("button", { name: "Always-on agents, 2, collapsed" })
    ).toBeInTheDocument();
  });

  it("Should report an unread profile as a failure where no agent here was read [#2471]", async () => {
    mockListAgentInstances.mockResolvedValue(agents(1, () => ({ workspace_id: "ws-other" })));
    mockUnreadAgentProfiles.profiles = ["default"];
    renderList({ sessions: [], view: drawerView() });

    const prefix = "session-sidebar-group-project:ws-alpha-always-on-drawer-read";
    await waitFor(() =>
      expect(screen.getByTestId(`${prefix}-status`)).toHaveTextContent(
        "Couldn’t load always-on agents"
      )
    );
    expect(screen.getByTestId(`${prefix}-retry`)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Always-on agents, / })).not.toBeInTheDocument();
  });

  it("Should report once, at list level, an unread profile whose project group is hidden [#2471]", async () => {
    // All profiles reads default and marketing; marketing's agents went unread, so its agent-only
    // project has no rows and no read resident, and its group is hidden.
    setProfileView({ kind: "aggregate" });
    mockListAgentInstances.mockResolvedValue([]);
    mockUnreadAgentProfiles.profiles = ["marketing"];
    const user = userEvent.setup();
    renderList({ sessions: [], view: drawerView({ groups: [] }) });

    const status = await screen.findByTestId("session-sidebar-always-on-read-status");
    await waitFor(() => expect(status).toHaveTextContent("Couldn’t load always-on agents"));
    expect(screen.getAllByText("Couldn’t load always-on agents")).toHaveLength(1);

    const reads = mockListAgentInstances.mock.calls.length;
    mockUnreadAgentProfiles.profiles = [];
    await user.click(screen.getByTestId("session-sidebar-always-on-read-retry"));
    await waitFor(() => expect(mockListAgentInstances.mock.calls.length).toBeGreaterThan(reads));
    await waitFor(() => expect(status).toBeEmptyDOMElement());
  });

  it("Should report a failed read at list level when no group is shown, and retry [#2471]", async () => {
    mockListAgentInstances.mockRejectedValue(new Error("down"));
    const user = userEvent.setup();
    renderList({ sessions: [], view: drawerView({ groups: [] }) });

    const status = await screen.findByTestId("session-sidebar-always-on-read-status");
    await waitFor(() => expect(status).toHaveTextContent("Couldn’t load always-on agents"));
    mockListAgentInstances.mockReset().mockResolvedValue(agents(1));
    await user.click(screen.getByTestId("session-sidebar-always-on-read-retry"));
    await waitFor(() => expect(mockListAgentInstances).toHaveBeenCalled());
    await waitFor(() => expect(status).toBeEmptyDOMElement());
  });

  it("Should report a failed read at list level beside the shown group's own notice [#2471 O-1]", async () => {
    // Under All projects a project that holds only agents is hidden without its agent read, so the
    // list says so even while shown groups carry their own notices.
    mockListAgentInstances.mockRejectedValue(new Error("down"));
    const user = userEvent.setup();
    renderList({ sessions: [], view: drawerView({ allProjects: true }) });

    const group = "session-sidebar-group-project:ws-alpha-always-on-drawer-read";
    const list = "session-sidebar-always-on-read";
    await waitFor(() =>
      expect(screen.getByTestId(`${list}-status`)).toHaveTextContent(
        "Couldn’t load always-on agents"
      )
    );
    expect(screen.getByTestId(`${group}-status`)).toHaveTextContent(
      "Couldn’t load always-on agents"
    );
    // One list-level notice, with its own Retry and test ids beside the group's.
    expect(screen.getAllByTestId(`${list}-status`)).toHaveLength(1);
    expect(screen.getAllByTestId(`${list}-retry`)).toHaveLength(1);
    expect(screen.getByTestId(`${list}-retry`)).not.toBe(screen.getByTestId(`${group}-retry`));

    mockListAgentInstances.mockReset().mockResolvedValue(agents(1));
    await user.click(screen.getByTestId(`${list}-retry`));
    await waitFor(() => expect(mockListAgentInstances).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByTestId(`${list}-status`)).toBeEmptyDOMElement());
    expect(screen.getByTestId(`${group}-status`)).toBeEmptyDOMElement();
  });

  it("Should leave an unread profile to the shown group that reports it, never twice [#2471]", async () => {
    mockListAgentInstances.mockResolvedValue(agents(2));
    mockUnreadAgentProfiles.profiles = ["default"];
    renderList({ sessions: [], view: drawerView() });

    const group = "session-sidebar-group-project:ws-alpha-always-on-drawer-read-status";
    await waitFor(() =>
      expect(screen.getByTestId(group)).toHaveTextContent("Couldn’t load always-on agents")
    );
    expect(screen.getByTestId("session-sidebar-always-on-read-status")).toBeEmptyDOMElement();
    expect(screen.getAllByText("Couldn’t load always-on agents")).toHaveLength(1);
  });

  it("UT-026: Should show no toggle for a project without agents, and Inline shows none either", async () => {
    mockListAgentInstances.mockResolvedValue(agents(2, () => ({ workspace_id: "ws-other" })));
    const { update } = renderList({ sessions: [], view: drawerView() });
    // The toolbar's Always-on shelf toggle is always shown (US-007); only drawer toggles count.
    const drawerToggles = () =>
      document.querySelectorAll('[data-testid$="-always-on-drawer"]').length;
    expect(await screen.findByText("My own work")).toBeInTheDocument();
    expect(drawerToggles()).toBe(0);

    mockListAgentInstances.mockResolvedValue(agents(2));
    update([], drawerView({ alwaysOnPlacement: "inline", placementParams: {} }));
    expect(await screen.findByText("My own work")).toBeInTheDocument();
    expect(drawerToggles()).toBe(0);
  });

  it("UT-028: Should show the read-error notice with retry when the open drawer's read fails", async () => {
    mockListAgentInstances.mockResolvedValue(agents(1));
    onlyStatus = 500;
    opened.add("project:ws-alpha");
    renderList({ sessions: [], view: drawerView() });

    expect(
      await screen.findByTestId(
        "session-sidebar-group-project:ws-alpha-always-on-drawer-block-retry"
      )
    ).toBeInTheDocument();
    // The header count stays from the instance read.
    expect(
      screen.getByRole("button", { name: "Always-on agents, 1, expanded" })
    ).toBeInTheDocument();
  });

  it("UT-029: Should cap the count at 99+", async () => {
    mockListAgentInstances.mockResolvedValue(agents(100));
    renderList({ sessions: [], view: drawerView() });

    const drawer = await screen.findByRole("button", { name: "Always-on agents, 99+, collapsed" });
    expect(within(drawer).getByText("99+")).toBeInTheDocument();
  });

  it("UT-033/UT-035: Should mark the closed toggle with the needs-you signal and the open agent", async () => {
    mockListAgentInstances.mockResolvedValue(
      agents(4, index => (index === 0 ? { needs_attention: true } : { activity: "working" }))
    );
    renderList({ sessions: [], view: drawerView(), currentSessionId: "sess-main-0" });

    const drawer = await screen.findByRole("button", {
      name: "Always-on agents, 4, collapsed, 1 needs you",
    });
    expect(drawer).toHaveAttribute("aria-current", "page");
    expect(toggle).not.toHaveBeenCalled();
  });

  it("UT-033: Should plate the toggle for a child of the main and not for a child of an operator fork of it [BUG-2]", async () => {
    mockListAgentInstances.mockResolvedValue(agents(1));
    const lineage = (kind: string, parent: string) =>
      ({ kind, parent_session_id: parent, root_session_id: "sess-main-0" }) as never;
    details = {
      "fork-1": row("fork-1", { lineage: lineage("fork", "sess-main-0") }),
      "fork-child": row("fork-child", { lineage: lineage("spawn", "fork-1") }),
      "child-1": row("child-1", { lineage: lineage("spawn", "sess-main-0") }),
    };
    const { update } = renderList({
      sessions: [],
      view: drawerView(),
      currentSessionId: "fork-child",
    });
    const drawer = await screen.findByRole("button", { name: "Always-on agents, 1, collapsed" });
    // The walk reads the fork's own lineage before it settles outside the thread.
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(
          ([input]) => new URL((input as Request).url).pathname === "/api/sessions/fork-1"
        )
      ).toBe(true)
    );
    await waitFor(() => expect(drawer).not.toHaveAttribute("aria-current"));

    update([], drawerView(), "child-1");
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Always-on agents, 1, collapsed" })
      ).toHaveAttribute("aria-current", "page")
    );
  });

  it("UT-035: Should name the toggle in Brazilian Portuguese", async () => {
    const previous = getLocalePreference();
    setLocalePreference("pt-BR");
    try {
      mockListAgentInstances.mockResolvedValue(
        agents(4, index => ({ needs_attention: index === 0 }))
      );
      renderList({ sessions: [], view: drawerView() });
      expect(
        await screen.findByRole("button", {
          name: "Agentes sempre ativos, 4, recolhida, 1 precisa de você",
        })
      ).toBeInTheDocument();
    } finally {
      setLocalePreference(previous);
    }
  });

  it("UT-050: Should put one drawer at the top of a flat list", async () => {
    mockListAgentInstances.mockResolvedValue(agents(3));
    renderList({
      sessions: [OWN],
      view: drawerView({
        storedGroupBy: "none",
        groupBy: "none",
        groupByOptions: ["none"],
        groups: [],
        catalog: sessionListCatalogFixture({ sessions: [OWN] }),
        scope: { kind: "project", workspaceId: "ws-alpha" },
        lens: { profile: "default" },
      }),
    });

    const drawer = await screen.findByRole("button", { name: "Always-on agents, 3, collapsed" });
    expect(drawer.closest('[data-slot="always-on-top-drawer"]')).not.toBeNull();
    expect(
      drawer.compareDocumentPosition(screen.getByText("My own work")) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  it("UT-010: Should offer the Always-on agents choice in the List's View options only", async () => {
    const user = userEvent.setup();
    const setAlwaysOn = vi.fn();
    renderList({ view: { ...view, alwaysOn: "inline", setAlwaysOn } });

    await user.click(screen.getByRole("button", { name: "View options" }));
    expect(await screen.findByTestId("session-sidebar-always-on-inline")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByRole("menuitemradio", { name: "Avatar strip" })).toBeInTheDocument();
    await user.click(screen.getByRole("menuitemradio", { name: "Drawer" }));
    expect(setAlwaysOn).toHaveBeenCalledWith("drawer");
  });
});

// #2471 US-005/US-006: under Avatar strip each project or profile group carries the restored strip
// of its own agents (User-scope agents in the User group), the group's rows read without instance
// threads, and a headerless list gets one strip at its top. A suspended placement renders none.
describe("Always-on strip (#2471)", () => {
  const WORKSPACES = [{ id: "ws-alpha", name: "Alpha" }];
  const facet = (all: number) => ({
    terminal_approvals: 0,
    instances_needing_attention: 0,
    all,
    working: 0,
    needs_you: 0,
    finished: 0,
    idle: all,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  });
  const OWN = {
    ...primarySessionFixture,
    id: "own-1",
    name: "My own work",
    archived_at: null,
    state: "active",
    workspace_id: "ws-alpha",
    profile_id: "default",
    profile_name: "default",
  } as SessionPayload;
  const AGENTS = [
    agentInstanceFixture({ id: "alpha-agent", workspace_id: "ws-alpha", label: "Alpha agent" }),
    agentInstanceFixture({
      id: "user-agent",
      workspace_id: "",
      scope: "@user",
      label: "User agent",
    }),
    agentInstanceFixture({
      id: "ops-agent",
      workspace_id: "ws-alpha",
      label: "Ops agent",
      profile_id: "prof-ops",
      profile_name: "ops",
    }),
  ];
  let fetcher: MockInstance<typeof globalThis.fetch>;

  function stripView(overrides: Partial<SessionListViewModel> = {}) {
    return sessionListViewFixture({
      ...view,
      storedGroupBy: "project",
      groupBy: "project",
      groupByOptions: ["none", "project", "profile"],
      groupFilters: { limit: 100, instance_threads: "exclude" },
      groups: projectSessionGroups(
        {
          by_workspace: [
            { workspace_id: "ws-alpha", facets: facet(1) },
            { workspace_id: "", facets: facet(1) },
          ],
        },
        { workspaces: WORKSPACES, lens: { profile: "default" } },
        "en"
      ),
      alwaysOn: "strip",
      alwaysOnPlacement: "strip",
      placementParams: { instance_threads: "exclude" },
      ...overrides,
    });
  }

  const seatsIn = (groupKey: string) =>
    within(
      within(
        document.querySelector(`section[data-group-key="${groupKey}"]`) as HTMLElement
      ).getByRole("toolbar", { name: "Always-on agents" })
    )
      .getAllByRole("button")
      .map(seat => seat.dataset.testid);

  beforeEach(() => {
    mockListAgentInstances.mockResolvedValue(AGENTS);
    fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL((input as Request).url);
      const json = (body: unknown, status = 200) =>
        new Response(JSON.stringify(body), {
          status,
          headers: { "content-type": "application/json" },
        });
      if (url.pathname.endsWith("/session-folders")) return json({ folders: [] });
      if (url.pathname === "/api/workspaces") return json({ workspaces: [] });
      if (url.pathname !== "/api/sessions") return json({ error: "not found" }, 404);
      const mode = url.searchParams.get("instance_threads");
      return json({
        sessions: [OWN],
        page: { has_more: false, limit: 100 },
        ...(mode ? { instance_threads: mode } : {}),
      });
    });
  });

  afterEach(() => {
    fetcher.mockRestore();
    mockListAgentInstances.mockReset().mockResolvedValue([]);
  });

  it("Should seat each project's agents under its header and User-scope agents in the User group [US-005 AC-1/AC-4/AC-5]", async () => {
    renderList({ sessions: [], view: stripView() });

    await screen.findAllByRole("toolbar", { name: "Always-on agents" });
    expect(seatsIn("user")).toEqual(["always-on-seat-user-agent"]);
    expect(seatsIn("project:ws-alpha")).toContain("always-on-seat-alpha-agent");
    expect(seatsIn("project:ws-alpha")).not.toContain("always-on-seat-user-agent");
    expect(await screen.findAllByText("My own work")).not.toHaveLength(0);
    // The strip replaces the drawer: no toggle, and the group rows carry no instance thread.
    expect(screen.queryByRole("button", { name: /^Always-on agents,/ })).not.toBeInTheDocument();
    const reads = fetcher.mock.calls
      .map(([input]) => new URL((input as Request).url))
      .filter(url => url.pathname === "/api/sessions");
    expect(reads.every(url => url.searchParams.get("instance_threads") === "exclude")).toBe(true);
  });

  it("Should say the agents failed to load, and retry, instead of dropping the strip", async () => {
    const pending: ((reason: Error) => void)[] = [];
    mockListAgentInstances.mockImplementation(
      () => new Promise((_resolve, reject) => pending.push(reject))
    );
    renderList({ sessions: [], view: stripView() });

    // Mounted and empty before the read settles; the failure only fills its text.
    const prefix = "always-on-strip-project:ws-alpha-read";
    const status = await screen.findByTestId(`${prefix}-status`);
    expect(status).toHaveAttribute("role", "status");
    expect(status).toBeEmptyDOMElement();

    await act(async () => pending.forEach(reject => reject(new Error("down"))));
    await waitFor(() => expect(status).toHaveTextContent("Couldn’t load always-on agents"));
    expect(screen.getByTestId(`${prefix}-status`)).toBe(status);
    const retry = screen.getByTestId(`${prefix}-retry`);
    expect(retry).toBeVisible();
    expect(status).not.toContainElement(retry);
    expect(screen.queryByRole("toolbar", { name: "Always-on agents" })).not.toBeInTheDocument();

    // While the reread runs, Retry stays mounted and focused, and the status keeps its text.
    let recover: (rows: AgentInstancePayload[]) => void = () => undefined;
    mockListAgentInstances
      .mockReset()
      .mockImplementation(() => new Promise(resolve => (recover = resolve)));
    const user = userEvent.setup();
    await user.click(retry);
    await waitFor(() => expect(mockListAgentInstances).toHaveBeenCalled());
    expect(retry).toBeInTheDocument();
    expect(retry).toHaveFocus();
    expect(status).toHaveTextContent("Couldn’t load always-on agents");
    await act(async () => recover(AGENTS));
    expect(await screen.findAllByRole("toolbar", { name: "Always-on agents" })).not.toHaveLength(0);
    expect(status).toBeEmptyDOMElement();
  });

  it("Should hide the strip with its collapsed group [US-005 EC-2]", async () => {
    renderList({
      sessions: [],
      view: stripView({ collapsedGroupKeys: new Set(["project:ws-alpha"]) }),
    });

    await screen.findAllByRole("toolbar", { name: "Always-on agents" });
    expect(screen.queryByTestId("always-on-seat-alpha-agent")).not.toBeInTheDocument();
    expect(seatsIn("user")).toEqual(["always-on-seat-user-agent"]);
  });

  it("UT-051: Should put one strip in each profile group with that profile's agents in scope", async () => {
    // The same profile's agents in User scope and in another project stay out (R1-01, BR-3).
    mockListAgentInstances.mockResolvedValue([
      ...AGENTS,
      agentInstanceFixture({ id: "beta-agent", workspace_id: "ws-beta", label: "Beta agent" }),
    ]);
    const owners = [
      { id: "default", name: "default", archived: false },
      { id: "prof-ops", name: "ops", archived: false },
    ];
    const groups = profileSessionGroups(
      {
        by_profile: [
          { profile_id: "default", facets: facet(1) },
          { profile_id: "prof-ops", facets: facet(1) },
        ],
      },
      { profiles: owners, scope: { kind: "project", workspaceId: "ws-alpha" } }
    );
    renderList({
      sessions: [],
      view: stripView({ storedGroupBy: "profile", groupBy: "profile", groups }),
    });

    await waitFor(() =>
      expect(screen.getAllByRole("toolbar", { name: "Always-on agents" })).toHaveLength(2)
    );
    expect(seatsIn("profile:default")).toEqual(["always-on-seat-alpha-agent"]);
    expect(seatsIn("profile:prof-ops")).toEqual(["always-on-seat-ops-agent"]);
  });

  it("Should put one strip at the top of a flat list [US-006 AC-1]", async () => {
    renderList({
      sessions: [OWN],
      view: stripView({
        storedGroupBy: "none",
        groupBy: "none",
        groupByOptions: ["none"],
        groups: [],
        catalog: sessionListCatalogFixture({ sessions: [OWN] }),
        scope: { kind: "project", workspaceId: "ws-alpha" },
        lens: { profile: "default" },
      }),
    });

    const strip = await screen.findByRole("toolbar", { name: "Always-on agents" });
    expect(within(strip).queryByTestId("always-on-seat-user-agent")).not.toBeInTheDocument();
    expect(within(strip).getByTestId("always-on-seat-alpha-agent")).toBeInTheDocument();
    expect(
      strip.compareDocumentPosition(screen.getByText("My own work")) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  it("Should render no strip while the placement is suspended by a filter or search [BR-8]", async () => {
    // A results view renders Inline: the view model reports `inline` with no placement params.
    renderList({
      sessions: [],
      view: stripView({
        alwaysOnPlacement: "inline",
        placementParams: {},
        groupFilters: { limit: 100 },
      }),
    });

    expect(await screen.findAllByText("My own work")).not.toHaveLength(0);
    expect(screen.queryByRole("toolbar", { name: "Always-on agents" })).not.toBeInTheDocument();
  });

  it.each([
    { layout: "grouped", overrides: {} },
    {
      layout: "flat",
      overrides: {
        storedGroupBy: "none",
        groupBy: "none",
        groupByOptions: ["none"],
        groups: [],
        catalog: sessionListCatalogFixture({ sessions: [OWN] }),
        scope: { kind: "project", workspaceId: "ws-alpha" },
      } satisfies Partial<SessionListViewModel>,
    },
  ])(
    "Should mount no always-on placement read under Inline ($layout) [US-002]",
    async ({ overrides }) => {
      renderList({
        sessions: [OWN],
        currentSessionId: "own-1",
        view: stripView({
          alwaysOn: "inline",
          alwaysOnPlacement: "inline",
          placementParams: {},
          groupFilters: { limit: 100 },
          ...overrides,
        }),
      });

      expect(await screen.findAllByText("My own work")).not.toHaveLength(0);
      // No drawer or strip, and none of the reads placement adds: the open session's lineage and
      // any `instance_threads` catalog read. Group catalogs read the profile scope as before.
      expect(screen.queryByRole("toolbar", { name: "Always-on agents" })).not.toBeInTheDocument();
      expect(document.querySelectorAll('[data-testid$="-always-on-drawer"]')).toHaveLength(0);
      const urls = fetcher.mock.calls.map(([input]) => new URL((input as Request).url));
      expect(urls.filter(url => url.pathname.startsWith("/api/sessions/"))).toEqual([]);
      expect(urls.filter(url => url.searchParams.has("instance_threads"))).toEqual([]);
    }
  );
});

// Invariant (US-007): the Always-on shelf is a fourth toolbar shelf, exclusive with Archive, Later
// and Pinned; its toggle counts the non-archived agents in scope and carries their loudest signal
// while off; on, the list shows the agents' main sessions alone, flat, with location lines.
// Owner: SessionList toolbar and shelf body (the Pinned shelf's suite above).
describe("Always-on shelf (#2471)", () => {
  const PROJECT = "ws-alpha";
  const agents = (patches: Partial<AgentInstancePayload>[]) =>
    patches.map((patch, index) =>
      agentInstanceFixture({
        id: `ainst-${index}`,
        main_session_id: `sess-main-${index}`,
        workspace_id: PROJECT,
        ...patch,
      })
    );
  const main = (id: string, patch: Partial<SessionPayload> = {}) =>
    ({
      ...primarySessionFixture,
      id,
      name: `Agent ${id}`,
      archived_at: null,
      state: "active",
      workspace_id: PROJECT,
      instance_id: `ainst-${id}`,
      ...patch,
    }) as SessionPayload;
  const agentRead = (rows: SessionPayload[], extra: Partial<MultiComputerPinnedRead> = {}) => ({
    sessions: rows,
    loading: false,
    failed: false,
    more: false,
    retry: vi.fn(),
    ...extra,
  });
  const shelfView = (overrides: Partial<SessionListViewModel> = {}): SessionListViewModel => ({
    ...view,
    scope: { kind: "project", workspaceId: PROJECT },
    ...overrides,
  });

  afterEach(() => {
    mockListAgentInstances.mockReset().mockResolvedValue([]);
  });

  it("UT-060/UT-061/UT-064/UT-065: Should count the agents in scope, signal while off, and switch shelves", async () => {
    mockListAgentInstances.mockResolvedValue(
      agents([
        { needs_attention: true },
        { activity: "working" },
        {},
        // An archived row the wire may still carry (the payload type omits it) never counts.
        { state: "archived" as AgentInstancePayload["state"] },
        { workspace_id: "ws-other" },
      ])
    );
    const user = userEvent.setup();
    const setShelf = vi.fn();
    const { update } = renderList({ sessions, view: shelfView({ setShelf }) });

    const toggle = await screen.findByRole("button", {
      name: "Always-on agents, 3, 1 needs you",
    });
    expect(toggle).toHaveAttribute("data-testid", "session-sidebar-always-on-shelf");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("session-sidebar-always-on-shelf-count")).toHaveTextContent("3");
    expect(toggle.querySelector('[data-slot="session-always-on-toggle-needs_you"]')).not.toBeNull();
    await user.click(toggle);
    expect(setShelf).toHaveBeenLastCalledWith("always_on");

    // On: the rows carry the signal, Pinned stays off, the toggle announces the shelf.
    update(sessions, shelfView({ setShelf, shelf: "always_on", pinned: agentRead([]) }));
    const on = screen.getByTestId("session-sidebar-always-on-shelf");
    expect(on).toHaveAttribute("aria-pressed", "true");
    expect(on).toHaveAccessibleName("Always-on agents, 3");
    expect(on.querySelector('[data-slot^="session-always-on-toggle-"]')).toBeNull();
    expect(screen.getByTestId("session-sidebar-pinned-shelf")).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    const announced = () =>
      [...document.querySelectorAll('[aria-live="polite"]')].map(region => region.textContent);
    expect(announced()).toContain("Always-on agents");

    // Pinned replaces it; off returns to the active list.
    await user.click(screen.getByTestId("session-sidebar-pinned-shelf"));
    expect(setShelf).toHaveBeenLastCalledWith("pinned");
    await user.click(on);
    expect(setShelf).toHaveBeenLastCalledWith("active");
  });

  // IT-012 (BR-9): the shelf lists the list's rows; a pin read or Needs-you read kept for the
  // toolbar never renders, orders or counts rows there.
  it("IT-012: Should list the agents as the body's rows, with no top tabs, each once", async () => {
    const local = main("local-main", { name: "Triage" });
    const other = main("other-main", { name: "Nightly", pinned_at: "2026-11-18T09:00:00Z" });
    const pins = agentRead([other, sessions[0]!]);
    const shelf = shelfView({
      shelf: "always_on",
      pinned: pins,
      needsYou: { sessions: [sessions[0]!], loading: false, failed: false, more: false },
    });
    renderList({ sessions: [local, other], view: shelf });

    expect(await screen.findByTestId("session-sidebar-session-local-main")).toBeVisible();
    expect(screen.getAllByTestId("session-sidebar-session-other-main")).toHaveLength(1);
    expect(screen.queryByTestId("session-sidebar-session-running")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-tab-needs-you")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-pinned")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-sidebar-pinned-shelf-count")).not.toBeInTheDocument();
    const threads = buildSessionListShelfThreads("always_on", [local, other], "");
    expect(sessionListVisibleCount(shelf, pins, threads, "")).toBe(2);
  });

  // IT-007 (US-002 EC-2): a computer whose daemon predates the shelf keeps its note and is never
  // read; the reads of every other computer go on.
  // IT-007 (US-002 EC-2): through the whole list, an older computer keeps its note and is never
  // asked for the shelf's rows; the current one is read. Scoped to the older computer, its note
  // stands alone.
  describe("IT-007: older computers", () => {
    const registry = {
      local: DEFAULT_COMPUTERS_LIST.local,
      computers: [
        {
          ...DEFAULT_COMPUTERS_LIST.computers[0]!,
          id: "cmp_devbox",
          name: "devbox",
          version: "0.8.22",
          status: "connected" as const,
          enabled: true,
        },
        {
          ...DEFAULT_COMPUTERS_LIST.computers[0]!,
          id: "cmp_old",
          name: "oldbox",
          version: "0.8.5",
          status: "connected" as const,
          enabled: true,
        },
      ],
    };
    const emptyFacets = {
      all: 0,
      working: 0,
      needs_you: 0,
      idle: 0,
      finished: 0,
      terminal_approvals: 0,
      instances_needing_attention: 0,
      board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
    };
    let requested: URL[] = [];
    let fetcher: MockInstance<typeof globalThis.fetch>;
    beforeEach(() => {
      requested = [];
      fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL((input as Request).url);
        requested.push(url);
        const path = url.pathname.replace(/^\/c\/[^/]+/, "");
        if (path === "/api/computers") return Response.json(registry);
        if (path === "/api/sessions/facets") {
          return Response.json({ facets: emptyFacets, by_workspace: [], by_profile: [] });
        }
        if (path === "/api/sessions") {
          return Response.json({ sessions: [], page: { has_more: false, limit: 100 } });
        }
        if (path === "/api/workspaces") return Response.json({ workspaces: [] });
        if (path === "/api/profiles") {
          return Response.json([{ id: "default", name: "default", default: true }]);
        }
        return Response.json({ error: "not found" }, { status: 404 });
      });
    });
    afterEach(async () => {
      fetcher.mockRestore();
      await act(async () => {
        sessionSidebarStore.trigger.computerScopeChanged({
          scopeId: SHELL_WORKTREE_SCOPE,
          computerScope: "all",
        });
      });
    });
    const oldReads = () =>
      requested.filter(url => url.pathname.startsWith("/c/cmp_old/api/sessions"));
    async function renderWithComputers(overrides: Partial<SessionListViewModel> = {}) {
      const list = renderList({
        sessions: [],
        view: shelfView({ shelf: "always_on", ...overrides }),
      });
      await act(async () => {
        list.queryClient.setQueryData(computerRegistryKeys.list(), registry);
      });
      return list;
    }

    it("Should note the older computer and send it no request for the shelf", async () => {
      await renderWithComputers();

      expect(
        await screen.findByTestId("session-sidebar-always-on-older-cmp_old")
      ).toHaveTextContent("oldbox runs an older CompozyOS.");
      expect(
        screen.queryByTestId("session-sidebar-always-on-older-cmp_devbox")
      ).not.toBeInTheDocument();
      // The linked computers are reached, but the older one is never asked for sessions.
      await waitFor(() =>
        expect(requested.some(url => url.pathname.startsWith("/c/cmp_devbox/api/"))).toBe(true)
      );
      expect(oldReads()).toEqual([]);
    });

    // Greptile round 1: a Filter that matches nothing on the readable computers still shows the
    // older computer's note, since that computer was never asked.
    it("Should keep the older computer's note when the Filter matches nothing", async () => {
      const list = renderList({
        sessions: [],
        view: shelfView({ shelf: "always_on", filtering: true }),
      });
      await act(async () => {
        list.queryClient.setQueryData(computerRegistryKeys.list(), registry);
      });

      expect(await screen.findByTestId("session-sidebar-filter-empty")).toBeInTheDocument();
      expect(screen.getByTestId("session-sidebar-always-on-older-cmp_old")).toHaveTextContent(
        "oldbox runs an older CompozyOS."
      );
      expect(oldReads()).toEqual([]);
    });

    it("Should show only the note when the list is scoped to the older computer", async () => {
      await act(async () => {
        sessionSidebarStore.trigger.computerScopeChanged({
          scopeId: SHELL_WORKTREE_SCOPE,
          computerScope: "cmp_old",
        });
      });
      // A settled search text: the message search must not reach the older computer either.
      await renderWithComputers({
        search: "deploy",
        groupFilters: { q: "deploy" },
        messageScopes: [{ q: "deploy" }],
      });

      expect(
        await screen.findByTestId("session-sidebar-always-on-older-cmp_old")
      ).toBeInTheDocument();
      expect(
        screen.queryByTestId("session-sidebar-always-on-agents-empty")
      ).not.toBeInTheDocument();
      expect(document.querySelector("[data-testid^='session-sidebar-computer-']")).toBeNull();
      // The older computer is reached for its workspaces, so its reads have run by now; none of
      // them asks for sessions.
      await waitFor(() =>
        expect(requested.some(url => url.pathname.startsWith("/c/cmp_old/api/workspaces"))).toBe(
          true
        )
      );
      expect(oldReads()).toEqual([]);
    });
  });

  // CodeRabbit round 1: a computer's own body on the grouped shelves names the shelf's population
  // when it is empty, and offers Retry when its own read fails.
  describe("Grouped shelves on one linked computer", () => {
    const registry = {
      local: DEFAULT_COMPUTERS_LIST.local,
      computers: [
        {
          ...DEFAULT_COMPUTERS_LIST.computers[0]!,
          id: "cmp_devbox",
          name: "devbox",
          version: "0.8.22",
          status: "connected" as const,
          enabled: true,
        },
      ],
    };
    let failing = false;
    let fetcher: MockInstance<typeof globalThis.fetch>;
    beforeEach(() => {
      failing = false;
      fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL((input as Request).url);
        const path = url.pathname.replace(/^\/c\/[^/]+/, "");
        if (path === "/api/computers") return Response.json(registry);
        // Ungrouped, the computer's body reads its own flat catalog.
        if (path === "/api/settings/shell") {
          return Response.json({ config: { sessions: { group_by: "none" } } });
        }
        if (path === "/api/sessions/facets") {
          const all = failing ? 1 : 0;
          return Response.json({
            facets: {
              all,
              working: 0,
              needs_you: 0,
              idle: all,
              finished: 0,
              terminal_approvals: 0,
              instances_needing_attention: 0,
              board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
            },
            by_workspace: [],
            by_profile: [],
          });
        }
        if (path === "/api/sessions") {
          return failing
            ? Response.json({ error: "unreachable" }, { status: 503 })
            : Response.json({ sessions: [], page: { has_more: false, limit: 100 } });
        }
        if (path === "/api/workspaces") return Response.json({ workspaces: [] });
        if (path === "/api/profiles") {
          return Response.json([{ id: "default", name: "default", default: true }]);
        }
        return Response.json({ error: "not found" }, { status: 404 });
      });
    });
    afterEach(async () => {
      fetcher.mockRestore();
      await act(async () => {
        sessionSidebarStore.trigger.computerScopeChanged({
          scopeId: SHELL_WORKTREE_SCOPE,
          computerScope: "all",
        });
        sessionListShelfStore.trigger.shelfChanged({
          scopeId: SHELL_WORKTREE_SCOPE,
          shelf: "active",
        });
      });
    });
    async function renderScoped(shelf: "pinned" | "always_on") {
      // The computer's own view reads the window's shelf, as the list's does.
      await act(async () => {
        sessionSidebarStore.trigger.computerScopeChanged({
          scopeId: SHELL_WORKTREE_SCOPE,
          computerScope: "cmp_devbox",
        });
        sessionListShelfStore.trigger.shelfChanged({ scopeId: SHELL_WORKTREE_SCOPE, shelf });
      });
      const list = renderList({ sessions: [], view: shelfView({ shelf, allProjects: true }) });
      await act(async () => {
        list.queryClient.setQueryData(computerRegistryKeys.list(), registry);
      });
    }

    it("Should name the Pinned shelf's population on an empty linked computer", async () => {
      await renderScoped("pinned");

      const empty = await screen.findByTestId("session-sidebar-cmp_devbox-pinned-empty");
      expect(empty).toHaveTextContent("Choose Pin to top on a session to keep it here.");
      expect(screen.queryByText(/No sessions on devbox/)).not.toBeInTheDocument();
    });

    it("Should name the Always-on shelf's population on an empty linked computer", async () => {
      await renderScoped("always_on");

      expect(
        await screen.findByTestId("session-sidebar-cmp_devbox-always-on-agents-empty")
      ).toHaveTextContent(/No always-on agents/);
      expect(screen.queryByText(/No sessions on devbox/)).not.toBeInTheDocument();
    });

    it("Should offer Retry when the linked computer's own read fails on the shelf", async () => {
      failing = true;
      await renderScoped("always_on");

      expect(
        await screen.findByTestId("session-sidebar-computer-cmp_devbox-retry")
      ).toBeInTheDocument();
    });
  });

  it("IT-007: Should leave only older computers out of the Always-on shelf", () => {
    const source = (key: string, version: string, isLocal = false) => ({
      key,
      isLocal,
      computer: { version },
    });
    const current = source("cmp_devbox", "v0.8.22");
    const old = source("cmp_old", "v0.8.5");
    expect(alwaysOnShelfOmittedSources("always_on", [current, old])).toEqual([old]);
    expect(alwaysOnShelfOmittedSources("pinned", [current, old])).toEqual([]);
  });

  it("IT-011: Should list a main nested under another main as its own row", async () => {
    const outer = main("outer-main", { name: "Lead" });
    // The inner agent's main keeps its stored parent; the shelf still lists it on its own.
    const inner = main("inner-main", {
      name: "Helper",
      tree_parent_session_id: "outer-main",
      lineage: { kind: "spawn", parent_session_id: "outer-main", root_session_id: "outer-main" },
    } as Partial<SessionPayload>);
    const shelf = shelfView({ shelf: "always_on" });
    renderList({ sessions: [outer, inner], view: shelf });

    // Both are rows of their own: the outer agent has no thread to fold the inner one into.
    expect(await screen.findByTestId("session-sidebar-session-outer-main")).toBeVisible();
    expect(screen.getByTestId("session-sidebar-session-inner-main")).toBeVisible();
    expect(screen.queryByTestId("session-sidebar-thread-outer-main")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("session-sidebar-thread-toggle-outer-main")
    ).not.toBeInTheDocument();
    // The header counts the rows it shows: two agents.
    const threads = buildSessionListShelfThreads("always_on", [outer, inner], "");
    expect(threads.map(thread => thread.session.id)).toEqual(["outer-main", "inner-main"]);
    expect(sessionListVisibleCount(shelf, undefined, threads, "")).toBe(2);
  });

  // CodeRabbit round 3: a label read on the Always-on shelf brings the unfiltered ancestors of the
  // agents it lists as context; an ordinary parent session is never a shelf row of its own.
  it("IT-011: Should leave a context parent off the Always-on shelf and keep its nested main", () => {
    const parent = { ...main("plain-parent", { name: "Ordinary" }), listContext: true as const };
    const nested = main("nested-main", {
      name: "Helper",
      tree_parent_session_id: "plain-parent",
      lineage: {
        kind: "spawn",
        parent_session_id: "plain-parent",
        root_session_id: "plain-parent",
      },
    } as Partial<SessionPayload>);

    const alwaysOn = buildSessionListShelfThreads("always_on", [parent, nested], "");
    expect(alwaysOn.map(thread => thread.session.id)).toEqual(["nested-main"]);
    expect(
      buildSessionListShelfThreads("pinned", [parent, nested], "").map(thread => thread.session.id)
    ).toEqual(["plain-parent"]);
  });

  it("IT-006: Should show no count and offer Add always-on agent on an empty shelf", async () => {
    mockListAgentInstances.mockResolvedValue([]);
    renderList({
      sessions: [],
      view: shelfView({
        shelf: "always_on",
        catalog: sessionListCatalogFixture(),
        focusedWorkspaceId: PROJECT,
        focusedScopeName: "alpha",
      }),
    });

    const empty = await screen.findByTestId("session-sidebar-always-on-agents-empty");
    expect(empty).toHaveTextContent(/No always-on agents/);
    expect(within(empty).getByRole("button", { name: "Add always-on agent" })).toBeVisible();
    expect(
      document.querySelector("[data-testid^='session-sidebar-group-'][aria-expanded]")
    ).toBeNull();
    await waitFor(() =>
      expect(screen.getByTestId("session-sidebar-always-on-shelf")).toHaveAccessibleName(
        "Always-on agents"
      )
    );
    expect(screen.queryByTestId("session-sidebar-always-on-shelf-count")).not.toBeInTheDocument();
  });

  it("UT-065: Should name the toggle in Brazilian Portuguese", async () => {
    const previous = getLocalePreference();
    setLocalePreference("pt-BR");
    try {
      mockListAgentInstances.mockResolvedValue(agents([{ activity: "working" }, {}]));
      renderList({ sessions, view: shelfView() });
      expect(
        await screen.findByRole("button", { name: /^Agentes sempre ativos, 2, / })
      ).toHaveAttribute("data-testid", "session-sidebar-always-on-shelf");
    } finally {
      setLocalePreference(previous);
    }
  });
});
