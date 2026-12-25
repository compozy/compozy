import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useMemo, useState } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";
import { useProfileReadScope, useProfiles } from "@/systems/profiles";

import type {
  SessionLabelConflictInfo,
  SessionLabelSettingsDraft,
} from "../components/session-labels/session-label-settings-editor";
import type { SettingsDragItem } from "../components/session-labels/session-label-settings-sections";
import { normalizeLabelDraftKey } from "../lib/session-labels-model";
import { SESSION_LABEL_SWATCHES, type SessionLabelPayload } from "../lib/session-labels-types";
import {
  buildSettingsDraftEdit,
  buildStepOrderEdit,
  classifySettingsApiError,
  computeGroupDropIds,
  computeLabelDropIds,
  deriveSettingsCatalogState,
  deriveSettingsListViewFlags,
  deriveSettingsOwnerAccess,
  describeMovedGroupOrderError,
  resolveInitialSettingsProfile,
  resolveSelectedOwnerProfile,
} from "../lib/session-label-settings-helpers";
import { useSessionLabelCatalog } from "./use-session-label-catalog";

export interface UseSessionLabelSettingsOptions {
  initialComputerId?: ComputerId;
  initialProfile?: string;
}

/** Saves one drop. Returns the refused order when the label already changed its group. */
async function saveSettingsDrop(
  catalog: ReturnType<typeof useSessionLabelCatalog>,
  item: SettingsDragItem,
  targetGroupId: string | null,
  beforeId: string | undefined,
  locale: Locale
): Promise<ReturnType<typeof describeMovedGroupOrderError> | null> {
  if (item.kind === "group") {
    const nextIds = computeGroupDropIds(catalog.groups, item.id, beforeId);
    if (!nextIds) return null;
    await catalog.editCatalog({
      op: "order_groups",
      expected_revision: catalog.revision,
      group_ids: nextIds,
    });
    return null;
  }
  const moving = catalog.labels.find(label => label.id === item.id);
  if (!moving) return null;
  let latestRevision = catalog.revision;
  let movedGroups = false;
  if (moving.group_id !== targetGroupId) {
    const updated = await catalog.editCatalog({
      op: "update_label",
      expected_revision: latestRevision,
      label_id: moving.id,
      group_id: targetGroupId,
    });
    latestRevision = updated.revision;
    movedGroups = true;
  }
  const nextOrder = computeLabelDropIds(
    catalog.labels,
    moving.id,
    targetGroupId,
    movedGroups,
    beforeId
  );
  if (!nextOrder) return null;
  try {
    await catalog.editCatalog({
      op: "order_labels",
      expected_revision: latestRevision,
      group_id: targetGroupId,
      label_ids: nextOrder,
    });
    return null;
  } catch (orderErr) {
    if (!movedGroups) throw orderErr;
    void catalog.refetch();
    return describeMovedGroupOrderError(
      orderErr,
      moving.name,
      targetGroupId,
      catalog.groups,
      locale
    );
  }
}

