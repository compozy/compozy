import { useCallback, useMemo, useState } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";
import { useProfileReadScope, useProfiles } from "@/systems/profiles";

import { SessionLabelApiError } from "../adapters/session-labels-api";
import type {
  SessionLabelConflictInfo,
  SessionLabelSettingsDraft,
} from "../components/session-labels/session-label-settings-editor";
import type { SettingsDragItem } from "../components/session-labels/session-label-settings-sections";
import {
  normalizeLabelDraftKey,
  validateGroupDraft,
  validateLabelDraft,
} from "../lib/session-labels-model";
import { SESSION_LABEL_SWATCHES, type SessionLabelPayload } from "../lib/session-labels-types";
import { useSessionLabelCatalog } from "./use-session-label-catalog";

function moveInList<T>(items: readonly T[], fromIndex: number, toIndex: number): T[] {
  const next = [...items];
  const [moved] = next.splice(fromIndex, 1);
  if (moved !== undefined) next.splice(toIndex, 0, moved);
  return next;
}

function activePeerIds(
  labels: readonly SessionLabelPayload[],
  groupId: string | null,
  excludeId?: string
): string[] {
  const result: string[] = [];
  for (const label of labels) {
    if (!label.archived && label.group_id === groupId && label.id !== excludeId) {
      result.push(label.id);
    }
  }
  return result;
}

export interface UseSessionLabelSettingsOptions {
  initialComputerId?: ComputerId;
  initialProfile?: string;
}

