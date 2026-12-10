// Suite: session list Filter
// Invariant: the Filter narrows the list on the server. Each facet maps to its `listSessions`
// parameters before the page cut and enters the query key, `is` is the default match, a chip
// without values filters nothing, and Project applies only to a list that spans projects. The
// archive and any filtered list read whole threads of ancestors, so a match keeps its parent.
// Owning layer: session query layer (lib). Canonical suite: this lib test.
import { describe, expect, it } from "vitest";

import { sessionKeys } from "../query-keys";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  computerFilterParams,
  computerReadFilters,
  effectiveSessionListFilters,
  sessionListAncestorParams,
  sessionListFacetParams,
  sessionListFilterChips,
  sessionListFilterCount,
  sessionListFiltering,
  sessionListFiltersFromChips,
  type SessionListFilterState,
} from "../session-list-filter";
import { normalizeSessionListFilters } from "../session-list-query";
import { sessionListGroupFiltersFor } from "../session-list-view-helpers";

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
});
