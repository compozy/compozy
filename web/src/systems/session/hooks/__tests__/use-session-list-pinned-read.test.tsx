// Suite: the Pinned read and the per-computer list reads on the Pinned shelf (#2136).
// Invariant (#2136): the Pinned read (the active list's Pinned section, the Pinned shelf and the
// Pinned toggle's count) lists only pins the daemon holds in the active population, so a pin that
// is archived or moved to Later leaves it on the same catalog invalidation the archive and Later
// mutations run, and comes back in its pin position on return, without a reload.
// Owning layer: hooks (systems/session/hooks).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { translateLabelFiltersForTarget } from "../../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import { invalidateSessionMutationQueries } from "../../lib/session-query-invalidation";
import { sessionListGroupFiltersFor } from "../../lib/session-list-view-helpers";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useComputerSectionSearch } from "../use-computer-section-search";
import { useMultiComputerPinned } from "../use-multi-computer-pinned";
import { useSessionListPinnedRead } from "../use-session-list-pinned-read";
import { useSessionListTogetherFlatPages } from "../use-session-list-together-flat-pages";
import { DEFAULT_SESSION_LIST_FILTERS } from "../../lib/session-list-filter";

const WORKSPACE = "ws_launch_hq";

const pin = (id: string, position: number): SessionPayload => ({
  ...primarySessionFixture,
  id,
  name: id,
  workspace_id: WORKSPACE,
  archived_at: null,
  pinned_at: `2026-11-18T0${position}:00:00Z`,
});

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

describe("useSessionListPinnedRead", () => {
  /** What the daemon serves for `pinned=only`: the pins of the active population, in pin order. */
  let served: SessionPayload[];

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async () =>
        ({
          sessions: served,
          page: { has_more: false, next_cursor: "", limit: 100 },
        }) as never
    );
  });

  function renderPinnedRead(shelf: SessionListShelf) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = renderHook(
      () =>
        useSessionListPinnedRead({
          scope: { kind: "project", workspaceId: WORKSPACE },
          pair: null,
          groupFilters: sessionListGroupFiltersFor(
            "",
            undefined,
            shelf,
            DEFAULT_SESSION_LIST_FILTERS
          ),
          enabled: true,
          shelf,
          pending: false,
          lens: { profile: "default" },
        }),
      { wrapper: wrap(client) }
    );
    return { client, ...view };
  }

  it.each<SessionListShelf>(["active", "pinned"])(
    "Should drop an archived or parked pin and return it in its position on the %s shelf",
    async shelf => {
      const [first, second, third] = [pin("first", 1), pin("second", 2), pin("third", 3)];
      served = [first, second, third];
      const { client, result } = renderPinnedRead(shelf);
      await waitFor(() =>
        expect(result.current?.sessions.map(session => session.id)).toEqual([
          "first",
          "second",
          "third",
        ])
      );
      // The read asks for the active population: the daemon leaves archived and parked rows out.
      const query = vi.mocked(fetchSessionCatalogPage).mock.calls.at(-1)![0]!;
      expect(query).toMatchObject({ pinned: "only", sort: "pinned" });
      expect(query.archive).toBeUndefined();
      expect(query.later).toBeUndefined();

      // Archive (or Move to Later): the mutation's catalog invalidation rereads the pins.
      served = [first, third];
      await act(() => invalidateSessionMutationQueries(client, WORKSPACE, second.id));
      await waitFor(() =>
        expect(result.current?.sessions.map(session => session.id)).toEqual(["first", "third"])
      );

      // Unarchive (or Back from Later): the pin returns where it was.
      served = [first, second, third];
      await act(() => invalidateSessionMutationQueries(client, WORKSPACE, second.id));
      await waitFor(() =>
        expect(result.current?.sessions.map(session => session.id)).toEqual([
          "first",
          "second",
          "third",
        ])
      );
    }
  );

  it.each<SessionListShelf>(["archive", "later"])("Should not read pins on the %s shelf", shelf => {
    served = [pin("first", 1)];
    const { result } = renderPinnedRead(shelf);
    expect(result.current).toBeUndefined();
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
  });
});

