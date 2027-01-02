import type { SessionListFilters } from "../types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import type { SessionLabelViewState } from "./session-labels-types";
import type { SessionListAlwaysOnPlacement } from "./session-list-preferences";

/**
 * The session list's Filter (one window's choice): value facets narrow the list, and the
 * "Automation runs" toggle facet widens it. Facets combine with AND, the values inside one facet
 * with OR. The server filters, counts and pages every facet: the list never filters a page.
 */
export type SessionListFacetKey = "type" | "agent" | "model" | "project";

/** `is` keeps the matching sessions, `is_not` drops them. */
export type SessionListFacetMatch = "is" | "is_not";

export interface SessionListFacet {
  match: SessionListFacetMatch;
  /** Empty only while its chip waits for a first value: such a facet filters nothing. */
  values: string[];
}

export interface SessionListFilterState {
  type: SessionListFacet | null;
  agent: SessionListFacet | null;
  /** `provider/model` for one model, `provider/*` for any model of a provider. */
  model: SessionListFacet | null;
  /** Workspace ids. Applies only where the list spans projects (All projects). */
  project: SessionListFacet | null;
  /** "Automation runs": sessions an automation job or trigger started join the list (#1355). */
  automation: boolean;
}

export const SESSION_LIST_FACET_KEYS = [
  "type",
  "agent",
  "model",
  "project",
] as const satisfies readonly SessionListFacetKey[];

/** The Type facet's values, as the wire `kind` parameter names them. */
export const SESSION_LIST_KINDS = ["root", "child", "subagent", "always_on"] as const;
export type SessionListKind = (typeof SESSION_LIST_KINDS)[number];

