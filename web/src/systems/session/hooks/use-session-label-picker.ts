import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { SessionLabelApiError } from "../adapters/session-labels-api";
import { getSessionDisplayTitle } from "../lib/session-display-title";
import { validateLabelDraft } from "../lib/session-labels-model";
import { SESSION_LABEL_SWATCHES, type SessionLabelGroupPayload } from "../lib/session-labels-types";
import {
  collectPickerAllLabels,
  derivePickerSelectionPreview,
  derivePickerVisibility,
  formatSingleToggleAnnouncement,
} from "../lib/session-label-picker-helpers";
import {
  buildRootLabelsPatchBody,
  prepareBulkPatchRequests,
  previewLabelIds,
  reconcileRetrySnapshot,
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
  const locale = useLocale();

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

  const allLabels = collectPickerAllLabels(catalog.labels, targets);
  const { currentTargetIds, memberCount, allSelected, someSelected, replacedSingleGroups } =
    derivePickerSelectionPreview({
      bulk,
      first,
      targets,
      activeSingleOverrideIds: activeSingleOverride?.ids,
      singleRootLabelIds: singleRootQuery.data?.label_ids,
      pendingChanges,
      groups: catalog.groups,
      allLabels,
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
    let before: readonly string[] = currentTargetIds[0] ?? [];
    let expectedRevision =
      activeSingleOverride?.revision ??
      singleRootQuery.data?.revision ??
      first.label_revision ??
      "r0";
    let catalogRevision =
      overrideCatalogRevision ?? singleRootQuery.data?.catalog_revision ?? catalog.revision;
    let effectiveGroups: readonly SessionLabelGroupPayload[] = catalog.groups;
    let effectiveLabels = [...allLabels];
    let effectiveEdits = edits;
    if (options?.refetchBeforeApply) {
      setSingleOverride(null);
      const [freshRoot, initialCatalog] = await Promise.all([
        singleRootQuery.refetch(),
        catalog.refetch(),
      ]);
      const freshCatalog =
        !freshRoot.isError &&
        freshRoot.data?.catalog_revision &&
        !initialCatalog.isError &&
        initialCatalog.data &&
        initialCatalog.data.revision !== freshRoot.data.catalog_revision
          ? await catalog.refetch()
          : initialCatalog;
      const reconciled = reconcileRetrySnapshot(
        {
          expectedRootId: first.id,
          root: freshRoot.data,
          rootFailed: freshRoot.isError,
          rootError: freshRoot.error,
          catalog: freshCatalog.data,
          catalogFailed: freshCatalog.isError,
          catalogError: freshCatalog.error,
          edits,
          fallbackAttachedLabels: first.session_labels ?? [],
        },
        locale
      );
      if (!reconciled.ok) {
        setApplyFailure({
          message: reconciled.message,
          retryPatch: edits,
          retryCatalogRevision: undefined,
        });
        return;
      }
      before = reconciled.before;
      expectedRevision = reconciled.expectedRevision;
      catalogRevision = reconciled.catalogRevision;
      effectiveGroups = reconciled.groups;
      effectiveLabels = reconciled.labels;
      effectiveEdits = reconciled.edits;
    } else {
      for (const edit of edits) {
        if (!effectiveLabels.some(item => item.id === edit.label.id)) {
          effectiveLabels.push(edit.label);
        }
      }
    }
    const beforeSet = new Set(before);
    const after = previewLabelIds(before, effectiveEdits, effectiveGroups, effectiveLabels);
    const body = buildRootLabelsPatchBody(
      before,
      after,
      expectedRevision,
      catalogRevision,
      effectiveGroups,
      effectiveLabels
    );
    if (!body) {
      setApplyFailure(null);
      return;
    }
    setApplyFailure(null);
    const save = async () => {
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
      const msg = formatSingleToggleAnnouncement(
        effectiveEdits,
        effectiveGroups,
        effectiveLabels,
        beforeSet,
        locale
      );
      if (msg) {
        setAnnouncement(msg);
        onApplied?.(msg);
      }
    };
    try {
      await save();
    } catch (err) {
      const stale = err instanceof SessionLabelApiError && err.labelCode === "session_label_stale";
      if (stale) {
        setSingleOverride(null);
        void singleRootQuery.refetch();
        void catalog.refetch();
      }
      const message =
        err instanceof Error
          ? err.message
          : m.session_actions_failed_to_update_session_labels_2({}, { locale });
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
    const { requests, preFailures } = await prepareBulkPatchRequests({
      activeTargets,
      resolvedProfile,
      resolvedComputer,
      isRetry: Boolean(subsetSet),
      changesToApply,
      catalogGroups: catalog.groups,
      catalogRevision: catalog.revision,
      allLabels,
      refetchCatalog: catalog.refetch,
    });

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
      const msg = m.session_actions_updated_labels_on_count_unit(
        {
          count: outcome.succeededIds.length,
          unit:
            outcome.succeededIds.length === 1
              ? m.session_actions_session({}, { locale })
              : m.session_actions_sessions({}, { locale }),
        },
        { locale }
      );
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
      setAnnouncement(
        m.session_actions_length_updated_length1_failed(
          { length: outcome.succeededIds.length, length1: allFailures.length },
          { locale }
        )
      );
    }
  };

  const handleQuickCreate = async () => {
    if (!draft || !first) return;
    const validationError = validateLabelDraft(draft, catalog.labels, locale);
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
        message: m.session_actions_name_was_created_but_could_not_be_applied(
          {
            name: result.createdLabel.name,
            detail1: getSessionDisplayTitle(first, undefined, locale),
          },
          { locale }
        ),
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
      const msg = m.session_actions_name_created_and_added(
        { name: result.createdLabel.name },
        { locale }
      );
      setAnnouncement(msg);
      onApplied?.(msg);
    }
  };

  const { mixedOwners, visibleLabels, canQuickCreate, groupedSections } = derivePickerVisibility(
    {
      targets,
      resolvedComputer,
      resolvedProfile,
      bulk,
      query,
      allLabels,
      catalogLabels: catalog.labels,
      catalogGroups: catalog.groups,
      unsupported: catalog.unsupported,
      forbidden: catalog.forbidden,
      memberCount,
    },
    locale
  );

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
