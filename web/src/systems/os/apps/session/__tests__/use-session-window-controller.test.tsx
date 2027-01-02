import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload, SessionAgentMain } from "@/systems/agent";
// Suite: OS session-window controller
// Invariant: context reads run whenever the window is live or the context sidebar is open.
// Invariant: runtime snapshot projection remains render-stable while the runtime store is unchanged.
// Boundary IN: retained-window liveness and inspector query admission.
// Boundary OUT: query transport behavior, owned by each domain hook suite.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import type { SessionPayload } from "@/systems/session";
import { primarySessionFixture } from "@/systems/session/mocks";
import {
  sessionPromptRuntimeInput,
  sessionPromptRuntimeStoreLogic,
  type SessionPromptRuntimeStore,
} from "@/systems/session/stores/session-prompt-runtime-store";

const mocks = vi.hoisted(() => ({
  inspectorOpen: false,
  instances: new Map<string, AgentInstancePayload[]>(),
  instancesRead: {
    settled: true,
    failed: false,
    refused: false,
    readProfiles: ["work", "home"] as string[],
    unreadProfiles: [] as string[],
  },
  limitedMains: {
    mains: undefined as SessionAgentMain[] | undefined,
    pending: false,
  },
  hasLiveGoal: undefined as boolean | undefined,
  sessionCases: vi.fn(),
  sessionCommands: vi.fn(),
  sessionTopbar: vi.fn(),
  sessionUsage: vi.fn(),
  usageTurns: vi.fn(),
  sessionVault: vi.fn(),
  worktreeBindingCall: vi.fn(),
  promptRuntimeStore: null as SessionPromptRuntimeStore | null,
  worktreeBinding: {
    worktreeId: "",
    worktree: undefined as { id: string; state: string } | undefined,
    bound: false,
    worktrees: [],
    forkAvailable: false,
    forkUnavailableReason: undefined,
  },
}));

vi.mock("@/systems/agent", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent")>()),
  useAgentInstances: (computerId = "local") => mocks.instances.get(computerId) ?? [],
  useAgentInstancesState: (computerId = "local") => ({
    instances: mocks.instances.get(computerId) ?? [],
    ...mocks.instancesRead,
  }),
  useSessionAgentMains: (_profile: string, _computerId: string, refused: boolean) =>
    refused ? mocks.limitedMains : { mains: undefined, pending: false },
}));

vi.mock("@/hooks/routes/use-session-clear-dialog", () => ({
  useSessionClearDialog: () => ({ openDialog: vi.fn() }),
}));

vi.mock("@/hooks/routes/use-session-page-controls", () => ({
  useSessionPageControls: () => ({
    canClear: true,
    handleClear: vi.fn(),
    handleQueuePrompt: vi.fn(),
    handleRemoveQueuedPrompt: vi.fn(),
    handleReplaceQueuedPrompt: vi.fn(),
    handleSteerPrompt: vi.fn(),
    handleSteerQueuedPrompt: vi.fn(),
    handleStop: vi.fn(),
    isClearing: false,
    isSessionRunning: false,
    isStopping: false,
    isUnarchiving: false,
  }),
}));

vi.mock("../use-session-window-sidebar", () => ({
  useSessionWindowSidebar: () => ({ open: false, toggle: vi.fn() }),
}));

vi.mock("@/systems/session", () => ({
  sessionSuccessorId: () => null,
  sessionTreeRootId: (session: { id: string }) => session.id,
  useSessionLinkedWork: () => ({
    items: [],
    lead: null,
    count: { total: 0, allPullRequests: true, needsYou: 0 },
  }),
  getSessionPromptRuntimeSnapshot: () => ({ model: "gpt-5.6-terra", provider: "codex" }),
  isSessionTransportDisconnected: () => false,
  SessionTransportChip: () => null,
  useSessionTransportState: () => ({ phase: "live", retry: vi.fn() }),
  useSessionCommands: (...args: unknown[]) => {
    mocks.sessionCommands(...args);
    return { catalog: [], isPending: false, refetch: vi.fn() };
  },
  useSessionCommandCatalog: () => ({ data: undefined, isLoading: false }),
  useSessionGoalHeader: () => ({
    hasLiveGoal: mocks.hasLiveGoal,
    onApprove: vi.fn(),
    onClear: vi.fn(),
    onPause: vi.fn(),
    onResume: vi.fn(),
    pendingAction: null,
    snapshot: null,
  }),
  useSessionInspectorState: () => ({ open: mocks.inspectorOpen, toggle: vi.fn() }),
  useSessionReviewPanelState: () => ({ open: false, toggle: vi.fn() }),
  useAgentMoveState: () => ({ instance: null, held: false, move: null, row: null, notice: null }),
  useSessionCompanionState: () => ({
    open: false,
    size: "22rem",
    openPanel: vi.fn(),
    close: vi.fn(),
    toggle: vi.fn(),
    setSize: vi.fn(),
  }),
  useSessionPromptRuntimeContext: () => mocks.promptRuntimeStore,
  useSessionTopbarSlot: (...args: unknown[]) => mocks.sessionTopbar(...args),
  useSessionWorktreeBinding: (...args: unknown[]) => {
    mocks.worktreeBindingCall(...args);
    return mocks.worktreeBinding;
  },
  useSessionUsageTurns: (...args: unknown[]) => {
    mocks.usageTurns(...args);
    return {};
  },
  useSessionContext: (...args: unknown[]) => {
    mocks.sessionUsage(...args);
    return { usage: undefined, context: { state: "unknown" } };
  },
}));