export function useSessionLabelSettings({
  initialComputerId,
  initialProfile,
}: UseSessionLabelSettingsOptions) {
  const { computers: remoteComputers } = useComputers();
  const profileScope = useProfileReadScope();
  const { data: localProfiles = [] } = useProfiles();

  const defaultProfile =
    initialProfile?.trim() ||
    profileScope.selectedProfile?.trim() ||
    profileScope.activeProfile?.trim() ||
    "default";

  const [selectedComputer, setSelectedComputer] = useState<ComputerId>(() =>
    normalizeComputerId(initialComputerId)
  );
  const [selectedProfile, setSelectedProfile] = useState<string>(defaultProfile);
  const [archivedView, setArchivedView] = useState(false);
  const [query, setQuery] = useState("");
  const [foldedSet, setFoldedSet] = useState<ReadonlySet<string>>(() => new Set());
  const [draft, setDraft] = useState<SessionLabelSettingsDraft | null>(null);
  const [stale, setStale] = useState(false);
  const [error, setError] = useState("");
  const [conflict, setConflict] = useState<SessionLabelConflictInfo | null>(null);
  const [dragItem, setDragItem] = useState<SettingsDragItem | null>(null);
  const [dragOver, setDragOver] = useState<string | null>(null);

  const selectedRemote = useMemo(
    () => remoteComputers.find(computer => computer.id === selectedComputer),
    [remoteComputers, selectedComputer]
  );

  const computerName =
    selectedComputer === LOCAL_COMPUTER_ID
      ? "This computer"
      : (selectedRemote?.name ?? selectedComputer);

  const isRemoteOffline =
    selectedComputer !== LOCAL_COMPUTER_ID &&
    selectedRemote !== undefined &&
    selectedRemote.status !== "connected";

  const profileChoices = useMemo(() => {
    const names = new Set<string>();
    if (selectedComputer === LOCAL_COMPUTER_ID) {
      for (const profile of localProfiles) {
        if (!profile.archived_at) names.add(profile.name);
      }
    }
    if (selectedProfile) names.add(selectedProfile);
    if (names.size === 0) names.add("default");
    return [...names];
  }, [localProfiles, selectedComputer, selectedProfile]);

  const catalog = useSessionLabelCatalog({
    profile: selectedProfile,
    computerId: selectedComputer,
    enabled: !isRemoteOffline,
    includeArchived: archivedView,
  });

  const readonly = isRemoteOffline || catalog.forbidden || catalog.unsupported;
  const activeCount = catalog.labels.filter(label => !label.archived).length;
  const normalizedQuery = normalizeLabelDraftKey(query);

  const displayedLabels = useMemo(() => {
    const source = archivedView ? catalog.archivedLabels : catalog.labels;
    if (!normalizedQuery) return source;
    return source.filter(label => normalizeLabelDraftKey(label.name).includes(normalizedQuery));
  }, [archivedView, catalog.archivedLabels, catalog.labels, normalizedQuery]);

  const isEmpty =
    archivedView || Boolean(normalizedQuery)
      ? displayedLabels.length === 0
      : activeCount === 0 && catalog.groups.length === 0;

  const handleApiError = useCallback((err: unknown) => {
    if (err instanceof SessionLabelApiError) {
      if (err.labelCode === "session_label_stale") {
        setStale(true);
        setError("Labels changed in another window. Reload before editing.");
        return;
      }
      if (err.labelCode === "session_label_conflict" && err.conflictCount > 0) {
        setConflict({ count: err.conflictCount, sessionIds: err.conflictSessionIds });
        setError(err.message);
        return;
      }
      setError(err.message);
      return;
    }
    setError(err instanceof Error ? err.message : "Failed to update labels.");
  }, []);

  const handleReload = useCallback(async () => {
    setStale(false);
    setError("");
    setConflict(null);
    await catalog.refetch();
  }, [catalog]);

  const selectOwnerComputer = useCallback((computer: string) => {
    setSelectedComputer(normalizeComputerId(computer));
    setStale(false);
    setError("");
    setConflict(null);
    setDraft(null);
  }, []);

  const selectOwnerProfile = useCallback((profile: string) => {
    setSelectedProfile(profile);
    setStale(false);
    setError("");
    setConflict(null);
    setDraft(null);
  }, []);

  const toggleFold = useCallback((groupKey: string) => {
    setFoldedSet(prev => {
      const next = new Set(prev);
      if (next.has(groupKey)) next.delete(groupKey);
      else next.add(groupKey);
      return next;
    });
  }, []);

  const openCreateLabel = useCallback((groupId: string | null = null) => {
    setError("");
    setConflict(null);
    setDraft({
      kind: "label",
      value: { name: "", color: SESSION_LABEL_SWATCHES[0], groupId },
    });
  }, []);

  const handleSubmitDraft = useCallback(async () => {
    if (!draft || readonly || stale) return;
    setError("");
    setConflict(null);
    try {
      if (draft.kind === "delete") {
        await catalog.editCatalog({
          op: "delete_group",
          expected_revision: catalog.revision,
          group_id: draft.value.id,
        });
        setDraft(null);
        return;
      }

      if (draft.kind === "group") {
        const validation = validateGroupDraft(draft.value, catalog.groups);
        if (validation) {
          setError(validation);
          return;
        }
        if (draft.value.id) {
          await catalog.editCatalog({
            op: "update_group",
            expected_revision: catalog.revision,
            group_id: draft.value.id,
            name: draft.value.name.trim(),
            mode: draft.value.mode,
          });
        } else {
          await catalog.editCatalog({
            op: "create_group",
            expected_revision: catalog.revision,
            name: draft.value.name.trim(),
            mode: draft.value.mode,
          });
        }
        setDraft(null);
        return;
      }

      const validation = validateLabelDraft(draft.value, catalog.labels);
      if (validation) {
        setError(validation);
        return;
      }
      if (draft.value.id) {
        await catalog.editCatalog({
          op: "update_label",
          expected_revision: catalog.revision,
          label_id: draft.value.id,
          name: draft.value.name.trim(),
          color: draft.value.color.trim(),
          group_id: draft.value.groupId,
        });
      } else {
        await catalog.editCatalog({
          op: "create_label",
          expected_revision: catalog.revision,
          name: draft.value.name.trim(),
          color: draft.value.color.trim(),
          group_id: draft.value.groupId,
        });
      }
      setDraft(null);
    } catch (err) {
      handleApiError(err);
    }
  }, [catalog, draft, handleApiError, readonly, stale]);

  const handleArchiveOrRestore = useCallback(
    async (label: SessionLabelPayload) => {
      setError("");
      setConflict(null);
      try {
        await catalog.editCatalog({
          op: label.archived ? "restore_label" : "archive_label",
          expected_revision: catalog.revision,
          label_id: label.id,
        });
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError]
  );

  const handleStepOrder = useCallback(
    async (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => {
      setError("");
      setConflict(null);
      try {
        if (item.kind === "group") {
          const ids = catalog.groups.map(group => group.id);
          const index = ids.indexOf(item.id);
          const nextIndex = index + delta;
          if (index < 0 || nextIndex < 0 || nextIndex >= ids.length) return;
          await catalog.editCatalog({
            op: "order_groups",
            expected_revision: catalog.revision,
            group_ids: moveInList(ids, index, nextIndex),
          });
          return;
        }
        const peers = activePeerIds(catalog.labels, groupId);
        const index = peers.indexOf(item.id);
        const nextIndex = index + delta;
        if (index < 0 || nextIndex < 0 || nextIndex >= peers.length) return;
        await catalog.editCatalog({
          op: "order_labels",
          expected_revision: catalog.revision,
          group_id: groupId,
          label_ids: moveInList(peers, index, nextIndex),
        });
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError]
  );

  const handleDropItem = useCallback(
    async (item: SettingsDragItem, targetGroupId: string | null, beforeId?: string) => {
      setError("");
      setConflict(null);
      try {
        if (item.kind === "group") {
          const ids = catalog.groups.map(group => group.id);
          const from = ids.indexOf(item.id);
          if (from < 0) return;
          const without = ids.filter(id => id !== item.id);
          const targetIdx = beforeId ? without.indexOf(beforeId) : without.length;
          const nextIds = [...without];
          nextIds.splice(targetIdx < 0 ? nextIds.length : targetIdx, 0, item.id);
          if (nextIds.every((id, idx) => id === ids[idx])) return;
          await catalog.editCatalog({
            op: "order_groups",
            expected_revision: catalog.revision,
            group_ids: nextIds,
          });
          return;
        }

        const moving = catalog.labels.find(label => label.id === item.id);
        if (!moving) return;

        let latestRevision = catalog.revision;
        if (moving.group_id !== targetGroupId) {
          const updated = await catalog.editCatalog({
            op: "update_label",
            expected_revision: latestRevision,
            label_id: moving.id,
            group_id: targetGroupId,
          });
          latestRevision = updated.revision;
        }

        const targetPeers = activePeerIds(catalog.labels, targetGroupId, moving.id);
        const insertIndex = beforeId ? targetPeers.indexOf(beforeId) : targetPeers.length;
        const nextOrder = [...targetPeers];
        nextOrder.splice(insertIndex < 0 ? nextOrder.length : insertIndex, 0, moving.id);

        const currentOrder = activePeerIds(catalog.labels, targetGroupId);
        if (
          moving.group_id === targetGroupId &&
          nextOrder.length === currentOrder.length &&
          nextOrder.every((id, idx) => id === currentOrder[idx])
        ) {
          return;
        }

        await catalog.editCatalog({
          op: "order_labels",
          expected_revision: latestRevision,
          group_id: targetGroupId,
          label_ids: nextOrder,
        });
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError]
  );

  return {
    remoteComputers,
    selectedComputer,
    selectedProfile,
    computerName,
    isRemoteOffline,
    profileChoices,
    catalog,
    readonly,
    activeCount,
    archivedView,
    setArchivedView,
    query,
    setQuery,
    normalizedQuery,
    displayedLabels,
    isEmpty,
    foldedSet,
    toggleFold,
    draft,
    setDraft,
    stale,
    error,
    setError,
    conflict,
    setConflict,
    dragItem,
    setDragItem,
    dragOver,
    setDragOver,
    selectOwnerComputer,
    selectOwnerProfile,
    handleReload,
    openCreateLabel,
    handleSubmitDraft,
    handleArchiveOrRestore,
    handleStepOrder,
    handleDropItem,
  };
}
