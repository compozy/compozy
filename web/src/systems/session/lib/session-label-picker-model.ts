import type {
  SessionLabelGroupPayload,
  SessionLabelPayload,
  SessionRootLabelsPatchRequest,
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
