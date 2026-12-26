// Types
export type { CredentialRequest } from "./types";
export type { SessionCredentialRequests } from "./adapters/credentials-api";

// Adapters
export {
  approveCredentialRequest,
  CredentialsApiError,
  denyCredentialRequest,
} from "./adapters/credentials-api";

// Query infrastructure
export { credentialKeysFor } from "./lib/query-keys";
export { credentialRequestOptions, sessionCredentialRequestsOptions } from "./lib/query-options";

// Statements and system check
export {
  decodeRequestSubject,
  type CredentialRequestSubject,
  type DecodedSubject,
} from "./lib/credential-subject";
export type { ApprovalScope } from "./lib/credential-statement";
export { signStatement } from "./lib/credential-webauthn";
export {
  computerIsOffline,
  sentFailure,
  systemCheckFailure,
  type DecisionFailure,
} from "./lib/credential-failure";
export { currentSystemCheck } from "./lib/current-approval-page";

// Text
export {
  approvalTimeText,
  clockText,
  credentialClosedText,
  credentialExpiryText,
  credentialFieldText,
  credentialItemGroups,
  credentialItemsText,
} from "./lib/credential-request-text";
export { noDeviceKeyText, systemCheckText } from "./lib/setup-text";
export { commandLine, visibleLines, visibleText } from "./lib/visible-text";

// Hooks
export { useApprovalDevice, type ApprovalDevice } from "./hooks/use-approval-device";
export { useCredentialSupport } from "./hooks/use-credential-support";
export { useDeviceConfirmations, type DeviceConfirmations } from "./hooks/use-device-confirmations";

// Components
export { DeviceConfirmationsBellSection } from "./components/device-confirmations-bell-section";
export { DeviceSetupDialog } from "./components/device-setup-dialog";
export { OnePasswordView } from "./components/one-password-view";