// The PR chip feed owns its own suite; the controller only forwards it.
vi.mock("../use-session-window-pull-request", () => ({
  useSessionWindowPullRequest: () => ({
    pullRequestExit: undefined,
    pullRequestRefresh: { mutate: vi.fn(), isPending: false },
    exitSurface: null,
    onSendPrompt: vi.fn(),
  }),
}));

vi.mock("@/systems/cases", () => ({
  SessionCaseChip: () => null,
  useSessionCases: (...args: unknown[]) => mocks.sessionCases(...args),
}));

vi.mock("@/systems/vault", () => ({
  useSessionVaultSecrets: (...args: unknown[]) => {
    mocks.sessionVault(...args);
    return { data: undefined, error: null, isLoading: false };
  },
}));

import { useSessionWindowController } from "../use-session-window-controller";

const session: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-1",
  state: "stopped",
  workspace_id: "ws-1",
};

const limitedMain = (sessionId: string): SessionAgentMain => ({
  id: "ainst-1",
  agent_name: "general",
  main_session_id: sessionId,
});

describe("useSessionWindowController", () => {
  beforeEach(() => {
    mocks.inspectorOpen = false;
    mocks.instances.clear();
    mocks.instancesRead = {
      settled: true,
      failed: false,
      refused: false,
      readProfiles: ["work", "home"],
      unreadProfiles: [],
    };
    mocks.limitedMains = { mains: undefined, pending: false };
    mocks.hasLiveGoal = undefined;
    mocks.sessionCases.mockReset().mockReturnValue(null);
    mocks.sessionCommands.mockReset();
    mocks.sessionTopbar.mockReset();
    mocks.sessionUsage.mockReset();
    mocks.usageTurns.mockReset();
    mocks.sessionVault.mockReset();
    mocks.worktreeBindingCall.mockReset();
    mocks.promptRuntimeStore = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "attachments_qa",
        canPrompt: true,
        effectiveRuntime: { model: "gpt-5.6-terra", provider: "codex" },
        selectedRuntime: undefined,
        selectionRevision: 0,
        sessionId: "sess-1",
        workspaceId: "ws-1",
      })
    );
    mocks.worktreeBinding.worktreeId = "";
    mocks.worktreeBinding.worktree = undefined;
    mocks.worktreeBinding.bound = false;
  });

  // The aggregate feeds the composer meter of a live session. The per-turn rows feed the sidebar only.
  it("Should admit context reads while live or open, turn reads while open, and never read vault", () => {
    const input = {
      windowId: "window:sess-1",
      sessionId: "sess-1",
      workspaceId: "ws-1",
      session,
      liveDataEnabled: true,
    };
    const { rerender } = renderHook(() => useSessionWindowController(input));
    expect(mocks.sessionUsage).toHaveBeenLastCalledWith("sess-1", "ws-1", "stopped", {
      enabled: true,
    });
    expect(mocks.usageTurns).toHaveBeenLastCalledWith("sess-1", "ws-1", "stopped", {
      enabled: false,
    });
    input.liveDataEnabled = false;
    rerender();
    expect(mocks.sessionUsage).toHaveBeenLastCalledWith("sess-1", "ws-1", "stopped", {
      enabled: false,
    });
    mocks.inspectorOpen = true;
    rerender();
    expect(mocks.sessionUsage).toHaveBeenLastCalledWith("sess-1", "ws-1", "stopped", {
      enabled: true,
    });
    expect(mocks.usageTurns).toHaveBeenLastCalledWith("sess-1", "ws-1", "stopped", {
      enabled: true,
    });
    expect(mocks.sessionVault).not.toHaveBeenCalled();
  });

  it("Should put the case of the session in the head, on its main session too", () => {
    const input = {
      windowId: "window:sess-1",
      sessionId: "sess-1",
      workspaceId: "ws-1",
      session,
      liveDataEnabled: true,
    };
    mocks.instances.set("local", [agentInstanceFixture({ main_session_id: session.id })]);
    const { rerender } = renderHook(() => useSessionWindowController(input));
    expect(mocks.sessionTopbar.mock.lastCall?.[0].caseChip.props.cases).toBeNull();
    const cases = { first: { id: "case-1" }, total: 1 };
    mocks.sessionCases.mockReturnValue(cases);
    rerender();
    expect(mocks.sessionTopbar.mock.lastCall?.[0].caseChip.props).toEqual({
      cases,
      sessionId: "sess-1",
    });
  });

  // Invariant: unknown Goal presence reaches the stop-confirmation owner unchanged.
  // Owner: session window controller; canonical suite: use-session-window-controller.
  it.each([undefined, false, true])(
    "Should preserve Goal presence %s in lifecycle controls",
    hasLiveGoal => {
      mocks.hasLiveGoal = hasLiveGoal;
      renderHook(() =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: "sess-1",
          workspaceId: "ws-1",
          session,
          liveDataEnabled: true,
        })
      );
      expect(mocks.sessionTopbar).toHaveBeenLastCalledWith(
        expect.objectContaining({ hasLiveGoal })
      );
    }
  );

  // Invariant: an always-on main is known only from a successful instances read that asked for and
  // reached the session's profile; any other read leaves it unknown.
  it.each([
    ["pending", { settled: false, failed: false, unreadProfiles: [] }, false],
    ["failed", { settled: true, failed: true, unreadProfiles: [] }, false],
    [
      "partial, missing this profile",
      { settled: true, failed: false, unreadProfiles: ["work"] },
      false,
    ],
    [
      "partial, missing another profile",
      { settled: true, failed: false, unreadProfiles: ["home"] },
      true,
    ],
    [
      "answered, without this profile",
      { settled: true, failed: false, readProfiles: ["home"], unreadProfiles: [] },
      false,
    ],
    ["answered", { settled: true, failed: false, unreadProfiles: [] }, true],
  ])(
    "Should report whether the always-on classification is known after a %s instances read",
    (_label, read, known) => {
      mocks.instancesRead = { refused: false, readProfiles: ["work", "home"], ...read };
      const { result } = renderHook(() =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: "sess-1",
          workspaceId: "ws-1",
          session: { ...session, profile_name: "work" },
          liveDataEnabled: true,
        })
      );
      expect(result.current.alwaysOnMain).toBe(false);
      expect(result.current.alwaysOnMainKnown).toBe(known);
    }
  );

  // Invariant: with only the sessions permission the mains alone classify the session, and the
  // absent instance never reads as an archived agent. Without that read the failure stays.
  it.each([
    {
      answer: "this session is a main",
      limited: { mains: [limitedMain("sess-1")], pending: false },
      want: { alwaysOnMain: true, alwaysOnMainKnown: true, alwaysOnMainReadFailed: false },
    },
    {
      answer: "another session is the main",
      limited: { mains: [limitedMain("sess-2")], pending: false },
      want: { alwaysOnMain: false, alwaysOnMainKnown: true, alwaysOnMainReadFailed: false },
    },
    {
      answer: "nothing yet",
      limited: { mains: undefined, pending: true },
      want: { alwaysOnMain: false, alwaysOnMainKnown: false, alwaysOnMainReadFailed: false },
    },
    {
      answer: "no such read on an older computer",
      limited: { mains: undefined, pending: false },
      want: { alwaysOnMain: false, alwaysOnMainKnown: false, alwaysOnMainReadFailed: true },
    },
  ])(
    "Should classify a session whose instances are refused after the answer: $answer",
    ({ limited, want }) => {
      mocks.instancesRead = {
        settled: true,
        failed: true,
        refused: true,
        readProfiles: ["work"],
        unreadProfiles: [],
      };
      mocks.limitedMains = limited;
      const { result } = renderHook(() =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: "sess-1",
          workspaceId: "ws-1",
          session: { ...session, profile_name: "work" },
          liveDataEnabled: true,
        })
      );
      expect(result.current).toMatchObject({
        ...want,
        alwaysOnInstance: null,
        alwaysOnInstanceKnown: false,
      });
      expect(mocks.sessionTopbar).toHaveBeenLastCalledWith(
        expect.objectContaining({ alwaysOnMain: want.alwaysOnMain })
      );
    }
  );

  it("Should route a bound worktree chip through the shell-owned lifecycle dialogs", () => {
    const worktree = { id: "wt-1", state: "ready" };
    mocks.worktreeBinding.worktreeId = worktree.id;
    mocks.worktreeBinding.worktree = worktree;
    mocks.worktreeBinding.bound = true;
    const onOpenWorktreeContext = vi.fn();
    const onResolveMissingWorktree = vi.fn();

    renderHook(() =>
      useSessionWindowController({
        windowId: "window:sess-1",
        sessionId: "sess-1",
        workspaceId: "ws-1",
        session,
        liveDataEnabled: true,
        onOpenWorktreeContext,
        onResolveMissingWorktree,
      })
    );

    const topbar = mocks.sessionTopbar.mock.lastCall?.[0] as {
      worktreeBinding?: { onOpenContext?: () => void; onResolve?: () => void };
    };
    topbar.worktreeBinding?.onOpenContext?.();
    topbar.worktreeBinding?.onResolve?.();

    expect(onOpenWorktreeContext).toHaveBeenCalledWith("ws-1", worktree);
    expect(onResolveMissingWorktree).toHaveBeenCalledWith("ws-1", worktree);
  });

  it("Should derive a stable runtime snapshot without re-rendering indefinitely", () => {
    const { result } = renderHook(() =>
      useSessionWindowController({
        windowId: "window:sess-1",
        sessionId: "sess-1",
        workspaceId: "ws-1",
        session,
        liveDataEnabled: true,
      })
    );

    expect(result.current.promptRuntimeSnapshot).toEqual({
      model: "gpt-5.6-terra",
      provider: "codex",
    });
  });

  it.each([
    { computerId: "local", expectedMain: true },
    { computerId: "cmp_ordinary", expectedMain: false },
    { computerId: "cmp_main", expectedMain: true },
  ])("Uses only $computerId instances to classify its session", ({ computerId, expectedMain }) => {
    const instance = agentInstanceFixture({ main_session_id: session.id, label: "Local agent" });
    mocks.instances.set("local", [instance]);
    mocks.instances.set("cmp_main", [{ ...instance, label: "Remote agent" }]);
    mocks.instances.set("cmp_ordinary", [{ ...instance, main_session_id: "sess-other" }]);

    const { result } = renderHook(
      () =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: session.id,
          workspaceId: "ws-1",
          session,
          liveDataEnabled: true,
        }),
      {
        wrapper: ({ children }) => (
          <ComputerScopeContext value={computerId}>{children}</ComputerScopeContext>
        ),
      }
    );
    expect(result.current.alwaysOnMain).toBe(expectedMain);
  });

  // Regression test for AST-008: remote session windows must forward their owning computer ID
  // into worktree binding reads instead of querying the local controller.
  it("AST-008: Should pass the owning remote computer ID into useSessionWorktreeBinding", () => {
    renderHook(
      () =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: "sess-1",
          workspaceId: "ws-1",
          session,
          liveDataEnabled: true,
        }),
      {
        wrapper: ({ children }) => (
          <ComputerScopeContext value="cmp_remote_controller">{children}</ComputerScopeContext>
        ),
      }
    );

    expect(mocks.worktreeBindingCall).toHaveBeenLastCalledWith(
      expect.objectContaining({
        workspaceId: "ws-1",
        computerId: "cmp_remote_controller",
      })
    );
  });

  // Invariant: the Terminal button works on the computer that runs the session. It is present only
  // when that computer answers and its grant covers terminals.
  it.each([
    { label: "a granted computer", grant: {}, archived: false, expected: { readOnly: false } },
    { label: "an archived session", grant: {}, archived: true, expected: { readOnly: true } },
    {
      label: "a computer without the terminal scope",
      grant: { scopes: ["sessions:operate"] },
      archived: false,
      expected: null,
    },
    {
      label: "an offline computer",
      grant: { status: "offline" as const },
      archived: false,
      expected: null,
    },
  ])("Should bind the session terminals for $label", ({ grant, archived, expected }) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(computersListOptions().queryKey, {
      ...DEFAULT_COMPUTERS_LIST,
      computers: DEFAULT_COMPUTERS_LIST.computers.map(computer => ({ ...computer, ...grant })),
    });
    renderHook(
      () =>
        useSessionWindowController({
          windowId: "window:sess-1",
          sessionId: "sess-1",
          workspaceId: "ws-1",
          session: {
            ...session,
            profile_name: "work",
            worktree_id: "wt-1",
            archived_at: archived ? "2026-12-01T12:00:00Z" : null,
          },
          liveDataEnabled: true,
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>
            <ComputerScopeContext value="cmp_devbox">{children}</ComputerScopeContext>
          </QueryClientProvider>
        ),
      }
    );
    const topbar = mocks.sessionTopbar.mock.lastCall?.[0] as { terminal?: unknown };
    if (expected === null) {
      expect(topbar.terminal).toBeUndefined();
      return;
    }
    expect(topbar.terminal).toMatchObject({
      windowId: "window:sess-1",
      sessionId: "sess-1",
      worktreeId: "wt-1",
      scope: { workspaceId: "ws-1", profile: "work", computerId: "cmp_devbox" },
      ...expected,
    });
  });
});
