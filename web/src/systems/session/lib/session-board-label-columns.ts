import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  isSessionLabelOwner,
  normalizeLabelDraftKey,
  sourceCatalogKey,
  type SharedLabelChoice,
  type SharedLabelFacet,
} from "./session-labels-model";
import type {
  SessionLabelBucket,
  SessionLabelPayload,
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelGroupPayload,
} from "./session-labels-types";
import { planMultipleGroupMove } from "./session-board-label-move-plan";
import type { SessionPayload } from "../types";

/**
 * Discriminated column identity for Kanban label columns (`_spec.md` §Web state).
 * Kept completely separate from runtime `SessionBoardColumnId` so status and label IDs can never collide.
 */
export interface SessionBoardLabelColumnIdentity {
  kind: "label";
  groupRef: SessionLabelRef;
  /** Shared choice anchor key (`computer:profile:id`) or `"none"` for `No {group}`. */
  key: string;
  /** Local/anchor bucket ID, or `null` for `No {group}`. */
  bucketId: string | null;
  label: string;
  /** Server-folded `name_key` of the anchor label (`_dx.md:26`), never recomputed via JS lowercasing. */
  nameKey?: string;
  color: string | null;
  archived: boolean;
  /** Exact matching root count across responding sources (`undefined` while loading). */
  count: number | undefined;
  /** Source key -> source's own label ID (or `null` when missing on that source). */
  sourceLabelId: ReadonlyMap<string, string | null>;
}

export type BoardLabelDropPlan =
  | { kind: "noop" }
  | { kind: "refuse"; reason: string }
  | {
      kind: "set";
      groupId: string;
      labelId: string;
      labelName: string;
      catalogRevision: string;
      preview: string;
      /** Multiple groups: source values the move removes. Siblings and other labels stay. */
      removeLabelIds?: string[];
      /** Multiple groups: the root already has `labelId`, so the move only removes the source. */
      skipAdd?: boolean;
    }
  | {
      kind: "clear";
      groupId: string;
      groupName: string;
      catalogRevision: string;
      preview: string;
      /** Multiple groups: remove only these values instead of clearing the group. */
      removeLabelIds?: string[];
    }
  | {
      kind: "remote_create";
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      groupId: string;
      groupName: string;
      catalogRevision: string;
      proposedName: string;
      proposedColor: string;
      preview: string;
    };

export interface PlanBoardLabelDropInput {
  card: SessionPayload;
  cardComputerId: ComputerId;
  cardProfileId: string;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  destinationGroupFacet: SharedLabelFacet;
  targetColumn: SessionBoardLabelColumnIdentity;
  /**
   * Column or swimlane the card leaves. Multiple groups show a root once per value, so the move
   * removes only this value. Single groups ignore it.
   */
  sourceColumn?: SessionBoardLabelColumnIdentity;
  /** When inside a Separate computer band, drops from another computer band are refused. */
  targetBandComputerId?: ComputerId;
  offline?: boolean;
  canOperate?: boolean;
}

/**
 * True only when the owner's complete archived catalog has been positively verified for
 * `sourceCatalog.revision`. Missing, bare `[]` without verified status/revision, loading, errored,
 * or revision-mismatched archived snapshots always fail closed.
 */
export function isArchivedCatalogVerifiedForRevision(
  sourceCatalog: SessionLabelSourceCatalog
): boolean {
  return (
    sourceCatalog.status === "ok" &&
    Boolean(sourceCatalog.revision) &&
    sourceCatalog.archivedLabels !== undefined &&
    sourceCatalog.archivedLabelsStatus === "verified" &&
    sourceCatalog.archivedLabelsRevision === sourceCatalog.revision
  );
}

function resolveTargetNameKey(
  targetColumn: SessionBoardLabelColumnIdentity,
  destinationGroupFacet: SharedLabelFacet
): string {
  const direct = targetColumn.nameKey?.trim();
  if (direct) return direct;
  const anchorChoice = destinationGroupFacet.options.find(
    choice =>
      `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}` ===
        targetColumn.key || choice.anchor.id === targetColumn.bucketId
  );
  const fromAnchor = anchorChoice?.label.name_key?.trim();
  if (fromAnchor) return fromAnchor;
  return normalizeLabelDraftKey(targetColumn.label);
}

