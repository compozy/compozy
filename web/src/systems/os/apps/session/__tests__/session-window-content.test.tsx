// Suite: OS session-window content
// Invariant: recovery preserves durable lineage, composer cancellation never
// stops the session, and the window's notice slot surfaces the daemon's
// runtime and stop truth with the one action that exists for each — a quiet
// supervision episode is never a window notice. Shown in the Kanban board's drawer (#1052) the
// content omits the sessions rail: the board beside it is the list. An always-on agent's main
// session (#1303) drops the transcript's message trail and the composer's context meter. The
// composer's context meter is the one toggle for the Context rail (#1487): pressed while open.
// Owning layer: the session-window recovery and stop-attention actions.
import type { ThreadMessage } from "@assistant-ui/react";
import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { UIProvider } from "@compozy/ui";
import { act, fireEvent, render as renderUI, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { createContext, type ReactNode, Suspense, use, useEffect, useState } from "react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { QuestionnaireTalkButton } from "@/systems/session/components/session-questionnaire-talk-button";
import { AgentMessagesDrawerContext } from "@/systems/session/contexts/agent-messages-context-value";
import {
  SessionReportJumpContext,
  SessionWindowPresentationContext,
  type SessionPayload,
} from "@/systems/session";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { sessionFindRequestStore } from "@/systems/session/lib/session-find-request";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";

// The real drawer consumes the application query/UI providers even when closed.
// Keep the recovery/stop invariants in this canonical suite with its normal host boundaries.
function TestProviders({ children }: { children: ReactNode }) {
  const [queryClient] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
  );
  return (
    <QueryClientProvider client={queryClient}>
      <UIProvider>{children}</UIProvider>
    </QueryClientProvider>
  );
}
function render(ui: ReactNode) {
  return renderUI(ui, { wrapper: TestProviders });
}

const mocks = vi.hoisted(() => ({
  cancelPrompt: vi.fn(),
  controls: {
    canPrompt: false,
    canRetryStop: true,
    handleCancelPrompt: vi.fn(),
    handleStop: vi.fn(),
    isBusyInputPending: false,
    isSessionRunning: false,
    isStopping: false,
    isStopRetrying: false,
    queuedPrompts: [],
    stopAttention: null as string | null,
    stopCompletionNote: false,
  },
  alwaysOnMain: false,
  alwaysOnInstance: null as unknown,
  forkMutation: { isPending: false, mutate: vi.fn() },
  selectSession: vi.fn(),
  openOrigin: vi.fn(),
  sessionThreadProps: vi.fn(),
  sessionThreadMounts: 0,
  sessionThreadDrawerContext: null as unknown,
  reportJump: null as ((reportId: string) => void) | null,
  queryClient: null as QueryClient | null,
  questionnaireTalkRequestId: null as string | null,
  toastError: vi.fn(),
  toastInfo: vi.fn(),
}));

vi.mock("../session-window-module-loader", () => ({
  loadSessionThread: async () => ({
    SessionThread: (props: Record<string, unknown>) => {
      mocks.sessionThreadDrawerContext = use(AgentMessagesDrawerContext);
      mocks.reportJump = use(SessionReportJumpContext);
      mocks.queryClient = useQueryClient();
      useEffect(() => {
        mocks.sessionThreadMounts += 1;
      }, []);
      mocks.sessionThreadProps(props);
      // The composer slot the real thread renders: the window's production context control.
      return (props.contextControl as ReactNode) ?? null;
    },
  }),
  // The Context rail's content is the inspector suite's; here it only marks that the rail opened.
  loadSessionInspector: async () => ({
    SessionInspector: () => <aside data-testid="session-context-rail" />,
  }),
}));

vi.mock("../use-session-window-controller", async () => {
  const { useSessionInspectorState } =
    await import("@/systems/session/hooks/use-session-inspector-state");
  const { useSessionCompanionState } =
    await import("@/systems/session/hooks/use-session-companion-state");
  const { deriveSessionContext } = await import("@/systems/session/lib/session-context");
  const { sessionContextFixture } = await import("@/systems/session/mocks/context-fixtures");
  const { sessionSuccessorId } = await import("@/systems/session/lib/session-superseded");
  return {
    useSessionWindowController: ({
      sessionId,
      session,
    }: {
      sessionId: string;
      session: SessionPayload;
    }) => ({
      alwaysOnMain: mocks.alwaysOnMain,
      alwaysOnInstance: mocks.alwaysOnInstance,
      agentMove: { instance: null, held: false, move: null, row: null, notice: null },
      alwaysOnMainKnown: true,
      alwaysOnInstanceKnown: true,
      clearDialog: { open: false },
      commandCatalog: { standaloneSections: [], inlineSkills: [] },
      commandCatalogStatus: "ready",
      controls: mocks.controls,
      successorId: sessionSuccessorId(session, []),
      // The production per-session inspector & companion preferences.
      inspector: useSessionInspectorState(sessionId),
      companion: useSessionCompanionState(sessionId),
      review: { open: false },
      sessionContext: { context: deriveSessionContext(sessionContextFixture) },
      sessionUsageTurns: {},
      activityGoal: null,
      inspectorUsage: null,
      refreshCommandCatalog: vi.fn(),
      promptRuntimeSnapshot: null,
      remoteOfflineComputerName: null,
      remoteEntitlementPausedComputerName: null,
      sidebar: {
        collapsedThreadIds: [],
        subagentThreadIds: [],
        disconnected: false,
        onNewSession: vi.fn(),
        onSelectSession: mocks.selectSession,
        onThreadBranchChange: vi.fn(),
        open: false,
        rowProcessDialog: { open: false },
        rowRenameDialog: { open: false },
        rowLaterDialog: { open: false },
        sessionActions: {},
        sessions: [],
        toggle: vi.fn(),
        view: {},
      },
    }),
  };
});

