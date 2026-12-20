import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfilePayload, ProfileReadScope } from "@/systems/profiles";

import type {
  ComputerSessionsSource,
  ProfilesDiscoveryStatus,
} from "../hooks/use-computer-sessions-sources";
import type {
  SessionLabelCatalogResponse,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import {
  isSessionLabelUnsupportedError,
  SessionLabelApiError,
} from "../adapters/session-labels-api";
import type { VerifiedArchivedLabelsSnapshot } from "./session-labels-query-options";

export type LabelCatalogPlanReadState =
  | "ok"
  | "offline"
  | "offline_empty"
  | "loading"
  | "error"
  | "forbidden"
  | "unsupported";

export interface LabelCatalogSourcePlan {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  readState: LabelCatalogPlanReadState;
  readError?: string;
  offline: boolean;
  forbidden?: boolean;
  canManage: boolean;
  onRetryComputer?: () => void;
}

export type ArchivedLabelActivationView = Pick<
  SessionLabelViewState,
  "include" | "exclude" | "columnGroup"
>;

function resolveRemoteReadState(source: ComputerSessionsSource): LabelCatalogPlanReadState {
  const remoteComputer = "status" in source.computer ? source.computer : null;
  if (
    remoteComputer?.status === "needs_attention" ||
    remoteComputer?.diagnosis?.code === "device_revoked" ||
    (source.read === "ok" && !source.canOperate)
  ) {
    return "forbidden";
  }
  switch (source.read) {
    case "ok":
      return "ok";
    case "offline":
      return "offline";
    case "offline_empty":
      return "offline_empty";
    case "connecting":
      return "loading";
    case "failed":
      return "error";
    case "denied":
      return "forbidden";
    case "incompatible":
    case "needs_pro":
      return "unsupported";
  }
}

export interface LocalProfilesDiscoveryState {
  status: ProfilesDiscoveryStatus;
  error?: string;
  retry?: () => void;
}

function makePlaceholderPlan(
  computerId: ComputerId,
  computerName: string,
  profileName: string,
  readState: LabelCatalogPlanReadState,
  extra: { readError?: string; onRetryComputer?: () => void } = {}
): LabelCatalogSourcePlan {
  return {
    computerId,
    computerName,
    profileId: "",
    profileName,
    readState,
    readError: extra.readError,
    offline: readState === "offline" || readState === "offline_empty",
    forbidden: readState === "forbidden",
    canManage: false,
    onRetryComputer: readState === "error" ? extra.onRetryComputer : undefined,
  };
}

function makeActivePlan(
  computerId: ComputerId,
  computerName: string,
  profileName: string,
  canManage: boolean,
  onRetryComputer?: () => void
): LabelCatalogSourcePlan {
  return {
    computerId,
    computerName,
    profileId: profileName,
    profileName,
    readState: "ok",
    offline: false,
    forbidden: false,
    canManage,
    onRetryComputer,
  };
}

export function buildLabelCatalogSourcePlans(
  multiSources: readonly ComputerSessionsSource[] | null,
  profileScope: ProfileReadScope,
  localProfiles: readonly ProfilePayload[],
  localProfilesState: LocalProfilesDiscoveryState,
  locale: Locale = getLocale()
): LabelCatalogSourcePlan[] {
  const activeLocal = localProfiles.filter(profile => !profile.archived_at);

  const pushLocalPlans = (
    computerName: string,
    list: LabelCatalogSourcePlan[],
    localSource?: ComputerSessionsSource
  ) => {
    if (!profileScope.aggregate) {
      const prof = profileScope.scopeLabel || profileScope.destination || "default";
      list.push(makeActivePlan(LOCAL_COMPUTER_ID, computerName, prof, true));
      return;
    }

    const discoveryStatus = localSource?.profilesStatus ?? localProfilesState.status;
    const discoveryError = localSource?.profilesError ?? localProfilesState.error;
    const discoveryRetry = localSource?.retryProfiles ?? localProfilesState.retry;

    if (
      discoveryStatus === "forbidden" ||
      discoveryStatus === "error" ||
      discoveryStatus === "loading"
    ) {
      list.push(
        makePlaceholderPlan(
          LOCAL_COMPUTER_ID,
          computerName,
          m.session_list_all_profiles({}, { locale }),
          discoveryStatus,
          {
            readError:
              discoveryError ??
              (discoveryStatus === "error"
                ? m.session_list_failed_to_load_profiles({}, { locale })
                : undefined),
            onRetryComputer: discoveryRetry,
          }
        )
      );
      return;
    }

    const discovered: string[] = [];
    if (localSource?.profilesStatus === "ok") {
      for (const profile of localSource.profiles ?? []) {
        if (!profile.archived) discovered.push(profile.name);
      }
    } else {
      for (const profile of activeLocal) discovered.push(profile.name);
    }
    for (const name of discovered) {
      list.push(makeActivePlan(LOCAL_COMPUTER_ID, computerName, name, true));
    }
  };

  const list: LabelCatalogSourcePlan[] = [];
  if (multiSources && multiSources.length > 0) {
    for (const source of multiSources) {
      if (source.isLocal) {
        pushLocalPlans(source.name, list, source);
        continue;
      }
      const readState = resolveRemoteReadState(source);
      const canManage = readState === "ok" && source.canOperate;
      const readError =
        readState === "error"
          ? source.detail || m.session_list_name_is_unavailable({ name: source.name }, { locale })
          : undefined;
      const remoteProfiles = (source.profiles ?? []).filter(profile => !profile.archived);

      if (readState === "ok") {
        if (
          source.profilesStatus === "forbidden" ||
          source.profilesStatus === "error" ||
          source.profilesStatus === "loading"
        ) {
          list.push(
            makePlaceholderPlan(
              source.key,
              source.name,
              m.session_list_profiles({}, { locale }),
              source.profilesStatus,
              {
                readError:
                  source.profilesError ??
                  (source.profilesStatus === "error"
                    ? m.session_list_failed_to_load_profiles({}, { locale })
                    : undefined),
                onRetryComputer: source.retryProfiles ?? source.retry,
              }
            )
          );
          continue;
        }
        if (remoteProfiles.length > 0) {
          for (const profile of remoteProfiles) {
            list.push(
              makeActivePlan(source.key, source.name, profile.name, canManage, source.retry)
            );
          }
          continue;
        }
        if (source.profilesStatus !== "ok") {
          list.push(
            makePlaceholderPlan(
              source.key,
              source.name,
              m.session_list_profiles({}, { locale }),
              "loading"
            )
          );
        }
        continue;
      }

      if (readState === "offline") {
        if (source.profilesStatus === "forbidden") {
          list.push(
            makePlaceholderPlan(
              source.key,
              source.name,
              m.session_list_profiles({}, { locale }),
              "forbidden",
              {
                readError: source.profilesError,
              }
            )
          );
          continue;
        }
        if (remoteProfiles.length > 0) {
          for (const profile of remoteProfiles) {
            list.push({
              computerId: source.key,
              computerName: source.name,
              profileId: profile.name,
              profileName: profile.name,
              readState: "offline",
              offline: true,
              forbidden: false,
              canManage: false,
            });
          }
          continue;
        }
      }

      list.push(
        makePlaceholderPlan(source.key, source.name, "default", readState, {
          readError,
          onRetryComputer: source.retry,
        })
      );
    }
    return list;
  }

  pushLocalPlans(m.session_list_this_computer({}, { locale }), list);
  return list;
}

/**
 * True when a consumer requires verified archived labels for this `(computer, profile)` source:
 * either explicitly requested (`includeArchived: true`), Kanban label-column mode is active, or an
 * active filter (`include` / `exclude`) references a label ID belonging to this source that is no
 * longer in its active catalog (e.g. a label archived while the filter stayed active).
 */
export function sourceNeedsArchivedVerification(
  plan: LabelCatalogSourcePlan,
  activeData: SessionLabelCatalogResponse | undefined,
  includeArchived: boolean,
  labelView: ArchivedLabelActivationView | null | undefined
): boolean {
  if (includeArchived) return true;
  if (!labelView) return false;
  if (labelView.columnGroup !== null) return true;
  if (labelView.include.length === 0 && labelView.exclude.length === 0) return false;

  const activeIds = new Set((activeData?.labels ?? []).map(label => label.id));
  const planComputer = normalizeComputerId(plan.computerId);
  const refs = [...labelView.include, ...labelView.exclude];
  return refs.some(ref => {
    if (ref.fallbackArchived) return true;
    const sameComputer = normalizeComputerId(ref.computerId) === planComputer;
    const sameProfile =
      plan.profileId === "" || ref.profileId === "" || ref.profileId === plan.profileId;
    return sameComputer && sameProfile && !activeIds.has(ref.id);
  });
}

export interface ActiveCatalogQuerySnapshot {
  data?: SessionLabelCatalogResponse;
  error?: unknown;
  isError?: boolean;
}

export interface ArchivedCatalogQuerySnapshot {
  data?: VerifiedArchivedLabelsSnapshot;
  error?: unknown;
  isError?: boolean;
  isFetching?: boolean;
}

export function resolveLabelSourceCatalog(
  plan: LabelCatalogSourcePlan,
  activeQuery: ActiveCatalogQuerySnapshot | undefined,
  archivedQuery: ArchivedCatalogQuerySnapshot | undefined,
  expectsArchiveCheck: boolean,
  locale: Locale = getLocale()
): SessionLabelSourceCatalog {
  const base = {
    computerId: plan.computerId,
    computerName: plan.computerName,
    profileId: plan.profileId,
    profileName: plan.profileName,
  };

  if (plan.readState === "forbidden") {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "forbidden",
      canManage: false,
    };
  }
  if (plan.readState === "unsupported") {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "unsupported",
      canManage: false,
    };
  }
  if (plan.readState === "loading") {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "loading",
      canManage: false,
    };
  }
  if (plan.readState === "error") {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "error",
      error: plan.readError ?? m.session_list_failed_to_load_labels({}, { locale }),
      canManage: false,
    };
  }
  if (plan.readState === "offline_empty") {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "offline",
      canManage: false,
    };
  }

  const data = activeQuery?.data;
  const activeError = activeQuery?.error;
  if (plan.readState === "offline") {
    const usableCache = !activeError && !activeQuery?.isError ? data : undefined;
    return {
      ...base,
      revision: usableCache?.revision ?? "",
      groups: usableCache?.groups ?? [],
      labels: usableCache?.labels ?? [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "offline",
      canManage: false,
    };
  }

  // Always check active error BEFORE cached data so a failed/denied refetch never leaks stale choices.
  if (activeError || activeQuery?.isError) {
    const unsupported = isSessionLabelUnsupportedError(activeError);
    const forbidden =
      activeError instanceof SessionLabelApiError &&
      (activeError.status === 403 || activeError.labelCode === "session_label_forbidden");
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: unsupported ? "unsupported" : forbidden ? "forbidden" : "error",
      error:
        activeError instanceof Error
          ? activeError.message
          : m.session_list_failed_to_load_labels({}, { locale }),
      canManage: false,
    };
  }

  if (!data) {
    return {
      ...base,
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "loading",
      canManage: plan.canManage,
    };
  }

  let archivedLabels: readonly SessionLabelSourceCatalog["labels"][number][] | undefined;
  let archivedLabelsRevision: string | undefined;
  let archivedLabelsStatus: SessionLabelSourceCatalog["archivedLabelsStatus"] = "idle";

  if (expectsArchiveCheck) {
    // Check error and active refetch BEFORE cached data so a denied/failed check never reuses a prior success.
    if (archivedQuery?.error || archivedQuery?.isError) {
      archivedLabelsStatus = "error";
    } else if (archivedQuery?.isFetching) {
      archivedLabelsStatus = "loading";
    } else if (archivedQuery?.data && archivedQuery.data.revision === data.revision) {
      archivedLabels = archivedQuery.data.labels;
      archivedLabelsRevision = archivedQuery.data.revision;
      archivedLabelsStatus = "verified";
    } else {
      archivedLabelsStatus = "loading";
    }
  }

  return {
    ...base,
    revision: data.revision,
    groups: data.groups,
    labels: data.labels,
    archivedLabels,
    archivedLabelsRevision,
    archivedLabelsStatus,
    status: "ok",
    canManage: plan.canManage,
  };
}
