// MCP settings surface: page models, editor drafts, sign-in, and runtime hooks.
export {
  isMCPAuthorizeAwaiting,
  isMCPAuthorizePending,
  useMCPAuthorize,
  type MCPAuthorizePhase,
  type MCPAuthorizePriorStatus,
  type MCPAuthorizeState,
  type UseMCPAuthorizeReturn,
} from "./hooks/use-mcp-authorize";

// MCP page models (status matrix + editor draft)
export {
  authorizeLabel,
  composeMCPRowStatus,
  deriveMCPAuthFilter,
  formatStatusLabel,
  isOAuthCapable,
  isOAuthRepairable,
  MCP_AUTH_STATUSES,
  MCP_PROBE_STATES,
  MCP_RUNTIME_STATES,
  probeToolLabel,
} from "./lib/mcp-status-view-model";
export {
  deriveMCPManagementFilter,
  mcpDefinitionKey,
  mcpManagementScopeLabel,
} from "./lib/mcp-management-target";
export type { MCPManagementFilter } from "./lib/mcp-management-target";
export {
  mcpAuthNoticeFailure,
  mcpAuthNoticeIdFromSearch,
  mcpAuthNoticeLocation,
  mcpAuthNoticeMatches,
  mcpAuthNoticeTargetFromSearch,
  mcpAuthNoticeWorkspaceId,
} from "./lib/mcp-sign-in-notice-target";
export type {
  MCPAuthorizeLabel,
  MCPAuthStatus,
  MCPProbeState,
  MCPRowStatus,
  MCPRuntimeState,
  MCPStatusCell,
} from "./lib/mcp-status-view-model";
export {
  emptyDraft,
  toDraft,
  toRequest,
  validateDraft,
  withoutMCPSecretPreservation,
} from "./lib/mcp-editor-model";
export type {
  MCPDraft,
  MCPDraftErrors,
  MCPDraftValidation,
  MCPEnvPair,
  MCPOAuthDraft,
  MCPSecretBinding,
  MCPSecretEnvEntry,
  MCPSecretMode,
  MCPTransport,
} from "./lib/mcp-editor-model";
export type {
  MCPOverrideDraft,
  MCPOverridePair,
  MCPOverrideErrors,
} from "./lib/mcp-override-model";

// MCP sign-in adapters and mutations
export {
  beginSettingsMCPAuth,
  exchangeSettingsMCPAuth,
  logoutSettingsMCPAuth,
} from "./adapters/settings-mcp-auth-api";
export {
  useBeginMCPAuth,
  useExchangeMCPAuth,
  useLogoutMCPAuth,
} from "./hooks/use-mcp-auth-mutations";

// MCP runtime approval and page hooks
export { isMCPApprovalWaiting } from "./lib/mcp-runtime-view-model";
export { mcpAllowPanelLaunch } from "./lib/mcp-allow-launch";
export { mcpPanelAnchor, type MCPPanelAnchor } from "./lib/mcp-panel-anchor";
export { useAllowMCPServer } from "./hooks/use-mcp-runtime-mutations";
export { useMCPEditor } from "./hooks/use-mcp-editor";
export { useMCPOverrideEditor } from "./hooks/use-mcp-override-editor";
export {
  useMCPServerManagement,
  useSettingsMCPPage,
  type MCPServerManagement,
} from "./hooks/use-settings-mcp-page";
export { useMCPDefinitionAuthorization } from "./hooks/use-mcp-definition-authorization";