export function useSessionLabelSettings({
  initialComputerId,
  initialProfile,
}: UseSessionLabelSettingsOptions) {
  const locale = useLocale();

  const { computers: remoteComputers } = useComputers();
  const profileScope = useProfileReadScope();

  const [selectedComputer, setSelectedComputer] = useState<ComputerId>(() =>
    normalizeComputerId(initialComputerId)
  );
  const [profileSelection, setProfileSelection] = useState<{
    profile: string;
    explicit: boolean;
  }>(() => resolveInitialSettingsProfile(initialProfile, profileScope));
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
  const ownerAccess = deriveSettingsOwnerAccess(selectedComputer, selectedRemote, locale);
  const ownerProfilesQuery = useProfiles(
    ownerAccess.ownerProfilesEnabled,
    ownerAccess.isRemoteSelected ? selectedComputer : undefined
  );
  const activeOwnerProfiles = useMemo(
    () => (ownerProfilesQuery.data ?? []).flatMap(p => (!p.archived_at ? [p.name] : [])),
    [ownerProfilesQuery.data]
  );
  const pendingOwnerProfile =
    !profileSelection.explicit &&
    profileSelection.profile === "" &&
    ownerAccess.ownerProfilesEnabled &&
    ownerProfilesQuery.isPending;

  const selectedProfile = useMemo(
    () => resolveSelectedOwnerProfile(profileSelection, activeOwnerProfiles),
    [activeOwnerProfiles, profileSelection]
  );
  const profileChoices = useMemo(() => {
    const names = new Set<string>(activeOwnerProfiles);
    if (selectedProfile) names.add(selectedProfile);
    if (names.size === 0) names.add("default");
    return [...names];
  }, [activeOwnerProfiles, selectedProfile]);

  const catalog = useSessionLabelCatalog({
    profile: selectedProfile,
    computerId: selectedComputer,
    enabled: !ownerAccess.isRemoteOffline && !ownerAccess.remoteDenied && !pendingOwnerProfile,
    includeArchived: archivedView,
  });

  const catalogState = deriveSettingsCatalogState({ archivedView, query, ownerAccess, catalog });
  const { denied, readonly } = catalogState;
  const normalizedQuery = normalizeLabelDraftKey(query);

  const displayedLabels = useMemo(() => {
    if (!normalizedQuery) return catalogState.source;
    return catalogState.source.filter(label =>
      normalizeLabelDraftKey(label.name).includes(normalizedQuery)
    );
  }, [catalogState.source, normalizedQuery]);

  const isEmpty = deriveSettingsListViewFlags({
    archivedView,
    normalizedQuery,
    displayedCount: displayedLabels.length,
    activeCount: catalogState.activeCount,
    groupsCount: catalog.groups.length,
    isArchivedLoading: catalogState.isArchivedLoading,
    archivedError: catalogState.archivedError,
    hasUnloadedArchivedPages: catalogState.hasUnloadedArchivedPages,
  });

  const handleApiError = useCallback(
    (err: unknown) => {
      const classified = classifySettingsApiError(err, locale);
      if (classified.stale) setStale(true);
      if (classified.conflict) setConflict(classified.conflict);
      setError(classified.message);
    },
    [locale]
  );

  const handleReload = useCallback(async () => {
    setStale(false);
    setError("");
    setConflict(null);
    await catalog.refetch();
  }, [catalog]);

  const handleRetryArchived = useCallback(async () => {
    setError("");
    await catalog.refetchArchived();
  }, [catalog]);

  const selectOwnerComputer = useCallback((computer: string) => {
    setSelectedComputer(normalizeComputerId(computer));
    setProfileSelection({ profile: "", explicit: false });
    setStale(false);
    setError("");
    setConflict(null);
    setDraft(null);
  }, []);

  const selectOwnerProfile = useCallback((profile: string) => {
    setProfileSelection({ profile, explicit: true });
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
    const built = buildSettingsDraftEdit(draft, catalog, locale);
    if (!built.ok) {
      setError(built.error);
      return;
    }
    try {
      await catalog.editCatalog(built.request);
      setDraft(null);
    } catch (err) {
      handleApiError(err);
    }
  }, [catalog, draft, handleApiError, readonly, stale, locale]);

  const handleArchiveOrRestore = useCallback(
    async (label: SessionLabelPayload) => {
      if (readonly || stale) return;
      setError("");
      setConflict(null);
      const op = label.archived ? "restore_label" : "archive_label";
      try {
        await catalog.editCatalog({
          op,
          expected_revision: catalog.revision,
          label_id: label.id,
        });
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError, readonly, stale]
  );

  const handleStepOrder = useCallback(
    async (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => {
      if (readonly || stale) return;
      setError("");
      setConflict(null);
      const request = buildStepOrderEdit(item, delta, groupId, catalog);
      if (!request) return;
      try {
        await catalog.editCatalog(request);
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError, readonly, stale]
  );

  const handleDropItem = useCallback(
    async (item: SettingsDragItem, targetGroupId: string | null, beforeId?: string) => {
      if (readonly || stale) return;
      setError("");
      setConflict(null);
      try {
        const refused = await saveSettingsDrop(catalog, item, targetGroupId, beforeId, locale);
        if (!refused) return;
        if (refused.stale) setStale(true);
        setError(refused.message);
      } catch (err) {
        handleApiError(err);
      }
    },
    [catalog, handleApiError, readonly, stale, locale]
  );

  return {
    remoteComputers,
    selectedComputer,
    selectedProfile,
    computerName: ownerAccess.computerName,
    denied,
    isRemoteOffline: ownerAccess.isRemoteOffline,
    isArchivedLoading: catalogState.isArchivedLoading,
    archivedError: catalogState.archivedError,
    hasUnloadedArchivedPages: catalogState.hasUnloadedArchivedPages,
    pendingOwnerProfile,
    profileChoices,
    catalog,
    readonly,
    activeCount: catalogState.activeCount,
    archivedView,
    setArchivedView,
    query,
    setQuery,
    normalizedQuery,
    displayedLabels,
    isEmpty,
    foldedSet,
    toggleFold,
    draft: denied ? null : draft,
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
    handleRetryArchived,
    openCreateLabel,
    handleSubmitDraft,
    handleArchiveOrRestore,
    handleStepOrder,
    handleDropItem,
  };
}
