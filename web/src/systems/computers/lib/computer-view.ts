import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { ComputersApiError } from "../adapters/computers-api";
import type {
  AccountUnaddedComputerFixture,
  ComputerAttentionReasonFixture,
  ComputerDiagnosisFixture,
  ComputerDiagnosisStepFixture,
  ComputerFixture,
  ComputerIconKind,
  ComputerPlatform,
  ComputerRouteFixture,
  ComputerRouteKind,
  ComputerStatus,
  DiagnosisHop,
  HostedRouteState,
  LocalComputerFixture,
  RemoteScope,
  SshHostSuggestionFixture,
} from "../mocks/remote-computers-types";
import type {
  AvailableComputerPayload,
  ComputerPayload,
  ComputerRoutePayload,
  ComputerSSHHostPayload,
  HostResourcesResponse,
  LocalComputerPayload,
  RemoteStatusPayload,
} from "../types";
import {
  normalizeLoadBalancingWeight,
  toHostLoadView,
  UNSAMPLED_LOCAL_LOAD,
} from "./placement-view";

export { extractLocalPendingApprovals, toRemoteDeviceView } from "./remote-device-view";

const KNOWN_PLATFORMS: ReadonlySet<ComputerPlatform> = new Set([
  "darwin_arm64",
  "darwin_x86_64",
  "linux_x86_64",
  "linux_arm64",
  "windows_x86_64",
]);

const KNOWN_STATUSES: ReadonlySet<ComputerStatus> = new Set([
  "connected",
  "connecting",
  "offline",
  "needs_attention",
  "needs_pro",
  "incompatible",
  "disabled",
]);

const KNOWN_SCOPES: ReadonlySet<RemoteScope> = new Set([
  "sessions:operate",
  "terminal:operate",
  "files:read",
  "files:write",
  "tasks:operate",
  "settings:write",
  "remote:admin",
]);

const DIAGNOSIS_HOPS = (locale: Locale): readonly { hop: DiagnosisHop; label: string }[] => [
  {
    hop: "cloud",
    get label() {
      return m.computers_compozy_cloud({}, { locale });
    },
  },
  {
    hop: "route",
    get label() {
      return m.computers_route({}, { locale });
    },
  },
  {
    hop: "computer",
    get label() {
      return m.computers_computer({}, { locale });
    },
  },
  {
    hop: "sign_in",
    get label() {
      return m.computers_sign_in({}, { locale });
    },
  },
];

export function isComputersCloudUnreachableError(error: unknown): boolean {
  if (error instanceof ComputersApiError) {
    return error.code === "account_cloud_unreachable" || error.status === 503;
  }
  return false;
}

export function normalizeComputerPlatform(platform?: string | null): ComputerPlatform {
  if (platform && KNOWN_PLATFORMS.has(platform as ComputerPlatform)) {
    return platform as ComputerPlatform;
  }
  if (platform?.startsWith("darwin")) return "darwin_arm64";
  if (platform?.startsWith("windows")) return "windows_x86_64";
  return "linux_x86_64";
}

export function iconKindForPlatform(platform?: string | null): ComputerIconKind {
  const normalized = normalizeComputerPlatform(platform);
  if (normalized.startsWith("darwin")) return "desktop";
  if (normalized.startsWith("windows")) return "windows";
  return "server";
}

export function normalizeComputerStatus(status?: string | null): ComputerStatus {
  if (status && KNOWN_STATUSES.has(status as ComputerStatus)) {
    return status as ComputerStatus;
  }
  return "offline";
}

function normalizeRouteKind(kind: string): ComputerRouteKind {
  if (kind === "direct" || kind === "ssh" || kind === "cloud") return kind;
  return "direct";
}

function routeDisplayLabel(route: ComputerRoutePayload, locale = getLocale()): string {
  if (route.kind === "direct")
    return m.computers_via_lan_address({ address: route.address }, { locale });
  if (route.kind === "ssh")
    return m.computers_via_ssh_address({ address: route.address }, { locale });
  if (route.kind === "cloud") return m.computers_via_hosted_route({}, { locale });
  return route.address;
}

