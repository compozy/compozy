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
} from "./session-labels-types";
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
    }
  | {
      kind: "clear";
      groupId: string;
      groupName: string;
      catalogRevision: string;
      preview: string;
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
  /** When inside a Separate computer band, drops from another computer band are refused. */
  targetBandComputerId?: ComputerId;
  offline?: boolean;
  canOperate?: boolean;
}

/**
 * True only when the owner's complete archived catalog has been positively verified for
 * `sourceCatalog.revision`. Missing, bare `[]` without verified status/revision, loading, errored,
 * or revision-mismatched archived snapshots always fail closed (`#82`, `#132`).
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
 * Never emits a request for children, offline sources, cross-band drops, archived columns, or same-column moves.
 */
export function planBoardLabelDrop(input: PlanBoardLabelDropInput): BoardLabelDropPlan {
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
  } = input;

  if (!isSessionLabelOwner(card)) {
    return { kind: "refuse", reason: "Only top-level sessions can move between label columns." };
  }
  const normalizedCardComputer = normalizeComputerId(cardComputerId);
  if (
    targetBandComputerId !== undefined &&
    normalizeComputerId(targetBandComputerId) !== normalizedCardComputer
  ) {
    return { kind: "refuse", reason: "Sessions cannot move across computer bands." };
  }
  if (offline || !canOperate) {
    return { kind: "refuse", reason: "This computer is currently read-only or offline." };
  }
  if (!sourceCatalog || sourceCatalog.status !== "ok") {
    return { kind: "refuse", reason: "Label catalog is not ready for this computer." };
  }
  if (targetColumn.archived) {
    return { kind: "refuse", reason: "Archived labels cannot receive sessions." };
  }

  const sk = sourceCatalogKey(normalizedCardComputer, cardProfileId);
  const localGroupEntry = destinationGroupFacet.bySource.get(sk)?.group ?? null;
  if (!localGroupEntry || localGroupEntry.mode !== "single") {
    return {
      kind: "refuse",
      reason: `${sourceCatalog.computerName} does not have a compatible Single group for ${destinationGroupFacet.group?.name ?? "this column"}.`,
    };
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
      preview: `Clear ${localGroupEntry.name}`,
    };
  }

  const resolvedLocalId = targetColumn.sourceLabelId.get(sk) ?? null;
  if (resolvedLocalId) {
    if (currentInGroup?.id === resolvedLocalId) return { kind: "noop" };
    const localLabel = sourceCatalog.labels.find(label => label.id === resolvedLocalId);
    if (!localLabel || localLabel.archived) {
      return {
        kind: "refuse",
        reason: `${targetColumn.label} is archived on ${sourceCatalog.computerName}.`,
      };
    }
    return {
      kind: "set",
      groupId: localGroupEntry.id,
      labelId: localLabel.id,
      labelName: localLabel.name,
      catalogRevision: sourceCatalog.revision,
      preview: `Set ${localGroupEntry.name} to ${localLabel.name}`,
    };
  }

  // Destination label does not exist yet on this owner: offer explicit remote creation only when
  // authorized, compatible Single group exists, and no conflicting active name or archived member exists.
  if (!sourceCatalog.canManage) {
    return {
      kind: "refuse",
      reason: `You don't have permission to create "${targetColumn.label}" on ${sourceCatalog.computerName}.`,
    };
  }

  const targetKey = resolveTargetNameKey(targetColumn, destinationGroupFacet);
  const activeConflict = sourceCatalog.labels.some(
    label => !label.archived && (label.name_key || normalizeLabelDraftKey(label.name)) === targetKey
  );
  if (activeConflict) {
    return {
      kind: "refuse",
      reason: `"${targetColumn.label}" already exists in another group on ${sourceCatalog.computerName}.`,
    };
  }
  if (!isArchivedCatalogVerifiedForRevision(sourceCatalog)) {
    return {
      kind: "refuse",
      reason:
        sourceCatalog.archivedLabelsStatus === "loading"
          ? `Checking archived labels on ${sourceCatalog.computerName} before creating "${targetColumn.label}".`
          : `Couldn't verify archived labels on ${sourceCatalog.computerName} for "${targetColumn.label}". Reload and try again.`,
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
      reason: `"${targetColumn.label}" is archived in ${localGroupEntry.name} on ${sourceCatalog.computerName}.`,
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
    preview: `Create ${targetColumn.label} on ${sourceCatalog.computerName} and move`,
  };
}

/**
 * Builds the dynamic horizontal Kanban columns for one Single group (`_uiux.md` §F):
 * all active values (including empty columns as drop targets), then used archived values,
 * then the final `No {group}` destination.
 */
export function buildBoardLabelColumns(options: {
  facet: SharedLabelFacet;
  groupRef: SessionLabelRef;
  sourceBuckets?: ReadonlyMap<string, readonly SessionLabelBucket[]>;
  missingAxisTotals?: ReadonlyMap<string, number>;
}): SessionBoardLabelColumnIdentity[] {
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
    label: `No ${facet.group?.name ?? "label"}`,
    color: null,
    archived: false,
    count: hasAnyCounts ? missingCount : undefined,
    sourceLabelId: missingMap,
  });

  return columns;
}
