// Suite: Together List label bucket resolution & scoping helpers (UT-009)
// Invariant: Together label grouping merges shared active values in local-first + remote-registry
//            order, sums exact server bucket totals across profiles, folds missing-axis sources
//            solely into `No {group}`, preserves used archived buckets with source identity before
//            `No {group}`, hides empty List sections without inflating live totals from offline cache,
//            and enforces exact per-profile & matched-workspace boundaries without `all_profiles`.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { buildSharedLabelFacets, sourceCatalogKey } from "../session-labels-model";
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import {
  formatTogetherBucketAriaLabel,
  resolveTogetherLabelBuckets,
  stripSingleSourceLabelParams,
  togetherBucketEffectiveTotal,
  togetherLabelScopedFilters,
} from "../session-list-together-label-sections";

function makeSource(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  const isLocal = overrides.key === LOCAL_COMPUTER_ID;
  return {
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({ id: overrides.key, name: overrides.name, status: "connected" }),
    read: "ok",
    detail: isLocal ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 0,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: () => undefined,
    ...overrides,
  };
}

const LOCAL_CATALOG: SessionLabelSourceCatalog = {
  computerId: LOCAL_COMPUTER_ID,
  computerName: "This computer",
  profileId: "default",
  profileName: "default",
  revision: "c3",
  status: "ok",
  canManage: true,
  groups: [{ id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
    {
      id: "ll-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      group_id: "lg-prio",
      position: 0,
      archived: false,
    },
    {
      id: "ll-high",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "lg-prio",
      position: 1,
      archived: false,
    },
    {
      id: "ll-normal",
      name: "Normal",
      name_key: "normal",
      color: "#3B82F6",
      group_id: "lg-prio",
      position: 2,
      archived: false,
    },
  ],
};

const OMARCHY_CATALOG: SessionLabelSourceCatalog = {
  computerId: "cmp_omarchy",
  computerName: "omarchy",
  profileId: "default",
  profileName: "default",
  revision: "c7",
  status: "ok",
  canManage: true,
  groups: [{ id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
    {
      id: "ol-high",
      name: "High",
      name_key: "high",
      color: "#F59E0B",
      group_id: "og-prio",
      position: 0,
      archived: false,
    },
    {
      id: "ol-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EC4899",
      group_id: "og-prio",
      position: 1,
      archived: false,
    },
    {
      id: "ol-low",
      name: "Low",
      name_key: "low",
      color: "#64748B",
      group_id: "og-prio",
      position: 2,
      archived: false,
    },
  ],
};

describe("Together List label section helpers (UT-009)", () => {
  it("Should merge opposing-order active buckets, append used archived buckets in source order, sum missing-axis sources into No Priority, and hide empty List sections", () => {
    const facets = buildSharedLabelFacets([LOCAL_CATALOG, OMARCHY_CATALOG]);
    const prioFacet = facets.find(facet => facet.group?.name_key === "priority")!;

    const sections = resolveTogetherLabelBuckets({
      facet: prioFacet,
      multiSource: true,
      sources: [
        {
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 1 },
            { label_id: null, total: 1 },
          ],
        },
        {
          computerId: "cmp_omarchy",
          computerName: "omarchy",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ol-urgent", total: 3 },
            { label_id: "ol-high", total: 0 },
            { label_id: "ol-low", total: 2 },
            {
              label_id: "ol-legacy",
              total: 1,
              archived_label: {
                id: "ol-legacy",
                name: "P0 Legacy",
                name_key: "p0 legacy",
                color: "#991B1B",
                group_id: "og-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 0 },
          ],
        },
        {
          // Third profile/computer without Priority contributes solely to No Priority.
          computerId: "cmp_plain",
          computerName: "plain-box",
          profileId: "work",
          profileName: "work",
          hasGroup: false,
          missingAxisTotal: 4,
        },
      ],
    });

    // High (total 0 on both) is hidden; order is Urgent -> Normal -> Low -> P0 Legacy (Archived) -> No Priority.
    expect(sections.map(s => [s.name, s.total, s.archived, s.isMissing])).toEqual([
      ["Urgent", 5, false, false],
      ["Normal", 1, false, false],
      ["Low", 2, false, false],
      ["P0 Legacy", 1, true, false],
      ["No Priority", 5, false, true],
    ]);

    // Shared Urgent maps to each source's own ID and takes the first participating definition's color.
    const urgent = sections[0]!;
    expect(urgent.color).toBe("#EF4444");
    expect(urgent.labelIdBySource.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "default"))).toBe(
      "ll-urgent"
    );
    expect(urgent.labelIdBySource.get(sourceCatalogKey("cmp_omarchy", "default"))).toBe(
      "ol-urgent"
    );
    expect(urgent.labelIdBySource.get(sourceCatalogKey("cmp_plain", "work"))).toBeUndefined();

    // Archived bucket keeps source identity and source qualification.
    const legacy = sections[3]!;
    expect(legacy.sourceQualification).toBe("omarchy");
    expect(legacy.labelIdBySource.get(sourceCatalogKey("cmp_omarchy", "default"))).toBe(
      "ol-legacy"
    );
    expect(legacy.labelIdBySource.size).toBe(1);
  });

  it("Should show a section that has offline cached matches without inflating its live total", () => {
    const facets = buildSharedLabelFacets([LOCAL_CATALOG, OMARCHY_CATALOG]);
    const prioFacet = facets.find(facet => facet.group?.name_key === "priority")!;
    const lowChoice = prioFacet.options.find(opt => opt.label.name === "Low")!;
    const lowKey = `${lowChoice.anchor.computerId}:${lowChoice.anchor.profileId}:${lowChoice.anchor.id}`;

    const sections = resolveTogetherLabelBuckets({
      facet: prioFacet,
      multiSource: true,
      sources: [
        {
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [{ label_id: "ll-urgent", total: 1 }],
        },
      ],
      offlineBucketCounts: new Map([[lowKey, 2]]),
    });

    expect(sections.map(s => [s.name, s.total, s.offlineMatchCount])).toEqual([
      ["Urgent", 1, 0],
      ["Low", 0, 2],
    ]);
  });

  it("Should exclude ineligible source keys from labelIdBySource for both named and No-group buckets", () => {
    const plainCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "work",
      profileName: "work",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };
    const facets = buildSharedLabelFacets([LOCAL_CATALOG, OMARCHY_CATALOG, plainCatalog]);
    const prioFacet = facets.find(facet => facet.group?.name_key === "priority")!;
    const localKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const omarchyKey = sourceCatalogKey("cmp_omarchy", "default");
    const plainKey = sourceCatalogKey("cmp_plain", "work");

    const sections = resolveTogetherLabelBuckets({
      facet: prioFacet,
      multiSource: true,
      eligibleSourceKeys: new Set([localKey, plainKey]),
      sources: [
        {
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: null, total: 1 },
          ],
        },
        {
          computerId: "cmp_plain",
          computerName: "plain-box",
          profileId: "work",
          profileName: "work",
          hasGroup: false,
          buckets: [],
          missingAxisTotal: 2,
        },
      ],
    });

    const urgent = sections.find(s => s.name === "Urgent")!;
    const none = sections.find(s => s.isMissing)!;
    expect(urgent.labelIdBySource.get(localKey)).toBe("ll-urgent");
    expect(urgent.labelIdBySource.has(omarchyKey)).toBe(false);
    expect(none.labelIdBySource.get(localKey)).toBeNull();
    expect(none.labelIdBySource.get(plainKey)).toBeNull();
    expect(none.labelIdBySource.has(omarchyKey)).toBe(false);
  });

  it("Should track per-source totals and compute exact partial effective totals and aria-labels when a section profile becomes unavailable", () => {
    const plainCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_plain",
      computerName: "plain-box",
      profileId: "work",
      profileName: "work",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };
    const facets = buildSharedLabelFacets([LOCAL_CATALOG, OMARCHY_CATALOG, plainCatalog]);
    const prioFacet = facets.find(facet => facet.group?.name_key === "priority")!;
    const localKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const omarchyKey = sourceCatalogKey("cmp_omarchy", "default");
    const plainKey = sourceCatalogKey("cmp_plain", "work");

    const sections = resolveTogetherLabelBuckets({
      facet: prioFacet,
      multiSource: true,
      sources: [
        {
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: null, total: 1 },
          ],
        },
        {
          computerId: "cmp_omarchy",
          computerName: "omarchy",
          profileId: "default",
          profileName: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ol-urgent", total: 3 },
            { label_id: null, total: 2 },
          ],
        },
        {
          computerId: "cmp_plain",
          computerName: "plain-box",
          profileId: "work",
          profileName: "work",
          hasGroup: false,
          missingAxisTotal: 4,
        },
      ],
    });

    const urgent = sections.find(s => s.name === "Urgent")!;
    const none = sections.find(s => s.isMissing)!;
    expect(urgent.total).toBe(5);
    expect(urgent.totalBySource.get(localKey)).toBe(2);
    expect(urgent.totalBySource.get(omarchyKey)).toBe(3);
    expect(togetherBucketEffectiveTotal(urgent, new Set([omarchyKey]))).toBe(2);
    expect(formatTogetherBucketAriaLabel(urgent, prioFacet, true, 2)).toBe("Urgent, 2");

    expect(none.total).toBe(7);
    expect(none.totalBySource.get(localKey)).toBe(1);
    expect(none.totalBySource.get(omarchyKey)).toBe(2);
    expect(none.totalBySource.get(plainKey)).toBe(4);
    expect(togetherBucketEffectiveTotal(none, new Set([plainKey]))).toBe(3);
    expect(formatTogetherBucketAriaLabel(none, prioFacet, true, 3)).toBe("No Priority, 3");
  });

  it("Should scope remote project queries to matchedWorkspaceIds, flag emptyRemoteMatch, and never set all_profiles", () => {
    const base = stripSingleSourceLabelParams({
      pinned: "exclude",
      q: "deploy",
      label: ["ll-urgent"],
      label_group_by: "lg-prio",
      label_catalog_revision: "c3",
    });
    expect(base).toEqual({ pinned: "exclude", q: "deploy" });

    const unmatchedRemote = makeSource({
      key: "cmp_omarchy",
      name: "omarchy",
      matchedWorkspaceIds: [],
    });
    const unmatched = togetherLabelScopedFilters(
      unmatchedRemote,
      { kind: "project", workspaceId: "ws_local" },
      base,
      "default"
    );
    expect(unmatched.emptyRemoteMatch).toBe(true);
    expect(unmatched.filters.all_profiles).toBeUndefined();
    expect(unmatched.filters.profile).toBe("default");

    const matchedRemote = makeSource({
      key: "cmp_omarchy",
      name: "omarchy",
      matchedWorkspaceIds: ["ws_r1"],
    });
    const matched = togetherLabelScopedFilters(
      matchedRemote,
      { kind: "project", workspaceId: "ws_local" },
      base,
      "work"
    );
    expect(matched.emptyRemoteMatch).toBe(false);
    expect(matched.filters.workspace_ids).toEqual(["ws_r1"]);
    expect(matched.filters.all_profiles).toBeUndefined();
    expect(matched.filters.profile).toBe("work");
  });
});
