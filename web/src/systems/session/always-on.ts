// Always-on surface: a main session's reports, relayed asks, and what replaced a rotated session.
export { SessionReportPart } from "./components/always-on/reports/session-report-part";
export { RelayedWaitingMarker } from "./components/always-on/reports/relayed-approvals";
export { SupersededNotice } from "./components/always-on/reports/superseded-notice";
export { SessionReportSendContext } from "./lib/session-report-send";
export { SessionReportJumpContext } from "./lib/session-report-jump";
export { useSessionReportJump } from "./hooks/use-session-report-jump";
export { sessionSuccessorId } from "./lib/session-superseded";
export { useMarkSeenOnLeave } from "./hooks/use-mark-seen-on-leave";
export { useSignedOutProviders } from "./hooks/use-signed-out-providers";
export {
  AlwaysOnEmptyChat,
  AlwaysOnEmptyChatContainer,
  type AlwaysOnEmptyChatContainerProps,
  type AlwaysOnEmptyChatProps,
  type AlwaysOnEmptyChatStarter,
  type AlwaysOnEmptyChatTool,
} from "./components/always-on/always-on-empty-chat";
export {
  AlwaysOnCompanionPanel,
  type AlwaysOnCompanionPanelProps,
} from "./components/always-on/companion/always-on-companion-panel";
export {
  AlwaysOnCompanionPanelView,
  type AlwaysOnCompanionPanelViewProps,
} from "./components/always-on/companion/always-on-companion-panel-view";
export {
  ProposalSnoozeMenu,
  type ProposalSnoozeMenuProps,
} from "./components/always-on/proposal-snooze-menu";
// The move of an always-on agent to another computer.
export { AgentMoveHost, type AgentMoveHostProps } from "./components/agent-move/agent-move-host";
export { AgentMoveRow, type AgentMoveRowProps } from "./components/agent-move/agent-move-row";
export {
  useAgentMoveState,
  type AgentMoveState,
  type AgentMoveStateInput,
} from "./hooks/use-agent-move-state";
export { sessionAgentMovedAway } from "./lib/agent-move-place";
