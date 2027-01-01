import type { SessionLabelCatalog } from "@/data/session-actions";
import { SESSION_SORTS, type SessionListOrder, type SessionSort } from "@/data/sessions";

import { DEFAULT_PROFILE } from "./session-profiles";

/** `status` is the grouping of the phone: Needs you, Working, and Recent. */
export const SESSION_GROUPINGS = ["none", "project", "profile", "status"] as const;
export const COMPUTER_LAYOUTS = ["together", "separate"] as const;
/** Where the list puts the always-on agents, as on the desktop. */
export const ALWAYS_ON_PLACEMENTS = ["inline", "strip", "drawer"] as const;
/** `groups` opens the groups and folds the threads, as "Expand groups" of the desktop does. */
export const FOLD_DEPTHS = ["groups", "expanded", "collapsed"] as const;

export type SessionGrouping = (typeof SESSION_GROUPINGS)[number];
export type ComputerLayout = (typeof COMPUTER_LAYOUTS)[number];
export type AlwaysOnPlacement = (typeof ALWAYS_ON_PLACEMENTS)[number];
export type FoldDepth = (typeof FOLD_DEPTHS)[number];

/** How the list shows the sessions. The phone keeps it, and the desktop has its own. */
export interface SessionView {
  sort: SessionSort;
  /** Key of the label group that sorts the list. It takes the place of `sort`. */
  labelSort: string | null;
  groupBy: SessionGrouping;
  /** Key of the label group that groups the list. It takes the place of `groupBy`. */
  labelGroup: string | null;
  computers: ComputerLayout;
  alwaysOn: AlwaysOnPlacement;
  folds: FoldDepth;
}

/** The defaults of the desktop list, with every thread folded. */
export const DEFAULT_VIEW: SessionView = {
  sort: "created",
  labelSort: null,
  groupBy: "project",
  labelGroup: null,
  computers: "separate",
  alwaysOn: "inline",
  folds: "groups",
};

function oneOf<Value extends string>(
  values: readonly Value[],
  saved: unknown,
  fallback: Value
): Value {
  return values.find(value => value === saved) ?? fallback;
}

const textOrNull = (saved: unknown) => (typeof saved === "string" && saved ? saved : null);

/** Reads a saved view. A value that this build does not know becomes the default. */
export function parseView(text: string | undefined): SessionView {
  let saved: unknown = null;
  try {
    saved = JSON.parse(text ?? "null");
  } catch {
    // An unreadable view is the same as no view. The next choice replaces it.
  }
  if (typeof saved !== "object" || saved === null) return DEFAULT_VIEW;
  const view = saved as Partial<Record<keyof SessionView, unknown>>;
  return {
    sort: oneOf(SESSION_SORTS, view.sort, DEFAULT_VIEW.sort),
    labelSort: textOrNull(view.labelSort),
    groupBy: oneOf(SESSION_GROUPINGS, view.groupBy, DEFAULT_VIEW.groupBy),
    labelGroup: textOrNull(view.labelGroup),
    computers: oneOf(COMPUTER_LAYOUTS, view.computers, DEFAULT_VIEW.computers),
    alwaysOn: oneOf(ALWAYS_ON_PLACEMENTS, view.alwaysOn, DEFAULT_VIEW.alwaysOn),
    folds: oneOf(FOLD_DEPTHS, view.folds, DEFAULT_VIEW.folds),
  };
}

type CatalogGroup = SessionLabelCatalog["groups"][number];

/** Names one label group on every computer. Each computer gives it another ID. */
export const labelGroupKey = ({ mode, name, name_key }: CatalogGroup) =>
  `${mode}:${name_key || name.toLowerCase()}`;

/** The ID of a label group on one computer. */
export const labelGroupIdOn = (
  catalog: SessionLabelCatalog | null | undefined,
  key: string
): string | undefined => catalog?.groups.find(group => labelGroupKey(group) === key)?.id;

/**
 * The order that one computer reads its pages in. A computer without the label group has nothing to
 * sort by it, so its sessions keep the second key of that order: the newest first. The catalog has
 * the groups of the default profile, and the computer refuses them for another profile or for all.
 */
export function listOrderOn(
  catalog: SessionLabelCatalog | null | undefined,
  { sort, labelSort }: Pick<SessionView, "sort" | "labelSort">,
  profile: string | null
): SessionListOrder {
  if (labelSort === null) return { sort };
  const labelGroupId = profile === DEFAULT_PROFILE ? labelGroupIdOn(catalog, labelSort) : undefined;
  return labelGroupId ? { labelGroupId } : { sort: "created" };
}
