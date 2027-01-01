export {
  addAccountComputer,
  answerComputerSetup,
  cancelComputerSetup,
  ComputersApiError,
  fetchAvailableComputers,
  fetchComputer,
  fetchComputers,
  fetchComputerSetupStatus,
  fetchComputerSSHHosts,
  fetchHostLimits,
  fetchHostResources,
  openComputersStream,
  patchComputer,
  patchHostLimits,
  patchLocalComputer,
  previewComputerPlacement,
  removeComputer,
  removeComputerRoute,
  startComputerUpdate,
  startSSHComputerSetup,
  type ComputersStreamHandlers,
} from "./adapters/computers-api";
export {
  endHostedBrowserSession,
  fetchHostedBrowserApproval,
  fetchHostedBrowserPeers,
  fetchHostedBrowserStatus,
  HostedBrowserApiError,
  startHostedBrowserSession,
  type BrowserApprovalStatusPayload,
  type BrowserPeersResponsePayload,
  type BrowserSessionRequestPayload,
  type BrowserSessionResponsePayload,
  type BrowserStatusPayload,
  type HostedPeerPayload,
} from "./adapters/hosted-browser-api";
export {
  fetchRemoteDevices,
  fetchRemoteStatus,
  linkRemoteHost,
  patchRemoteDevice,
  patchRemoteStatus,
  RemoteHostApiError,
  revokeRemoteDevice,
  unlinkRemoteHost,
} from "./adapters/remote-host-api";
export { AddComputerDialog, type AddComputerDialogProps } from "./components/add-computer-dialog";
export { RemoteLinkActivation } from "./components/remote-link-activation";
export { useRemoteLink } from "./hooks/use-remote-link";
export {
  BrowserSignInGate,
  type BrowserSignInGateKind,
  type BrowserSignInGateProps,
} from "./components/browser-sign-in-gate";
export {
  HostedBrowserAccessBoundary,
  type HostedBrowserAccessBoundaryProps,
} from "./components/hosted-browser-access-boundary";
export {
  HostedComputerMenu,
  type HostedComputerMenuProps,
} from "./components/hosted-computer-menu";
export { HostedPhoneApp } from "./components/hosted-phone-app";
export { PhoneComputerMenu, type PhoneComputerMenuProps } from "./components/phone-computer-menu";
export {
  ComputerChip,
  ComputerMetaLabel,
  type ComputerChipProps,
  type ComputerMetaLabelProps,
} from "./components/computer-chip";
export {
  ComputerDetailsPanel,
  type ComputerDetailsPanelProps,
  type ComputerDetailsTabId,
} from "./components/computer-details-panel";
export { ComputerIcon, type ComputerIconProps } from "./components/computer-icon";
export { ComputerLoadMeter, type ComputerLoadMeterProps } from "./components/computer-load-meter";
export {
  ComputerMark,
  ComputerTag,
  type ComputerMarkProps,
  type ComputerTagProps,
} from "./components/computer-mark";
export {
  ComputerScopePicker,
  type ComputerScope,
  type ComputerScopeCount,
  type ComputerScopePickerProps,
} from "./components/computer-scope-picker";
export {
  ComputerPlatformIcon,
  type ComputerPlatformIconProps,
} from "./components/computer-platform-icon";
export { ComputerProjects } from "./components/computer-projects";
export { ComputerRow, type ComputerRowProps } from "./components/computer-row";
export {
  ComputersBanners,
  ComputersListSection,
  type ComputersBannersProps,
  type ComputersListSectionProps,
} from "./components/computers-list-section";
export {
  AccountComputersSection,
  DisableLocalAgentsDialog,
  RemoveComputerDialog,
  type AccountComputersSectionProps,
  type DisableLocalAgentsDialogProps,
  type RemoveComputerDialogProps,
} from "./components/computers-secondary-sections";
export {
  ComputersThisComputerSection,
  type ComputersThisComputerSectionProps,
} from "./components/computers-this-computer-section";
export {
  ComputerStatusChip,
  type ComputerStatusChipProps,
} from "./components/computer-status-chip";
export {
  LoadBalancingSection,
  type LoadBalancingSectionProps,
} from "./components/load-balancing-section";
export { RunOnNotices, type RunOnNoticesProps } from "./components/run-on-notices";
export {
  RunOnPicker,
  type AutoResolutionSummary,
  type RunOnPickerProps,
  type RunOnTarget,
} from "./components/run-on-picker";
export {
  ScopedComputerBoardFailureStrip,
  ScopedComputerError,
  ScopedComputerSkeleton,
  type ScopedComputerErrorProps,
  type ScopedComputerFailureItem,
  type ScopedComputerSkeletonProps,
} from "./components/scoped-computer-status";
export { useAccountRemoteEviction } from "./hooks/use-account-eviction";
export { useCandidateProjects } from "./hooks/use-candidate-projects";
export { useComputerPlacement, type ComputerPlacementState } from "./hooks/use-computer-placement";
export {
  useComputerProviders,
  type ComputerProvidersController,
} from "./hooks/use-computer-providers";
export { useComputerWorkspaces } from "./hooks/use-computer-workspaces";
export { providerLoginCommand, toComputerProviderAuthView } from "./lib/provider-view";
export {
  findComputerById,
  useComputer,
  useComputers,
  useComputersStream,
} from "./hooks/use-computers";
export { useComputersSettingsPage } from "./hooks/use-computers-settings-page";
export {
  useHostedBrowserAccess,
  type HostedBrowserAccessModel,
  type HostedBrowserGateState,
  type UseHostedBrowserAccessOptions,
} from "./hooks/use-hosted-browser-access";
export { useHostedBrowserContext } from "./hooks/use-hosted-browser-context";
export { useComputersHostResources } from "./hooks/use-host-resources";
export { useIsWideBrowser, WIDE_BROWSER_MIN_WIDTH } from "./hooks/use-is-wide-browser";
export { useLiveAddComputer, type AddComputerLiveController } from "./hooks/use-live-add-computer";
export {
  HostedBrowserContext,
  type HostedBrowserContextValue,
} from "./contexts/hosted-browser-context";
export {
  DEFAULT_HOSTED_SCOPES,
  hasHostedScope,
  hostnameFromHostedUrl,
  normalizeHostedScopes,
  peerTargetUrl,
  toHostedComputerFixture,
  toHostedPeerViews,
} from "./lib/hosted-browser-view";
export {
  MAX_RESOURCE_SAMPLE_AGE_MS,
  normalizeLoadBalancingWeight,
  resolveEffectiveRunOnTarget,
  toHostLoadView,
  UNSAMPLED_LOCAL_LOAD,
} from "./lib/placement-view";
export {
  placementCandidateViews,
  placementExclusionViews,
  type PlacementCandidateView,
} from "./lib/placement-candidates";
export { placementReasonText } from "./lib/placement-reason";
export { computerPlacementRequest, type ComputerPlacementInput } from "./lib/placement-input";
export {
  computerCanOperateSessions,
  computerReadDetail,
  isComputerCounted,
  isComputerUncounted,
  mapComputerRead,
  uncountedComputerNames,
  type ComputerRead,
  type ComputerReadInput,
} from "./lib/computer-read";
export {
  COMPUTER_DEVICES,
  normalizeComputerDevice,
  type ComputerDevice,
} from "./lib/computer-device";
export { modelLine } from "./lib/model-line";
export {
  computerIconKind,
  extractLocalPendingApprovals,
  isComputersCloudUnreachableError,
  normalizeComputerPlatform,
  normalizeComputerStatus,
  runOnOptions,
  toAvailableComputerView,
  toComputerView,
  toLocalComputerView,
  toRemoteDeviceView,
  toSSHHostSuggestionView,
  type RunOnOption,
} from "./lib/computer-view";
export {
  mergeAutomationJobPages,
  type ComputerAutomationJobsInput,
  type MergeableAutomationJob,
  type MergedAutomationJob,
} from "./lib/merge-automation-jobs";
export { computerScopeName } from "./lib/computer-scope-name";
export { computerRegistryKeys } from "./lib/query-keys";
export {
  availableComputersOptions,
  computerDetailOptions,
  computerPlacementOptions,
  computersListOptions,
  migrationNoticesOptions,
  computerSSHHostsOptions,
  hostedBrowserPeersOptions,
  hostLimitsOptions,
  hostResourcesOptions,
  remoteDevicesOptions,
  remoteStatusOptions,
} from "./lib/query-options";
export {
  buildHostKeyRecoveryCommand,
  buildLiveSshSetupSteps,
  buildLiveUpdateSteps,
  extractLiveHostKeyPrompt,
  formatKnownHostsPinEntry,
  isSetupLinkedCommitReached,
  toLiveSshStage,
  toLiveUpdateState,
} from "./lib/ssh-setup-view";
export type {
  AddComputerRequest,
  AvailableComputerPayload,
  AvailableComputersResponse,
  ComputerChangePayload,
  ComputerDiagnosisPayload,
  ComputerEventPayload,
  ComputerListResponse,
  ComputerPayload,
  ComputerPlacementRequest,
  ComputerPlacementResponse,
  ComputerRouteInUsePayload,
  ComputerRoutePayload,
  ComputerSetupAnswerRequest,
  ComputerSetupCanceledPayload,
  ComputerSetupPromptPayload,
  ComputerSetupStartedPayload,
  ComputerSetupStatusPayload,
  ComputerSSHHostPayload,
  ComputerSSHHostsResponse,
  ComputerUpdateStartedPayload,
  HostLimitsResponse,
  HostResourcesResponse,
  LocalComputerPayload,
  PatchComputerRequest,
  PatchHostLimitsRequest,
  PatchLocalComputerRequest,
  RemoteApprovalPayload,
  RemoteDevicePatchRequest,
  RemoteDevicePayload,
  RemoteDevicesResponse,
  RemoteLinkRequest,
  RemoteLinkResponse,
  RemotePatchRequest,
  RemoteStatusPayload,
  RemoveComputerResponse,
} from "./types";

export { useMigrationNotice } from "./hooks/use-migration-notice";
export { GatewayUpgradeNotice } from "./components/gateway-upgrade-notice";
