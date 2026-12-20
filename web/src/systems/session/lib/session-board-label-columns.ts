import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  isSessionLabelOwner,
  normalizeLabelDraftKey,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import type { SessionLabelSourceCatalog, SessionLabelGroupPayload } from "./session-labels-types";
import { planMultipleGroupMove } from "./session-board-label-move-plan";
import type { SessionPayload } from "../types";
import { type SessionBoardLabelColumnIdentity } from "./session-board-label-column-model";

export {
  type SessionBoardLabelColumnIdentity,
  buildBoardLabelColumns,
} from "./session-board-label-column-model";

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
  locale: Locale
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
  locale: Locale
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
