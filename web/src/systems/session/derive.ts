/**
 * The session system's derive surface: continuing a session with another
 * agent, forking it with the same one, starting an empty session with its
 * setup, plus how a derived session shows
 * where it came from. Grouped so the public barrel reads as one contract.
 */
export { SessionDeriveHost } from "./components/session-derive-host";
export { SessionContinueDialog } from "./components/session-continue-dialog";
export { SessionForkDialog } from "./components/session-fork-dialog";
export { SessionForkMessageAction } from "./components/session-fork-message-action";
export { SessionRewindMessageAction } from "./components/session-rewind-message-action";
export {
  SessionContinueDivider,
  SessionContinueEmptyChild,
} from "./components/session-continue-divider";
export { SessionOriginPill } from "./components/session-origin-pill";
export {
  SessionClearContext,
  type SessionClearRequest,
} from "./contexts/session-clear-context-value";
export {
  SessionDeriveContext,
  type SessionContinueRequest,
} from "./contexts/session-derive-context-value";
export {
  SessionForkContext,
  type SessionForkPoint,
  type SessionForkRequest,
} from "./contexts/session-fork-context-value";
export {
  SessionSameSetupContext,
  type SessionSameSetupRequest,
} from "./contexts/session-same-setup-context-value";
export { SESSION_SAME_SETUP_RUNTIME_FAILED } from "./hooks/use-session-same-setup";
export { requestSessionSameSetup } from "./lib/session-same-setup-request";
export { useSessionSameSetupOffered } from "./hooks/use-session-same-setup-offered";
export {
  SessionOriginContext,
  type SessionOriginContextValue,
} from "./contexts/session-origin-context-value";
export { useSessionDeriveHost, type SessionDeriveHostState } from "./hooks/use-session-derive-host";
export { SessionComposerAgentControl } from "./components/session-composer-agent-control";
export {
  useSessionComposerAgentSwitch,
  type SessionComposerAgentSwitch,
} from "./hooks/use-session-composer-agent-switch";
export { sessionComposerAgentSwitchOffered } from "./lib/session-composer-agent-switch";
export { sessionDeriveWorkspaceId } from "./adapters/session-workspace-path";
export {
  landDerivedSession,
  type SessionDerivePlacement,
  type SessionDerivePlacementHandlers,
} from "./hooks/use-session-derive";
export { useSessionOrigin } from "./hooks/use-session-origin";
export {
  useSessionInheritedPredecessor,
  useSessionInheritedTranscript,
  type SessionInheritedTranscriptState,
} from "./hooks/use-session-inherited-transcript";
export type { SessionOriginView } from "./lib/session-origin";
export {
  sessionInheritedView,
  type SessionInheritedView,
} from "./lib/session-inherited-transcript";
export {
  continueSession,
  fetchSessionDerivePreview,
  forkSession,
  type ContinueSessionRequest,
  type ForkSessionRequest,
  type SessionDerivePreview,
  type SessionDeriveResult,
} from "./adapters/session-derive-api";