function isRouteIdentityMismatch(lastError: string | null | undefined): boolean {
  if (!lastError) return false;
  const lower = lastError.toLowerCase();
  return (
    lower.includes("route_identity_mismatch") ||
    lower.includes("different computer at this address") ||
    lower.includes("identity mismatch")
  );
}

function formatRelativeLabel(
  iso: string | null | undefined,
  emptyFallback = m.computers_never(),
  locale: Locale = getLocale()
): string {
  if (!iso) return emptyFallback;
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const diffSeconds = Math.max(0, Math.floor((Date.now() - parsed) / 1000));
  if (diffSeconds < 60) return m.computers_just_now({}, { locale });
  const minutes = Math.floor(diffSeconds / 60);
  if (minutes < 60) return m.computers_minutes_ago({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.computers_hours_ago({ hours }, { locale });
  return m.computers_days_ago({ value: String(Math.floor(hours / 24)) }, { locale });
}

function buildDiagnosisView(
  computer: ComputerPayload,
  locale: Locale = getLocale()
): ComputerDiagnosisFixture | null {
  if (!computer.diagnosis) return null;
  const failingStep: DiagnosisHop =
    computer.diagnosis.step === "cloud" ||
    computer.diagnosis.step === "route" ||
    computer.diagnosis.step === "computer" ||
    computer.diagnosis.step === "sign_in"
      ? computer.diagnosis.step
      : "route";
  const failIdx = DIAGNOSIS_HOPS(locale).findIndex(item => item.hop === failingStep);
  const relativeAt = formatRelativeLabel(computer.diagnosis.at, "", locale);

  const steps: ComputerDiagnosisStepFixture[] = DIAGNOSIS_HOPS(locale).map((item, idx) => {
    if (idx < failIdx) {
      return {
        step: item.hop,
        label: item.label,
        status: "done",
        message:
          item.hop === "cloud"
            ? m.computers_account_verified({}, { locale })
            : item.hop === "route"
              ? (computer.route_in_use?.label ?? m.computers_route_reachable({}, { locale }))
              : `CompozyOS ${computer.version || "connected"}`,
        at: relativeAt || undefined,
      };
    }
    if (idx === failIdx) {
      return {
        step: item.hop,
        label: item.label,
        status: "failed",
        message: computer.diagnosis?.message,
        at: relativeAt || undefined,
      };
    }
    return {
      step: item.hop,
      label: item.label,
      status: "skipped",
      message: m.computers_not_checked({}, { locale }),
    };
  });

  const whatToTry: string[] = [];
  if (failingStep === "route") {
    whatToTry.push(
      m.computers_check_that_name_is_powered_on_and_reachable({ name: computer.name }, { locale })
    );
    whatToTry.push(m.computers_open_the_routes_tab_to_remove_stale_or({}, { locale }));
  } else if (failingStep === "sign_in") {
    whatToTry.push(
      m.computers_open_compozyos_on_name_or_a_device_trusted({ name: computer.name }, { locale })
    );
  } else if (failingStep === "computer") {
    whatToTry.push(
      m.computers_check_that_compozyos_is_running_and_up_to({ name: computer.name }, { locale })
    );
  } else if (failingStep === "cloud") {
    whatToTry.push(
      m.computers_check_your_internet_connection_and_compozy_cloud_status({}, { locale })
    );
  }

  return {
    failingStep,
    code: computer.diagnosis.code,
    message: computer.diagnosis.message,
    at: computer.diagnosis.at,
    whatToTry,
    steps,
  };
}

function buildAttentionReason(
  computer: ComputerPayload,
  locale: Locale = getLocale()
): ComputerAttentionReasonFixture | undefined {
  if (computer.diagnosis?.code === "linger_off") {
    const sshRoute = computer.routes.find(route => route.kind === "ssh");
    const userPart = sshRoute?.address.includes("@")
      ? sshRoute.address.slice(0, sshRoute.address.indexOf("@"))
      : "$USER";
    return {
      kind: "linger_off",
      summary: m.computers_runs_only_while_youre_logged_in_on_name(
        { name: computer.name },
        { locale }
      ),
      detail:
        computer.diagnosis.message ||
        m.computers_enable_linux_user_lingering_so_agents_keep_running({}, { locale }),
      command: `sudo loginctl enable-linger ${userPart}`,
      actionLabel: m.computers_fix({}, { locale }),
    };
  }
  return undefined;
}

/**
 * Projects a live generated `Computer` DTO into the view model consumed by
 * `ComputerRow`, `ComputerDetailsPanel`, `RunOnPicker`, and `ComputerChip`.
 */
export function toComputerView(
  computer: ComputerPayload,
  options: { load?: HostResourcesResponse | null; locale?: Locale } = {},
  locale: Locale = getLocale()
): ComputerFixture {
  const platform = normalizeComputerPlatform(computer.platform);
  const routes: ComputerRouteFixture[] = computer.routes.map(route => ({
    id: route.id,
    kind: normalizeRouteKind(route.kind),
    address: route.address,
    label: routeDisplayLabel(route, options.locale),
    inUse: route.in_use,
    learned: route.learned,
    lastError: route.last_error,
    identityMismatch: isRouteIdentityMismatch(route.last_error),
  }));
  const routeInUse = computer.route_in_use
    ? (routes.find(r => r.id === computer.route_in_use?.id) ?? {
        id: computer.route_in_use.id,
        kind: normalizeRouteKind(computer.route_in_use.kind),
        address: computer.route_in_use.label,
        label: computer.route_in_use.label,
        inUse: true,
        learned: false,
        lastError: null,
      })
    : null;
  const scopes = computer.scopes.filter((scope): scope is RemoteScope =>
    KNOWN_SCOPES.has(scope as RemoteScope)
  );
  const sshRoute = routes.find(route => route.kind === "ssh");
  const cloudRoute = routes.find(route => route.kind === "cloud");

  return {
    id: computer.id,
    name: computer.name,
    platform,
    iconKind: iconKindForPlatform(platform),
    version: computer.version,
    protocol: computer.protocol ?? { min: 1, max: 1 },
    status: normalizeComputerStatus(computer.status),
    enabled: computer.enabled,
    planState: computer.plan_state === "limited" ? "limited" : "ok",
    originKind: sshRoute ? "ssh" : "account",
    ...(sshRoute ? { sshTarget: sshRoute.address } : {}),
    routeInUse,
    routes,
    scopes,
    load: toHostLoadView(options.load, undefined, locale),
    loadBalancingWeight: normalizeLoadBalancingWeight(computer.load_balancing_weight),
    attentionReason: buildAttentionReason(computer, locale),
    diagnosis: buildDiagnosisView(computer, locale),
    providers: [],
    projects: [],
    addedAt: computer.added_at,
    lastConnectedAt: computer.last_connected_at ?? "",
    lastConnectedLabel: formatRelativeLabel(computer.last_connected_at, undefined, locale),
    ...(cloudRoute ? { hostedUrl: cloudRoute.address } : {}),
  };
}

function normalizeHostedRouteState(
  state: string | undefined,
  enabled: boolean,
  diagnosis?: string | null
): HostedRouteState {
  if (!enabled) return "off";
  if (state === "ready" || state === "connected" || state === "active") return "ready";
  if (state === "starting" || state === "connecting" || state === "pending") return "starting";
  if (state === "retrying") return diagnosis ? "unreachable" : "starting";
  if (state === "unreachable" || state === "error" || state === "failed") return "unreachable";
  return "starting";
}

/** Projects the local daemon info + optional `/api/remote` status into `LocalComputerFixture`. */
export function toLocalComputerView(
  local: LocalComputerPayload | undefined,
  options: {
    name?: string;
    locale?: Locale;
    platform?: ComputerPlatform;
    remote?: RemoteStatusPayload;
    activeLocalSessions?: number;
    load?: HostResourcesResponse | null;
  } = {},
  locale: Locale = getLocale()
): LocalComputerFixture {
  const platform = options.platform ?? "darwin_arm64";
  const remote = options.remote;
  const hostedEnabled = Boolean(remote?.cloud_route?.enabled);
  const hostedDiagnosis = remote?.cloud_route?.diagnosis?.trim() || undefined;
  const hostedState = normalizeHostedRouteState(
    remote?.cloud_route?.state,
    hostedEnabled,
    hostedDiagnosis
  );

  return {
    id: "local",
    name:
      remote?.name?.trim() ||
      options.name ||
      m.computers_this_computer({}, { locale: options.locale ?? getLocale() }),
    linked: Boolean(remote?.computer_id),
    platform,
    iconKind: platform.startsWith("darwin") ? "laptop" : iconKindForPlatform(platform),
    version: "",
    localRunAgents: local?.run_agents ?? true,
    activeLocalSessions: options.activeLocalSessions ?? 0,
    remoteEnabled: Boolean(remote?.enabled),
    hostedRouteEnabled: hostedEnabled,
    hostedRouteState: hostedState,
    ...(hostedDiagnosis ? { hostedRouteError: hostedDiagnosis } : {}),
    hostedUrl: remote?.cloud_route?.hostname ?? "",
    requireDeviceApproval: Boolean(remote?.require_device_approval),
    load: toHostLoadView(options.load, undefined, locale) ?? UNSAMPLED_LOCAL_LOAD,
    loadBalancingWeight: normalizeLoadBalancingWeight(local?.load_balancing_weight ?? 50),
    projects: [],
  };
}

export function toAvailableComputerView(
  computer: AvailableComputerPayload
): AccountUnaddedComputerFixture {
  return {
    id: computer.id,
    name: computer.name,
    platform: "linux_x86_64",
    iconKind: "server",
    online: computer.online,
    hostedOnly: false,
    linkedVia: "device",
  };
}

export function toSSHHostSuggestionView(
  host: ComputerSSHHostPayload,
  addedComputers: readonly ComputerPayload[]
): SshHostSuggestionFixture {
  const targetHost = host.hostname || host.alias;
  const alreadyAdded = addedComputers.some(computer =>
    computer.routes.some(
      route =>
        route.kind === "ssh" &&
        (route.address === targetHost ||
          route.address.includes(`@${targetHost}`) ||
          route.address.startsWith(`${targetHost}:`) ||
          computer.name.toLowerCase() === host.alias.toLowerCase())
    )
  );
  return {
    alias: host.alias,
    hostname: host.hostname || host.alias,
    user: host.user,
    port: host.port || 22,
    source: host.source === "known_hosts" ? "known_hosts" : "ssh_config",
    alreadyAdded,
  };
}

export interface RunOnOption {
  id: string;
  name: string;
  status: ComputerStatus;
  selectable: boolean;
  hint?: string;
}

/**
 * Pure option projection for `RunOnPicker` (`_uiux.md` U4, UT-080/UT-083).
 * `needs_pro` and `incompatible` computers are listed with a clear hint and marked non-selectable.
 * Offline computers stay selectable for drafting so Send can explain `<name> is offline`.
 */
export function runOnOptions(
  computers: readonly Pick<ComputerPayload, "id" | "name" | "status" | "enabled">[],
  locale: Locale = getLocale()
): RunOnOption[] {
  const options: RunOnOption[] = [];
  for (const computer of computers) {
    if (!computer.enabled) continue;
    const status = normalizeComputerStatus(computer.status);
    if (status === "needs_pro") {
      options.push({
        id: computer.id,
        name: computer.name,
        status,
        selectable: false,
        hint: m.computers_needs_pro({}, { locale }),
      });
      continue;
    }
    if (status === "incompatible") {
      options.push({
        id: computer.id,
        name: computer.name,
        status,
        selectable: false,
        hint: m.computers_incompatible({}, { locale }),
      });
      continue;
    }
    if (status === "offline") {
      options.push({
        id: computer.id,
        name: computer.name,
        status,
        selectable: true,
        hint: m.computers_offline({}, { locale }),
      });
      continue;
    }
    options.push({
      id: computer.id,
      name: computer.name,
      status,
      selectable: true,
    });
  }
  return options;
}