/**
 * Pure transition planner for both drag-and-drop and keyboard `Move to column` (`_uiux.md` §F, §H, UT-007).
 * Single groups replace the value. Multiple groups remove only the source column value.
 * Never emits a request for children, offline sources, cross-band drops, archived columns, or same-column moves.
 */
export function planBoardLabelDrop(
  input: PlanBoardLabelDropInput,
  locale: Locale = getLocale()
): BoardLabelDropPlan {
  const {
    card,
    cardComputerId,
    cardProfileId,
    sourceCatalog,
    destinationGroupFacet,
    targetColumn,
    targetBandComputerId,
    offline = false,
    canOperate = true,
    sourceColumn,
  } = input;

  if (!isSessionLabelOwner(card)) {
    return {
      kind: "refuse",
      reason: m.session_list_only_top_level_sessions_can_move_between_label({}, { locale }),
    };
  }
  const normalizedCardComputer = normalizeComputerId(cardComputerId);
  if (
    targetBandComputerId !== undefined &&
    normalizeComputerId(targetBandComputerId) !== normalizedCardComputer
  ) {
    return {
      kind: "refuse",
      reason: m.session_list_sessions_cannot_move_across_computer_bands({}, { locale }),
    };
  }
  if (offline || !canOperate) {
    return {
      kind: "refuse",
      reason: m.session_list_this_computer_is_currently_read_only_or_offline({}, { locale }),
    };
  }
  if (!sourceCatalog || sourceCatalog.status !== "ok") {
    return {
      kind: "refuse",
      reason: m.session_list_label_catalog_is_not_ready_for_this_computer({}, { locale }),
    };
  }
  if (targetColumn.archived) {
    return {
      kind: "refuse",
      reason: m.session_list_archived_labels_cannot_receive_sessions({}, { locale }),
    };
  }

  const sk = sourceCatalogKey(normalizedCardComputer, cardProfileId);
  const localGroupEntry = destinationGroupFacet.bySource.get(sk)?.group ?? null;
  const multiple = destinationGroupFacet.mode === "multiple";
  if (!localGroupEntry || localGroupEntry.mode !== (multiple ? "multiple" : "single")) {
    return {
      kind: "refuse",
      reason: m.session_list_computer_name_does_not_have_a_compatible_detail1(
        {
          computer_name: sourceCatalog.computerName,
          detail1: multiple
            ? m.session_list_multiple({}, { locale })
            : m.session_list_single({}, { locale }),
          detail2: destinationGroupFacet.group?.name ?? m.session_list_this_column({}, { locale }),
        },
        { locale }
      ),
    };
  }
  if (multiple) {
    const removal = planMultipleGroupMove(
      {
        card,
        sk,
        sourceCatalog,
        groupId: localGroupEntry.id,
        groupName: localGroupEntry.name,
        targetColumn,
        sourceColumn,
      },
      locale
    );
    if (removal.kind !== "add") return removal;
    return planTargetValue(
      {
        ...input,
        sk,
        normalizedCardComputer,
        sourceCatalog,
        localGroupEntry,
        currentLabelId: null,
        removeLabelIds: removal.removeLabelIds,
        sourceName: removal.sourceName,
      },
      locale
    );
  }

  const currentInGroup = (card.session_labels ?? []).find(
    label => label.group_id === localGroupEntry.id
  );

  // Drop on `No {group}` clears this group alone.
  if (targetColumn.bucketId === null) {
    if (!currentInGroup) return { kind: "noop" };
    return {
      kind: "clear",
      groupId: localGroupEntry.id,
      groupName: localGroupEntry.name,
      catalogRevision: sourceCatalog.revision,
      preview: m.session_list_clear_name({ name: localGroupEntry.name }, { locale }),
    };
  }

  return planTargetValue(
    {
      ...input,
      sk,
      normalizedCardComputer,
      sourceCatalog,
      localGroupEntry,
      currentLabelId: currentInGroup?.id ?? null,
      removeLabelIds: undefined,
    },
    locale
  );
}

function movePreview(
  groupName: string,
  labelName: string,
  removeLabelIds: readonly string[] | undefined,
  sourceName: string | undefined,
  locale: Locale = getLocale()
): string {
  if (removeLabelIds === undefined)
    return m.session_list_set_group_name_to_label_name(
      {
        group_name: groupName,
        label_name: labelName,
      },
      { locale }
    );
  if (removeLabelIds.length === 0)
    return m.session_list_add_label_name({ label_name: labelName }, { locale });
  return m.session_list_move_from_value_to_label_name(
    {
      value: sourceName ?? m.session_list_this_value({}, { locale }),
      label_name: labelName,
    },
    { locale }
  );
}

