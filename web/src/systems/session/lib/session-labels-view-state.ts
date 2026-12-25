import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type {
  SessionLabelGroupMode,
  SessionLabelRef,
  SessionLabelViewState,
} from "./session-labels-types";

export const DEFAULT_SESSION_LABEL_VIEW_STATE: SessionLabelViewState = {
  include: [],
  exclude: [],
  withoutGroups: [],
  unlabeled: false,
  sortGroup: null,
  groupBy: null,
  columnGroup: null,
  folds: {},
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function optionalString(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed === "" ? undefined : trimmed;
}

function optionalMode(value: unknown): SessionLabelGroupMode | undefined {
  return value === "single" || value === "multiple" ? value : undefined;
}

export function normalizeSessionLabelRef(value: unknown): SessionLabelRef | null {
  if (!isRecord(value)) return null;
  const id = optionalString(value.id);
  const profileId = typeof value.profileId === "string" ? value.profileId.trim() : "";
  if (!id) return null;
  const computerId = normalizeComputerId(
    typeof value.computerId === "string" ? value.computerId : undefined
  );
  const ref: SessionLabelRef = { computerId, profileId, id };
  const fallbackName = optionalString(value.fallbackName);
  const fallbackNameKey = optionalString(value.fallbackNameKey);
  const fallbackColor = optionalString(value.fallbackColor);
  const fallbackGroupName = optionalString(value.fallbackGroupName);
  const fallbackGroupNameKey = optionalString(value.fallbackGroupNameKey);
  const fallbackGroupMode = optionalMode(value.fallbackGroupMode);
  if (fallbackName) ref.fallbackName = fallbackName;
  if (fallbackNameKey) ref.fallbackNameKey = fallbackNameKey;
  if (fallbackColor) ref.fallbackColor = fallbackColor;
  if (value.fallbackGroupId === null) ref.fallbackGroupId = null;
  else {
    const gid = optionalString(value.fallbackGroupId);
    if (gid) ref.fallbackGroupId = gid;
  }
  if (fallbackGroupName) ref.fallbackGroupName = fallbackGroupName;
  if (fallbackGroupNameKey) ref.fallbackGroupNameKey = fallbackGroupNameKey;
  if (fallbackGroupMode) ref.fallbackGroupMode = fallbackGroupMode;
  if (value.fallbackArchived === true) ref.fallbackArchived = true;
  return ref;
}

export function sessionLabelRefKey(
  ref: Pick<SessionLabelRef, "computerId" | "profileId" | "id">
): string {
  return `${normalizeComputerId(ref.computerId)}\u0000${ref.profileId.trim()}\u0000${ref.id.trim()}`;
}

export function sameSessionLabelRef(
  left: SessionLabelRef | null | undefined,
  right: SessionLabelRef | null | undefined
): boolean {
  if (left === right) return true;
  if (!left || !right) return false;
  return sessionLabelRefKey(left) === sessionLabelRefKey(right);
}

function normalizeRefList(value: unknown): SessionLabelRef[] {
  if (!Array.isArray(value)) return [];
  const seen = new Set<string>();
  const refs: SessionLabelRef[] = [];
  for (const item of value) {
    const normalized = normalizeSessionLabelRef(item);
    if (!normalized) continue;
    const key = sessionLabelRefKey(normalized);
    if (seen.has(key)) continue;
    seen.add(key);
    refs.push(normalized);
  }
  return refs;
}

function normalizeFolds(value: unknown): Record<string, boolean> {
  if (!isRecord(value)) return {};
  return Object.fromEntries(
    Object.entries(value).filter(
      (entry): entry is [string, boolean] => typeof entry[1] === "boolean"
    )
  );
}

/**
 * Additive decoder for persisted `labelViews` entries (`_spec.md` §Web state and live updates).
 * Missing or malformed fields decode cleanly without altering standard sort/group/folds.
 */
export function normalizeSessionLabelViewState(value: unknown): SessionLabelViewState {
  if (!isRecord(value)) return DEFAULT_SESSION_LABEL_VIEW_STATE;
  const include = normalizeRefList(value.include);
  const exclude = normalizeRefList(value.exclude);
  const withoutGroups = normalizeRefList(value.withoutGroups);
  const unlabeled = value.unlabeled === true;
  const sortGroup = normalizeSessionLabelRef(value.sortGroup);
  const groupBy = normalizeSessionLabelRef(value.groupBy);
  const columnGroup = normalizeSessionLabelRef(value.columnGroup);
  const folds = normalizeFolds(value.folds);
  return {
    include,
    exclude,
    withoutGroups,
    unlabeled,
    sortGroup,
    groupBy,
    columnGroup,
    folds,
  };
}

export function normalizeSessionLabelViews(value: unknown): Record<string, SessionLabelViewState> {
  if (!isRecord(value)) return {};
  const result: Record<string, SessionLabelViewState> = {};
  for (const [key, entry] of Object.entries(value)) {
    if (!key.trim()) continue;
    const normalized = normalizeSessionLabelViewState(entry);
    if (!isSessionLabelViewEmpty(normalized)) {
      result[key] = normalized;
    }
  }
  return result;
}

export function isSessionLabelViewEmpty(state: SessionLabelViewState): boolean {
  return (
    state.include.length === 0 &&
    state.exclude.length === 0 &&
    state.withoutGroups.length === 0 &&
    !state.unlabeled &&
    state.sortGroup === null &&
    state.groupBy === null &&
    state.columnGroup === null &&
    Object.keys(state.folds).length === 0
  );
}

export function hasActiveLabelFilters(state: SessionLabelViewState): boolean {
  return (
    state.unlabeled ||
    state.include.length > 0 ||
    state.exclude.length > 0 ||
    state.withoutGroups.length > 0
  );
}

/**
 * Canonical per-window key for `labelViews` (`_spec.md` §Web state and live updates).
 * Uses separate entries for single-computer vs All computers scopes, and per profile lens.
 * Switching Separate ↔ Together keeps the same key so filters are preserved.
 */
export function sessionLabelViewKey(computerScope: string, profileLens: string): string {
  const scope = computerScope.trim() || "all";
  const lens = profileLens.trim() || "default";
  return `${scope}\u0000${lens}`;
}

/** Fold key inside `labelViews[key].folds`, qualified by axis, group ref and bucket. */
export function activeLabelFilterCount(view: SessionLabelViewState): number {
  return (
    view.include.length + view.exclude.length + view.withoutGroups.length + (view.unlabeled ? 1 : 0)
  );
}

/** Fold key inside `labelViews[key].folds`, qualified by axis, group ref and bucket. */
export function sessionLabelFoldKey(
  axis: "list" | "board-column" | "board-lane",
  groupRef: Pick<SessionLabelRef, "computerId" | "profileId" | "id">,
  bucketId: string | null,
  bandComputerId?: ComputerId
): string {
  const band = bandComputerId ? normalizeComputerId(bandComputerId) : "all";
  return `${axis}:${band}:${sessionLabelRefKey(groupRef)}:${bucketId ?? "none"}`;
}

/** Drops remote-computer references on sign-out or computer removal without disturbing local views. */
export function withoutRemoteLabelViews(
  views: Record<string, SessionLabelViewState>,
  targetComputerId?: ComputerId
): Record<string, SessionLabelViewState> {
  const target = targetComputerId ? normalizeComputerId(targetComputerId) : undefined;
  const keepComputer = (computerId: ComputerId) =>
    target ? normalizeComputerId(computerId) !== target : !isRemoteComputerId(computerId);
  let changed = false;
  const next: Record<string, SessionLabelViewState> = {};
  for (const [viewKey, state] of Object.entries(views)) {
    const scopePart = viewKey.split("\u0000")[0] ?? "";
    if (scopePart !== "all" && scopePart !== "local" && !keepComputer(scopePart)) {
      changed = true;
      continue;
    }
    const include = state.include.filter(ref => keepComputer(ref.computerId));
    const exclude = state.exclude.filter(ref => keepComputer(ref.computerId));
    const withoutGroups = state.withoutGroups.filter(ref => keepComputer(ref.computerId));
    const sortGroup =
      state.sortGroup && keepComputer(state.sortGroup.computerId) ? state.sortGroup : null;
    const groupBy = state.groupBy && keepComputer(state.groupBy.computerId) ? state.groupBy : null;
    const columnGroup =
      state.columnGroup && keepComputer(state.columnGroup.computerId) ? state.columnGroup : null;
    const folds = Object.fromEntries(
      Object.entries(state.folds).filter(([foldKey]) => {
        if (!target) return !foldKey.includes(":remote:");
        return !foldKey.includes(`:${target}:`);
      })
    );
    const updated: SessionLabelViewState = {
      include,
      exclude,
      withoutGroups,
      unlabeled: state.unlabeled,
      sortGroup,
      groupBy,
      columnGroup,
      folds,
    };
    if (
      include.length !== state.include.length ||
      exclude.length !== state.exclude.length ||
      withoutGroups.length !== state.withoutGroups.length ||
      sortGroup !== state.sortGroup ||
      groupBy !== state.groupBy ||
      columnGroup !== state.columnGroup ||
      Object.keys(folds).length !== Object.keys(state.folds).length
    ) {
      changed = true;
    }
    if (!isSessionLabelViewEmpty(updated)) next[viewKey] = updated;
  }
  return changed ? next : views;
}