vi.mock("../use-session-window-derive", () => ({
  useSessionWindowDerive: () => ({
    deriveHost: {},
    openInNewWindow: vi.fn(),
    origin: null,
    originContext: null,
    onOpenOriginSource: mocks.openOrigin,
  }),
}));

vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  // The stop-attention notice is under test here: the real composite, not a stand-in.
  ...(await import("@/systems/session/components/session-stop-attention-notice")),
  hasUnrecoverableRuntime: (session: SessionPayload) =>
    session.failure?.kind === "process_exit" && session.health?.health === "dead",
  SessionEnvironmentControl: () => null,
  SessionComposerSubagents: () => null,
  // The rail's activity reads the transcript the stubbed thread would provide.
  useSessionContextActivity: () => null,
  SessionComposerMonitors: () => null,
  SessionPromptRuntimeSelector: () => null,
  SessionResumeFailure: ({ onRetry, retryLabel }: { onRetry: () => void; retryLabel?: string }) => (
    <button type="button" onClick={onRetry}>
      {retryLabel}
    </button>
  ),
  SessionRuntimeRecoveryNotice: ({
    attempt,
    maxAttempts,
    reason,
  }: {
    attempt?: number;
    maxAttempts?: number;
    reason?: string;
  }) => (
    <div data-reason={reason} role="status">
      Reconnecting to the agent… · Attempt {attempt} of {maxAttempts}
    </div>
  ),
  SessionSidebar: () => null,
  SessionQuestionnairePanel: () =>
    mocks.questionnaireTalkRequestId ? (
      <aside data-testid="mock-questions-panel">
        <QuestionnaireTalkButton requestId={mocks.questionnaireTalkRequestId} />
      </aside>
    ) : null,
  AlwaysOnCompanionPanel: ({ onClose }: { onClose: () => void }) => (
    <aside data-testid="mock-companion-panel">
      <button onClick={onClose} type="button">
        Close companion
      </button>
    </aside>
  ),
  SessionSidebarLayout: ({ children }: { children: ReactNode }) => (
    <div data-testid="session-rail-layout">{children}</div>
  ),
  SessionDeriveHost: ({ children }: { children: ReactNode }) => children,
  SessionOriginContext: createContext(null),
  SessionClearContext: (await import("@/systems/session/contexts/session-clear-context-value"))
    .SessionClearContext,
  useCreateSession: () => mocks.forkMutation,
}));

vi.mock("sonner", () => ({ toast: { error: mocks.toastError, info: mocks.toastInfo } }));

import { SessionWindowContent } from "../session-window-content";
import { sessionInspectorFocusStore } from "@/systems/session/hooks/use-session-inspector-focus";
import { sessionRightRegion, sessionRightRegionStore } from "@/systems/session-panels/right-region";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";
import { SessionDeriveContext } from "@/systems/session/contexts/session-derive-context-value";
import { codexPoolTarget } from "@/systems/provider-usage/mocks/proxy-fixtures";
import { usageEnvelope } from "@/systems/provider-usage/mocks/fixtures";
import { providerUsageHandlers } from "@/systems/provider-usage/mocks/handlers";
import { OsShellContext, type OsShellHandle } from "../../../contexts/os-shell-context";
import { primaryAgentFixture } from "@/systems/agent/mocks";
import { handlers as agentHandlers } from "@/systems/agent/mocks/handlers";
import { handlers as profileHandlers } from "@/systems/profiles/mocks/handlers";
import { handlers as runtimeHandlers } from "@/systems/runtime/mocks/handlers";
import { handlers as sessionHandlers } from "@/systems/session/mocks/handlers";

const deadSession: SessionPayload = {
  board_column: "done",
  pull_request: null,
  pull_request_lookup: null,
  profile_id: "00000000000000000000000000",
  profile_name: "default",
  scope: "workspace",
  ...sessionPermissionDefaults,
  effective_workspace_access: "",
  agent_name: "codex-agent",
  archived_at: null,
  attachable: false,
  available_commands: [],
  pending_interactions: [],
  badge: "stopped",
  created_at: "2026-08-13T12:00:00Z",
  failure: { kind: "process_exit", summary: "Codex exited" },
  health: {
    active_prompt: false,
    agent_name: "codex-agent",
    attachable: false,
    eligible_for_wake: false,
    health: "dead",
    session_id: "sess-dead",
    state: "stopped",
    updated_at: "2026-08-13T12:01:00Z",
    workspace_id: "ws-alpha",
  },
  id: "sess-dead",
  runtime: { selection_revision: 0, status: "unbound" },
  state: "stopped",
  supervision: null,
  updated_at: "2026-08-13T12:01:00Z",
  workspace_id: "ws-alpha",
};

const quietSupervision = {
  quiet_warning: {
    quiet_since: "2026-09-06T10:00:00Z",
    stop_at: "2026-09-06T10:40:00Z",
    warned_at: "2026-09-06T10:30:00Z",
  },
  sources: [],
  work_signals: [],
} satisfies SessionPayload["supervision"];

const quietSession = {
  ...deadSession,
  badge: "idle",
  failure: undefined,
  health: undefined,
  id: "sess-quiet",
  runtime: { effective: { provider: "codex" }, selection_revision: 0, status: "ready" },
  state: "active",
  supervision: quietSupervision,
} satisfies SessionPayload;

