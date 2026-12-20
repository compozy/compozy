import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { computerCanOperateSessions, type ComputerPayload } from "@/systems/computers";

import { SessionLabelApiError } from "../adapters/session-labels-api";
import type { SessionLabelSettingsDraft } from "../components/session-labels/session-label-settings-editor";
import type { SettingsDragItem } from "../components/session-labels/session-label-settings-sections";
import { validateGroupDraft, validateLabelDraft } from "./session-labels-model";
import type {
  SessionLabelCatalogEditRequest,
  SessionLabelGroupPayload,
  SessionLabelPayload,
} from "./session-labels-types";

export function moveInList<T>(items: readonly T[], fromIndex: number, toIndex: number): T[] {
  const next = [...items];
  const [moved] = next.splice(fromIndex, 1);
  if (moved !== undefined) next.splice(toIndex, 0, moved);
  return next;
}

export function activePeerIds(
  labels: readonly SessionLabelPayload[],
  groupId: string | null,
  excludeId?: string
): string[] {
  return labels.flatMap(l =>
    !l.archived && l.group_id === groupId && l.id !== excludeId ? [l.id] : []
  );
}

export function deriveSettingsOwnerAccess(
  selectedComputer: ComputerId,
  selectedRemote: ComputerPayload | undefined,
  locale: Locale = getLocale()
) {
  const isRemoteSelected = selectedComputer !== LOCAL_COMPUTER_ID;
  const computerName = isRemoteSelected
    ? (selectedRemote?.name ?? selectedComputer)
    : m.session_list_this_computer({}, { locale });
  const remoteDenied =
    isRemoteSelected &&
    selectedRemote !== undefined &&
    (selectedRemote.diagnosis?.code === "device_revoked" ||
      selectedRemote.status === "needs_attention" ||
      (selectedRemote.status === "connected" &&
        !computerCanOperateSessions(selectedRemote.scopes, false)));
  const isRemoteOffline =
    isRemoteSelected && selectedRemote !== undefined && selectedRemote.status !== "connected";
  const ownerProfilesEnabled =
    !isRemoteSelected || (selectedRemote?.status === "connected" && !remoteDenied);
  return {
    isRemoteSelected,
    computerName,
    remoteDenied,
    isRemoteOffline,
    ownerProfilesEnabled,
  };
}

export function resolveSelectedOwnerProfile(
  profileSelection: { profile: string; explicit: boolean },
  activeOwnerProfiles: readonly string[]
): string {
  if (profileSelection.explicit && profileSelection.profile) {
    return profileSelection.profile;
  }
  if (activeOwnerProfiles.length > 0) {
    if (profileSelection.profile && activeOwnerProfiles.includes(profileSelection.profile)) {
      return profileSelection.profile;
    }
    if (activeOwnerProfiles.includes("default")) return "default";
    return activeOwnerProfiles[0]!;
  }
  return profileSelection.profile || "default";
}

export function deriveSettingsListViewFlags(input: {
  archivedView: boolean;
  normalizedQuery: string;
  displayedCount: number;
  activeCount: number;
  groupsCount: number;
  isArchivedLoading: boolean;
  archivedError: unknown;
  hasUnloadedArchivedPages: boolean;
}): boolean {
  const {
    archivedView,
    normalizedQuery,
    displayedCount,
    activeCount,
    groupsCount,
    isArchivedLoading,
    archivedError,
    hasUnloadedArchivedPages,
  } = input;
  if (archivedView) {
    return (
      !isArchivedLoading && !archivedError && displayedCount === 0 && !hasUnloadedArchivedPages
    );
  }
  if (normalizedQuery) return displayedCount === 0;
  return activeCount === 0 && groupsCount === 0;
}

