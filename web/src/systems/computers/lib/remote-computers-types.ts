import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import type { ComputerDevice } from "./computer-device";

/**
 * Pure domain types and constant lookup tables for Remote Computers views and fixtures.
 */

export type AccountPlan = "free" | "pro";

export type AccountProvider = "google" | "github";

export type AccountSessionSource = "session" | "host_link" | "account_token";

export type AccountPresetKey =
  | "pro"
  | "free"
  | "downgraded"
  | "past_due"
  | "ending"
  | "signed_out"
  | "cloud_unreachable"
  | "token_installation"
  | "link_only_installation";

export interface AccountTokenFixture {
  id: string;
  name: string;
  createdLabel: string;
  lastUsedLabel: string | null;
}

export type AccountSubscriptionSource = "stripe" | "complimentary" | "apple" | "google_play";

export interface AccountStateFixture {
  signedIn: boolean;
  accountId: string;
  name: string;
  email: string;
  provider: AccountProvider | null;
  source: AccountSessionSource;
  /** Token name when `source === "account_token"` (e.g. `"ci"`). */
  tokenName: string | null;
  marketingOptIn: boolean;
  /** True when this computer is also linked to the account for remote access. */
  installationLinked: boolean;
  plan: AccountPlan;
  remoteComputersUsed: number;
  /** `null` = unlimited (Pro). */
  remoteComputersLimit: number | null;
  cloudRoutesUsed: number;
  /** `0` = not included on plan (Free). */
  cloudRoutesLimit: number;
  paymentIssue: boolean;
  cancelAtPeriodEnd: boolean;
  renewsAt: string | null;
  endsAt: string | null;
  /** Subscription billing source from `/api/account`. */
  subscriptionSource?: AccountSubscriptionSource | null;
  /** Billing interval (`year` or `month`) of a paid subscription. */
  subscriptionInterval?: "year" | "month" | null;
  /** ISO deadline for an automatic full refund on deletion (14 days from eligible payment). */
  refundEligibleUntil?: string | null;
  formerSubscriber: boolean;
  cloudUnreachable: boolean;
  /** Days remaining in the 7-day entitlement-only hosted-route window after downgrade. */
  hostedRouteGraceDaysLeft: number | null;
}

export type DeviceKind = "desktop" | "browser" | "cli" | "mobile";

export type RemoteScope =
  | "sessions:operate"
  | "terminal:operate"
  | "browsers:read"
  | "browsers:operate"
  | "files:read"
  | "files:write"
  | "tasks:operate"
  | "settings:write"
  | "remote:admin";

export interface RemoteScopeMeta {
  scope: RemoteScope;
  label: string;
  consequence: string;
}

export function displayedRemoteScopes(locale: Locale): readonly RemoteScopeMeta[] {
  return [
    {
      scope: "sessions:operate",
      label: m.computers_scope_sessions_label({}, { locale }),
      consequence: m.computers_scope_sessions_consequence({}, { locale }),
    },
    {
      scope: "terminal:operate",
      label: m.computers_scope_terminal_label({}, { locale }),
      consequence: m.computers_scope_terminal_consequence({}, { locale }),
    },
    {
      scope: "browsers:read",
      label: m.computers_scope_browser_read_label({}, { locale }),
      consequence: m.computers_scope_browser_read_consequence({}, { locale }),
    },
    {
      scope: "browsers:operate",
      label: m.computers_scope_browser_operate_label({}, { locale }),
      consequence: m.computers_scope_browser_operate_consequence({}, { locale }),
    },
    {
      scope: "files:read",
      label: m.computers_scope_read_label({}, { locale }),
      consequence: m.computers_scope_read_consequence({}, { locale }),
    },
    {
      scope: "files:write",
      label: m.computers_scope_write_label({}, { locale }),
      consequence: m.computers_scope_write_consequence({}, { locale }),
    },
    {
      scope: "tasks:operate",
      label: m.computers_scope_tasks_label({}, { locale }),
      consequence: m.computers_scope_tasks_consequence({}, { locale }),
    },
    {
      scope: "settings:write",
      label: m.computers_scope_settings_label({}, { locale }),
      consequence: m.computers_scope_settings_consequence({}, { locale }),
    },
  ];
}

