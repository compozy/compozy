import { useCallback, useMemo, useRef, useState } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { SessionLabelApiError } from "../adapters/session-labels-api";
import { getSessionDisplayTitle } from "../lib/session-display-title";
import {
  normalizeLabelDraftKey,
  UNGROUPED_LABEL_GROUP_ID,
  validateLabelDraft,
} from "../lib/session-labels-model";
import {
  SESSION_LABEL_SWATCHES,
  type SessionLabelGroupPayload,
  type SessionLabelPayload,
  type SessionRootLabelsPatchRequest,
} from "../lib/session-labels-types";
import type { SessionPayload } from "../types";
import {
  useSessionLabelCatalog,
  useSessionRootLabels,
  useSessionRootLabelsMutation,
  type BulkRootLabelFailure,
} from "./use-session-label-catalog";
import type { SessionLabelDraft } from "../components/session-labels/session-label-fields";

export interface LabelPendingChange {
  label: SessionLabelPayload;
  add: boolean;
}

export interface LabelApplyFailure {
  message: string;
  retryCatalogRevision?: string;
  retryPatch?: LabelPendingChange[];
}

function previewIds(
  currentIds: readonly string[],
  edits: readonly LabelPendingChange[],
  groups: readonly SessionLabelGroupPayload[],
  labels: readonly SessionLabelPayload[]
): string[] {
  const singleGroupIds = new Set<string>();
  for (const group of groups) {
    if (group.mode === "single") singleGroupIds.add(group.id);
  }
  const nextSet = new Set(currentIds);
  for (const edit of edits) {
    if (!edit.add) {
      nextSet.delete(edit.label.id);
      continue;
    }
    if (edit.label.group_id && singleGroupIds.has(edit.label.group_id)) {
      for (const label of labels) {
        if (label.group_id === edit.label.group_id) nextSet.delete(label.id);
      }
    }
    nextSet.add(edit.label.id);
  }
  return [...nextSet];
}

function buildPatchBody(
  beforeIds: readonly string[],
  afterIds: readonly string[],
  expectedRevision: string,
  catalogRevision: string,
  groups: readonly SessionLabelGroupPayload[],
  labels: readonly SessionLabelPayload[]
): SessionRootLabelsPatchRequest | null {
  const before = new Set(beforeIds);
  const after = new Set(afterIds);
  const add = afterIds.filter(id => !before.has(id));
  const remove = beforeIds.filter(id => !after.has(id));
  if (add.length === 0 && remove.length === 0) return null;

  if (add.length === 0 && remove.length === 1) {
    const removedLabel = labels.find(l => l.id === remove[0]);
    if (
      removedLabel?.group_id &&
      groups.some(g => g.id === removedLabel.group_id && g.mode === "single")
    ) {
      return {
        expected_revision: expectedRevision,
        catalog_revision: catalogRevision,
        clear_group: removedLabel.group_id,
      };
    }
  }

  return {
    expected_revision: expectedRevision,
    catalog_revision: catalogRevision,
    ...(add.length > 0 ? { add } : {}),
    ...(remove.length > 0 ? { remove } : {}),
  };
}

export interface UseSessionLabelPickerOptions {
  targets: readonly SessionPayload[];
  computerId?: ComputerId;
  profileName?: string;
  anchorElement?: () => HTMLElement | null;
  fallbackAnchorElement?: () => HTMLElement | null;
  onClose: () => void;
  onApplied?: (message: string) => void;
}