export function buildSettingsDraftEdit(
  draft: SessionLabelSettingsDraft,
  catalog: {
    revision: string;
    groups: readonly SessionLabelGroupPayload[];
    labels: readonly SessionLabelPayload[];
  },
  locale: Locale = getLocale()
): { ok: true; request: SessionLabelCatalogEditRequest } | { ok: false; error: string } {
  if (draft.kind === "delete") {
    return {
      ok: true,
      request: {
        op: "delete_group",
        expected_revision: catalog.revision,
        group_id: draft.value.id,
      },
    };
  }
  if (draft.kind === "group") {
    const validation = validateGroupDraft(draft.value, catalog.groups, locale);
    if (validation) return { ok: false, error: validation };
    return {
      ok: true,
      request: draft.value.id
        ? {
            op: "update_group",
            expected_revision: catalog.revision,
            group_id: draft.value.id,
            name: draft.value.name.trim(),
            mode: draft.value.mode,
          }
        : {
            op: "create_group",
            expected_revision: catalog.revision,
            name: draft.value.name.trim(),
            mode: draft.value.mode,
          },
    };
  }
  const validation = validateLabelDraft(draft.value, catalog.labels, locale);
  if (validation) return { ok: false, error: validation };
  return {
    ok: true,
    request: draft.value.id
      ? {
          op: "update_label",
          expected_revision: catalog.revision,
          label_id: draft.value.id,
          name: draft.value.name.trim(),
          color: draft.value.color.trim(),
          group_id: draft.value.groupId,
        }
      : {
          op: "create_label",
          expected_revision: catalog.revision,
          name: draft.value.name.trim(),
          color: draft.value.color.trim(),
          group_id: draft.value.groupId,
        },
  };
}

export function buildStepOrderEdit(
  item: SettingsDragItem,
  delta: -1 | 1,
  groupId: string | null,
  catalog: {
    revision: string;
    groups: readonly SessionLabelGroupPayload[];
    labels: readonly SessionLabelPayload[];
  }
): SessionLabelCatalogEditRequest | null {
  if (item.kind === "group") {
    const ids = catalog.groups.map(group => group.id);
    const index = ids.indexOf(item.id);
    const nextIndex = index + delta;
    if (index < 0 || nextIndex < 0 || nextIndex >= ids.length) return null;
    return {
      op: "order_groups",
      expected_revision: catalog.revision,
      group_ids: moveInList(ids, index, nextIndex),
    };
  }
  const peers = activePeerIds(catalog.labels, groupId);
  const index = peers.indexOf(item.id);
  const nextIndex = index + delta;
  if (index < 0 || nextIndex < 0 || nextIndex >= peers.length) return null;
  return {
    op: "order_labels",
    expected_revision: catalog.revision,
    group_id: groupId,
    label_ids: moveInList(peers, index, nextIndex),
  };
}

export function computeGroupDropIds(
  groups: readonly SessionLabelGroupPayload[],
  draggedId: string,
  beforeId?: string
): string[] | null {
  const ids = groups.map(group => group.id);
  if (!ids.includes(draggedId)) return null;
  const without = ids.filter(id => id !== draggedId);
  const targetIdx = beforeId ? without.indexOf(beforeId) : without.length;
  const nextIds = [...without];
  nextIds.splice(targetIdx < 0 ? nextIds.length : targetIdx, 0, draggedId);
  return nextIds.every((id, idx) => id === ids[idx]) ? null : nextIds;
}

export function computeLabelDropIds(
  labels: readonly SessionLabelPayload[],
  movingId: string,
  targetGroupId: string | null,
  movedGroups: boolean,
  beforeId?: string
): string[] | null {
  const targetPeers = activePeerIds(labels, targetGroupId, movingId);
  const insertIndex = beforeId ? targetPeers.indexOf(beforeId) : targetPeers.length;
  const nextOrder = [...targetPeers];
  nextOrder.splice(insertIndex < 0 ? nextOrder.length : insertIndex, 0, movingId);
  const currentOrder = activePeerIds(labels, targetGroupId);
  if (
    !movedGroups &&
    nextOrder.length === currentOrder.length &&
    nextOrder.every((id, idx) => id === currentOrder[idx])
  ) {
    return null;
  }
  return nextOrder;
}