/**
 * Plans the assignment of the target value. Single groups replace the current value. Multiple
 * groups add the target and remove only `removeLabelIds` (an empty list adds without removal).
 */
function planTargetValue(
  input: PlanBoardLabelDropInput & {
    sk: string;
    normalizedCardComputer: ComputerId;
    sourceCatalog: SessionLabelSourceCatalog;
    localGroupEntry: SessionLabelGroupPayload;
    currentLabelId: string | null;
    removeLabelIds: string[] | undefined;
    sourceName?: string;
  },
  locale: Locale = getLocale()
): BoardLabelDropPlan {
  const {
    cardProfileId,
    destinationGroupFacet,
    targetColumn,
    sk,
    normalizedCardComputer,
    sourceCatalog,
    localGroupEntry,
    currentLabelId,
    removeLabelIds,
    sourceName,
  } = input;
  const resolvedLocalId = targetColumn.sourceLabelId.get(sk) ?? null;
  if (resolvedLocalId) {
    if (currentLabelId === resolvedLocalId) return { kind: "noop" };
    const localLabel = sourceCatalog.labels.find(label => label.id === resolvedLocalId);
    if (!localLabel || localLabel.archived) {
      return {
        kind: "refuse",
        reason: m.session_list_label_is_archived_on_computer_name(
          {
            label: targetColumn.label,
            computer_name: sourceCatalog.computerName,
          },
          { locale }
        ),
      };
    }
    return {
      kind: "set",
      groupId: localGroupEntry.id,
      labelId: localLabel.id,
      labelName: localLabel.name,
      catalogRevision: sourceCatalog.revision,
      preview: movePreview(
        localGroupEntry.name,
        localLabel.name,
        removeLabelIds,
        sourceName,
        locale
      ),
      ...(removeLabelIds ? { removeLabelIds } : {}),
    };
  }

  // Destination label does not exist yet on this owner: offer explicit remote creation only when
  // authorized, a compatible group exists, and no conflicting active name or archived member exists.
  if (localGroupEntry.mode !== "single") {
    return {
      kind: "refuse",
      reason: m.session_list_label_does_not_exist_on_computer_name(
        {
          label: targetColumn.label,
          computer_name: sourceCatalog.computerName,
        },
        { locale }
      ),
    };
  }
  if (!sourceCatalog.canManage) {
    return {
      kind: "refuse",
      reason: m.session_list_you_dont_have_permission_to_create_label_on(
        {
          label: targetColumn.label,
          computer_name: sourceCatalog.computerName,
        },
        { locale }
      ),
    };
  }

  const targetKey = resolveTargetNameKey(targetColumn, destinationGroupFacet);
  const activeConflict = sourceCatalog.labels.some(
    label => !label.archived && (label.name_key || normalizeLabelDraftKey(label.name)) === targetKey
  );
  if (activeConflict) {
    return {
      kind: "refuse",
      reason: m.session_list_label_already_exists_in_another_group_on_computer(
        {
          label: targetColumn.label,
          computer_name: sourceCatalog.computerName,
        },
        { locale }
      ),
    };
  }
  if (!isArchivedCatalogVerifiedForRevision(sourceCatalog)) {
    return {
      kind: "refuse",
      reason:
        sourceCatalog.archivedLabelsStatus === "loading"
          ? m.session_list_checking_archived_labels_on_computer_name_before_creating(
              {
                computer_name: sourceCatalog.computerName,
                label: targetColumn.label,
              },
              { locale }
            )
          : m.session_list_couldnt_verify_archived_labels_on_computer_name_for(
              {
                computer_name: sourceCatalog.computerName,
                label: targetColumn.label,
              },
              { locale }
            ),
    };
  }
  const archivedConflict = (sourceCatalog.archivedLabels ?? []).some(
    label =>
      label.group_id === localGroupEntry.id &&
      (label.name_key || normalizeLabelDraftKey(label.name)) === targetKey
  );
  if (archivedConflict) {
    return {
      kind: "refuse",
      reason: m.session_list_label_is_archived_in_name_on_computer_name(
        {
          label: targetColumn.label,
          name: localGroupEntry.name,
          computer_name: sourceCatalog.computerName,
        },
        { locale }
      ),
    };
  }

  return {
    kind: "remote_create",
    computerId: normalizedCardComputer,
    computerName: sourceCatalog.computerName,
    profileId: cardProfileId,
    groupId: localGroupEntry.id,
    groupName: localGroupEntry.name,
    catalogRevision: sourceCatalog.revision,
    proposedName: targetColumn.label,
    proposedColor: targetColumn.color ?? "#3B82F6",
    preview: m.session_list_create_label_on_computer_name_and_move(
      {
        label: targetColumn.label,
        computer_name: sourceCatalog.computerName,
      },
      { locale }
    ),
  };
}