export function useSessionLabelPicker({
  targets,
  computerId = LOCAL_COMPUTER_ID,
  profileName,
  anchorElement,
  fallbackAnchorElement,
  onClose,
  onApplied,
}: UseSessionLabelPickerOptions) {
  const first = targets[0];
  const bulk = targets.length > 1;
  const resolvedComputer = normalizeComputerId(computerId);
  const resolvedProfile = profileName?.trim() || first?.profile_name?.trim() || "default";

  const catalog = useSessionLabelCatalog({
    profile: resolvedProfile,
    computerId: resolvedComputer,
    enabled: Boolean(first),
  });

  const singleRootQuery = useSessionRootLabels(
    !bulk && first
      ? {
          workspaceId: first.workspace_id ?? "",
          sessionId: first.id,
          profile: resolvedProfile,
        }
      : null,
    resolvedComputer,
    !bulk && Boolean(first)
  );

  const mutations = useSessionRootLabelsMutation();
  const searchRef = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [announcement, setAnnouncement] = useState("");
  const [pendingChanges, setPendingChanges] = useState<LabelPendingChange[]>([]);
  const [draft, setDraft] = useState<SessionLabelDraft | null>(null);
  const [draftError, setDraftError] = useState("");
  const [applyFailure, setApplyFailure] = useState<LabelApplyFailure | null>(null);
  const [bulkFailures, setBulkFailures] = useState<BulkRootLabelFailure[]>([]);
  const [bulkRetryChanges, setBulkRetryChanges] = useState<LabelPendingChange[]>([]);
  const [optimisticSingleIds, setOptimisticSingleIds] = useState<string[] | null>(null);
  const [latestSingleRevision, setLatestSingleRevision] = useState<string | null>(null);

  const allLabels = useMemo(() => {
    const map = new Map<string, SessionLabelPayload>();
    for (const label of catalog.labels) map.set(label.id, label);
    for (const target of targets) {
      for (const attached of target.session_labels ?? []) {
        if (!map.has(attached.id)) map.set(attached.id, attached);
      }
    }
    return [...map.values()];
  }, [catalog.labels, targets]);

  const currentTargetIds = useMemo(() => {
    if (!bulk && first) {
      const serverIds =
        optimisticSingleIds ??
        singleRootQuery.data?.label_ids ??
        (first.session_labels ?? []).map(label => label.id);
      return [serverIds];
    }
    return targets.map(target => (target.session_labels ?? []).map(label => label.id));
  }, [bulk, first, optimisticSingleIds, singleRootQuery.data?.label_ids, targets]);

  const previewTargetIdSets = useMemo(() => {
    const lists = bulk
      ? currentTargetIds.map(ids => previewIds(ids, pendingChanges, catalog.groups, allLabels))
      : currentTargetIds;
    return lists.map(ids => new Set(ids));
  }, [allLabels, bulk, catalog.groups, currentTargetIds, pendingChanges]);

  const memberCount = useCallback(
    (labelId: string) => {
      let count = 0;
      for (const set of previewTargetIdSets) {
        if (set.has(labelId)) count++;
      }
      return count;
    },
    [previewTargetIdSets]
  );

  const allSelected = useCallback(
    (labelId: string) => targets.length > 0 && memberCount(labelId) === targets.length,
    [memberCount, targets.length]
  );

  const someSelected = useCallback(
    (labelId: string) => {
      const count = memberCount(labelId);
      return count > 0 && count < targets.length;
    },
    [memberCount, targets.length]
  );

  const replacedSingleGroups = useMemo(() => {
    if (!bulk || pendingChanges.length === 0) return [];
    const currentSets = currentTargetIds.map(ids => new Set(ids));
    return catalog.groups.filter(group => {
      if (group.mode !== "single") return false;
      const groupLabels = allLabels.filter(label => label.group_id === group.id);
      return targets.some((_, index) => {
        const beforeSet = currentSets[index];
        const afterSet = previewTargetIdSets[index];
        if (!beforeSet || !afterSet) return false;
        const before = groupLabels.find(label => beforeSet.has(label.id));
        const after = groupLabels.find(label => afterSet.has(label.id));
        return Boolean(before && after && before.id !== after.id);
      });
    });
  }, [
    allLabels,
    bulk,
    catalog.groups,
    currentTargetIds,
    pendingChanges.length,
    previewTargetIdSets,
    targets,
  ]);

  const resolveFinalFocus = useCallback(() => {
    const primary = anchorElement?.();
    if (primary && document.contains(primary)) return primary;
    const fallback = fallbackAnchorElement?.();
    if (fallback && document.contains(fallback)) return fallback;
    return false as const;
  }, [anchorElement, fallbackAnchorElement]);

  const applySingleChange = useCallback(
    async (edits: LabelPendingChange[], overrideCatalogRevision?: string) => {
      if (!first) return;
      const before = currentTargetIds[0] ?? [];
      const beforeSet = new Set(before);
      const after = previewIds(before, edits, catalog.groups, allLabels);
      const expectedRevision =
        latestSingleRevision ?? singleRootQuery.data?.revision ?? first.label_revision ?? "r0";
      const catalogRevision =
        overrideCatalogRevision ?? singleRootQuery.data?.catalog_revision ?? catalog.revision;
      const body = buildPatchBody(
        before,
        after,
        expectedRevision,
        catalogRevision,
        catalog.groups,
        allLabels
      );
      if (!body) return;
      setApplyFailure(null);
      try {
        const result = await mutations.patchRoot(
          {
            workspaceId: first.workspace_id ?? "",
            sessionId: first.id,
            profile: resolvedProfile,
          },
          body,
          resolvedComputer
        );
        setOptimisticSingleIds(result.label_ids);
        setLatestSingleRevision(result.revision);
        const last = edits.at(-1);
        if (last) {
          const singleGroup = catalog.groups.find(
            g => g.id === last.label.group_id && g.mode === "single"
          );
          const previous = singleGroup
            ? allLabels.find(
                l => l.group_id === singleGroup.id && l.id !== last.label.id && beforeSet.has(l.id)
              )
            : undefined;
          const msg =
            last.add && previous
              ? `${last.label.name} replaced ${previous.name}.`
              : `${last.label.name} ${last.add ? "added" : "removed"}.`;
          setAnnouncement(msg);
          onApplied?.(msg);
        }
      } catch (err) {
        const message = err instanceof Error ? err.message : "Failed to update session labels.";
        setApplyFailure({
          message,
          retryPatch: edits,
          retryCatalogRevision: overrideCatalogRevision,
        });
        if (err instanceof SessionLabelApiError && err.labelCode === "session_label_stale") {
          void singleRootQuery.refetch();
          void catalog.refetch();
        }
      }
    },
    [
      allLabels,
      catalog,
      currentTargetIds,
      first,
      latestSingleRevision,
      mutations,
      onApplied,
      resolvedComputer,
      resolvedProfile,
      singleRootQuery,
    ]
  );

  const handleToggle = useCallback(
    (edits: LabelPendingChange[]) => {
      if (bulk) {
        if (bulkFailures.length > 0) return;
        setPendingChanges(prev => [...prev, ...edits]);
      } else {
        void applySingleChange(edits);
      }
    },
    [applySingleChange, bulk, bulkFailures.length]
  );

  const handleApplyBulk = useCallback(
    async (subsetSessionIds?: readonly string[], changesToApply = pendingChanges) => {
      const subsetSet = subsetSessionIds ? new Set(subsetSessionIds) : null;
      const activeTargets = subsetSet
        ? targets.filter(target => subsetSet.has(target.id))
        : targets;
      const requests: {
        scope: { workspaceId: string; sessionId: string; profile: string };
        title: string;
        body: SessionRootLabelsPatchRequest;
      }[] = [];

      for (const target of activeTargets) {
        const before = (target.session_labels ?? []).map(l => l.id);
        const after = previewIds(before, changesToApply, catalog.groups, allLabels);
        const body = buildPatchBody(
          before,
          after,
          target.label_revision ?? "r0",
          catalog.revision,
          catalog.groups,
          allLabels
        );
        if (!body) continue;
        requests.push({
          scope: {
            workspaceId: target.workspace_id ?? "",
            sessionId: target.id,
            profile: resolvedProfile,
          },
          title: getSessionDisplayTitle(target),
          body,
        });
      }

      if (requests.length === 0) {
        onClose();
        return;
      }

      const outcome = await mutations.patchBulkRoots(requests, resolvedComputer);
      if (outcome.failures.length === 0) {
        const msg = `Updated labels on ${outcome.succeededIds.length} ${outcome.succeededIds.length === 1 ? "session" : "sessions"}.`;
        setAnnouncement(msg);
        onApplied?.(msg);
        setPendingChanges([]);
        setBulkFailures([]);
        setBulkRetryChanges([]);
        onClose();
      } else {
        setBulkFailures(outcome.failures);
        setBulkRetryChanges(changesToApply);
        setPendingChanges([]);
        setAnnouncement(
          `${outcome.succeededIds.length} updated, ${outcome.failures.length} failed.`
        );
      }
    },
    [
      allLabels,
      catalog.groups,
      catalog.revision,
      mutations,
      onApplied,
      onClose,
      pendingChanges,
      resolvedComputer,
      resolvedProfile,
      targets,
    ]
  );

  const handleQuickCreate = useCallback(async () => {
    if (!draft || !first) return;
    const validationError = validateLabelDraft(draft, catalog.labels);
    if (validationError) {
      setDraftError(validationError);
      return;
    }
    setDraftError("");
    const expectedRootRevision =
      latestSingleRevision ?? singleRootQuery.data?.revision ?? first.label_revision ?? "r0";
    const result = await mutations.createAndApply({
      scope: {
        workspaceId: first.workspace_id ?? "",
        sessionId: first.id,
        profile: resolvedProfile,
      },
      computerId: resolvedComputer,
      expectedCatalogRevision: catalog.revision,
      expectedRootRevision,
      name: draft.name.trim(),
      color: draft.color.trim(),
      groupId: draft.groupId,
    });
    if (result.createError) {
      setDraftError(result.createError.message);
      return;
    }
    setDraft(null);
    setQuery("");
    if (result.applyError && result.createdLabel) {
      setApplyFailure({
        message: `${result.createdLabel.name} was created, but could not be applied to ${getSessionDisplayTitle(first)}.`,
        retryCatalogRevision: result.newCatalogRevision ?? undefined,
        retryPatch: [{ label: result.createdLabel, add: true }],
      });
      return;
    }
    if (result.applied && result.createdLabel) {
      setOptimisticSingleIds(result.applied.label_ids);
      setLatestSingleRevision(result.applied.revision);
      const msg = `${result.createdLabel.name} created and added.`;
      setAnnouncement(msg);
      onApplied?.(msg);
    }
  }, [
    catalog.labels,
    catalog.revision,
    draft,
    first,
    latestSingleRevision,
    mutations,
    onApplied,
    resolvedComputer,
    resolvedProfile,
    singleRootQuery.data?.revision,
  ]);

  const mixedOwners = targets.some(
    target =>
      normalizeComputerId(target.computerId) !== resolvedComputer ||
      (target.profile_name && target.profile_name !== resolvedProfile)
  );

  const normalizedQuery = normalizeLabelDraftKey(query);
  const visibleLabels = allLabels.filter(
    label =>
      (!label.archived || memberCount(label.id) > 0) &&
      normalizeLabelDraftKey(label.name).includes(normalizedQuery)
  );
  const canQuickCreate =
    !bulk &&
    !catalog.unsupported &&
    !catalog.forbidden &&
    !catalog.labels.some(
      label => !label.archived && normalizeLabelDraftKey(label.name) === normalizedQuery
    );

  const groupedSections = [
    ...catalog.groups.map(group => ({
      id: group.id,
      name: group.name,
      mode: group.mode,
      isGroup: true,
    })),
    {
      id: UNGROUPED_LABEL_GROUP_ID,
      name: "Ungrouped",
      mode: "multiple" as const,
      isGroup: false,
    },
  ];

  const beginQuickCreate = () => {
    setDraftError("");
    setDraft({ name: query.trim(), color: SESSION_LABEL_SWATCHES[0], groupId: null });
  };

  return {
    first,
    bulk,
    resolvedComputer,
    resolvedProfile,
    catalog,
    mutations,
    searchRef,
    query,
    setQuery,
    announcement,
    pendingChanges,
    draft,
    setDraft,
    draftError,
    setDraftError,
    applyFailure,
    bulkFailures,
    bulkRetryChanges,
    allLabels,
    visibleLabels,
    groupedSections,
    mixedOwners,
    canQuickCreate,
    replacedSingleGroups,
    memberCount,
    allSelected,
    someSelected,
    resolveFinalFocus,
    applySingleChange,
    handleToggle,
    handleApplyBulk,
    handleQuickCreate,
    beginQuickCreate,
  };
}
