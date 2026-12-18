import type { SessionChangesScope } from "@/systems/session/adapters/session-changes-api";

/**
 * One session's right region (ADR-011): exactly one surface is open at a time. This value is
 * the single place where Review, the Inspector, the Companion panel, the Questions panel and
 * extension panels exclude each other. `questions` shows the pending questionnaire and is never
 * restored from storage.
 */
export type RightRegionKind =
  | "none"
  | "review"
  | "inspector"
  | "extension"
  | "questions"
  | "companion";

export type RightRegionDiffMode = "split" | "unified";

/** The Review panel's Changes preferences, moved unchanged from `compozy:session:review-panel:v1`. */
export interface RightRegionReviewPreference {
  /** Changes: split or unified diffs. */
  diffMode?: RightRegionDiffMode;
  /** Changes: the operator's scope; absent means the daemon default. */
  scope?: SessionChangesScope;
  /** Changes: the operator's base ref; absent means the daemon default. */
  base?: string;
  /** Changes: the changed-files tree beside the diffs; stored only when hidden. */
  changesTree?: false;
}

export interface SessionRightRegion {
  kind: RightRegionKind;
  /** The extension panel last used in this session; kept after the panel closes. */
  panel?: string;
  /** Widths as a percentage of the session window ("45%"). */
  sizes: { review?: string; companion?: string; extension: Record<string, string> };
  review: RightRegionReviewPreference;
  /** The last tab of each extension panel. */
  tabs: Record<string, string>;
  /** Extension panels that already opened once by themselves in this session. */
  auto_opened: Record<string, true>;
}

export const RIGHT_REGION_DEFAULT_SIZE = "45%";
export const COMPANION_PANEL_DEFAULT_SIZE = "34%";

export const EMPTY_RIGHT_REGION: SessionRightRegion = {
  kind: "none",
  sizes: { extension: {} },
  review: {},
  tabs: {},
  auto_opened: {},
};

const PERCENT = /^\d+(\.\d+)?%$/;

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmptyString(value: unknown): string | undefined {
  return typeof value === "string" && value !== "" ? value : undefined;
}

export function percentSize(value: unknown): string | undefined {
  return typeof value === "string" && PERCENT.test(value) ? value : undefined;
}

function stringRecord<T>(value: unknown, accept: (entry: unknown) => T | undefined) {
  const out: Record<string, T> = {};
  if (!isRecord(value)) return out;
  for (const [key, entry] of Object.entries(value)) {
    const accepted = accept(entry);
    if (key !== "" && accepted !== undefined) out[key] = accepted;
  }
  return out;
}

/** Keeps the Changes fields of a stored Review value; anything else (a stale `tab`) drops. */
export function normalizedReviewPreference(record: Record<string, unknown>) {
  const preference: RightRegionReviewPreference = {};
  if (record.diffMode === "split" || record.diffMode === "unified") {
    preference.diffMode = record.diffMode;
  }
  if (record.scope === "branch" || record.scope === "uncommitted") preference.scope = record.scope;
  const base = nonEmptyString(record.base);
  if (base) preference.base = base;
  if (record.changesTree === false) preference.changesTree = false;
  return preference;
}

const KINDS: readonly RightRegionKind[] = ["none", "review", "inspector", "extension", "companion"];

/** Reads one stored right-region value; null when it is not a right-region value at all. */
export function normalizedRightRegion(value: unknown): SessionRightRegion | null {
  if (!isRecord(value)) return null;
  const stored = value.kind === "questions" ? "none" : value.kind;
  const kind = KINDS.find(candidate => candidate === stored);
  if (!kind) return null;
  const panel = nonEmptyString(value.panel);
  const sizes = isRecord(value.sizes) ? value.sizes : {};
  const review = percentSize(sizes.review);
  const companion = percentSize(sizes.companion);
  return {
    // An extension kind without a panel has nothing to show.
    kind: kind === "extension" && !panel ? "none" : kind,
    ...(panel ? { panel } : {}),
    sizes: {
      ...(review ? { review } : {}),
      ...(companion ? { companion } : {}),
      extension: stringRecord(sizes.extension, percentSize),
    },
    review: normalizedReviewPreference(isRecord(value.review) ? value.review : {}),
    tabs: stringRecord(value.tabs, nonEmptyString),
    auto_opened: stringRecord(value.auto_opened, entry => (entry === true ? true : undefined)),
  };
}