function renderContent(session: SessionPayload) {
  return (
    <Suspense fallback={null}>
      <SessionWindowContent
        agentName="codex-agent"
        liveDataEnabled={false}
        session={session}
        sessionId={session.id}
        windowId={`session:${session.id}`}
        workspaceId="ws-alpha"
      />
    </Suspense>
  );
}

const unverifiedStopSession = {
  ...deadSession,
  attention: "stop_verification_failed",
  badge: "needs-attention",
  escalated: true,
  failure: undefined,
  health: undefined,
  id: "sess-unverified",
  runtime: { effective: { provider: "codex" }, selection_revision: 0, status: "ready" },
  state: "stopping",
} satisfies SessionPayload;

function renderUnverifiedStop() {
  return render(
    <Suspense fallback={null}>
      <SessionWindowContent
        agentName="codex-agent"
        liveDataEnabled={false}
        session={unverifiedStopSession}
        sessionId={unverifiedStopSession.id}
        windowId={`session:${unverifiedStopSession.id}`}
        workspaceId="ws-alpha"
      />
    </Suspense>
  );
}

describe("SessionWindowContent", () => {
  beforeEach(() => {
    mocks.cancelPrompt.mockReset();
    mocks.controls.canPrompt = false;
    mocks.controls.canRetryStop = true;
    mocks.controls.handleCancelPrompt = mocks.cancelPrompt;
    mocks.controls.handleStop.mockReset();
    mocks.sessionThreadMounts = 0;
    mocks.sessionThreadDrawerContext = null;
    mocks.reportJump = null;
    mocks.questionnaireTalkRequestId = null;
    mocks.controls.isStopping = false;
    mocks.controls.isStopRetrying = false;
    mocks.controls.stopAttention = null;
    mocks.alwaysOnMain = false;
    mocks.alwaysOnInstance = null;
    mocks.forkMutation.isPending = false;
    mocks.forkMutation.mutate.mockReset();
    mocks.openOrigin.mockReset();
    mocks.selectSession.mockReset();
    mocks.sessionThreadProps.mockReset();
    mocks.toastError.mockReset();
    mocks.toastInfo.mockReset();
  });

  // Invariant (#958): the window names no element for view transitions. A permanently named
  // pane is captured by every transition anywhere on the desktop; the session switch animates
  // through the keyed boundary in `SessionWindowView` instead.
  it("Should not carry a permanent view-transition name on any element", async () => {
    const { container } = render(renderContent(deadSession));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());

    expect(container.querySelector('[style*="view-transition-name"]')).toBeNull();
  });

  it("Should land the waiting banner's show-all on the inspector's Subagents section (m19)", async () => {
    const session = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: { effective: { provider: "codex" }, selection_revision: 0, status: "ready" },
      state: "active",
    } satisfies SessionPayload;
    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={session}
          sessionId={session.id}
          windowId={`session:${session.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    const props = mocks.sessionThreadProps.mock.lastCall?.[0] as {
      subagentNavigation: { showSubagents: () => void };
    };
    act(() => props.subagentNavigation.showSubagents());
    expect(sessionInspectorFocusStore.getSnapshot().context.request).toEqual({
      sessionId: session.id,
      section: "subagents",
    });
  });

  it("Should bind Stop generation to prompt cancellation instead of session stopping", async () => {
    const session = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: {
        effective: { provider: "codex" },
        selection_revision: 0,
        status: "ready",
      },
      state: "active",
    } satisfies SessionPayload;

    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={session}
          sessionId={session.id}
          windowId={`session:${session.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    const props = mocks.sessionThreadProps.mock.lastCall?.[0] as {
      onCancelPrompt: () => void;
      statusSession: unknown;
      stopCompletionNote: boolean;
    };
    act(() => props.onCancelPrompt());

    expect(mocks.cancelPrompt).toHaveBeenCalledOnce();
    expect(mocks.controls.handleStop).not.toHaveBeenCalled();
    // The status row reads the session resource and the stop verdict from the controls.
    expect(props.statusSession).toBe(session);
    expect(props.stopCompletionNote).toBe(false);
  });

  // Invariant (US-009.AC-3, ADR-004 invariant 3): a stop the daemon could not
  // verify surfaces in the notice slot as a warning that stays while the
  // session reads stopping; Retry is the session stop action itself.
  it("Should surface an unverified stop and retry it through the session stop action", async () => {
    mocks.controls.stopAttention = "stop_verification_failed";

    renderUnverifiedStop();

    const notice = await screen.findByTestId("session-stop-attention");
    expect(notice).toHaveAttribute("role", "alert");
    expect(notice).toHaveAttribute("data-attention", "stop_verification_failed");
    expect(screen.getByTestId("session-stop-attention-title")).toHaveTextContent(
      "Couldn’t confirm the agent stopped."
    );
    // The attention code rides on data-attention; it never reads on screen.
    expect(notice).not.toHaveTextContent("stop_verification_failed");
    expect(screen.queryByRole("button", { name: "Restart in a new session" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Retry stop" }));

    expect(mocks.controls.handleStop).toHaveBeenCalledOnce();
    expect(mocks.cancelPrompt).not.toHaveBeenCalled();
    // The thread still reads the stop in progress: the composer pill holds.
    await waitFor(() =>
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({ sessionState: "stopping" })
      )
    );
  });

  it("Should hold Retry while a retry is landing and omit it for a managed session", async () => {
    mocks.controls.stopAttention = "stop_verification_failed";
    mocks.controls.isStopRetrying = true;

    const { rerender } = renderUnverifiedStop();

    // The button keeps its name while waiting: the spinner is decorative, the state is aria-busy.
    const retry = await screen.findByRole("button", { name: "Retry stop" });
    expect(retry).toBeDisabled();
    expect(retry).toHaveAttribute("aria-busy", "true");
    fireEvent.click(retry);
    expect(mocks.controls.handleStop).not.toHaveBeenCalled();

    mocks.controls.isStopRetrying = false;
    mocks.controls.canRetryStop = false;
    rerender(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={{ ...unverifiedStopSession, type: "system" }}
          sessionId={unverifiedStopSession.id}
          windowId={`session:${unverifiedStopSession.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    expect(screen.getByTestId("session-stop-attention")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry stop" })).toBeNull();
  });

  // Invariant: a quiet supervision episode is never a session-level notice. The
  // window's notice slot stays empty and the episode reaches the thread only
  // through the session resource its status row reads ("quiet for {d}").
  it("Should raise no window notice for a quiet episode and hand it to the thread status", async () => {
    render(renderContent(quietSession));

    await waitFor(() =>
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({
          statusSession: expect.objectContaining({ supervision: quietSupervision }),
        })
      )
    );
    expect(screen.getByTestId("session-window-notice-rail")).toBeEmptyDOMElement();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("button", { name: "Stop now" })).toBeNull();
    expect(mocks.controls.handleStop).not.toHaveBeenCalled();
  });

  it("Should lay the rail beside the session in a window but never in the board drawer", async () => {
    const { unmount } = render(renderContent(quietSession));
    expect(await screen.findByTestId("session-rail-layout")).toBeInTheDocument();
    unmount();

    render(
      <SessionWindowPresentationContext value="board-drawer">
        {renderContent(quietSession)}
      </SessionWindowPresentationContext>
    );
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    expect(screen.queryByTestId("session-rail-layout")).toBeNull();
  });

  // Invariant: history is read-only while its successor exists and becomes writable on restore.
  // Owner: session-window composition. Suite: SessionWindowContent.
  it("Should offer the current session and remove the read-only state after restoration", async () => {
    mocks.controls.canPrompt = true;
    const replaced = { ...quietSession, replaced_by_session_id: "sess-successor" };
    const { rerender } = render(renderContent(replaced));
    const openCurrent = await screen.findByRole("button", { name: "Open the current one" });
    expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
      expect.objectContaining({ readOnly: true, canPrompt: false })
    );
    fireEvent.click(openCurrent);
    expect(mocks.openOrigin).toHaveBeenCalledWith("sess-successor");

    rerender(renderContent(quietSession));
    await waitFor(() =>
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({ readOnly: false, canPrompt: true })
      )
    );
    expect(screen.queryByRole("button", { name: "Open the current one" })).not.toBeInTheDocument();
  });

  it("Should drop the message trail and context meter and wire always-on empty kickoff only for an always-on main (#1303)", async () => {
    const { unmount } = render(renderContent(quietSession));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    expect(mocks.sessionThreadProps.mock.lastCall?.[0]).toMatchObject({ messageTrail: true });
    expect(mocks.sessionThreadProps.mock.lastCall?.[0].contextControl).toBeDefined();
    expect(mocks.sessionThreadProps.mock.lastCall?.[0].renderEmptyState).toBeUndefined();
    unmount();

    mocks.sessionThreadProps.mockReset();
    mocks.alwaysOnMain = true;
    render(renderContent(quietSession));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    const props = mocks.sessionThreadProps.mock.lastCall?.[0] as Record<string, unknown>;
    expect(props).toMatchObject({ messageTrail: false });
    expect(props.contextControl).toBeUndefined();
    expect(props.renderEmptyState).toEqual(expect.any(Function));
    // The composer keeps the agent and activity controls the operator uses.
    expect(props.subagentControl).toBeDefined();
    expect(props.monitorControl).toBeDefined();
  });

  it("Should open and close the Context rail from the composer's context control (#1487)", async () => {
    const session = { ...quietSession, id: "sess-context-toggle" } satisfies SessionPayload;
    // The per-session preference is a module store: start closed even on a retried attempt.
    sessionRightRegionStore.trigger.closed({ sessionId: session.id });
    render(renderContent(session));

    const control = await screen.findByTestId("composer-context-button");
    expect(control).toHaveAttribute("aria-pressed", "false");
    expect(screen.queryByTestId("session-context-rail")).toBeNull();

    fireEvent.click(control);
    await waitFor(() => expect(control).toHaveAttribute("aria-pressed", "true"));
    expect(await screen.findByTestId("session-context-rail")).toBeInTheDocument();

    fireEvent.click(control);
    await waitFor(() => expect(control).toHaveAttribute("aria-pressed", "false"));
    expect(screen.queryByTestId("session-context-rail")).toBeNull();
  });

  // UT-041 (US-019.EC-3). Invariant: Escape closes the extension panel only while focus is inside
  // it; Escape in the session pane (the composer) leaves the panel open.
  it("Should close the extension panel on Escape only when focus is inside it", async () => {
    const session = { ...quietSession, id: "sess-panel-escape" } satisfies SessionPayload;
    sessionRightRegionStore.trigger.opened({
      sessionId: session.id,
      kind: "extension",
      panel: "ext.swarm.swarm",
    });
    render(renderContent(session));

    const slot = await screen.findByTestId("session-extension-panel-slot");
    expect(slot).toHaveAttribute("data-panel", "ext.swarm.swarm");

    fireEvent.keyDown(await screen.findByTestId("composer-context-button"), { key: "Escape" });
    expect(sessionRightRegion(session.id).kind).toBe("extension");
    expect(screen.getByTestId("session-extension-panel-slot")).toBeInTheDocument();

    fireEvent.keyDown(slot, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("session-extension-panel-slot")).toBeNull());
    expect(sessionRightRegion(session.id)).toMatchObject({
      kind: "none",
      panel: "ext.swarm.swarm",
    });
  });

  // IT-007: Companion right-region opens on always-on mains and closes on Escape inside the slot.
  it("Should render the always-on Companion panel in the right region and close it on Escape inside the panel [IT-007]", async () => {
    const session = {
      ...quietSession,
      id: "sess-companion-escape",
      instance_id: "ainst-1",
    } satisfies SessionPayload;
    mocks.alwaysOnMain = true;
    mocks.alwaysOnInstance = { id: "ainst-1", agent_name: "triage", label: "Triage Lead" };
    sessionRightRegionStore.trigger.opened({ sessionId: session.id, kind: "companion" });

    render(renderContent(session));

    const slot = await screen.findByTestId("session-companion-panel-slot");
    expect(slot).toHaveAttribute("data-panel", "companion");
    expect(screen.getByTestId("mock-companion-panel")).toBeInTheDocument();

    fireEvent.keyDown(slot, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("session-companion-panel-slot")).toBeNull());
    expect(sessionRightRegion(session.id).kind).toBe("none");
  });

  it("Should restart a dead session as a recovery child in its workspace and select it", async () => {
    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={deadSession}
          sessionId="sess-dead"
          windowId="session:sess-dead"
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    fireEvent.click(await screen.findByRole("button", { name: "Restart in a new session" }));

    expect(mocks.forkMutation.mutate).toHaveBeenCalledWith(
      {
        agent_name: "codex-agent",
        parent_session_id: "sess-dead",
        lineage_kind: "recovery",
        workspace: "ws-alpha",
      },
      expect.objectContaining({ onError: expect.any(Function), onSuccess: expect.any(Function) })
    );
    const callbacks = mocks.forkMutation.mutate.mock.calls[0]?.[1];
    const child = { ...deadSession, failure: undefined, health: undefined, id: "sess-child" };
    callbacks?.onSuccess(child);

    expect(mocks.selectSession).toHaveBeenCalledWith(child);
  });

  it("Should show automatic recovery progress while the runtime is recovering", async () => {
    const recoveringSession = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: {
        generation: 3,
        recovery: {
          attempt: 2,
          generation: 3,
          last_attempt_at: "2026-08-22T16:00:02Z",
          max_attempts: 3,
          started_at: "2026-08-22T16:00:00Z",
        },
        selection_revision: 0,
        status: "recovering",
      },
      state: "active",
    } satisfies SessionPayload;

    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={recoveringSession}
          sessionId={recoveringSession.id}
          windowId={`session:${recoveringSession.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Reconnecting to the agent… · Attempt 2 of 3"
    );
    expect(screen.getByRole("status")).not.toHaveAttribute("data-reason");
    expect(
      screen.queryByRole("button", { name: "Restart in a new session" })
    ).not.toBeInTheDocument();
  });

  describe("a session that waits for quota", () => {
    const waitingSession = {
      ...quietSession,
      badge: "waiting",
      id: "sess-quota",
      quota_wait: {
        provider: "codex",
        since: "2026-12-30T14:00:00Z",
        attempt: 1,
        state: "waiting",
        message_waiting: true,
      },
      supervision: null,
      waiting_on: "provider_quota",
    } satisfies SessionPayload;
    const CANCEL_PATH = "/api/workspaces/ws-alpha/sessions/sess-quota/quota-wait/cancel";
    const cancels = vi.fn();
    // The window reads each route in its real shape. MSW refuses a route without a handler and
    // prints its URL.
    const server = setupServer(
      ...providerUsageHandlers(() => usageEnvelope([codexPoolTarget()])),
      ...profileHandlers,
      ...agentHandlers,
      ...runtimeHandlers,
      ...sessionHandlers
    );

    function answerCancel(status: number, body: Record<string, unknown>) {
      server.use(
        http.post(`*${CANCEL_PATH}`, () => {
          cancels();
          return HttpResponse.json(body, { status });
        })
      );
    }
    beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
    beforeEach(() => {
      cancels.mockReset();
    });
    afterEach(() => server.resetHandlers());
    afterAll(() => server.close());

    it("Should count the accounts of the provider and open the handoff to another agent", async () => {
      answerCancel(200, {});
      const requestContinue = vi.fn();
      render(
        <SessionDeriveContext value={requestContinue}>
          {renderContent({
            ...waitingSession,
            quota_wait: { ...waitingSession.quota_wait, message_waiting: false },
          })}
        </SessionDeriveContext>
      );
      const text = await screen.findByTestId("session-quota-wait-text");
      await waitFor(() =>
        expect(text).toHaveTextContent(
          "All 2 Codex accounts reached their limit. This session continues by itself when one returns. No return time yet."
        )
      );
      fireEvent.click(screen.getByTestId("session-quota-wait-continue"));
      expect(requestContinue).toHaveBeenCalledWith();
      expect(cancels).not.toHaveBeenCalled();
    });

    it("Should name the provider from the catalog when Usage has no answer", async () => {
      server.use(
        http.get("*/api/provider-usage", () =>
          HttpResponse.json({ error: "usage is unavailable" }, { status: 400 })
        )
      );
      render(
        renderContent({
          ...waitingSession,
          quota_wait: { ...waitingSession.quota_wait, message_waiting: false },
        })
      );
      const text = await screen.findByTestId("session-quota-wait-text");
      expect(text).not.toHaveTextContent("codex");
      await waitFor(() => expect(text).toHaveTextContent("No Codex account has quota."));
    });

    // US-017.EC-1: the operator sees the result that won.
    it.each([
      [
        "the canceled message",
        { canceled: true, canceled_replay: true, canceled_count: 1 },
        "Your message was not sent.",
      ],
      [
        "the canceled resume",
        { canceled: true, canceled_replay: false, canceled_count: 1 },
        "This session does not continue by itself.",
      ],
      [
        "the resume that came first",
        { canceled: false, canceled_replay: false, canceled_count: 0 },
        "The session continued before you stopped the wait.",
      ],
    ])("Should say %s after Don't continue", async (_result, answer, words) => {
      answerCancel(200, { session_id: "sess-quota", ...answer });
      render(renderContent(waitingSession));
      fireEvent.click(await screen.findByTestId("session-quota-wait-cancel"));
      await waitFor(() => expect(mocks.toastInfo).toHaveBeenCalledWith(words));
      expect(cancels).toHaveBeenCalledTimes(1);
      expect(mocks.toastError).not.toHaveBeenCalled();
    });

    it("Should open the agent page for a reserve model only when a list can help", async () => {
      const userOpen = vi.fn().mockResolvedValue(null);
      const shell = { coordinator: { userOpen } } as unknown as OsShellHandle;
      const reads = vi.fn();
      const answerAgent = (overrides: Partial<typeof primaryAgentFixture>) =>
        server.use(
          http.get("*/api/agents", () => {
            reads();
            return HttpResponse.json({
              agents: [{ ...primaryAgentFixture, name: "codex-agent", ...overrides }],
            });
          })
        );
      const shown = (session: SessionPayload) => (
        <OsShellContext value={shell}>{renderContent(session)}</OsShellContext>
      );
      const withoutList = { fallback_chain: undefined, effective_runtime: undefined };
      answerAgent(withoutList);
      const first = render(shown(waitingSession));
      fireEvent.click(await screen.findByRole("button", { name: "Add a reserve model" }));
      expect(userOpen).toHaveBeenCalledWith({
        app: "agents",
        route: {
          pathname: "/agents/codex-agent",
          search: expect.objectContaining({ workspace: "ws-alpha" }),
        },
      });
      first.unmount();

      // The app cannot edit the file of an extension, so the docs show the other place.
      answerAgent({ ...withoutList, package_owned: true });
      const owned = render(shown(waitingSession));
      expect(await screen.findByTestId("session-quota-wait-reserve-docs")).toHaveAttribute(
        "href",
        "https://compozy.com/docs/agents/definitions#fallback-chain"
      );
      expect(screen.queryByTestId("session-quota-wait-add-reserve")).toBeNull();
      owned.unmount();

      // The daemon keeps a model that the person selected, so a list has no effect there.
      const chosen = render(
        shown({
          ...waitingSession,
          runtime: {
            ...waitingSession.runtime,
            selected: { provider: "codex", model: "gpt-6" },
          },
        })
      );
      expect(await screen.findByTestId("session-quota-wait-cancel")).toBeInTheDocument();
      expect(screen.queryByTestId("session-quota-wait-add-reserve")).toBeNull();
      chosen.unmount();

      reads.mockClear();
      answerAgent({ ...withoutList, fallback_chain: [{ provider: "claude", model: "opus" }] });
      render(shown(waitingSession));
      expect(await screen.findByTestId("session-quota-wait-cancel")).toBeInTheDocument();
      await waitFor(() => expect(reads).toHaveBeenCalled());
      expect(screen.queryByTestId("session-quota-wait-add-reserve")).toBeNull();
    });

    it("Should keep the notice and say why when the wait could not stop", async () => {
      answerCancel(500, { error: "session store is unavailable" });
      render(renderContent(waitingSession));
      fireEvent.click(await screen.findByTestId("session-quota-wait-cancel"));
      await waitFor(() => expect(mocks.toastError).toHaveBeenCalledTimes(1));
      await waitFor(() => expect(screen.getByTestId("session-quota-wait-cancel")).toBeEnabled());
      expect(mocks.toastInfo).not.toHaveBeenCalled();
    });
  });

  it("Should tell the recovery notice when the turn waits for a provider sign-in", async () => {
    const waitingSession = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: {
        generation: 1,
        recovery: {
          attempt: 3,
          generation: 2,
          last_attempt_at: "2026-11-03T18:11:45Z",
          max_attempts: 11,
          reason: "provider_auth",
          started_at: "2026-11-03T18:11:00Z",
        },
        selection_revision: 0,
        status: "recovering",
      },
      state: "active",
    } satisfies SessionPayload;

    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={waitingSession}
          sessionId={waitingSession.id}
          windowId={`session:${waitingSession.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    expect(await screen.findByRole("status")).toHaveAttribute("data-reason", "provider_auth");
  });

  it("Should treat absent ACP capabilities as unknown", async () => {
    const session = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: {
        effective: { model: "active-model", provider: "codex" },
        selected: { model: "active-model", provider: "codex" },
        selection_revision: 1,
        status: "ready",
      },
      state: "active",
    } satisfies SessionPayload;

    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={session}
          sessionId={session.id}
          windowId={`session:${session.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    await waitFor(() => {
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({
          promptEmbeddedContextCapability: "unknown",
          promptImageCapability: "unknown",
        })
      );
    });
  });

  it("Should treat stale ACP capabilities as unknown", async () => {
    const session = {
      ...deadSession,
      failure: undefined,
      health: undefined,
      runtime: {
        acp_caps: {
          prompt_audio: false,
          prompt_embedded_context: false,
          prompt_image: false,
          supports_fork_session: false,
          supports_load_session: false,
          supports_resume_session: false,
        },
        effective: { model: "previous-model", provider: "codex" },
        selected: { model: "next-model", provider: "codex" },
        selection_revision: 1,
        status: "ready",
      },
      state: "active",
    } satisfies SessionPayload;

    render(
      <Suspense fallback={null}>
        <SessionWindowContent
          agentName="codex-agent"
          liveDataEnabled={false}
          session={session}
          sessionId={session.id}
          windowId={`session:${session.id}`}
          workspaceId="ws-alpha"
        />
      </Suspense>
    );

    await waitFor(() => {
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({
          promptEmbeddedContextCapability: "unknown",
          promptImageCapability: "unknown",
        })
      );
    });
  });

  // Regression test for AST-008: the rendered environment control in a remote session window must
  // receive the owning computer ID so worktree actions target `/c/{computerId}`.
  it("AST-008: Should pass the owning remote computer ID into SessionEnvironmentControl", async () => {
    render(
      <ComputerScopeContext value="cmp_remote_window">
        <Suspense fallback={null}>
          <SessionWindowContent
            agentName="codex-agent"
            liveDataEnabled={false}
            session={quietSession}
            sessionId={quietSession.id}
            windowId={`session:${quietSession.id}`}
            workspaceId="ws-alpha"
          />
        </Suspense>
      </ComputerScopeContext>
    );

    await waitFor(() => {
      expect(mocks.sessionThreadProps).toHaveBeenCalled();
    });
    const lastThreadProps = mocks.sessionThreadProps.mock.lastCall?.[0] as
      | { environmentControl?: { props?: Record<string, unknown> } }
      | undefined;
    expect(lastThreadProps?.environmentControl?.props).toEqual(
      expect.objectContaining({
        computerId: "cmp_remote_window",
        sessionId: quietSession.id,
        workspaceId: "ws-alpha",
      })
    );
  });

  // Regression test for CR-009: eligible user windows receive `/rewind` in the command catalog,
  // while ineligible (managed/archived) sessions omit it cleanly.
  it("CR-009: Should expose /rewind in the command catalog for eligible sessions and omit it for ineligible sessions", async () => {
    const { rerender } = render(renderContent(quietSession));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    const eligibleProps = mocks.sessionThreadProps.mock.lastCall?.[0] as {
      commandCatalog?: {
        standaloneSections: Array<{ commands: Array<{ token: string }> }>;
        inlineSkills: unknown[];
      };
    };
    const eligibleTokens = (eligibleProps.commandCatalog?.standaloneSections ?? []).flatMap(
      section => section.commands.map(cmd => cmd.token)
    );
    expect(eligibleTokens).toContain("/rewind");

    mocks.sessionThreadProps.mockReset();
    rerender(renderContent({ ...quietSession, type: "system" }));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    const ineligibleProps = mocks.sessionThreadProps.mock.lastCall?.[0] as {
      commandCatalog?: {
        standaloneSections: Array<{ commands: Array<{ token: string }> }>;
        inlineSkills: unknown[];
      };
    };
    const ineligibleTokens = (ineligibleProps.commandCatalog?.standaloneSections ?? []).flatMap(
      section => section.commands.map(cmd => cmd.token)
    );
    expect(ineligibleTokens).not.toContain("/rewind");
  });

  // AM-07: transitioning a window to read-only disables AgentMessagesDrawerContext without
  // remounting the thread subtree.
  it("AM-07: Should disable AgentMessagesDrawerContext without remounting the thread when read-only", async () => {
    const { rerender } = render(renderContent(quietSession));
    await waitFor(() => expect(mocks.sessionThreadProps).toHaveBeenCalled());
    expect(mocks.sessionThreadMounts).toBe(1);
    expect(mocks.sessionThreadDrawerContext).not.toBeNull();

    rerender(renderContent({ ...quietSession, replaced_by_session_id: "sess-successor" }));
    await waitFor(() => {
      expect(mocks.sessionThreadProps).toHaveBeenLastCalledWith(
        expect.objectContaining({ readOnly: true })
      );
    });
    expect(mocks.sessionThreadDrawerContext).toBeNull();
    expect(mocks.sessionThreadMounts).toBe(1);
  });

  // US-014: a later check of the day goes to its card, so the window must give the thread the jump.
  it("Should let a report of the thread move this conversation to another report [UT-032]", async () => {
    render(renderContent(quietSession));
    await waitFor(() => expect(mocks.reportJump).not.toBeNull());
    const report = { report_id: "arpt-day-1", instance_id: "ainst-1", kind: "activity" };
    mocks.queryClient?.setQueryData(sessionKeys.transcript("ws-alpha", quietSession.id), {
      pageParams: [],
      pages: [
        {
          entries: [
            {
              start_sequence: 41,
              message: { id: "m-1", parts: [{ type: "data-compozy-report", data: report }] },
            },
          ],
        },
      ],
    });

    act(() => mocks.reportJump?.("arpt-day-1"));

    const { request } = sessionFindRequestStore.getSnapshot().context;
    expect(request).toMatchObject({ sequence: 41, text: "" });
    if (request) act(() => sessionFindRequestStore.trigger.settled({ key: request.key }));
  });

  // CodeRabbit 5099856068: "See the talk" closes Questions when Questions is, or becomes, an
  // overlay (e.g. 1200 px where inline messages shrinks right region below 900 px, or 800 px
  // where Questions is already an overlay), and keeps both open when both fit inline (1600 px).
  it("Should close Questions on See the talk at 1200 px and 800 px, and keep both inline at 1600 px (5099856068)", async () => {
    const requestId = "req-see-talk";
    const turnId = "turn-see-talk";
    const t0 = Date.parse("2026-10-08T10:00:00.000Z");
    const messages = [
      {
        id: "op-talk-0",
        role: "user",
        content: [{ type: "text", text: "Kickoff" }],
        createdAt: new Date(t0),
        attachments: [],
        metadata: { custom: { timestamp: new Date(t0).toISOString(), turn_id: "turn-kickoff" } },
      },
      {
        id: "in-talk-1",
        role: "user",
        content: [{ type: "text", text: "Please clarify deployment window" }],
        createdAt: new Date(t0 + 1_000),
        attachments: [],
        metadata: {
          custom: {
            timestamp: new Date(t0 + 1_000).toISOString(),
            message_id: "m-talk-1",
            turn_id: turnId,
            origin: {
              kind: "session",
              session_id: "sess-billing",
              workspace_id: "ws-alpha",
              agent_name: "Billing",
              title_at_send: "Billing",
            },
          },
        },
      },
      {
        id: "asst-talk-1",
        role: "assistant",
        status: { type: "complete", reason: "stop" },
        content: [{ type: "text", text: "Checking deployment window..." }],
        createdAt: new Date(t0 + 1_500),
        metadata: {
          unstable_state: null,
          unstable_annotations: [],
          unstable_data: [],
          steps: [],
          custom: { timestamp: new Date(t0 + 1_500).toISOString(), turn_id: turnId },
        },
      },
      {
        id: `clarify:${requestId}`,
        role: "assistant",
        status: { type: "complete", reason: "stop" },
        content: [
          {
            type: "data-compozy-event",
            id: "ev-clarify-1",
            turnId: `clarify:${requestId}`,
            data: {
              type: "clarify",
              turn_id: `clarify:${requestId}`,
              request_id: requestId,
              timestamp: new Date(t0 + 2_000).toISOString(),
              raw: {
                status: "pending",
                at: new Date(t0 + 2_000).toISOString(),
                request: {
                  request_id: requestId,
                  workspace_id: "ws-alpha",
                  session_id: quietSession.id,
                  agent_name: "claude",
                  question: "Which window?",
                  choices: [],
                  asked_at: new Date(t0 + 2_000).toISOString(),
                  deadline: null,
                },
              },
            },
          },
        ],
        createdAt: new Date(t0 + 2_000),
        metadata: {
          unstable_state: null,
          unstable_annotations: [],
          unstable_data: [],
          steps: [],
          custom: {
            timestamp: new Date(t0 + 2_000).toISOString(),
            turn_id: `clarify:${requestId}`,
          },
        },
      },
    ] as unknown as ThreadMessage[];

    const noop = () => {};
    let windowWidth = 1200;
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(() => windowWidth);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(() => ({
      width: windowWidth,
      height: 800,
      top: 0,
      left: 0,
      right: windowWidth,
      bottom: 800,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    }));

    mocks.questionnaireTalkRequestId = requestId;

    const runScenario = async (width: number, sessionId: string) => {
      windowWidth = width;
      const session = { ...quietSession, id: sessionId };
      sessionRightRegionStore.trigger.opened({ sessionId, kind: "questions" });
      const rendered = render(
        <SessionTranscriptThreadProvider
          messages={messages}
          status="success"
          error={null}
          hasOlder={false}
          loadOlder={noop}
          retry={noop}
        >
          {renderContent(session)}
        </SessionTranscriptThreadProvider>
      );
      const talkButton = await screen.findByTestId("clarification-see-the-talk");
      fireEvent.click(talkButton);
      await screen.findByTestId("session-messages-drawer");
      return {
        regionKind: sessionRightRegion(sessionId).kind,
        unmount: rendered.unmount,
      };
    };

    try {
      // 1200 px: inline messages drawer (540 px) leaves 660 px (< 900 px), so Questions would
      // become an overlay and must close.
      const mid = await runScenario(1200, "sess-talk-1200");
      expect(mid.regionKind).toBe("none");
      expect(screen.queryByTestId("session-questions-panel-slot")).not.toBeInTheDocument();
      mid.unmount();

      // 1600 px: inline messages drawer (540 px) leaves 1060 px (>= 900 px), so both fit inline
      // and both stay open.
      const wide = await runScenario(1600, "sess-talk-1600");
      expect(wide.regionKind).toBe("questions");
      expect(screen.getByTestId("session-questions-panel-slot")).toBeInTheDocument();
      wide.unmount();

      // 800 px: Questions is already an overlay (< 900 px) and must close on "See the talk".
      const narrow = await runScenario(800, "sess-talk-800");
      expect(narrow.regionKind).toBe("none");
      await waitFor(() => {
        expect(screen.queryByTestId("session-questions-panel-slot")).not.toBeInTheDocument();
      });
      narrow.unmount();
    } finally {
      vi.restoreAllMocks();
    }
  });
});