export const DEFAULT_SESSION_LIST_FILTERS: SessionListFilterState = {
  type: null,
  agent: null,
  model: null,
  project: null,
  automation: false,
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const SESSION_LIST_KIND_SET: ReadonlySet<string> = new Set(SESSION_LIST_KINDS);

function normalizedFacet(
  value: unknown,
  allowed: ReadonlySet<string> | undefined,
  keepEmpty: boolean
): SessionListFacet | null {
  if (!isRecord(value) || !Array.isArray(value.values)) return null;
  const values = [
    ...new Set(
      value.values.filter(
        (item): item is string =>
          typeof item === "string" &&
          item.trim() !== "" &&
          (allowed === undefined || allowed.has(item))
      )
    ),
  ];
  if (values.length === 0 && !keepEmpty) return null;
  return { match: value.match === "is_not" ? "is_not" : "is", values };
}

/** A facet with values: one still waiting for its first value filters nothing. */
function isActiveFacet(facet: SessionListFacet | null): facet is SessionListFacet {
  return facet !== null && facet.values.length > 0;
}

/**
 * Reads a stored Filter. Blobs written before the Filter kept only `showAutomation`, the
 * "Show automation runs" checkbox: it becomes the "Automation runs" facet, so nothing is lost.
 */
export function normalizedSessionListFilters(
  value: unknown,
  legacyShowAutomation?: unknown,
  options: { keepEmpty?: boolean } = {}
): SessionListFilterState {
  const keepEmpty = options.keepEmpty === true;
  if (!isRecord(value)) {
    return legacyShowAutomation === true
      ? { ...DEFAULT_SESSION_LIST_FILTERS, automation: true }
      : DEFAULT_SESSION_LIST_FILTERS;
  }
  return {
    type: normalizedFacet(value.type, SESSION_LIST_KIND_SET, keepEmpty),
    agent: normalizedFacet(value.agent, undefined, keepEmpty),
    model: normalizedFacet(value.model, undefined, keepEmpty),
    project: normalizedFacet(value.project, undefined, keepEmpty),
    automation: value.automation === true,
  };
}

/** The facets that apply where the list is: Project needs a list that spans projects. */
export function effectiveSessionListFilters(
  filters: SessionListFilterState,
  options: { allProjects: boolean }
): SessionListFilterState {
  if (options.allProjects || filters.project === null) return filters;
  return { ...filters, project: null };
}

/** A value facet narrows the list: its context threads open, and empty means "no match". */
export function sessionListFiltering(filters: SessionListFilterState): boolean {
  return SESSION_LIST_FACET_KEYS.some(key => isActiveFacet(filters[key]));
}

/** What the toolbar trigger counts: every facet set, the Automation runs toggle included. */
export function sessionListFilterCount(filters: SessionListFilterState): number {
  return (
    SESSION_LIST_FACET_KEYS.filter(key => isActiveFacet(filters[key])).length +
    (filters.automation ? 1 : 0)
  );
}

/**
 * The query parameters of the value facets (wire contract of `listSessions`). While a Type facet
 * applies, its `kind` predicate alone decides the population: the list's defaults that leave out
 * subagents and always-on main sessions step aside, whatever the match.
 */
export function sessionListFacetParams(filters: SessionListFilterState): SessionListFilters {
  const params: SessionListFilters = {};
  const { type, agent, model, project } = filters;
  if (isActiveFacet(type)) {
    params.kind = type.values as SessionListKind[];
    if (type.match === "is_not") params.kind_match = "is_not";
    params.subagents = "include";
    params.exclude_instance_main = false;
  }
  if (isActiveFacet(agent)) {
    params.agents = agent.values;
    if (agent.match === "is_not") params.agents_match = "is_not";
  }
  if (isActiveFacet(model)) {
    params.model = model.values;
    if (model.match === "is_not") params.model_match = "is_not";
  }
  if (isActiveFacet(project)) {
    params.workspace_ids = project.values;
    if (project.match === "is_not") params.workspace_match = "is_not";
  }
  return params;
}

/**
 * Where a list reads its rows' ancestors whatever their own state: the archive (an archived
 * child of a running session nests under it) and any filtered list (a parent that does not match
 * holds its matches). Ancestors never change the total or the cursor.
 */
export function sessionListAncestorParams(
  shelf: "active" | "archive" | "later" | "pinned" | "always_on",
  filtering: boolean
): SessionListFilters {
  // BR-10: the Always-on shelf lists each agent as its own row, so an ancestor has nowhere to
  // nest and would list as a stray row; a filtered shelf reads none either.
  if (shelf === "always_on") return {};
  if (shelf === "archive" || (filtering && shelf !== "pinned")) {
    return { include_ancestors: true, ancestor_scope: "thread" };
  }
  return shelf === "active" ? { include_ancestors: true } : {};
}

/**
 * BR-8: a Filter facet, a label filter or search text turns the list into a results view, where
 * matches render inline with their hierarchy whatever the always-on placement. Only the active
 * shelf places agents; the other shelves list their rows as they always have.
 */
export function sessionListPlacementSuspended(input: {
  filters: SessionListFilterState;
  search: string;
  labelView?: SessionLabelViewState;
  shelf: string;
}): boolean {
  return (
    input.shelf !== "active" ||
    sessionListFiltering(input.filters) ||
    input.search.trim() !== "" ||
    (input.labelView !== undefined &&
      // Label sections have no group header to hold a drawer, so they list agents inline too.
      (hasActiveLabelFilters(input.labelView) || input.labelView.groupBy !== null))
  );
}

/**
 * The catalog parameters of an always-on placement: a strip or drawer takes whole instance
 * threads out of the rows (and their facets, so totals equal rendered rows); Inline and a
 * suspended placement read the list as before.
 */
export function sessionListPlacementParams(
  placement: SessionListAlwaysOnPlacement,
  suspended: boolean
): Pick<SessionListFilters, "instance_threads"> {
  return (placement === "strip" || placement === "drawer") && !suspended
    ? { instance_threads: "exclude" }
    : {};
}

/**
 * The placement a list renders. A strip or drawer needs the daemon to have taken the threads
 * out: a daemon that predates `instance_threads` does not echo it and still returns the agents'
 * rows, so that list renders them Inline (mixed-version fallback). Until the echo arrives,
 * nothing about the agents renders but their rows.
 */
export function renderedAlwaysOnPlacement(
  placement: SessionListAlwaysOnPlacement,
  params: Pick<SessionListFilters, "instance_threads">,
  echo: SessionListFilters["instance_threads"] | undefined
): SessionListAlwaysOnPlacement {
  return params.instance_threads === "exclude" && echo === "exclude" ? placement : "inline";
}

/**
 * One computer's read of the list's filters. The Project facet names local workspace ids, so only
 * the local computer reads it: a remote computer reads every other facet. Pages, counts and pins
 * of every computer layout share this rule.
 */
export function computerReadFilters(
  filters: SessionListFilters,
  isLocal: boolean
): SessionListFilters {
  if (isLocal || (filters.workspace_ids === undefined && filters.workspace_match === undefined)) {
    return filters;
  }
  const { workspace_ids: _ids, workspace_match: _match, ...rest } = filters;
  return rest;
}

/** The facet parameters of one computer's read (`computerReadFilters`). */
export function computerFilterParams(
  view: {
    listFilters: SessionListFilterState;
    placementParams?: Pick<SessionListFilters, "instance_threads">;
  },
  isLocal: boolean
): SessionListFilters {
  return {
    ...computerReadFilters(sessionListFacetParams(view.listFilters), isLocal),
    ...view.placementParams,
  };
}

/** The Filter control's operators: `is` and `is not` over any of the chosen values. */
export const SESSION_LIST_FILTER_OPERATORS = {
  is: "is_any_of",
  is_not: "is_not_any_of",
} as const satisfies Record<SessionListFacetMatch, string>;

/** The Filter control's chip: one per facet (`allowMultiple={false}`). */
export interface SessionListFilterChip {
  id: string;
  field: string;
  operator: string;
  values: unknown[];
}

const AUTOMATION_FIELD = "automation";

/** The stored Filter as the control's chips, in facet order, Automation runs last. */
export function sessionListFilterChips(filters: SessionListFilterState): SessionListFilterChip[] {
  const chips: SessionListFilterChip[] = SESSION_LIST_FACET_KEYS.flatMap(key => {
    const facet = filters[key];
    if (!facet) return [];
    return [
      {
        id: `session-filter-${key}`,
        field: key,
        operator: SESSION_LIST_FILTER_OPERATORS[facet.match],
        values: [...facet.values],
      },
    ];
  });
  if (filters.automation) {
    chips.push({
      id: `session-filter-${AUTOMATION_FIELD}`,
      field: AUTOMATION_FIELD,
      operator: SESSION_LIST_FILTER_OPERATORS.is,
      values: [true],
    });
  }
  return chips;
}

/**
 * The control's chips as the stored Filter. A chip still waiting for its first value stays, so
 * the control keeps it open, but it filters nothing until it holds one.
 */
export function sessionListFiltersFromChips(
  chips: readonly SessionListFilterChip[]
): SessionListFilterState {
  const facet = (key: SessionListFacetKey) => {
    const chip = chips.find(item => item.field === key);
    if (!chip) return null;
    const match = chip.operator === SESSION_LIST_FILTER_OPERATORS.is_not ? "is_not" : "is";
    return normalizedSessionListFilters({ [key]: { match, values: chip.values } }, undefined, {
      keepEmpty: true,
    })[key];
  };
  return {
    type: facet("type"),
    agent: facet("agent"),
    model: facet("model"),
    project: facet("project"),
    automation: chips.some(chip => chip.field === AUTOMATION_FIELD),
  };
}
