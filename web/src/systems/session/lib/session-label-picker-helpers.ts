import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { normalizeLabelDraftKey, UNGROUPED_LABEL_GROUP_ID } from "./session-labels-model";
import type { SessionLabelGroupPayload, SessionLabelPayload } from "./session-labels-types";
import { previewLabelIds, type LabelPendingChange } from "./session-label-picker-model";
import type { SessionPayload } from "../types";

export function collectPickerAllLabels(
  catalogLabels: readonly SessionLabelPayload[],
  targets: readonly SessionPayload[]
): SessionLabelPayload[] {
  const map = new Map<string, SessionLabelPayload>();
  for (const label of catalogLabels) map.set(label.id, label);
  for (const target of targets) {
    for (const attached of target.session_labels ?? []) {
      if (!map.has(attached.id)) map.set(attached.id, attached);
    }
  }
  return [...map.values()];
}

export function derivePickerSelectionPreview(input: {
  bulk: boolean;
  first: SessionPayload | undefined;
  targets: readonly SessionPayload[];
  activeSingleOverrideIds: string[] | undefined;
  singleRootLabelIds: string[] | undefined;
  pendingChanges: readonly LabelPendingChange[];
  groups: readonly SessionLabelGroupPayload[];
  allLabels: readonly SessionLabelPayload[];
}) {
  const {
    bulk,
    first,
    targets,
    activeSingleOverrideIds,
    singleRootLabelIds,
    pendingChanges,
    groups,
    allLabels,
  } = input;
  const currentTargetIds =
    !bulk && first
      ? [
          activeSingleOverrideIds ??
            singleRootLabelIds ??
            (first.session_labels ?? []).map(label => label.id),
        ]
      : targets.map(target => (target.session_labels ?? []).map(label => label.id));

  const previewTargetIdSets = (
    bulk
      ? currentTargetIds.map(ids => previewLabelIds(ids, pendingChanges, groups, allLabels))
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
      : groups.filter(group => {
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

  return { currentTargetIds, memberCount, allSelected, someSelected, replacedSingleGroups };
}

export function derivePickerVisibility(
  input: {
    targets: readonly SessionPayload[];
    resolvedComputer: ComputerId;
    resolvedProfile: string;
    bulk: boolean;
    query: string;
    allLabels: readonly SessionLabelPayload[];
    catalogLabels: readonly SessionLabelPayload[];
    catalogGroups: readonly SessionLabelGroupPayload[];
    unsupported: boolean;
    forbidden: boolean;
    memberCount: (labelId: string) => number;
  },
  locale: Locale
) {
  const {
    targets,
    resolvedComputer,
    resolvedProfile,
    bulk,
    query,
    allLabels,
    catalogLabels,
    catalogGroups,
    unsupported,
    forbidden,
    memberCount,
  } = input;
  const mixedOwners = targets.some(
    target =>
      normalizeComputerId(target.computerId) !== resolvedComputer ||
      (target.profile_name && target.profile_name !== resolvedProfile)
  );
  const normalizedQuery = normalizeLabelDraftKey(query);
  const search = foldSearchText(query.trim());
  const visibleLabels = allLabels.filter(
    label =>
      (!label.archived || memberCount(label.id) > 0) && searchTextIncludes(label.name, search)
  );
  const canQuickCreate =
    !bulk &&
    !unsupported &&
    !forbidden &&
    !catalogLabels.some(
      label => !label.archived && normalizeLabelDraftKey(label.name) === normalizedQuery
    );
  const groupedSections = [
    ...catalogGroups.map(group => ({
      id: group.id,
      name: group.name,
      mode: group.mode,
      isGroup: true,
    })),
    {
      id: UNGROUPED_LABEL_GROUP_ID,
      name: m.session_list_ungrouped({}, { locale }),
      mode: "multiple" as const,
      isGroup: false,
    },
  ];
  return { mixedOwners, visibleLabels, canQuickCreate, groupedSections };
}

export function formatSingleToggleAnnouncement(
  effectiveEdits: readonly LabelPendingChange[],
  effectiveGroups: readonly SessionLabelGroupPayload[],
  effectiveLabels: readonly SessionLabelPayload[],
  beforeSet: ReadonlySet<string>,
  locale: Locale
): string | null {
  const last = effectiveEdits.at(-1);
  if (!last) return null;
  const singleGroup = effectiveGroups.find(
    g => g.id === last.label.group_id && g.mode === "single"
  );
  const previous = singleGroup
    ? effectiveLabels.find(
        l => l.group_id === singleGroup.id && l.id !== last.label.id && beforeSet.has(l.id)
      )
    : undefined;
  return last.add && previous
    ? m.session_list_name_replaced_name1(
        { name: last.label.name, name1: previous.name },
        { locale }
      )
    : `${last.label.name} ${last.add ? "added" : "removed"}.`;
}

/** Prefer the clicked occurrence. If a label edit moves it, follow the remaining row. */
export function sessionLabelPickerAnchors(trigger: HTMLButtonElement, sessionId: string) {
  const rowSelector = '[data-slot="session-list-row"]';
  const row = trigger.closest(rowSelector);
  const computerId = normalizeComputerId(trigger.dataset.computerId);
  const sameOwner = (element: HTMLElement) =>
    normalizeComputerId(
      element.dataset.computerId ?? element.closest<HTMLElement>(rowSelector)?.dataset.computerId
    ) === computerId;
  const findButton = (selector: string) =>
    Array.from(document.querySelectorAll<HTMLButtonElement>(selector)).find(
      button =>
        sameOwner(button) &&
        Boolean(button.closest(rowSelector)) === Boolean(row) &&
        !button.closest('[data-collapsed="true"]')
    ) ?? null;
  return {
    anchorElement: () =>
      trigger.isConnected ? trigger : findButton(`button[data-label-owner="${sessionId}"]`),
    fallbackAnchorElement: () => {
      const target = findButton(`button[data-session-id="${sessionId}"]`);
      if (!row) return target;
      const container = row.isConnected ? row : target?.closest(rowSelector);
      return (
        container?.querySelector<HTMLButtonElement>(
          `button[data-testid="session-row-actions-${sessionId}"]`
        ) ?? target
      );
    },
  };
}