// Invariant (#2136): the Pinned shelf lists the pins alone, so no computer's rows are read for
// it: neither the Together list's per-computer pages nor a Separate section's search probe.
describe("Per-computer list reads on the Pinned shelf", () => {
  const local: ComputerSessionsSource = {
    key: LOCAL_COMPUTER_ID,
    isLocal: true,
    name: "MacBook Pro",
    computer: LOCAL_COMPUTER,
    read: "ok",
    detail: "This computer",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 1,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [{ id: WORKSPACE, name: "compozy" } as never],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
  };
  const devbox: ComputerSessionsSource = {
    ...local,
    key: "cmp_devbox",
    isLocal: false,
    name: "devbox",
    computer: makeComputerFixture({ id: "cmp_devbox", name: "devbox", status: "connected" }),
  };

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue({
      sessions: [],
      page: { has_more: false, next_cursor: "", limit: 50 },
    } as never);
  });

  it.each<[SessionListShelf, boolean]>([
    ["active", true],
    ["pinned", false],
  ])("Should read each computer's Together pages on the %s shelf: %s", async (shelf, reads) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local, devbox],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf,
            groupFilters: sessionListGroupFiltersFor(
              "",
              undefined,
              shelf,
              DEFAULT_SESSION_LIST_FILTERS
            ),
          },
        }),
      { wrapper: wrap(client) }
    );
    if (reads) {
      await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalledTimes(2));
    } else {
      await act(async () => {});
      expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    }
  });

  it.each<[SessionListShelf, boolean]>([
    ["active", true],
    ["pinned", false],
  ])("Should probe a section's search on the %s shelf: %s", async (shelf, reads) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderHook(
      () =>
        useComputerSectionSearch({
          source: devbox,
          scope: { kind: "all" },
          search: "launch",
          shelf,
          showAutomation: false,
        }),
      { wrapper: wrap(client) }
    );
    if (reads) {
      await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalledOnce());
    } else {
      await act(async () => {});
      expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    }
  });

  it("Should translate per-computer pinned & group label filters with each source's IDs/revision and never send label_view=threads or all_profiles=true on pinned label reads (#32/#33)", async () => {
    const localCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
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
      ],
      archivedLabels: [],
    };
    const remoteCatalog: SessionLabelSourceCatalog = {
      computerId: devbox.key,
      computerName: devbox.name,
      profileId: "default",
      profileName: "default",
      revision: "c4",
      status: "ok",
      canManage: true,
      groups: [
        { id: "rg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "rl-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "rg-prio",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
    };
    const facets = buildSharedLabelFacets([localCatalog, remoteCatalog]);
    const labelSources = {
      sources: [localCatalog, remoteCatalog],
      facets,
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCatalog],
        [sourceCatalogKey(devbox.key, "default"), remoteCatalog],
      ]),
      hasAnySupportedSource: true,
    };
    const labelView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-urgent" }],
    };

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Deliberately pass dirty local groupFilters carrying label_view=threads + local ll-urgent + c3.
    const dirtyLocalFilters = {
      ...sessionListGroupFiltersFor("", undefined, "active", DEFAULT_SESSION_LIST_FILTERS),
      include_labels: true,
      label: ["ll-urgent"],
      label_catalog_revision: "c3",
      label_view: "threads" as const,
    };

    renderHook(
      () =>
        useMultiComputerPinned({
          enabled: true,
          sources: [local, devbox],
          scope: { kind: "all" },
          localLens: { profile: "default" },
          groupFilters: dirtyLocalFilters,
          allProjects: true,
          sort: "last_activity",
          labelView,
          labelSources,
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalledTimes(2));
    const calls = vi.mocked(fetchSessionCatalogPage).mock.calls;
    const localCall = calls.find(([, , cid]) => cid === undefined || cid === LOCAL_COMPUTER_ID);
    const remoteCall = calls.find(([, , cid]) => cid === devbox.key);

    expect(localCall?.[0]).toMatchObject({
      pinned: "only",
      profile: "default",
      label: ["ll-urgent"],
      label_catalog_revision: "c3",
    });
    expect(localCall?.[0]).not.toHaveProperty("label_view");

    expect(remoteCall?.[0]).toMatchObject({
      pinned: "only",
      profile: "default",
      label: ["rl-urgent"],
      label_catalog_revision: "c4",
    });
    expect(remoteCall?.[0]).not.toHaveProperty("all_profiles");
    expect(remoteCall?.[0]).not.toHaveProperty("label_view");

    // Also verify per-target group translation swaps local ll-urgent/c3 -> remote rl-urgent/c4
    // and blocks instead of leaking when a peer catalog is missing.
    const translatedRemote = translateLabelFiltersForTarget({
      baseFilters: dirtyLocalFilters,
      computerId: devbox.key,
      profileId: "default",
      labelView,
      labelSources,
      mode: "list",
    });
    expect(translatedRemote.enabled).toBe(true);
    expect(translatedRemote.filters).toMatchObject({
      label: ["rl-urgent"],
      label_catalog_revision: "c4",
      label_view: "threads",
    });

    const missingPeer = translateLabelFiltersForTarget({
      baseFilters: dirtyLocalFilters,
      computerId: "cmp_unloaded",
      profileId: "default",
      labelView,
      labelSources,
      mode: "list",
    });
    expect(missingPeer.enabled).toBe(false);
    expect(missingPeer.filters).not.toHaveProperty("label");
    expect(missingPeer.filters).not.toHaveProperty("label_catalog_revision");
  });
});

