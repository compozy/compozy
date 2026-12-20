import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { fetchSessionRootLabels, SessionLabelApiError } from "../adapters/session-labels-api";
import type { BulkRootLabelFailure } from "../hooks/use-session-label-catalog";
import type { SessionPayload } from "../types";
import type { ComputerId } from "@/lib/computer-scope";
import { getSessionDisplayTitle } from "./session-display-title";
import type {
  SessionLabelCatalogResponse,
  SessionLabelGroupPayload,
  SessionLabelPayload,
  SessionRootLabelsPatchRequest,
  SessionRootLabelsResponse,
} from "./session-labels-types";

export interface LabelPendingChange {
  label: SessionLabelPayload;
  add: boolean;
}

export interface LabelApplyFailure {
  message: string;
  retryCatalogRevision?: string;
  retryPatch?: LabelPendingChange[];
}

export function previewLabelIds(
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

export function buildRootLabelsPatchBody(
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
      removedLabel &&
      !removedLabel.archived &&
      removedLabel.group_id &&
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

export type ReconciledRetryResult =
  | {
      ok: true;
      groups: readonly SessionLabelGroupPayload[];
      labels: SessionLabelPayload[];
      edits: LabelPendingChange[];
      before: readonly string[];
      expectedRevision: string;
      catalogRevision: string;
    }
  | {
      ok: false;
      message: string;
    };

/**
 * Reconciles pending picker edits against fresh, successful root and owner-catalog snapshots before
 * sending a retry PATCH. Fails closed on refresh errors, mismatched catalog revisions, inconsistent
 * group references, or adds targeting labels no longer active, while preserving explicit removal of
 * already-assigned archived labels.
 */
export function reconcileRetrySnapshot(
  options: {
    expectedRootId: string;
    root: SessionRootLabelsResponse | null | undefined;
    rootFailed: boolean;
    rootError?: unknown;
    catalog: SessionLabelCatalogResponse | null | undefined;
    catalogFailed: boolean;
    catalogError?: unknown;
    edits: readonly LabelPendingChange[];
    fallbackAttachedLabels?: readonly SessionLabelPayload[];
  },
  locale: Locale = getLocale()
): ReconciledRetryResult {
  const {
    expectedRootId,
    root,
    rootFailed,
    rootError,
    catalog,
    catalogFailed,
    catalogError,
    edits,
    fallbackAttachedLabels = [],
  } = options;
  if (rootFailed || !root) {
    return {
      ok: false,
      message:
        rootError instanceof Error
          ? rootError.message
          : m.session_list_failed_to_refresh_session_labels({}, { locale }),
    };
  }
  if (catalogFailed || !catalog) {
    return {
      ok: false,
      message:
        catalogError instanceof Error
          ? catalogError.message
          : m.session_list_failed_to_refresh_label_catalog({}, { locale }),
    };
  }
  const rootId = typeof root.root_id === "string" ? root.root_id.trim() : "";
  const rootRevision = typeof root.revision === "string" ? root.revision.trim() : "";
  const rootCatalogRevision =
    typeof root.catalog_revision === "string" ? root.catalog_revision.trim() : "";
  const catalogRevision = typeof catalog.revision === "string" ? catalog.revision.trim() : "";
  if (
    !rootId ||
    rootId !== expectedRootId.trim() ||
    !rootRevision ||
    !rootCatalogRevision ||
    !catalogRevision ||
    !Array.isArray(root.label_ids) ||
    !Array.isArray(catalog.groups) ||
    !Array.isArray(catalog.labels)
  ) {
    return {
      ok: false,
      message: m.session_list_label_state_is_incomplete_retry_again({}, { locale }),
    };
  }
  if (rootCatalogRevision !== catalogRevision) {
    return {
      ok: false,
      message: m.session_list_label_catalog_changed_while_refreshing_retry_again({}, { locale }),
    };
  }

  const groupIds = new Set(catalog.groups.map(group => group.id));
  const freshActiveById = new Map<string, SessionLabelPayload>();
  const freshLabelsById = new Map<string, SessionLabelPayload>();
  for (const label of catalog.labels) {
    freshLabelsById.set(label.id, label);
    if (!label.archived) freshActiveById.set(label.id, label);
  }
  const assignedIds = new Set(root.label_ids);
  for (const attached of fallbackAttachedLabels) {
    if (assignedIds.has(attached.id) && !freshLabelsById.has(attached.id)) {
      freshLabelsById.set(attached.id, { ...attached, archived: true });
    }
  }

  const reconciledEdits: LabelPendingChange[] = [];
  for (const edit of edits) {
    if (edit.add) {
      const freshLabel = freshActiveById.get(edit.label.id);
      if (!freshLabel) {
        return {
          ok: false,
          message: m.session_list_label_name_is_no_longer_available_to_add(
            {
              name: edit.label.name,
            },
            { locale }
          ),
        };
      }
      if (freshLabel.group_id !== null && !groupIds.has(freshLabel.group_id)) {
        return {
          ok: false,
          message: m.session_list_label_catalog_data_is_inconsistent_retry_again({}, { locale }),
        };
      }
      reconciledEdits.push({ label: freshLabel, add: true });
      continue;
    }
    const freshLabel =
      freshLabelsById.get(edit.label.id) ??
      (assignedIds.has(edit.label.id) ? { ...edit.label, archived: true } : edit.label);
    if (!freshLabelsById.has(freshLabel.id)) {
      freshLabelsById.set(freshLabel.id, freshLabel);
    }
    reconciledEdits.push({ label: freshLabel, add: false });
  }

  return {
    ok: true,
    groups: catalog.groups,
    labels: [...freshLabelsById.values()],
    edits: reconciledEdits,
    before: root.label_ids,
    expectedRevision: rootRevision,
    catalogRevision,
  };
}

export interface CatalogRefetchResult {
  data: SessionLabelCatalogResponse | undefined;
  isError: boolean;
  error: unknown;
}

export async function prepareBulkPatchRequests(options: {
  activeTargets: readonly SessionPayload[];
  resolvedProfile: string;
  resolvedComputer: ComputerId;
  isRetry: boolean;
  changesToApply: readonly LabelPendingChange[];
  catalogGroups: readonly SessionLabelGroupPayload[];
  catalogRevision: string;
  allLabels: readonly SessionLabelPayload[];
  refetchCatalog: () => Promise<CatalogRefetchResult>;
}): Promise<{
  requests: {
    scope: { workspaceId: string; sessionId: string; profile: string };
    title: string;
    body: SessionRootLabelsPatchRequest;
  }[];
  preFailures: BulkRootLabelFailure[];
}> {
  const {
    activeTargets,
    resolvedProfile,
    resolvedComputer,
    isRetry,
    changesToApply,
    catalogGroups,
    catalogRevision,
    allLabels,
    refetchCatalog,
  } = options;
  const requests: {
    scope: { workspaceId: string; sessionId: string; profile: string };
    title: string;
    body: SessionRootLabelsPatchRequest;
  }[] = [];
  const preFailures: BulkRootLabelFailure[] = [];
  let freshCatalogResult = isRetry ? await refetchCatalog() : null;

  for (const target of activeTargets) {
    const scope = {
      workspaceId: target.workspace_id ?? "",
      sessionId: target.id,
      profile: resolvedProfile,
    };
    const title = getSessionDisplayTitle(target);
    let before: readonly string[] = (target.session_labels ?? []).map(l => l.id);
    let expectedRevision = target.label_revision ?? "r0";
    let nextCatalogRevision = catalogRevision;
    let effectiveGroups = catalogGroups;
    let effectiveLabels = allLabels;
    let effectiveEdits = changesToApply;

    if (isRetry) {
      if (!freshCatalogResult || freshCatalogResult.isError || !freshCatalogResult.data) {
        preFailures.push({
          sessionId: target.id,
          workspaceId: scope.workspaceId,
          sessionTitle: title,
          message:
            freshCatalogResult?.error instanceof Error
              ? freshCatalogResult.error.message
              : m.session_list_failed_to_refresh_label_catalog({}, { locale: getLocale() }),
          code: null,
        });
        continue;
      }
      let freshRoot: SessionRootLabelsResponse | null = null;
      let rootError: unknown;
      try {
        // react-doctor-disable-next-line react-doctor/async-await-in-loop -- Sequential retry reconciliation shares and updates freshCatalogResult across targets to avoid duplicate catalog refetches.
        freshRoot = await fetchSessionRootLabels(scope, undefined, resolvedComputer);
      } catch (err) {
        rootError = err;
      }
      if (
        freshRoot?.catalog_revision &&
        freshCatalogResult.data.revision !== freshRoot.catalog_revision
      ) {
        freshCatalogResult = await refetchCatalog();
      }
      const reconciled = reconcileRetrySnapshot(
        {
          expectedRootId: target.id,
          root: freshRoot,
          rootFailed: rootError !== undefined,
          rootError,
          catalog: freshCatalogResult.data,
          catalogFailed: freshCatalogResult.isError,
          catalogError: freshCatalogResult.error,
          edits: changesToApply,
          fallbackAttachedLabels: target.session_labels ?? [],
        },
        getLocale()
      );
      if (!reconciled.ok) {
        preFailures.push({
          sessionId: target.id,
          workspaceId: scope.workspaceId,
          sessionTitle: title,
          message: reconciled.message,
          code: rootError instanceof SessionLabelApiError ? rootError.labelCode : null,
        });
        continue;
      }
      before = reconciled.before;
      expectedRevision = reconciled.expectedRevision;
      nextCatalogRevision = reconciled.catalogRevision;
      effectiveGroups = reconciled.groups;
      effectiveLabels = reconciled.labels;
      effectiveEdits = reconciled.edits;
    }

    const after = previewLabelIds(before, effectiveEdits, effectiveGroups, effectiveLabels);
    const body = buildRootLabelsPatchBody(
      before,
      after,
      expectedRevision,
      nextCatalogRevision,
      effectiveGroups,
      effectiveLabels
    );
    if (!body) continue;
    requests.push({ scope, title, body });
  }

  return { requests, preFailures };
}