export const ALL_REMOTE_SCOPES: readonly RemoteScope[] = [
  "sessions:operate",
  "terminal:operate",
  "browsers:read",
  "browsers:operate",
  "files:read",
  "files:write",
  "tasks:operate",
  "settings:write",
  "remote:admin",
];

export function isRemoteScope(value: string): value is RemoteScope {
  return ALL_REMOTE_SCOPES.some(scope => scope === value);
}

export interface AccountDeviceFixture {
  id: string;
  name: string;
  kind: DeviceKind;
  /** Hardware model reported by a phone, such as "iPhone 17 Pro". */
  model?: string;
  admin: boolean;
  thisDevice: boolean;
  lastSeenAt: string;
  lastSeenLabel: string;
  keyFingerprint: string;
  scopesOnLocal: readonly RemoteScope[];
}

export type ApprovalState = "pending" | "delivering" | "approved" | "denied" | "expired";

export interface PendingApprovalFixture {
  id: string;
  computerId: string;
  computerName: string;
  deviceName: string;
  deviceKind: DeviceKind;
  keyFingerprint: string;
  createdAt: string;
  createdLabel: string;
  state: ApprovalState;
  appliedResult: "approved" | "denied" | "expired" | null;
  canDecide: boolean;
}

export type ComputerStatus =
  | "connected"
  | "connecting"
  | "offline"
  | "needs_attention"
  | "needs_pro"
  | "incompatible"
  | "disabled";

export type ComputerPlatform =
  | "darwin_arm64"
  | "darwin_x86_64"
  | "linux_x86_64"
  | "linux_arm64"
  | "windows_x86_64";

/** What the icon shows: the machine when the daemon knows it, else a plain sign for the platform. */
export type ComputerIconKind = ComputerDevice | "laptop" | "desktop" | "linux" | "gpu" | "windows";

export type ComputerRouteKind = "direct" | "ssh" | "cloud";

export interface ComputerRouteFixture {
  id: string;
  kind: ComputerRouteKind;
  address: string;
  label: string;
  inUse: boolean;
  learned: boolean;
  lastError: string | null;
  identityMismatch?: boolean;
}

export interface ComputerLoadFixture {
  cpuCount: number;
  /** 0..1 */
  cpuUtil: number;
  memTotalBytes: number;
  memAvailableBytes: number;
  sampledAt: string;
  sampledAgoLabel: string;
  stale?: boolean;
}

export type DiagnosisHop = "cloud" | "route" | "computer" | "sign_in";

export interface ComputerDiagnosisStepFixture {
  step: DiagnosisHop;
  label: string;
  status: "done" | "failed" | "skipped" | "pending";
  message?: string;
  at?: string;
}

export interface ComputerDiagnosisFixture {
  failingStep: DiagnosisHop;
  code: string;
  message: string;
  at: string;
  retryInSeconds?: number;
  attempt?: number;
  whatToTry?: readonly string[];
  steps: readonly ComputerDiagnosisStepFixture[];
}

export interface ComputerProviderAuthFixture {
  id: string;
  name: string;
  status: "ready" | "signed_out" | "not_installed";
  accountLabel?: string;
  /** Command run in the remote terminal when signing in (e.g. `claude login`). */
  loginCommand?: string;
}

export type LoadBalancingWeight = 100 | 50 | 25 | 0;

export function loadBalancingWeightOptions(locale: Locale): ReadonlyArray<{
  value: LoadBalancingWeight;
  label: string;
  shortLabel: string;
}> {
  return [
    {
      value: 100,
      label: m.computers_priority_prefer({}, { locale }),
      shortLabel: m.computers_priority_short_prefer({}, { locale }),
    },
    {
      value: 50,
      label: m.computers_priority_normal({}, { locale }),
      shortLabel: m.computers_priority_short_normal({}, { locale }),
    },
    {
      value: 25,
      label: m.computers_priority_less({}, { locale }),
      shortLabel: m.computers_priority_short_less({}, { locale }),
    },
    {
      value: 0,
      label: m.computers_priority_manual({}, { locale }),
      shortLabel: m.computers_priority_short_manual({}, { locale }),
    },
  ];
}

