// Suite: session list Filter
// Invariant: the Filter narrows the list on the server. Each facet maps to its `listSessions`
// parameters before the page cut and enters the query key, `is` is the default match, a chip
// without values filters nothing, and Project applies only to a list that spans projects. The
// archive and any filtered list read whole threads of ancestors, so a match keeps its parent.
// Owning layer: session query layer (lib). Canonical suite: this lib test.
import { describe, expect, it } from "vitest";

import { sessionKeys } from "../query-keys";
import { buildSharedLabelFacets, compileLabelReadForSource } from "../session-labels-model";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../session-labels-view-state";
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  computerFilterParams,
  computerReadFilters,
  effectiveSessionListFilters,
  renderedAlwaysOnPlacement,
  sessionListAncestorParams,
  sessionListFacetParams,
  sessionListFilterChips,
  sessionListFilterCount,
  sessionListFiltering,
  sessionListFiltersFromChips,
  sessionListPlacementParams,
  sessionListPlacementSuspended,
  type SessionListFilterState,
} from "../session-list-filter";
import { normalizeSessionListFilters } from "../session-list-query";
import { hiddenProjectGroupKeys, sessionListGroupFiltersFor } from "../session-list-view-helpers";

const filters = (patch: Partial<SessionListFilterState>): SessionListFilterState => ({
  ...DEFAULT_SESSION_LIST_FILTERS,
  ...patch,
});

