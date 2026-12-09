import { SessionSideDrawer } from "./session-side-drawer";
import { SessionSubagentDrawer } from "./session-subagent-drawer";
import {
  SessionComposerMCP,
  SessionComposerMonitors,
  SessionComposerProcesses,
  SessionComposerSubagents,
  SessionContextControl,
  subagentNavigationTarget,
  type SessionInspectorProps,
} from "@/systems/session";
import { use, useRef } from "react";

import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "@/components/assistant-ui/session-thread-content-rail-constants";
import { SessionThread } from "./session-thread-lazy";
import { SessionWindowRightRegion } from "./session-window-right-panel";
import { SessionPullRequestExitSurface } from "./session-pull-request-exit-surface";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { SessionWindowRailLayout, SessionWindowSidebarRail } from "./session-window-rail";
import { SessionWindowClearDialog, SessionWindowRowDialogs } from "./session-window-row-dialogs";
import { useSessionWindowController } from "./use-session-window-controller";
import { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import { useSessionWindowReplacements } from "./hooks/use-session-window-replacements";
import { useSessionWindowWorktreeDialogs } from "./hooks/use-session-window-worktree-dialogs";
import type { useSessionWindowDerive } from "./use-session-window-derive";
import { useQueryClient } from "@tanstack/react-query";
import { OsShellContext } from "../../contexts/os-shell-context";
import { computerRegistryKeys } from "@/systems/computers";
import { RemoteEntitlementPausedBanner } from "@/systems/session/components/remote-entitlement-paused-banner";
import { RemoteOfflineComposerBanner } from "@/systems/session/components/remote-offline-composer-banner";
import { sessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";
import { requestSessionInspectorSection } from "@/systems/session/hooks/use-session-inspector-focus";
import {
  type SessionPayload,
  SessionEnvironmentControl,
  type SessionEnvironmentControlHandle,
  SessionComposerAgentControl,
  SessionClearContext,
  SessionDeriveHost,
  SessionLinkDialogHost,
  SessionMoveComposerSlot,
  SessionMoveRequestDock,
  SessionOriginContext,
  SessionReportSendContext,
  SessionResumeFailure,
  SessionRuntimeRecoveryNotice,
  SessionStopAttentionNotice,
  SupersededNotice,
  hasUnrecoverableRuntime,
  sessionMoveIsSealed,
} from "@/systems/session";

type SessionWindowControls = ReturnType<typeof useSessionWindowController>["controls"];

/** Drill-in from a subagent row (S1 rule): this window, or a new one with ⌘/Ctrl. */
function subagentOpener(
  openSession: ReturnType<typeof useSessionWindowController>["sidebar"]["openSession"],
  workspaceId: string,
  computerId: ComputerId
): NonNullable<SessionInspectorProps["onOpenSubagent"]> {
  return (subagent, options) => {
    const target = subagentNavigationTarget(subagent, workspaceId, computerId);
    if (target) openSession(target, options);
  };
}

/**
 * The one session-level notice above the transcript, on the transcript's inset
 * rail so it aligns with the messages below instead of running edge to edge.
 * Precedence: a recovering runtime, then an unverified stop, then an attach
 * failure, then a runtime that can only be forked. A turn that went quiet is
 * not a session-level notice: the working status line under the transcript
 * says so, and the composer and topbar Stop stay the action.
 */
type SessionWindowNoticeProps = {
  agentName: string;
  controls: SessionWindowControls;
  isForking: boolean;
  onFork: () => void;
  session: SessionPayload;
  sessionId: string;
};

function SessionWindowNotice(props: SessionWindowNoticeProps) {
  return (
    <ThreadContentRail
      data-testid="session-window-notice-rail"
      inset={SESSION_THREAD_CONTENT_INSET_DEFAULT}
    >
      <SessionWindowNoticeContent {...props} />
    </ThreadContentRail>
  );
}

function SessionWindowNoticeContent({
  agentName,
  controls,
  isForking,
  onFork,
  session,
  sessionId,
}: SessionWindowNoticeProps) {
  if (session.runtime.status === "recovering") {
    return (
      <SessionRuntimeRecoveryNotice
        attempt={session.runtime.recovery?.attempt}
        maxAttempts={session.runtime.recovery?.max_attempts}
        reason={session.runtime.recovery?.reason}
      />
    );
  }
  if (controls.stopAttention !== null) {
    return (
      <SessionStopAttentionNotice
        isRetrying={controls.isStopRetrying}
        onRetry={controls.canRetryStop ? () => controls.handleStop() : undefined}
      />
    );
  }
  if (hasUnrecoverableRuntime(session)) {
    return (
      <SessionResumeFailure
        agentName={agentName}
        isRetrying={isForking}
        message="This session can't continue. Start a new session to keep working — the history stays here."
        missingProvider={null}
        onDismiss={() => undefined}
        onRetry={onFork}
        retryLabel="Restart in a new session"
        sessionId={sessionId}
        showDismiss={false}
        title="Session ended"
      />
    );
  }
  return null;
}

type SessionWindowPage = ReturnType<typeof useSessionWindowController>;
type SessionWindowDerive = ReturnType<typeof useSessionWindowDerive>;

/** The parent a subagent session links back to, reached in this window. */
function subagentOriginProps(
  origin: SessionWindowDerive["subagentOrigin"],
  sidebar: SessionWindowPage["sidebar"],
  workspaceId: string,
  computerId: ComputerId
) {
  if (!origin) return origin;
  const parent = origin.parent ?? null;
  return {
    parent,
    onOpenParent: parent
      ? () =>
          sidebar.openSession(
            { sessionId: parent.id, agentName: parent.agentName, workspaceId, computerId },
            { newWindow: false }
          )
      : undefined,
  };
}

/** Remote offline / Pro-plan pause banner rendered directly below the session composer. */
function SessionRemoteComposerBanner({
  offlineComputerName,
  entitlementPausedComputerName,
}: {
  offlineComputerName: string | null;
  entitlementPausedComputerName: string | null;
}) {
  const shell = use(OsShellContext);
  const queryClient = useQueryClient();

  if (offlineComputerName) {
    return (
      <RemoteOfflineComposerBanner
        computerName={offlineComputerName}
        onReconnect={() =>
          void queryClient.invalidateQueries({
            queryKey: computerRegistryKeys.all,
          })
        }
      />
    );
  }
  if (!entitlementPausedComputerName) return null;
  return (
    <RemoteEntitlementPausedBanner
      computerName={entitlementPausedComputerName}
      onUpgrade={
        shell
          ? () =>
              void shell.coordinator.userOpen({
                app: "settings",
                route: { pathname: "/settings/account", search: {} },
              })
          : undefined
      }
    />
  );
}

function sessionWindowThreadAccess(input: {
  session: SessionPayload;
  liveDataEnabled: boolean;
  successorId: string | null;
  offlineComputerName: string | null;
  entitlementPausedComputerName: string | null;
  canPrompt: boolean;
}) {
  const sealed = sessionMoveIsSealed(input.session.computer_move);
  const remoteBlocked =
    input.offlineComputerName !== null || input.entitlementPausedComputerName !== null;
  return {
    liveDataEnabled: input.liveDataEnabled && !remoteBlocked,
    readOnly: input.successorId !== null || remoteBlocked || sealed,
    canPrompt: input.canPrompt && !remoteBlocked && !sealed,
  };
}

/** Compose the active session window and the sidebar-owned single or batch lifecycle dialogs. */
export function SessionWindowContent({
  windowId,
  agentName,
  sessionId,
  session,
  workspaceId,
  liveDataEnabled,
  focused = false,
}: {
  windowId: string;
  agentName: string;
  sessionId: string;
  session: SessionPayload;
  workspaceId: string;
  liveDataEnabled: boolean;
  focused?: boolean;
}) {
  const { computerId, onOpenWorktreeContext, onResolveMissingWorktree } =
    useSessionWindowWorktreeDialogs();
  const { derive, sideChat } = useSessionWindowDerivedSessions({ windowId, session, workspaceId });
  const page = useSessionWindowController({
    windowId,
    sessionId,
    workspaceId,
    session,
    liveDataEnabled,
    onOpenWorktreeContext,
    onResolveMissingWorktree,
    origin: derive.origin,
    onOpenOriginSource: derive.onOpenOriginSource,
    sideChatsControl: sideChat.control,
  });
  const {
    controls,
    inspector,
    review,
    sidebar,
    sessionContext,
    sessionUsageTurns,
    activityGoal,
    inspectorUsage,
    clearDialog,
    commandCatalog,
    commandCatalogStatus,
    refreshCommandCatalog,
    promptRuntimeSnapshot,
    worktreeBinding,
    pullRequestExitSurface,
    onSendPrompt,
    successorId,
    alwaysOnMain,
    alwaysOnMainKnown,
    remoteOfflineComputerName,
    remoteEntitlementPausedComputerName,
  } = page;
  const threadAccess = sessionWindowThreadAccess({
    session,
    liveDataEnabled,
    successorId,
    offlineComputerName: remoteOfflineComputerName,
    entitlementPausedComputerName: remoteEntitlementPausedComputerName,
    canPrompt: controls.canPrompt,
  });
  const environmentControl = useRef<SessionEnvironmentControlHandle>(null);
  const promptImageCapability = sessionPromptCapability(
    session,
    "prompt_image",
    promptRuntimeSnapshot
  );
  const promptEmbeddedContextCapability = sessionPromptCapability(
    session,
    "prompt_embedded_context",
    promptRuntimeSnapshot
  );
  const openSubagent = subagentOpener(sidebar.openSession, workspaceId, computerId);
  const { deadSession, agentSwitch, submitInterceptor } = useSessionWindowReplacements({
    session,
    sessionId,
    workspaceId,
    computerId,
    alwaysOnMain: alwaysOnMainKnown ? alwaysOnMain : null,
    sideChatInterceptor: sideChat.submitInterceptor,
    openInThisWindow: sidebar.onSelectSession,
  });
  const sessionTitle = session.name ?? sessionId;
  const workspaceName = session.workspace_path ?? workspaceId;

  return (
    <SessionDeriveHost
      host={derive.deriveHost}
      openInNewWindow={derive.openInNewWindow}
      openInThisWindow={sidebar.onSelectSession}
      // Like Fork, the palette's same-setup session starts on this computer only.
      paletteSession={focused && !isRemoteComputerId(computerId) ? session : null}
      paletteMoveSession={focused ? session : null}
    >
      <SessionOriginContext value={derive.originContext}>
        <SessionClearContext
          value={{ sessionId, canClear: controls.canClear, request: clearDialog.openDialog }}
        >
          <SessionSubagentDrawer openSession={sidebar.openSession} store={sideChat.store}>
            <SessionSideDrawer chat={sideChat} session={session} workspaceId={workspaceId}>
              <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
                <SessionWindowRightRegion
                  sessionId={sessionId}
                  workspaceId={workspaceId}
                  review={review}
                  inspector={inspector}
                  inspectorProps={{
                    activitySource: {
                      session,
                      running: controls.isSessionRunning,
                      live: liveDataEnabled,
                      queued: controls.queuedPrompts.length,
                      goal: activityGoal,
                    },
                    context: sessionContext.context,
                    session,
                    onOpenSubagent: openSubagent,
                    turns: sessionUsageTurns.data,
                    turnsUnavailable: sessionUsageTurns.isError,
                    turnsLoading: sessionUsageTurns.isLoading,
                    usage: inspectorUsage,
                  }}
                >
                  <SessionWindowRailLayout
                    sidebar={
                      <SessionWindowSidebarRail
                        windowId={windowId}
                        sidebar={sidebar}
                        currentSessionId={sessionRowKeyFor({ id: sessionId, computerId })}
                        revealedSession={session}
                      />
                    }
                  >
                    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                      <SessionWindowNotice
                        agentName={agentName}
                        controls={controls}
                        isForking={deadSession.isForking}
                        onFork={deadSession.fork}
                        session={session}
                        sessionId={sessionId}
                      />
                      <SessionReportSendContext value={successorId ? null : onSendPrompt}>
                        <SessionThread
                          {...threadAccess}
                          sessionId={sessionId}
                          workspaceId={workspaceId}
                          agentName={agentName}
                          acpSessionId={session.runtime.acp_session_id}
                          sessionState={session.state}
                          failure={session.failure}
                          statusSession={session}
                          stopCompletionNote={controls.stopCompletionNote}
                          onCancelPrompt={controls.handleCancelPrompt}
                          onQueuePrompt={controls.handleQueuePrompt}
                          onSteerPrompt={controls.handleSteerPrompt}
                          isBusyInputPending={controls.isBusyInputPending}
                          isSessionRunning={controls.isSessionRunning}
                          stopPhase={controls.stopPhase}
                          allowBusyInput={controls.allowBusyInput}
                          busyInputDefaultMode={controls.busyInputDefaultMode}
                          queuedPrompts={controls.queuedPrompts}
                          onRemoveQueuedPrompt={controls.handleRemoveQueuedPrompt}
                          onReplaceQueuedPrompt={controls.handleReplaceQueuedPrompt}
                          onSteerQueuedPrompt={controls.handleSteerQueuedPrompt}
                          onClearQueue={controls.handleClearQueue}
                          queueCap={controls.queueCap}
                          unconfirmedSends={controls.unconfirmedSends}
                          onRetryUnconfirmedSend={controls.handleRetryUnconfirmedSend}
                          onDiscardUnconfirmedSend={controls.handleDiscardUnconfirmedSend}
                          messageTrail={!alwaysOnMain}
                          moveDock={
                            <SessionMoveRequestDock
                              agentName={agentName}
                              computerId={computerId}
                              openInThisWindow={sidebar.onSelectSession}
                              session={session}
                            />
                          }
                          contextControl={
                            // The daemon rotates an always-on main when its context runs out and files a report.
                            alwaysOnMain ? undefined : (
                              <SessionContextControl
                                context={sessionContext.context}
                                open={inspector.open}
                                onToggle={inspector.toggle}
                              />
                            )
                          }
                          mcpControl={<SessionComposerMCP session={session} />}
                          subagentControl={
                            <SessionComposerSubagents session={session} onOpen={openSubagent} />
                          }
                          monitorControl={<SessionComposerMonitors session={session} />}
                          processControl={<SessionComposerProcesses session={session} />}
                          runtimeControl={
                            <SessionComposerAgentControl
                              agentSwitch={agentSwitch}
                              canPrompt={controls.canPrompt}
                            />
                          }
                          environmentControl={
                            <SessionEnvironmentControl
                              ref={environmentControl}
                              binding={worktreeBinding}
                              computerId={computerId}
                              sessionId={sessionId}
                              sessionTitle={sessionTitle}
                              workspaceId={workspaceId}
                              workspaceName={workspaceName}
                            />
                          }
                          commandCatalog={commandCatalog}
                          commandCatalogStatus={commandCatalogStatus}
                          onCommandCatalogOpen={refreshCommandCatalog}
                          onCommandAction={token => {
                            if (token !== "/worktree") return sideChat.onCommandAction(token);
                            environmentControl.current?.openFork();
                            return true;
                          }}
                          submitInterceptor={submitInterceptor}
                          promptImageCapability={promptImageCapability}
                          promptEmbeddedContextCapability={promptEmbeddedContextCapability}
                          subagentNavigation={{
                            openSession: sidebar.openSession,
                            // "and N more" lands on the inspector's Subagents section, as the chip does.
                            showSubagents: () =>
                              requestSessionInspectorSection(sessionId, "subagents"),
                          }}
                          subagentOrigin={subagentOriginProps(
                            derive.subagentOrigin,
                            sidebar,
                            workspaceId,
                            computerId
                          )}
                        />
                      </SessionReportSendContext>
                      <SessionMoveComposerSlot
                        computerId={computerId}
                        openInThisWindow={sidebar.onSelectSession}
                        session={session}
                      />
                      <SessionRemoteComposerBanner
                        entitlementPausedComputerName={remoteEntitlementPausedComputerName}
                        offlineComputerName={remoteOfflineComputerName}
                      />
                      {successorId ? (
                        <SupersededNotice
                          onOpenCurrent={() =>
                            sidebar.onSelectSession({ ...session, id: successorId })
                          }
                        />
                      ) : null}
                    </div>
                  </SessionWindowRailLayout>
                </SessionWindowRightRegion>
                <SessionPullRequestExitSurface model={pullRequestExitSurface} />
                <SessionLinkDialogHost
                  focused={focused}
                  profile={session.profile_name}
                  sessionId={sessionId}
                  workspaceId={workspaceId}
                  workspaceName={workspaceName}
                />
                <SessionWindowRowDialogs sidebar={sidebar} />
                <SessionWindowClearDialog clearDialog={clearDialog} controls={controls} />
              </div>
            </SessionSideDrawer>
          </SessionSubagentDrawer>
        </SessionClearContext>
      </SessionOriginContext>
    </SessionDeriveHost>
  );
}