export interface ComputerAttentionReasonFixture {
  kind: "linger_off" | "provider_signed_out";
  summary: string;
  detail: string;
  command?: string;
  actionLabel: string;
}

export interface ComputerFixture {
  id: string;
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
  /** The machine. Absent for an older daemon, then `iconKind` comes from the platform. */
  deviceKind?: ComputerDevice;
  /** The machine in the words of its owner, for example "Mac Studio". */
  model?: string;
  version: string;
  protocol: { min: number; max: number };
  status: ComputerStatus;
  enabled: boolean;
  planState: "ok" | "limited";
  originKind: "ssh" | "account";
  sshTarget?: string;
  routeInUse: ComputerRouteFixture | null;
  routes: readonly ComputerRouteFixture[];
  scopes: readonly RemoteScope[];
  load: ComputerLoadFixture | null;
  loadBalancingWeight: LoadBalancingWeight;
  attentionReason?: ComputerAttentionReasonFixture;
  diagnosis: ComputerDiagnosisFixture | null;
  providers: readonly ComputerProviderAuthFixture[];
  projects: readonly string[];
  addedAt: string;
  lastConnectedAt: string;
  lastConnectedLabel: string;
  hostedUrl?: string;
}

export type HostedRouteState = "ready" | "starting" | "unreachable" | "off";

export interface LocalComputerFixture {
  id: "local";
  /** The ID of this computer in the account. The records of other computers name it by this ID. */
  accountId?: string;
  name: string;
  /** The name of the machine. Only the map shows it, because there each computer has its own label. */
  machineName?: string;
  /** True once this computer is linked to CompozyOS Cloud and can be renamed there. */
  linked?: boolean;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
  /** The machine. Absent for an older daemon, then `iconKind` comes from the platform. */
  deviceKind?: ComputerDevice;
  /** The machine in the words of its owner, for example "Mac Studio". */
  model?: string;
  version: string;
  localRunAgents: boolean;
  activeLocalSessions: number;
  remoteEnabled: boolean;
  /** The reason that remote access is on but did not start. */
  remoteError?: string;
  hostedRouteEnabled: boolean;
  hostedRouteState: HostedRouteState;
  hostedUrl: string;
  hostedRouteError?: string;
  requireDeviceApproval: boolean;
  load: ComputerLoadFixture;
  loadBalancingWeight: LoadBalancingWeight;
  projects: readonly string[];
}

export interface AccountUnaddedComputerFixture {
  id: string;
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
  online: boolean;
  hostedOnly: boolean;
  linkedVia: "command" | "device";
}

export interface SshHostSuggestionFixture {
  alias: string;
  hostname: string;
  user: string;
  port: number;
  source: "ssh_config" | "known_hosts";
  alreadyAdded?: boolean;
  unsupportedPlatform?: boolean;
}

export interface HostedPeerFixture {
  id: string;
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
  hostname: string;
  hostedUrl?: string;
  online: boolean;
  current?: boolean;
}

export interface UnifiedSessionFixture {
  id: string;
  title: string;
  computerId: string;
  computerName: string;
  isLocal: boolean;
  computerOffline?: boolean;
  project: string;
  agent: string;
  model: string;
  state: "running" | "attention" | "done" | "idle";
  column: "in_progress" | "needs_you" | "in_review" | "done";
  prNumber?: number;
  updatedLabel: string;
}

export interface UpgradeMigrationNoticeFixture {
  key: "gateway_removed";
  devicesRemoved: number;
  providersRemoved: number;
  connectionProfilesRemoved: number;
  bindingsNeedingConfirmation: number;
}