// Invariant (#2471 US-007 AC-2): with All profiles and a label constraint, the Always-on shelf reads
// each profile in the window sort and lists their agents merged in it, not profile after profile.
describe("Always-on shelf across profiles", () => {
  const catalog = (profileId: string): SessionLabelSourceCatalog => ({
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId,
    profileName: profileId,
    revision: `r-${profileId}`,
    status: "ok",
    canManage: true,
    groups: [],
    labels: [],
    archivedLabels: [],
  });
  const main = (id: string, profile: string, lastActivity: string): SessionPayload => ({
    ...primarySessionFixture,
    id,
    name: id,
    workspace_id: WORKSPACE,
    profile_id: profile,
    profile_name: profile,
    archived_at: null,
    updated_at: lastActivity,
    activity: { last_activity_at: lastActivity } as never,
  });

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const older = main("older-main", "default", "2026-11-01T00:00:00Z");
      const newer = main("newer-main", "ops", "2026-11-20T00:00:00Z");
      return {
        sessions: (filters as { profile?: string }).profile === "ops" ? [newer] : [older],
        page: { has_more: false, next_cursor: "", limit: 100 },
      } as never;
    });
  });

  it("Should read each profile in the window sort and merge their agents in it", async () => {
    const catalogs = [catalog("default"), catalog("ops")];
    const labelSources = {
      sources: catalogs,
      facets: buildSharedLabelFacets(catalogs),
      bySourceKey: new Map(
        catalogs.map(source => [sourceCatalogKey(LOCAL_COMPUTER_ID, source.profileId), source])
      ),
      hasAnySupportedSource: true,
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () =>
        useSessionListPinnedRead({
          scope: { kind: "project", workspaceId: WORKSPACE },
          pair: null,
          groupFilters: sessionListGroupFiltersFor(
            "",
            undefined,
            "always_on",
            DEFAULT_SESSION_LIST_FILTERS
          ),
          sort: "last_activity",
          enabled: true,
          shelf: "always_on",
          pending: false,
          multiProfileLabel: {
            enabled: true,
            labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
            labelSources: labelSources as never,
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() =>
      expect(result.current?.sessions.map(session => session.id)).toEqual([
        "newer-main",
        "older-main",
      ])
    );
    const sorts = vi.mocked(fetchSessionCatalogPage).mock.calls.map(([filters]) => filters?.sort);
    expect(sorts).toEqual(["last_activity", "last_activity"]);
  });
});