describe("session list Filter", () => {
  it("Should map each facet to its query parameters, sending only the is_not match", () => {
    expect(
      sessionListFacetParams(
        filters({
          type: { match: "is_not", values: ["child"] },
          agent: { match: "is", values: ["reviewer"] },
          model: { match: "is_not", values: ["codex/*", "claude/claude-opus-5-5"] },
          project: { match: "is", values: ["ws-alpha"] },
        })
      )
    ).toEqual({
      kind: ["child"],
      kind_match: "is_not",
      // A Type facet decides which kinds show, so the list's population defaults step aside.
      subagents: "include",
      exclude_instance_main: false,
      agents: ["reviewer"],
      model: ["codex/*", "claude/claude-opus-5-5"],
      model_match: "is_not",
      workspace_ids: ["ws-alpha"],
    });
  });

  // While Type applies, `kind` alone decides the population: "is not Child session" and the
  // three other kinds named one by one read the same sessions, Always-on included.
  it("Should let the Type facet alone decide the population for every match", () => {
    const positive = sessionListFacetParams(
      filters({ type: { match: "is", values: ["root", "subagent", "always_on"] } })
    );
    const negative = sessionListFacetParams(
      filters({ type: { match: "is_not", values: ["child"] } })
    );
    const population = { subagents: "include", exclude_instance_main: false };

    expect(positive).toEqual({ kind: ["root", "subagent", "always_on"], ...population });
    expect(negative).toEqual({ kind: ["child"], kind_match: "is_not", ...population });
    expect(sessionListFacetParams(DEFAULT_SESSION_LIST_FILTERS)).toEqual({});
  });

  it("Should filter nothing while a chip waits on its first value", () => {
    const pending = filters({ agent: { match: "is", values: [] } });

    expect(sessionListFacetParams(pending)).toEqual({});
    expect(sessionListFiltering(pending)).toBe(false);
    expect(sessionListFilterCount(pending)).toBe(0);
    // The control still shows the pending chip, so the operator can pick its value.
    expect(sessionListFiltersFromChips(sessionListFilterChips(pending)).agent).toEqual({
      match: "is",
      values: [],
    });
  });

  it("Should count Automation runs without treating it as a narrowing facet", () => {
    const automation = filters({ automation: true });

    expect(sessionListFilterCount(automation)).toBe(1);
    expect(sessionListFiltering(automation)).toBe(false);
    expect(sessionListFacetParams(automation)).toEqual({});
  });

  it("Should round-trip the stored Filter through the control's chips", () => {
    const stored = filters({
      type: { match: "is", values: ["subagent"] },
      model: { match: "is_not", values: ["codex/*"] },
      automation: true,
    });

    expect(sessionListFiltersFromChips(sessionListFilterChips(stored))).toEqual(stored);
  });

  it("Should keep Project out of a list that does not span projects or computers", () => {
    const stored = filters({
      project: { match: "is", values: ["ws-alpha"] },
      agent: { match: "is", values: ["reviewer"] },
    });

    expect(effectiveSessionListFilters(stored, { allProjects: false }).project).toBeNull();
    expect(effectiveSessionListFilters(stored, { allProjects: true })).toBe(stored);
    // Each computer names its projects with its own ids: only the local one reads Project.
    expect(computerFilterParams({ listFilters: stored }, false)).toEqual({ agents: ["reviewer"] });
    expect(computerFilterParams({ listFilters: stored }, true)).toEqual({
      agents: ["reviewer"],
      workspace_ids: ["ws-alpha"],
    });
    const remote = computerReadFilters({ q: "x", workspace_ids: ["ws-alpha"] }, false);
    expect(remote).toEqual({ q: "x" });
  });

  const THREAD = { include_ancestors: true, ancestor_scope: "thread" };
  it.each([
    { shelf: "archive", filtering: false, expected: THREAD },
    { shelf: "active", filtering: true, expected: THREAD },
    { shelf: "later", filtering: true, expected: THREAD },
    { shelf: "active", filtering: false, expected: { include_ancestors: true } },
    { shelf: "later", filtering: false, expected: {} },
    // The Pinned shelf lists its pins alone, with no thread around them.
    { shelf: "pinned", filtering: true, expected: {} },
    // The Always-on shelf lists main sessions flat; a filtered one still reads what holds them.
    { shelf: "always_on", filtering: false, expected: {} },
    { shelf: "always_on", filtering: true, expected: { include_ancestors: true } },
  ] as const)(
    "Should read ancestors for the $shelf shelf (filtering: $filtering)",
    ({ shelf, filtering, expected }) => {
      expect(sessionListAncestorParams(shelf, filtering)).toEqual(expected);
    }
  );

  it("Should give two Filters two query keys and sort equal facets into one key", () => {
    const one = normalizeSessionListFilters({
      model: ["codex/*", "claude/claude-opus-5-5"],
      model_match: "is_not",
    });
    const same = normalizeSessionListFilters({
      model: ["claude/claude-opus-5-5", "codex/*", "codex/*"],
      model_match: "is_not",
    });
    const other = normalizeSessionListFilters({ model: ["codex/*"], model_match: "is" });

    expect(sessionKeys.list(one)).toEqual(sessionKeys.list(same));
    expect(sessionKeys.list(one)).not.toEqual(sessionKeys.list(other));
    expect(other).not.toHaveProperty("model_match");
    expect(normalizeSessionListFilters({ ancestor_scope: "thread" })).not.toHaveProperty(
      "ancestor_scope"
    );
  });

  it("Should carry a group's facets and thread ancestors into its read", () => {
    const group = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      filters({ type: { match: "is", values: ["root", "always_on"] }, automation: true })
    );

    expect(group).toMatchObject({
      include_ancestors: true,
      ancestor_scope: "thread",
      kind: ["root", "always_on"],
      subagents: "include",
      // The Type facet overrides the shelf's default that hides always-on main sessions.
      exclude_instance_main: false,
    });
    expect(group).not.toHaveProperty("exclude_automation");
  });

  // UT-002: Permutations of Web/API and Release yield the same stable selectors; removing Release
  // preserves the other set; missing-value choice cannot emit a contradictory positive set;
  // independent List filters stay intact across a board switch.
  it("Should compile stable label filter selectors, drop contradictions, and keep List filters independent across board switches (UT-002)", () => {
    const source: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c4",
      status: "ok",
      canManage: true,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "g-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
      ],
      labels: [
        {
          id: "l-web",
          name: "Web",
          name_key: "web",
          color: "#3B82F6",
          group_id: "g-area",
          position: 0,
          archived: false,
        },
        {
          id: "l-api",
          name: "API",
          name_key: "api",
          color: "#06B6D4",
          group_id: "g-area",
          position: 1,
          archived: false,
        },
        {
          id: "l-rel",
          name: "Release",
          name_key: "release",
          color: "#22C55E",
          group_id: null,
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
    };
    const facets = buildSharedLabelFacets([source]);
    const ref = (id: string) => ({ computerId: "local" as const, profileId: "default", id });

    const permA = compileLabelReadForSource({
      view: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [ref("l-web"), ref("l-api"), ref("l-rel")],
      },
      facets,
      source,
      mode: "list",
      useCommonSortOrder: false,
    });
    const permB = compileLabelReadForSource({
      view: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [ref("l-rel"), ref("l-api"), ref("l-web")],
      },
      facets,
      source,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(sessionKeys.list(normalizeSessionListFilters(permA.params))).toEqual(
      sessionKeys.list(normalizeSessionListFilters(permB.params))
    );
    expect(permA.params.label).toEqual(["l-api", "l-rel", "l-web"]);
    expect(permA.params.label_view).toBe("threads");

    const withoutRelease = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [ref("l-web"), ref("l-api")] },
      facets,
      source,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(withoutRelease.params.label).toEqual(["l-api", "l-web"]);

    const missingOnly = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: true },
      facets,
      source,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(missingOnly.params.unlabeled).toBe(true);
    expect(missingOnly.params.label).toBeUndefined();

    // Switching to board mode preserves List-only filters while using board label_view semantics.
    const listOnly = filters({ type: { match: "is", values: ["root"] }, automation: true });
    const boardRead = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [ref("l-web")] },
      facets,
      source,
      mode: "board",
      useCommonSortOrder: false,
    });
    expect(boardRead.params.label).toEqual(["l-web"]);
    expect(boardRead.params.label_view).toBe("rows");
    expect(sessionListFacetParams(listOnly)).toMatchObject({ kind: ["root"] });
  });

  // #2471 Key Decisions: one predicate suspends the placement, one helper names its parameters.
  describe("always-on placement parameters", () => {
    const active = { filters: DEFAULT_SESSION_LIST_FILTERS, search: "", shelf: "active" };
    const ref = (id: string) => ({ computerId: "local" as const, profileId: "default", id });

    it("UT-036: Should exclude instance threads for strip and drawer only while nothing narrows the list", () => {
      expect(sessionListPlacementParams("drawer", false)).toEqual({ instance_threads: "exclude" });
      expect(sessionListPlacementParams("strip", false)).toEqual({ instance_threads: "exclude" });
      expect(sessionListPlacementParams("inline", false)).toEqual({});
      expect(sessionListPlacementParams("drawer", true)).toEqual({});

      const typed = filters({ type: { match: "is", values: ["always_on"] } });
      expect(sessionListPlacementSuspended(active)).toBe(false);
      expect(sessionListPlacementSuspended({ ...active, filters: typed })).toBe(true);
      expect(sessionListPlacementSuspended({ ...active, search: "  docs " })).toBe(true);
      expect(sessionListPlacementSuspended({ ...active, search: "   " })).toBe(false);
      expect(sessionListPlacementSuspended({ ...active, shelf: "archive" })).toBe(true);
    });

    it("UT-038: Should suspend the placement for a label filter or label sections", () => {
      expect(
        sessionListPlacementSuspended({
          ...active,
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
        })
      ).toBe(false);
      expect(
        sessionListPlacementSuspended({
          ...active,
          labelView: {
            ...DEFAULT_SESSION_LABEL_VIEW_STATE,
            include: [ref("l-web")],
          },
        })
      ).toBe(true);
      expect(
        sessionListPlacementSuspended({
          ...active,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: true },
        })
      ).toBe(true);
      // Label sections have no group header to hold a drawer.
      expect(
        sessionListPlacementSuspended({
          ...active,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: ref("g-team") },
        })
      ).toBe(true);
    });

    it("UT-039: Should render inline where the daemon did not echo the exclude it was asked for", () => {
      const params = sessionListPlacementParams("drawer", false);
      expect(renderedAlwaysOnPlacement("drawer", params, "exclude")).toBe("drawer");
      // A daemon that predates `instance_threads` returns the agents' rows: they stay inline.
      expect(renderedAlwaysOnPlacement("drawer", params, undefined)).toBe("inline");
      expect(renderedAlwaysOnPlacement("strip", {}, "include")).toBe("inline");
    });

    it("UT-017/UT-037: Should keep instance_threads in the request and key, and in every computer read", () => {
      const excluded = normalizeSessionListFilters({ instance_threads: "exclude" });
      const only = normalizeSessionListFilters({ instance_threads: "only" });
      expect(excluded.instance_threads).toBe("exclude");
      expect(only.instance_threads).toBe("only");
      expect(normalizeSessionListFilters({ instance_threads: "include" })).toEqual(
        normalizeSessionListFilters({})
      );
      expect(sessionKeys.list(excluded)).not.toEqual(sessionKeys.list(only));
      expect(sessionKeys.list(excluded)).not.toEqual(
        sessionKeys.list(normalizeSessionListFilters({}))
      );

      const placementParams = sessionListPlacementParams("drawer", false);
      const view = { listFilters: DEFAULT_SESSION_LIST_FILTERS, placementParams };
      expect(computerFilterParams(view, true)).toEqual({ instance_threads: "exclude" });
      expect(computerFilterParams(view, false)).toEqual({ instance_threads: "exclude" });
      expect(computerFilterParams({ listFilters: DEFAULT_SESSION_LIST_FILTERS }, false)).toEqual(
        {}
      );
    });
  });
});

// Invariant (#2471): a collapsed project folder hides its groups under the fold key its header
// uses, so a remote computer's folder folds on its computer-qualified key, never the bare id.
describe("hiddenProjectGroupKeys", () => {
  const tree = {
    folders: [{ folder: { id: "fold-1" }, groups: [{ key: "project:ws-alpha" }] }],
    root: [],
  } as never;

  it("Should hide a local folder's groups under its bare id", () => {
    expect(hiddenProjectGroupKeys(tree, new Set(["fold-1"]))).toEqual(["project:ws-alpha"]);
  });

  it("Should hide a remote folder's groups only under its computer-qualified key", () => {
    expect(hiddenProjectGroupKeys(tree, new Set(["fold-1"]), "cmp_devbox")).toEqual([]);
    expect(
      hiddenProjectGroupKeys(tree, new Set(["folder:cmp_devbox:fold-1"]), "cmp_devbox")
    ).toEqual(["project:ws-alpha"]);
  });
});