/** Opens `kind`; every other surface closes. An extension kind needs a panel id. */
export function openedRightRegion(
  value: SessionRightRegion,
  kind: RightRegionKind,
  panel?: string
): SessionRightRegion {
  if (kind !== "extension") return value.kind === kind ? value : { ...value, kind };
  const target = panel || value.panel;
  if (!target) return value;
  if (value.kind === "extension" && value.panel === target) return value;
  return {
    ...value,
    kind,
    panel: target,
    auto_opened: { ...value.auto_opened, [target]: true },
  };
}

/** Closes the region; with `kind` (and `panel`) only when that surface is the open one. */
export function closedRightRegion(
  value: SessionRightRegion,
  kind?: RightRegionKind,
  panel?: string
): SessionRightRegion {
  if (value.kind === "none") return value;
  if (kind && value.kind !== kind) return value;
  if (kind === "extension" && panel && value.panel !== panel) return value;
  return { ...value, kind: "none" };
}

export function rightRegionShows(
  value: SessionRightRegion,
  kind: RightRegionKind,
  panel?: string
): boolean {
  if (value.kind !== kind) return false;
  return kind !== "extension" || !panel || value.panel === panel;
}

export function toggledRightRegion(
  value: SessionRightRegion,
  kind: RightRegionKind,
  panel?: string
): SessionRightRegion {
  return rightRegionShows(value, kind, panel)
    ? closedRightRegion(value, kind, panel)
    : openedRightRegion(value, kind, panel);
}

/**
 * A panel whose badge asks to open once (`open_once`) opens by itself one time per session. It
 * opens only into an empty region, so it never replaces Review or the Inspector, and it never
 * opens again after the operator closes it.
 */
export function autoOpenedRightRegion(
  value: SessionRightRegion,
  panel: string
): SessionRightRegion {
  if (!panel || value.auto_opened[panel] || value.kind !== "none") return value;
  return {
    ...value,
    kind: "extension",
    panel,
    auto_opened: { ...value.auto_opened, [panel]: true },
  };
}

/** Records a width: Review's without `panel`, else that extension panel's. */
export function resizedRightRegion(
  value: SessionRightRegion,
  size: string,
  panel?: string
): SessionRightRegion {
  if (!percentSize(size)) return value;
  if (!panel) return { ...value, sizes: { ...value.sizes, review: size } };
  return {
    ...value,
    sizes: { ...value.sizes, extension: { ...value.sizes.extension, [panel]: size } },
  };
}

/** Records the Companion panel's resized width as a percentage of the session window. */
export function resizedCompanionRightRegion(
  value: SessionRightRegion,
  size: string
): SessionRightRegion {
  if (!percentSize(size)) return value;
  return { ...value, sizes: { ...value.sizes, companion: size } };
}

/** A patch value of `undefined` removes that preference (the daemon default applies again). */
export type RightRegionReviewPatch = Omit<RightRegionReviewPreference, "changesTree"> & {
  changesTree?: boolean;
};

export function patchedReviewPreference(
  value: SessionRightRegion,
  patch: RightRegionReviewPatch
): SessionRightRegion {
  const merged: Record<string, unknown> = { ...value.review, ...patch };
  return { ...value, review: normalizedReviewPreference(merged) };
}

export function tabSelectedRightRegion(
  value: SessionRightRegion,
  panel: string,
  tab: string
): SessionRightRegion {
  if (!panel || !tab || value.tabs[panel] === tab) return value;
  return { ...value, tabs: { ...value.tabs, [panel]: tab } };
}

/**
 * The extension panel that `session.panel.toggle` acts on (ADR-011 decision 7). An open extension
 * panel closes. Otherwise the last panel used in the session opens when it is still active, else
 * the first active panel in display order. No active panel: nothing to open.
 */
export function rightRegionToggleTarget(
  value: SessionRightRegion,
  activePanelIds: readonly string[]
): { action: "close" } | { action: "open"; panel: string } | null {
  if (value.kind === "extension") return { action: "close" };
  if (value.panel && activePanelIds.includes(value.panel)) {
    return { action: "open", panel: value.panel };
  }
  const first = activePanelIds[0];
  return first ? { action: "open", panel: first } : null;
}