/**
 * Builds the dynamic horizontal Kanban columns for one label group (`_uiux.md` §F):
 * all active values (including empty columns as drop targets), then used archived values,
 * then the final `No {group}` destination.
 */
export function buildBoardLabelColumns(
  options: {
    facet: SharedLabelFacet;
    groupRef: SessionLabelRef;
    sourceBuckets?: ReadonlyMap<string, readonly SessionLabelBucket[]>;
    missingAxisTotals?: ReadonlyMap<string, number>;
  },
  locale: Locale = getLocale()
): SessionBoardLabelColumnIdentity[] {
  const { facet, groupRef, sourceBuckets, missingAxisTotals } = options;
  const countsBySourceLabel = new Map<string, number>();
  const extraArchived: Array<{ sourceKey: string; label: SessionLabelPayload; total: number }> = [];
  let missingCount = 0;
  const hasAnyCounts = sourceBuckets !== undefined && sourceBuckets.size > 0;

  if (sourceBuckets) {
    for (const [sk, buckets] of sourceBuckets) {
      for (const bucket of buckets) {
        if (bucket.label_id === null) {
          missingCount += bucket.total;
        } else {
          countsBySourceLabel.set(`${sk}\u0000${bucket.label_id}`, bucket.total);
          if (bucket.archived_label && bucket.total > 0) {
            extraArchived.push({
              sourceKey: sk,
              label: bucket.archived_label,
              total: bucket.total,
            });
          }
        }
      }
    }
  }
  if (missingAxisTotals) {
    for (const total of missingAxisTotals.values()) missingCount += total;
  }

  const columns: SessionBoardLabelColumnIdentity[] = [];
  const seenArchived = new Set<string>();

  const toColumn = (choice: SharedLabelChoice): SessionBoardLabelColumnIdentity | null => {
    let total = 0;
    const sourceLabelId = new Map<string, string | null>();
    for (const [sk, entry] of choice.bySource) {
      sourceLabelId.set(sk, entry.label.id);
      total += countsBySourceLabel.get(`${sk}\u0000${entry.label.id}`) ?? 0;
      if (choice.archived) seenArchived.add(`${sk}\u0000${entry.label.id}`);
    }
    // Archived columns appear only when at least one matching root uses them.
    if (choice.archived && total === 0) return null;
    return {
      kind: "label",
      groupRef,
      key: `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`,
      bucketId: choice.anchor.id,
      label: choice.label.name,
      nameKey: choice.label.name_key,
      color: choice.label.color,
      archived: choice.archived,
      count: hasAnyCounts ? total : undefined,
      sourceLabelId,
    };
  };

  for (const choice of facet.options) {
    const column = toColumn(choice);
    if (column) columns.push(column);
  }

  for (const item of extraArchived) {
    const key = `${item.sourceKey}\u0000${item.label.id}`;
    if (seenArchived.has(key)) continue;
    seenArchived.add(key);
    columns.push({
      kind: "label",
      groupRef,
      key: `archived:${item.sourceKey}:${item.label.id}`,
      bucketId: item.label.id,
      label: item.label.name,
      nameKey: item.label.name_key,
      color: item.label.color,
      archived: true,
      count: item.total,
      sourceLabelId: new Map([[item.sourceKey, item.label.id]]),
    });
  }

  const missingMap = new Map<string, string | null>();
  for (const sk of facet.bySource.keys()) missingMap.set(sk, null);
  columns.push({
    kind: "label",
    groupRef,
    key: "none",
    bucketId: null,
    label: m.session_list_no_value(
      { value: facet.group?.name ?? m.session_list_label({}, { locale }) },
      { locale }
    ),
    color: null,
    archived: false,
    count: hasAnyCounts ? missingCount : undefined,
    sourceLabelId: missingMap,
  });

  return columns;
}
