import { useRef, useState } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { fetchSessionRootLabels, SessionLabelApiError } from "../adapters/session-labels-api";
import { getSessionDisplayTitle } from "../lib/session-display-title";
import {
  normalizeLabelDraftKey,
  UNGROUPED_LABEL_GROUP_ID,
  validateLabelDraft,
} from "../lib/session-labels-model";
import {
  SESSION_LABEL_SWATCHES,
  type SessionLabelPayload,
  type SessionRootLabelsPatchRequest,
} from "../lib/session-labels-types";
import {
  buildRootLabelsPatchBody,
  previewLabelIds,
  type LabelApplyFailure,
  type LabelPendingChange,
} from "../lib/session-label-picker-model";
import type { SessionPayload } from "../types";
import {
  useSessionLabelCatalog,
  useSessionRootLabels,
  useSessionRootLabelsMutation,
  type BulkRootLabelFailure,
} from "./use-session-label-catalog";
import type { SessionLabelDraft } from "../components/session-labels/session-label-fields";

export type { LabelApplyFailure, LabelPendingChange };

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
  const [singleOverride, setSingleOverride] = useState<{
    ids: string[];
    revision: string;
    baseUpdatedAt: number;
  } | null>(null);
  const activeSingleOverride =
    singleOverride !== null && singleRootQuery.dataUpdatedAt <= singleOverride.baseUpdatedAt
      ? singleOverride
      : null;

  const allLabels = (() => {
    const map = new Map<string, SessionLabelPayload>();
    for (const label of catalog.labels) map.set(label.id, label);
    for (const target of targets) {
      for (const attached of target.session_labels ?? []) {
        if (!map.has(attached.id)) map.set(attached.id, attached);
      }
    }
    return [...map.values()];
  })();

  const currentTargetIds =
    !bulk && first
      ? [
          activeSingleOverride?.ids ??
            singleRootQuery.data?.label_ids ??
            (first.session_labels ?? []).map(label => label.id),
        ]
      : targets.map(target => (target.session_labels ?? []).map(label => label.id));

  const previewTargetIdSets = (
    bulk
      ? currentTargetIds.map(ids => previewLabelIds(ids, pendingChanges, catalog.groups, allLabels))
      : currentTargetIds
  ).map(ids => new Set(ids));

  const memberCount = (labelId: string) => {
    let count = 0;
    for (const set of previewTargetIdSets) {
      if (set.has(labelId)) count++;
    }
    return count;
  };
  const allSelected = (labelId: string) =>
    targets.length > 0 && memberCount(labelId) === targets.length;
  const someSelected = (labelId: string) => {
    const count = memberCount(labelId);
    return count > 0 && count < targets.length;
  };

  const replacedSingleGroups =
    !bulk || pendingChanges.length === 0
      ? []
      : catalog.groups.filter(group => {
          if (group.mode !== "single") return false;
          const groupLabels = allLabels.filter(label => label.group_id === group.id);
          return targets.some((_, index) => {
            const beforeSet = new Set(currentTargetIds[index]);
            const afterSet = previewTargetIdSets[index];
            if (!afterSet) return false;
            const before = groupLabels.find(label => beforeSet.has(label.id));
            const after = groupLabels.find(label => afterSet.has(label.id));
            return Boolean(before && after && before.id !== after.id);
          });
        });

  const resolveFinalFocus = () => {
    const primary = anchorElement?.();
    if (primary && document.contains(primary)) return primary;
    const fallback = fallbackAnchorElement?.();
    if (fallback && document.contains(fallback)) return fallback;
    return false as const;
  };

  const applySingleChange = async (
    edits: LabelPendingChange[],
    overrideCatalogRevision?: string,
    options?: { refetchBeforeApply?: boolean }
  ) => {
    if (!first) return;
    let before = currentTargetIds[0] ?? [];
    let expectedRevision =
      activeSingleOverride?.revision ??
      singleRootQuery.data?.revision ??
      first.label_revision ??
      "r0";
    let catalogRevision =
      overrideCatalogRevision ?? singleRootQuery.data?.catalog_revision ?? catalog.revision;
    if (options?.refetchBeforeApply) {
      setSingleOverride(null);
      const [freshRoot] = await Promise.all([singleRootQuery.refetch(), catalog.refetch()]);
      if (freshRoot.data) {
        before = freshRoot.data.label_ids;
        expectedRevision = freshRoot.data.revision;
        catalogRevision =
          freshRoot.data.catalog_revision ?? overrideCatalogRevision ?? catalog.revision;
      }
    }
    const effectiveLabels = [...allLabels];
    for (const edit of edits) {
      if (!effectiveLabels.some(item => item.id === edit.label.id)) {
        effectiveLabels.push(edit.label);
      }
    }
    const beforeSet = new Set(before);
    const after = previewLabelIds(before, edits, catalog.groups, effectiveLabels);
    const body = buildRootLabelsPatchBody(
      before,
      after,
      expectedRevision,
      catalogRevision,
      catalog.groups,
      effectiveLabels
    );
    if (!body) {
      setApplyFailure(null);
      return;
    }
    setApplyFailure(null);
    try {
      const result = await mutations.patchRoot(
        { workspaceId: first.workspace_id ?? "", sessionId: first.id, profile: resolvedProfile },
        body,
        resolvedComputer
      );
      setSingleOverride({
        ids: result.label_ids,
        revision: result.revision,
        baseUpdatedAt: singleRootQuery.dataUpdatedAt,
      });
      const last = edits.at(-1);
      if (last) {
        const singleGroup = catalog.groups.find(
          g => g.id === last.label.group_id && g.mode === "single"
        );
        const previous = singleGroup
          ? effectiveLabels.find(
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
      const stale = err instanceof SessionLabelApiError && err.labelCode === "session_label_stale";
      if (stale) {
        setSingleOverride(null);
        void singleRootQuery.refetch();
        void catalog.refetch();
      }
      const message = err instanceof Error ? err.message : "Failed to update session labels.";
      setApplyFailure({
        message,
        retryPatch: edits,
        retryCatalogRevision: stale ? undefined : overrideCatalogRevision,
      });
    }
  };

  const handleToggle = (edits: LabelPendingChange[]) => {
    if (bulk) {
      if (bulkFailures.length > 0) return;
      setPendingChanges(prev => [...prev, ...edits]);
    } else {
      void applySingleChange(edits);
    }
  };

  const handleApplyBulk = async (
    subsetSessionIds?: readonly string[],
    changesToApply = pendingChanges
  ) => {
    const subsetSet = subsetSessionIds ? new Set(subsetSessionIds) : null;
    const activeTargets = subsetSet ? targets.filter(target => subsetSet.has(target.id)) : targets;
    const isRetry = Boolean(subsetSet);
    const requests: {
      scope: { workspaceId: string; sessionId: string; profile: string };
      title: string;
      body: SessionRootLabelsPatchRequest;
    }[] = [];
    const preFailures: BulkRootLabelFailure[] = [];

    for (const target of activeTargets) {
      const scope = {
        workspaceId: target.workspace_id ?? "",
        sessionId: target.id,
        profile: resolvedProfile,
      };
      const title = getSessionDisplayTitle(target);
      let before = (target.session_labels ?? []).map(l => l.id);
      let expectedRevision = target.label_revision ?? "r0";
      let catalogRevision = catalog.revision;
      if (isRetry) {
        try {
          const fresh = await fetchSessionRootLabels(scope, undefined, resolvedComputer);
          before = fresh.label_ids;
          expectedRevision = fresh.revision;
          if (fresh.catalog_revision) catalogRevision = fresh.catalog_revision;
        } catch (err) {
          preFailures.push({
            sessionId: target.id,
            workspaceId: scope.workspaceId,
            sessionTitle: title,
            message: err instanceof Error ? err.message : "Failed to refresh session labels.",
            code: err instanceof SessionLabelApiError ? err.labelCode : null,
          });
          continue;
        }
      }
      const after = previewLabelIds(before, changesToApply, catalog.groups, allLabels);
      const body = buildRootLabelsPatchBody(
        before,
        after,
        expectedRevision,
        catalogRevision,
        catalog.groups,
        allLabels
      );
      if (!body) continue;
      requests.push({ scope, title, body });
    }

    if (requests.length === 0 && preFailures.length === 0) {
      setBulkFailures([]);
      setBulkRetryChanges([]);
      onClose();
      return;
    }

    const outcome =
      requests.length > 0
        ? await mutations.patchBulkRoots(requests, resolvedComputer)
        : { succeededIds: [], failures: [] };
    const allFailures = [...preFailures, ...outcome.failures];
    if (allFailures.length === 0) {
      const msg = `Updated labels on ${outcome.succeededIds.length} ${outcome.succeededIds.length === 1 ? "session" : "sessions"}.`;
      setAnnouncement(msg);
      onApplied?.(msg);
      setPendingChanges([]);
      setBulkFailures([]);
      setBulkRetryChanges([]);
      onClose();
    } else {
      setBulkFailures(allFailures);
      setBulkRetryChanges(changesToApply);
      setPendingChanges([]);
      setAnnouncement(`${outcome.succeededIds.length} updated, ${allFailures.length} failed.`);
    }
  };

  const handleQuickCreate = async () => {
    if (!draft || !first) return;
    const validationError = validateLabelDraft(draft, catalog.labels);
    if (validationError) {
      setDraftError(validationError);
      return;
    }
    setDraftError("");
    const expectedRootRevision =
      activeSingleOverride?.revision ??
      singleRootQuery.data?.revision ??
      first.label_revision ??
      "r0";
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
      const stale =
        result.applyError instanceof SessionLabelApiError &&
        result.applyError.labelCode === "session_label_stale";
      if (stale) {
        setSingleOverride(null);
        void singleRootQuery.refetch();
      }
      setApplyFailure({
        message: `${result.createdLabel.name} was created, but could not be applied to ${getSessionDisplayTitle(first)}.`,
        retryCatalogRevision: result.newCatalogRevision ?? undefined,
        retryPatch: [{ label: result.createdLabel, add: true }],
      });
      return;
    }
    if (result.applied && result.createdLabel) {
      setSingleOverride({
        ids: result.applied.label_ids,
        revision: result.applied.revision,
        baseUpdatedAt: singleRootQuery.dataUpdatedAt,
      });
      const msg = `${result.createdLabel.name} created and added.`;
      setAnnouncement(msg);
      onApplied?.(msg);
    }
  };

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
