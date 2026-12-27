import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import { AuiConfig, AuiProvider } from "@assistant-ui/react";
import { useSelector } from "@xstate/store-react";
import { use } from "react";
import { shallowEqual } from "@xstate/store";

import { useSessionPageControls } from "@/hooks/routes/use-session-page-controls";
import {
  canPromptSession,
  getSessionPromptRuntimeSnapshot,
  SessionChatRuntimeProvider,
  SessionComposerAgentControl,
  SessionComposerMCP,
  SessionComposerSubagents,
  SessionPromptRuntimeProvider,
  sessionComposerAgentSwitchOffered,
  sessionPromptCapability,
  SessionSideSendToMainContext,
  SessionSideThreadBoundary,
  type SessionPayload,
  type SessionWindowDrawerStore,
  SubagentDrawerContext,
  useSessionCommands,
  useSessionComposerAgentSwitch,
  useSessionPromptRuntimeContext,
} from "@/systems/session";
import { SessionSideFirstQuestion } from "./session-side-first-question";
import { SessionThread } from "./session-thread-lazy";

interface SessionSideThreadProps {
  side: SessionPayload;
  workspaceId: string;
  store: SessionWindowDrawerStore;
  /** A viewer follows the side chat: no composer and no decisions. */
  readOnly: boolean;
  /** "Send to main" on replies; null while the main session can't take a prompt. */
  onSendToMain: ((text: string) => void) | null;
}

/**
 * A side chat's own conversation inside the side panel (`_uiux.md` S3): its own runtime, prompt
 * controls and command catalog, the same composer as any session — agent switch in place, MCP,
 * subagents, image and embedded-context capabilities — without the worktree and context
 * controls. It hosts no `/side` interceptor: the daemon refuses a side chat inside a side chat.
 */
function SessionSideThreadContent({
  side,
  workspaceId,
  store,
  readOnly,
  liveEnabled,
}: Omit<SessionSideThreadProps, "onSendToMain"> & { liveEnabled: boolean }) {
  const promptRuntime = useSessionPromptRuntimeContext();
  const controls = useSessionPageControls(side.id, side, {
    getRuntimeSnapshot: () => getSessionPromptRuntimeSnapshot(promptRuntime),
    liveDataEnabled: liveEnabled,
    workspaceId: side.workspace_id,
  });
  const commands = useSessionCommands(workspaceId, side.id, { enabled: liveEnabled && !readOnly });
  // The switch replaces this side chat with one on the new agent; its tab follows (ADR-002).
  const agentSwitch = useSessionComposerAgentSwitch({
    session: side,
    workspaceId,
    offered: !readOnly && sessionComposerAgentSwitchOffered(side, { alwaysOnMain: false }),
    openInThisWindow: child => store.trigger.sideReplaced({ fromId: side.id, toId: child.id }),
  });
  const runtimeSnapshot = useSelector(
    promptRuntime,
    () => getSessionPromptRuntimeSnapshot(promptRuntime),
    shallowEqual
  );
  const firstMessage = side.derivation?.first_message;
  return (
    <SessionThread
      undeliveredMessage={
        firstMessage ? (
          <SessionSideFirstQuestion
            canSend={!readOnly && controls.canPrompt}
            message={firstMessage}
            running={controls.isSessionRunning}
            side={side}
            workspaceId={workspaceId}
          />
        ) : null
      }
      liveDataEnabled={liveEnabled}
      sessionId={side.id}
      workspaceId={workspaceId}
      agentName={side.agent_name}
      acpSessionId={side.runtime.acp_session_id}
      sessionState={side.state}
      failure={side.failure}
      statusSession={side}
      readOnly={readOnly}
      stopCompletionNote={controls.stopCompletionNote}
      canPrompt={controls.canPrompt}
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
      messageTrail={false}
      // Opening the panel, a question settling into its thread, or a switch lands in this composer.
      autoFocus
      submitInterceptor={{
        claims: () => agentSwitch.submitInterceptor.claims(),
        submit: submission => agentSwitch.submitInterceptor.submit(submission),
      }}
      // The side chat's own agent and runtime: a change applies to this side chat only (B-011).
      runtimeControl={
        <SessionComposerAgentControl agentSwitch={agentSwitch} canPrompt={controls.canPrompt} />
      }
      mcpControl={<SessionComposerMCP session={side} />}
      subagentControl={<SessionComposerSubagents session={side} />}
      promptImageCapability={sessionPromptCapability(side, "prompt_image", runtimeSnapshot)}
      promptEmbeddedContextCapability={sessionPromptCapability(
        side,
        "prompt_embedded_context",
        runtimeSnapshot
      )}
      commandCatalog={commands.catalog}
      commandCatalogStatus={commands.isPending ? "loading" : "ready"}
      onCommandCatalogOpen={() => {
        void commands.refetch();
      }}
    />
  );
}

/**
 * The side chat transcript and composer. A fresh assistant-ui scope keeps it apart from the main
 * thread; the boundary drops the window's fork, continue, clear and report actions (S6). Its
 * subagents open inside the panel (S5); ⌘/Ctrl still opens a delegated one in a new window.
 */
export function SessionSideThread({ onSendToMain, ...props }: SessionSideThreadProps) {
  const liveEnabled = useCurrentWindowLiveDataEnabled();
  const { side, store } = props;
  const drawer = use(SubagentDrawerContext);
  return (
    <AuiProvider extends={null} config={AuiConfig({})}>
      <SessionSideThreadBoundary>
        <SubagentDrawerContext
          value={
            drawer
              ? {
                  ...drawer,
                  open: (subagent, options, ws, computerId) => {
                    if (options.newWindow && subagent.origin !== "provider_native") {
                      drawer.open(subagent, options, ws, computerId);
                      return;
                    }
                    store.trigger.sideDrillInOpened({ sideId: side.id, subagent });
                  },
                }
              : null
          }
        >
          <SessionSideSendToMainContext value={onSendToMain}>
            <SessionPromptRuntimeProvider canPrompt={canPromptSession(side)} session={side}>
              <SessionChatRuntimeProvider
                key={side.id}
                session={side}
                sessionId={side.id}
                workspaceId={props.workspaceId}
                liveTailEnabled={liveEnabled}
              >
                <SessionSideThreadContent {...props} liveEnabled={liveEnabled} />
              </SessionChatRuntimeProvider>
            </SessionPromptRuntimeProvider>
          </SessionSideSendToMainContext>
        </SubagentDrawerContext>
      </SessionSideThreadBoundary>
    </AuiProvider>
  );
}