export function resolveInitialSettingsProfile(
  initialProfile: string | undefined,
  profileScope: { scopeLabel?: string | null; destination?: string | null }
) {
  const explicitInitialProfile = initialProfile?.trim() ?? "";
  const defaultProfile =
    explicitInitialProfile ||
    profileScope.scopeLabel?.trim() ||
    profileScope.destination?.trim() ||
    "default";
  return { profile: defaultProfile, explicit: explicitInitialProfile !== "" };
}

export function deriveSettingsCatalogState(input: {
  archivedView: boolean;
  query: string;
  ownerAccess: ReturnType<typeof deriveSettingsOwnerAccess>;
  catalog: {
    forbidden: boolean;
    archivedForbidden: boolean;
    unsupported: boolean;
    isLoadingArchived: boolean;
    archivedError: unknown;
    hasMoreArchived: boolean;
    labels: readonly SessionLabelPayload[];
    archivedLabels: readonly SessionLabelPayload[];
    groups: readonly SessionLabelGroupPayload[];
  };
}) {
  const { archivedView, query, ownerAccess, catalog } = input;
  const denied = catalog.forbidden || catalog.archivedForbidden || ownerAccess.remoteDenied;
  const readonly = ownerAccess.isRemoteOffline || denied || catalog.unsupported;
  const isArchivedLoading = archivedView && catalog.isLoadingArchived;
  const archivedError =
    archivedView && !denied && !ownerAccess.isRemoteOffline ? catalog.archivedError : null;
  const hasUnloadedArchivedPages = archivedView && catalog.hasMoreArchived;
  const activeCount = catalog.labels.filter(label => !label.archived).length;
  const source = archivedView ? catalog.archivedLabels : catalog.labels;
  return {
    denied,
    readonly,
    isArchivedLoading,
    archivedError,
    hasUnloadedArchivedPages,
    activeCount,
    source,
    query,
  };
}

export function classifySettingsApiError(
  err: unknown,
  locale: Locale = getLocale()
): {
  stale?: boolean;
  conflict?: { count: number; sessionIds: readonly string[] };
  message: string;
} {
  if (err instanceof SessionLabelApiError) {
    if (err.labelCode === "session_label_stale") {
      return {
        stale: true,
        message: m.session_list_labels_changed_in_another_window_reload_before_editing(
          {},
          { locale }
        ),
      };
    }
    if (err.labelCode === "session_label_conflict" && err.conflictCount > 0) {
      return {
        conflict: { count: err.conflictCount, sessionIds: err.conflictSessionIds },
        message: err.message,
      };
    }
    return { message: err.message };
  }
  return {
    message:
      err instanceof Error ? err.message : m.session_list_failed_to_update_labels({}, { locale }),
  };
}

export function describeMovedGroupOrderError(
  orderErr: unknown,
  movingName: string,
  targetGroupId: string | null,
  groups: readonly SessionLabelGroupPayload[],
  locale: Locale = getLocale()
): { stale: boolean; message: string } {
  const targetGroupName =
    targetGroupId === null
      ? m.session_list_ungrouped({}, { locale })
      : (groups.find(g => g.id === targetGroupId)?.name ??
        m.session_list_the_target_group({}, { locale }));
  if (orderErr instanceof SessionLabelApiError && orderErr.labelCode === "session_label_stale") {
    return {
      stale: true,
      message: m.session_list_moved_moving_name_to_target_group_name_but(
        {
          moving_name: movingName,
          target_group_name: targetGroupName,
        },
        { locale }
      ),
    };
  }
  const reason =
    orderErr instanceof Error
      ? orderErr.message
      : m.session_list_failed_to_save_label_order({}, { locale });
  return {
    stale: false,
    message: m.session_list_moved_moving_name_to_target_group_name_but_2(
      {
        moving_name: movingName,
        target_group_name: targetGroupName,
        reason,
      },
      { locale }
    ),
  };
}
