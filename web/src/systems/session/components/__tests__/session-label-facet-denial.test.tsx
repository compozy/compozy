// Suite: LabelFacetDenialStore population-key isolation and offline fallback (#701)
// Invariant: A 200 on a narrower facet population (e.g. subagents=exclude without search) never
//            releases a 403 recorded for a wider population (e.g. subagents=include with search)
//            on the same QueryClient; search text changes do not grow store entries; offline
//            fallback vetoes matching or wider populations without touching unrelated caches.
// Owning layer: component (systems/session/components/session-list)
import { QueryClient, QueryClientProvider, useInfiniteQuery } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { computerRegistryKeys } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { makeComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import {
  clearActiveWorkspaceSelection,
  enableAllProjects,
  setActiveWorkspaceId,
} from "@/systems/workspace";

import type { SessionCatalogFacetsPayload } from "../../hooks/use-computer-sessions-sources";
import { sessionSidebarStore } from "../../hooks/use-session-sidebar-state";
import { useSessionListView } from "../../hooks/use-session-list-view";
import { useSessionsBoard } from "../../hooks/use-sessions-board";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogOptions, sessionFacetsOptions } from "../../lib/session-catalog-options";
import {
  getLabelFacetDenialStore,
  isLabelFacetDeniedForOfflineFallback,
} from "../../lib/session-label-facet-denial";
import { readCachedOfflineRowsForComputer } from "../../lib/session-offline-catalog";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import { SessionsBoard } from "../session-board/sessions-board";
import { SessionList } from "../session-list/session-list";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function makeFacets(all: number, profileId: string, revision = "c2"): SessionCatalogFacetsPayload {
  const counts = {
    all,
    working: all,
    needs_you: 0,
    idle: 0,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working: all, waiting: 0, in_review: 0, done: 0 },
  };
  return {
    facets: counts,
    by_workspace: [],
    by_profile: [{ profile_id: profileId, facets: counts }],
    later: 0,
    label_catalog_revision: revision,
  };
}

describe("LabelFacetDenialStore population isolation (#701)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    clearActiveWorkspaceSelection();
  });

  it("keeps a search-window (subagents=include) 403 sticky across 503 even when a sibling non-search window (subagents=exclude) returns 200 on the same QueryClient (#701)", async () => {
    const scopeA = "win-701-a";
    const scopeB = "win-701-b";
    setActiveWorkspaceId("ws_local_701");

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    sessionSidebarStore.trigger.groupByChanged({ scopeId: scopeA, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId: scopeA, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId: scopeA, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId: scopeA,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    sessionSidebarStore.trigger.groupByChanged({ scopeId: scopeB, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId: scopeB, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId: scopeB, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId: scopeB,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
    const makeRow = (id: string, name: string, profileName: string, workspaceId: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: workspaceId,
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    let workIncludeMode: "ok" | "403" | "503" = "ok";
    let workExclude200Hits = 0;
    let workInclude403Hits = 0;
    let workInclude503Hits = 0;
    let workInclude200Hits = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");
      const q = url.searchParams.get("q") ?? "";

      if (url.pathname.endsWith("/api/computers")) {
        return jsonResp(computersListResponse);
      }
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({
          workspaces: isStudio
            ? [
                {
                  id: "ws_peer_701",
                  name: "App",
                  path: "/peer/app",
                  repository_key: "github.com/acme/app-701",
                },
              ]
            : [
                {
                  id: "ws_local_701",
                  name: "App",
                  path: "/local/app",
                  repository_key: "github.com/acme/app-701",
                },
              ],
        });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (isStudio && profile === "work" && isActiveShelf) {
          if (subagents === "include") {
            if (workIncludeMode === "403") {
              workInclude403Hits += 1;
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (workIncludeMode === "503") {
              workInclude503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
            workInclude200Hits += 1;
          } else if (subagents === "exclude") {
            workExclude200Hits += 1;
          }
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const suffix = q || "ABC";
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-studio-work", `Studio Work Secret ${suffix}`, "work", "ws_peer_701")]
            : [
                makeRow(
                  "sess-studio-default",
                  `Studio Default Visible ${suffix}`,
                  "default",
                  "ws_peer_701"
                ),
              ]
          : [makeRow("sess-local-1", `Local Visible ${suffix}`, "default", "ws_local_701")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) {
        return jsonResp({ folders: [] });
      }
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
    const emptyIds: readonly string[] = [];

    function ListWindow({ search, prefix }: { search: string; prefix: string }) {
      const view = useSessionListView({
        scope: { kind: "project", workspaceId: "ws_local_701" },
        search,
      });
      return (
        <div data-testid={prefix}>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix={prefix}
            view={view}
          />
        </div>
      );
    }

    function TwoWindowHarness({ searchA }: { searchA: string }) {
      return (
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeA}>
              <ListWindow prefix="win-a" search={searchA} />
            </WindowScopeContext>
            <WindowScopeContext value={scopeB}>
              <ListWindow prefix="win-b" search="" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
    }

    try {
      const { rerender } = render(<TwoWindowHarness searchA="ABC" />);
      const facetDenialStore = getLabelFacetDenialStore(qc)!;
      const winA = () => within(screen.getByTestId("win-a"));
      const winB = () => within(screen.getByTestId("win-b"));

      // 1. Both windows start healthy (200 on both subagents=include and subagents=exclude).
      await waitFor(() => {
        expect(screen.getByTestId("win-a").textContent).toContain("Studio Default Visible");
        expect(screen.getByTestId("win-a").textContent).toContain("Studio Work Secret");
        expect(screen.getByTestId("win-b").textContent).toContain("Studio Default Visible");
        expect(screen.getByTestId("win-b").textContent).toContain("Studio Work Secret");
      });
      expect(workInclude200Hits).toBeGreaterThanOrEqual(1);
      expect(workExclude200Hits).toBeGreaterThanOrEqual(1);
      expect(facetDenialStore.getDeniedCount()).toBe(0);

      // 2. Window A (search="ABC", subagents=include) receives 403 session_label_forbidden.
      workIncludeMode = "403";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(workInclude403Hits).toBeGreaterThanOrEqual(1);
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
        expect(winA().getByTestId("win-a-not-counted")).toHaveTextContent(
          "Not counted: Studio (work)"
        );
      });
      expect(winA().queryByRole("button", { name: /Retry/i })).toBeNull();
      const deniedFacetQueries = qc
        .getQueryCache()
        .getAll()
        .filter(q => q.queryKey[5] === "facets" && q.state.status === "error")
        .map(q => q.queryKey[6] as { profile?: string; subagents?: string });
      expect(deniedFacetQueries.length).toBeGreaterThanOrEqual(1);
      expect(deniedFacetQueries.every(f => f.profile === "work" && f.subagents === "include")).toBe(
        true
      );
      const countAfter403 = facetDenialStore.getDeniedCount();
      expect(countAfter403).toBe(deniedFacetQueries.length);

      // 3. Window B (no search, subagents=exclude) refreshes with its own post-denial 200 AFTER
      //    Window A's 403 -> Window B shows work, while Window A's denial entries stay intact
      //    (#701, #753). Then Window A receives 503 while pages still return 200.
      const excludeHitsBeforeRefresh = workExclude200Hits;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const key = q.queryKey;
            const filters = key[6] as { subagents?: string; profile?: string } | undefined;
            return (
              key[5] === "facets" && filters?.profile === "work" && filters.subagents === "exclude"
            );
          },
        });
      });
      await waitFor(() => {
        expect(workExclude200Hits).toBeGreaterThan(excludeHitsBeforeRefresh);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });
      const countAfterWindowB200 = facetDenialStore.getDeniedCount();
      expect(countAfterWindowB200).toBe(countAfter403);

      workIncludeMode = "503";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(workInclude503Hits).toBeGreaterThanOrEqual(1);
      });
      // Window A MUST keep work hidden and show zero Retry until its own 200 arrives.
      expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
      expect(winA().getByText(/Studio Default Visible/)).toBeVisible();
      expect(winA().getByTestId("win-a-not-counted")).toHaveTextContent(
        "Not counted: Studio (work)"
      );
      expect(winA().queryByRole("button", { name: /Retry/i })).toBeNull();
      expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      expect(facetDenialStore.getDeniedCount()).toBe(countAfterWindowB200);

      // 4. Changing Window A's search text ("ABC" -> "DEF") does not grow store entries.
      const include503BeforeSearchChange = workInclude503Hits;
      rerender(<TwoWindowHarness searchA="DEF" />);
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(workInclude503Hits).toBeGreaterThan(include503BeforeSearchChange);
        expect(winA().getByText(/Studio Default Visible/)).toBeVisible();
      });
      expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
      expect(winA().queryByRole("button", { name: /Retry/i })).toBeNull();
      expect(facetDenialStore.getDeniedCount()).toBe(countAfterWindowB200);

      // 5. Window A's own post-denial 200 (subagents=include) releases its veto and restores work.
      workIncludeMode = "ok";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winA().queryByTestId("win-a-not-counted")).toBeNull();
      });
      expect(facetDenialStore.getDeniedCount()).toBe(0);
    } finally {
      qc.clear();
    }
  });

  it("enforces stale-revision contract on real sessionFacetsOptions adapter and blocks/restores offline rows across coarse profile vetoes (#701, #733)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000 } },
    });
    const store = getLabelFacetDenialStore(qc)!;

    const workRow = {
      ...primarySessionFixture,
      id: "sess-work-offline-733",
      name: "Studio Work Offline 733",
      state: "active" as const,
      workspace_id: "ws_peer_733",
      profile_name: "work",
      label_root_id: "sess-work-offline-733",
      session_labels: [],
    };
    const unfilteredCacheKey = sessionCatalogOptions(
      {
        all_workspaces: true,
        all_profiles: true,
        exclude_instance_main: true,
        exclude_automation: true,
        pinned: "exclude",
        subagents: "exclude",
      },
      "cmp_studio"
    ).queryKey;
    qc.setQueryData(unfilteredCacheKey, {
      pages: [{ sessions: [workRow], page: { has_more: false, limit: 50, total: 1 } }],
      pageParams: [undefined],
    });
    const workCatalogKey = sessionKeys.forComputer("cmp_studio").labelCatalogForProfile("work");
    qc.setQueryData(workCatalogKey, {
      revision: "c2",
      groups: [],
      labels: [],
    });

    let facetHttpResponse: () => Response = () =>
      jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      if (url.pathname === "/c/cmp_studio/api/sessions/facets") {
        return facetHttpResponse();
      }
      return jsonResp({});
    });

    const baseFacet = {
      all_workspaces: true as const,
      exclude_instance_main: true as const,
      exclude_automation: true as const,
      include_labels: true as const,
      label_view: "threads" as const,
      label_catalog_revision: "c2",
      profile: "work",
      unlabeled: true as const,
    };

    try {
      // Control before denial: cached work row IS readable offline.
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          pinned: "exclude",
          subagents: "exclude",
        }).map(row => row.id)
      ).toEqual(["sess-work-offline-733"]);

      // Case A: Real HTTP 403 on c2 subagents=exclude vetoes offline rows across List body,
      // offline search (subagents=include, #684), Pinned shelf, and grouped list, while keeping
      // the unfiltered all_profiles read open.
      await expect(
        qc.fetchQuery(sessionFacetsOptions({ ...baseFacet, subagents: "exclude" }, "cmp_studio"))
      ).rejects.toMatchObject({ status: 403, code: "session_label_forbidden" });

      expect(store.getDeniedCount()).toBe(1);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          pinned: "exclude",
          subagents: "exclude",
        })
      ).toEqual([]);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          q: "Offline",
          pinned: "exclude",
          subagents: "include",
        })
      ).toEqual([]);
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            exclude_instance_main: true,
            exclude_automation: true,
            include_labels: true,
            pinned: "only",
            profile: "work",
            subagents: "exclude",
            unlabeled: true,
          },
          "cmp_studio"
        )
      ).toBe(true);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          pinned: "exclude",
          subagents: "exclude",
          label_group_by: "grp-priority",
        })
      ).toEqual([]);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          all_workspaces: true,
          all_profiles: true,
          exclude_instance_main: true,
          exclude_automation: true,
          pinned: "exclude",
          subagents: "exclude",
        }).map(row => row.id)
      ).toEqual(["sess-work-offline-733"]);

      // Stale c2 body answered for a c3 request MUST be rejected with 409 by the real adapter
      // and MUST keep both the denial and the offline block active (#733).
      qc.setQueryData(workCatalogKey, {
        revision: "c3",
        groups: [],
        labels: [],
      });
      facetHttpResponse = () => jsonResp(makeFacets(1, "work", "c2"), 200);
      await expect(
        qc.fetchQuery(
          sessionFacetsOptions(
            { ...baseFacet, label_catalog_revision: "c3", subagents: "exclude" },
            "cmp_studio"
          )
        )
      ).rejects.toMatchObject({ status: 409, code: "session_label_revision_mismatch" });
      expect(store.getDeniedCount()).toBe(1);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          label_catalog_revision: "c3",
          pinned: "exclude",
          subagents: "exclude",
        })
      ).toEqual([]);

      // Later real c3 body answered for the c3 request succeeds, releases the denial, and
      // restores the cached work row offline (#733).
      facetHttpResponse = () => jsonResp(makeFacets(1, "work", "c3"), 200);
      await qc.fetchQuery(
        sessionFacetsOptions(
          { ...baseFacet, label_catalog_revision: "c3", subagents: "exclude" },
          "cmp_studio"
        )
      );
      expect(store.getDeniedCount()).toBe(0);
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          label_catalog_revision: "c3",
          pinned: "exclude",
          subagents: "exclude",
        }).map(row => row.id)
      ).toEqual(["sess-work-offline-733"]);

      // Case B: Coarse offline veto (#719, #723 Note A / #724): while any denial exists for
      // (cmp_studio, work), every label-constrained/label-authorized offline read for that
      // profile returns zero rows regardless of scope/population/sort/group, while ordinary
      // unfiltered single-profile reads remain untouched.
      facetHttpResponse = () =>
        jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
      await expect(
        qc.fetchQuery(
          sessionFacetsOptions(
            {
              ...baseFacet,
              label_catalog_revision: "c3",
              workspace_ids: ["ws_peer_733"],
              subagents: "include",
            },
            "cmp_studio"
          )
        )
      ).rejects.toMatchObject({ status: 403, code: "session_label_forbidden" });

      expect(store.getDeniedCount()).toBe(1);
      // Scope changed from project P to All projects (#715)
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          ...baseFacet,
          label_catalog_revision: "c3",
          pinned: "exclude",
          subagents: "exclude",
        })
      ).toEqual([]);
      // Label-sort-only read (no label predicates, #723 Note A / #724)
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          all_workspaces: true,
          exclude_instance_main: true,
          exclude_automation: true,
          pinned: "exclude",
          subagents: "exclude",
          profile: "work",
          label_sort_group: "grp-prio",
          label_catalog_revision: "c3",
          label_view: "threads",
        })
      ).toEqual([]);
      // Group-by-only read (no label predicates, #723 Note A / #724)
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          all_workspaces: true,
          exclude_instance_main: true,
          exclude_automation: true,
          pinned: "exclude",
          subagents: "exclude",
          profile: "work",
          label_group_by: "grp-prio",
          label_catalog_revision: "c3",
          label_view: "threads",
        })
      ).toEqual([]);
      // Lane-bucket read (label_group_by + label_bucket, no predicates, #723 Note A / #724)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            profile: "work",
            label_group_by: "grp-prio",
            label_bucket: "lbl-urgent",
            label_catalog_revision: "c3",
            label_view: "rows",
          },
          "cmp_studio"
        )
      ).toBe(true);
      // Ordinary unfiltered single-profile read (no label auth/filter params) stays open
      expect(
        readCachedOfflineRowsForComputer(qc, "cmp_studio", {
          all_workspaces: true,
          profile: "work",
          include_labels: true,
          exclude_instance_main: true,
          exclude_automation: true,
          pinned: "exclude",
          subagents: "exclude",
        }).map(row => row.id)
      ).toEqual(["sess-work-offline-733"]);
    } finally {
      qc.clear();
    }
  });

  it.each([
    { direction: "no-search-to-search" as const, initialSearch: "", nextSearch: "ABC" },
    { direction: "search-to-no-search" as const, initialSearch: "ABC", nextSearch: "" },
  ])(
    "carries a profile 403 across search-created facet identity switches ($direction) when the new facet returns 503 until its own 200 (#739)",
    async ({ direction, initialSearch, nextSearch }) => {
      const scopeId = `win-739-${direction}`;
      clearActiveWorkspaceSelection();

      const unlabeledView = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        unlabeled: true,
      };
      const labelViewKey = sessionLabelViewKey("all", "default");
      sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: unlabeledView,
      });

      const studio = makeComputerFixture({
        id: "cmp_studio",
        name: "Studio",
        status: "connected",
        scopes: ["sessions:operate"],
      });
      const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
      const makeRow = (id: string, name: string, profileName: string) => ({
        ...primarySessionFixture,
        id,
        name,
        state: "running" as const,
        workspace_id: "ws_739",
        profile_name: profileName,
        label_root_id: id,
        session_labels: [] as const,
      });

      const initialSubagents = initialSearch ? "include" : "exclude";
      const nextSubagents = nextSearch ? "include" : "exclude";
      let phase: "initial_200" | "initial_403" | "next_503" | "next_200" = "initial_200";
      let next503Hits = 0;
      let next200Hits = 0;

      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
          "http://localhost"
        );
        const isStudio = url.pathname.startsWith("/c/cmp_studio/");
        const profile = url.searchParams.get("profile") ?? "default";
        const subagents = url.searchParams.get("subagents");

        if (url.pathname.endsWith("/api/computers")) return jsonResp(computersListResponse);
        if (url.pathname.endsWith("/api/profiles/selection")) {
          return jsonResp({ active: "default", view: "default" });
        }
        if (url.pathname.endsWith("/api/profiles")) {
          return jsonResp(
            isStudio
              ? [
                  { id: "default", name: "default", default: true },
                  { id: "work", name: "work" },
                ]
              : [{ id: "default", name: "default", default: true }]
          );
        }
        if (url.pathname.endsWith("/api/workspaces")) return jsonResp({ workspaces: [] });
        if (url.pathname.endsWith("/api/session-labels")) {
          return jsonResp({
            revision: "c2",
            groups: [],
            labels: [],
            page: { has_more: false, limit: 100 },
          });
        }
        if (url.pathname.endsWith("/api/sessions/facets")) {
          const isActiveShelf =
            url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
          if (isStudio && profile === "work" && isActiveShelf) {
            if (phase === "initial_403" && subagents === initialSubagents) {
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (phase === "next_503" && subagents === nextSubagents) {
              next503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
            if (phase === "next_200" && subagents === nextSubagents) {
              next200Hits += 1;
            }
          }
          return jsonResp(makeFacets(1, profile));
        }
        if (url.pathname.endsWith("/api/sessions")) {
          if (url.searchParams.get("pinned") === "only") {
            return jsonResp({
              sessions: [],
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 50, total: 0, unit: "thread" },
            });
          }
          const rows = isStudio
            ? profile === "work"
              ? [makeRow("sess-work-739", "Studio Work Secret ABC", "work")]
              : [makeRow("sess-def-739", "Studio Default Visible ABC", "default")]
            : [makeRow("sess-loc-739", "Local Visible ABC", "default")];
          return jsonResp({
            sessions: rows,
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
          });
        }
        if (url.pathname.endsWith("/api/settings/shell")) {
          return jsonResp({ config: { sessions: {} } });
        }
        if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
        return jsonResp({});
      });

      const qc = new QueryClient({
        defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
      });
      qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
      const emptyIds: readonly string[] = [];

      function Harness739({ search }: { search: string }) {
        const view = useSessionListView({ scope: { kind: "all" }, search });
        return (
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix="win-739"
            view={view}
          />
        );
      }

      try {
        const { rerender } = render(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <Harness739 search={initialSearch} />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );
        const store = getLabelFacetDenialStore(qc)!;

        // 1. Initial population healthy (200).
        await waitFor(() => {
          expect(screen.getByText(/Studio Default Visible/)).toBeVisible();
          expect(screen.getByText(/Studio Work Secret/)).toBeVisible();
        });

        // 2. Initial facet gets 403 -> work hidden, zero Retry.
        phase = "initial_403";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(screen.queryByText(/Studio Work Secret/)).toBeNull();
          expect(screen.getByTestId("win-739-not-counted")).toHaveTextContent(
            "Not counted: Studio (work)"
          );
        });
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
        expect(store.getDeniedCount()).toBeGreaterThanOrEqual(1);

        // 3. Switch search (subagents exclude <-> include); new facet gets 503 while pages return 200.
        phase = "next_503";
        rerender(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <Harness739 search={nextSearch} />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );
        await waitFor(() => {
          expect(next503Hits).toBeGreaterThanOrEqual(1);
          expect(screen.getByText(/Studio Default Visible/)).toBeVisible();
        });
        expect(screen.queryByText(/Studio Work Secret/)).toBeNull();
        expect(screen.getByTestId("win-739-not-counted")).toHaveTextContent(
          "Not counted: Studio (work)"
        );
        expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();

        // 4. New facet's own post-denial 200 authorizes this identity online and shows work (#739).
        phase = "next_200";
        await act(async () => {
          await qc.invalidateQueries();
        });
        await waitFor(() => {
          expect(next200Hits).toBeGreaterThanOrEqual(1);
          expect(screen.getByText(/Studio Work Secret/)).toBeVisible();
          expect(screen.queryByTestId("win-739-not-counted")).toBeNull();
        });
        // Earlier population's denial entry remains intact until its own 200 (#753/#754).
        expect(store.getDeniedCount()).toBeGreaterThanOrEqual(1);
      } finally {
        qc.clear();
      }
    }
  );

  it("keeps unmounted stale denial entries fail-closed offline after another population recovers online (#740 accepted residual, #754)", async () => {
    const scopeId = "win-740-offline-recovery";
    clearActiveWorkspaceSelection();

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    const studioConnected = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const studioOffline = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "offline",
      scopes: ["sessions:operate"],
    });
    let peerOffline = false;
    let workFacetsMode: "403" | "ok" = "403";
    let include403Hits = 0;
    const computersList = () => ({
      ...DEFAULT_COMPUTERS_LIST,
      computers: [peerOffline ? studioOffline : studioConnected],
    });
    const makeRow = (id: string, name: string, profileName: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: "ws_740",
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");

      if (url.pathname.endsWith("/api/computers")) return jsonResp(computersList());
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) return jsonResp({ workspaces: [] });
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (isStudio && profile === "work" && isActiveShelf && workFacetsMode === "403") {
          if (subagents === "include") include403Hits += 1;
          return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-work-740", "Studio Work Recovered ABC", "work")]
            : [makeRow("sess-def-740", "Studio Default Visible ABC", "default")]
          : [makeRow("sess-loc-740", "Local Visible ABC", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersList());
    const emptyIds: readonly string[] = [];

    function Harness740({ search }: { search: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      return (
        <SessionList
          collapsedThreadIds={emptyIds}
          disconnected={false}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          sessions={view.catalog?.sessions ?? []}
          subagentThreadIds={emptyIds}
          testIdPrefix="win-740"
          view={view}
        />
      );
    }

    try {
      const { rerender } = render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeId}>
              <Harness740 search="" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const store = getLabelFacetDenialStore(qc)!;

      // 1. Population A (no search, subagents=exclude) gets 403.
      await waitFor(() => {
        expect(screen.getByText(/Studio Default Visible/)).toBeVisible();
        expect(screen.queryByText(/Studio Work Recovered/)).toBeNull();
        expect(store.getDeniedCount()).toBe(1);
      });

      // 2. Switch to population B (search="ABC", subagents=include) while still 403 -> entry B added.
      rerender(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeId}>
              <Harness740 search="ABC" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      await waitFor(() => {
        expect(include403Hits).toBeGreaterThanOrEqual(1);
        expect(store.getDeniedCount()).toBeGreaterThanOrEqual(2);
      });

      // 3. Access recovers online on population B (200) -> B recovers online while unmounted A
      //    is NOT pruned (#753/#754 accepted residual).
      workFacetsMode = "ok";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.getByText(/Studio Work Recovered/)).toBeVisible();
      });
      expect(store.getDeniedCount()).toBe(1);

      // 4. Peer goes offline -> coarse offline veto (#719) stays fail-closed behind stale entry A:
      //    default shows while work stays hidden until reconnect/reload (#754).
      peerOffline = true;
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersList());
      });
      await waitFor(() => {
        expect(screen.getByText(/Studio Default Visible/)).toBeVisible();
        expect(screen.queryByText(/Studio Work Recovered/)).toBeNull();
      });
    } finally {
      qc.clear();
    }
  });

  it("keeps monotonic profileLatestDenialEpoch across three mounted windows and rejects pre-403 in-flight 200s (#747)", async () => {
    const scopeA = "win-747-a";
    const scopeB = "win-747-b";
    const scopeC = "win-747-c";
    clearActiveWorkspaceSelection();

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    for (const sid of [scopeA, scopeB, scopeC]) {
      sessionSidebarStore.trigger.groupByChanged({ scopeId: sid, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId: sid, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId: sid, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId: sid,
        viewKey: labelViewKey,
        view: unlabeledView,
      });
    }
    sessionSidebarStore.trigger.showAutomationChanged({ scopeId: scopeC, show: true });

    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
    const makeRow = (id: string, name: string, profileName: string, workspaceId: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: workspaceId,
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    let modeA: "ok" | "403" = "ok";
    let modeB: "ok" | "hold" | "503" = "ok";
    let modeC: "ok" | "403" = "ok";
    let b200Hits = 0;
    let b503Hits = 0;
    let c403Hits = 0;
    let c200Hits = 0;
    let resolveHeldB: ((resp: Response) => void) | null = null;
    let heldBStartedResolve: (() => void) | null = null;
    const heldBStarted = new Promise<void>(resolve => {
      heldBStartedResolve = resolve;
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");
      const isWindowC = url.searchParams.get("exclude_automation") !== "true";

      if (url.pathname.endsWith("/api/computers")) return jsonResp(computersListResponse);
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({
          workspaces: isStudio
            ? [
                {
                  id: "ws_peer_747",
                  name: "Project C",
                  path: "/peer/c",
                  repository_key: "github.com/acme/project-747",
                },
              ]
            : [
                {
                  id: "ws_local_747",
                  name: "Project C",
                  path: "/local/c",
                  repository_key: "github.com/acme/project-747",
                },
              ],
        });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (isStudio && profile === "work" && isActiveShelf) {
          if (isWindowC) {
            if (modeC === "403") {
              c403Hits += 1;
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            c200Hits += 1;
            return jsonResp(makeFacets(1, "work"));
          }
          if (subagents === "include") {
            if (modeB === "hold" && resolveHeldB === null) {
              return await new Promise<Response>(resolve => {
                resolveHeldB = resolve;
                heldBStartedResolve?.();
              });
            }
            if (modeB === "503") {
              b503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
            b200Hits += 1;
            return jsonResp(makeFacets(1, "work"));
          }
          if (subagents === "exclude" && modeA === "403") {
            return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
          }
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-work-747", "Studio Work Secret ABC", "work", "ws_peer_747")]
            : [makeRow("sess-def-747", "Studio Default Visible ABC", "default", "ws_peer_747")]
          : [makeRow("sess-loc-747", "Local Visible ABC", "default", "ws_local_747")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
    const emptyIds: readonly string[] = [];

    function ThreeWindowPane({ search, prefix }: { search: string; prefix: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      return (
        <div data-testid={prefix}>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix={prefix}
            view={view}
          />
        </div>
      );
    }

    try {
      render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeA}>
              <ThreeWindowPane prefix="win747-a" search="" />
            </WindowScopeContext>
            <WindowScopeContext value={scopeB}>
              <ThreeWindowPane prefix="win747-b" search="ABC" />
            </WindowScopeContext>
            <WindowScopeContext value={scopeC}>
              <ThreeWindowPane prefix="win747-c" search="" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const winA = () => within(screen.getByTestId("win747-a"));
      const winB = () => within(screen.getByTestId("win747-b"));
      const winC = () => within(screen.getByTestId("win747-c"));

      // Initial healthy render across A, B, and C.
      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winC().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // 1. A (no search, exclude_automation=true) gets 403.
      modeA = "403";
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; exclude_automation?: boolean }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "exclude" &&
              f.exclude_automation === true
            );
          },
        });
      });
      await waitFor(() => {
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
      });

      // 2. B (with search) gets its own post-denial 200 -> shows work.
      const b200BeforeStep2 = b200Hits;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "include";
          },
        });
      });
      await waitFor(() => {
        expect(b200Hits).toBeGreaterThan(b200BeforeStep2);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // 3. Start an in-flight fetch of B BEFORE C's 403, then C (showAutomation=true) gets 403.
      modeB = "hold";
      const heldBRefetchPromise = qc.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as
            | { profile?: string; subagents?: string; exclude_automation?: boolean }
            | undefined;
          return (
            q.queryKey[5] === "facets" &&
            f?.profile === "work" &&
            f.subagents === "include" &&
            f.exclude_automation === true
          );
        },
      });
      await heldBStarted;

      modeC = "403";
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; exclude_automation?: boolean }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "exclude" &&
              f.exclude_automation !== true
            );
          },
        });
      });
      await waitFor(() => {
        expect(c403Hits).toBeGreaterThanOrEqual(1);
        expect(winC().queryByText(/Studio Work Secret/)).toBeNull();
        expect(winB().queryByText(/Studio Work Secret/)).toBeNull();
      });

      // 4. C recovers with 200 while A stays denied.
      const c200BeforeStep4 = c200Hits;
      modeC = "ok";
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; exclude_automation?: boolean }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "exclude" &&
              f.exclude_automation !== true
            );
          },
        });
      });
      await waitFor(() => {
        expect(c200Hits).toBeGreaterThan(c200BeforeStep4);
        expect(winC().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // 5. B's in-flight response (started BEFORE C's 403) finishes AFTER C's 200 -> MUST NOT
      //    re-authorize B! Then B gets 503 with pages 200 -> B stays hidden with zero Retry.
      await act(async () => {
        resolveHeldB?.(jsonResp(makeFacets(1, "work")));
        await heldBRefetchPromise;
      });
      expect(winB().queryByText(/Studio Work Secret/)).toBeNull();

      modeB = "503";
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "include";
          },
        });
      });
      await waitFor(() => {
        expect(b503Hits).toBeGreaterThanOrEqual(1);
      });
      expect(winB().queryByText(/Studio Work Secret/)).toBeNull();
      expect(winB().getByText(/Studio Default Visible/)).toBeVisible();
      expect(winB().queryByRole("button", { name: /Retry/i })).toBeNull();

      // 6. A fresh 200 of B started AFTER C's 403 restores work in B.
      const b200BeforeStep6 = b200Hits;
      modeB = "ok";
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "include";
          },
        });
      });
      await waitFor(() => {
        expect(b200Hits).toBeGreaterThan(b200BeforeStep6);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });
    } finally {
      qc.clear();
    }
  });

  it("keeps Window A denied across transient all_profiles 503 while Window B gets 200, and hides work offline in B while A stays denied (#753, #751)", async () => {
    const scopeA = "win-753-a";
    const scopeB = "win-753-b";
    clearActiveWorkspaceSelection();

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    for (const sid of [scopeA, scopeB]) {
      sessionSidebarStore.trigger.groupByChanged({ scopeId: sid, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId: sid, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId: sid, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId: sid,
        viewKey: labelViewKey,
        view: unlabeledView,
      });
    }

    const studioConnected = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const studioOffline = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "offline",
      scopes: ["sessions:operate"],
    });
    let peerOffline = false;
    let aggregateA503 = false;
    let workAMode: "ok" | "403" | "503" = "ok";
    let aggregateA503Hits = 0;
    let workA503Hits = 0;
    let workB200Hits = 0;
    const computersList = () => ({
      ...DEFAULT_COMPUTERS_LIST,
      computers: [peerOffline ? studioOffline : studioConnected],
    });
    const makeRow = (id: string, name: string, profileName: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: "ws_753",
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");

      if (url.pathname.endsWith("/api/computers")) return jsonResp(computersList());
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) return jsonResp({ workspaces: [] });
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (
          isStudio &&
          url.searchParams.get("all_profiles") === "true" &&
          subagents === "include" &&
          isActiveShelf &&
          aggregateA503
        ) {
          aggregateA503Hits += 1;
          return jsonResp({ error: "aggregate outage" }, 503);
        }
        if (isStudio && profile === "work" && isActiveShelf) {
          if (subagents === "include") {
            if (workAMode === "403") {
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (workAMode === "503") {
              workA503Hits += 1;
              return jsonResp({ error: "work outage" }, 503);
            }
          } else if (subagents === "exclude") {
            workB200Hits += 1;
          }
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-work-753", "Studio Work Secret ABC", "work")]
            : [makeRow("sess-def-753", "Studio Default Visible ABC", "default")]
          : [makeRow("sess-loc-753", "Local Visible ABC", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersList());
    const emptyIds: readonly string[] = [];

    function Window753({ search, prefix }: { search: string; prefix: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      return (
        <div data-testid={prefix}>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix={prefix}
            view={view}
          />
        </div>
      );
    }

    try {
      render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeA}>
              <Window753 prefix="win753-a" search="ABC" />
            </WindowScopeContext>
            <WindowScopeContext value={scopeB}>
              <Window753 prefix="win753-b" search="" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const winA = () => within(screen.getByTestId("win753-a"));
      const winB = () => within(screen.getByTestId("win753-b"));
      const store = getLabelFacetDenialStore(qc)!;

      // 1. Both start healthy; then Window A gets 403 on work.
      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });
      workAMode = "403";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
        expect(store.getDeniedCount()).toBeGreaterThanOrEqual(1);
      });

      // 2. Window A's aggregate all_profiles facet fails with 503 -> source becomes failed and
      //    temporarily unmounts Window A's work facet observer.
      aggregateA503 = true;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { all_profiles?: boolean; subagents?: string } | undefined;
            return (
              q.queryKey[5] === "facets" && f?.all_profiles === true && f.subagents === "include"
            );
          },
        });
      });
      await waitFor(() => {
        expect(aggregateA503Hits).toBeGreaterThanOrEqual(1);
      });

      // 3. Window B refreshes work with 200 while Window A's observer is absent -> Window B
      //    recovers online, MUST NOT prune Window A's denial entry (#753).
      const bHitsBefore = workB200Hits;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "exclude";
          },
        });
      });
      await waitFor(() => {
        expect(workB200Hits).toBeGreaterThan(bHitsBefore);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });
      expect(store.getDeniedCount()).toBeGreaterThanOrEqual(1);

      // 4. Window A's aggregate recovers (200), while Window A's work facet gets 503 and pages
      //    return 200 -> Window A MUST keep work hidden with ZERO Retry (#753).
      aggregateA503 = false;
      workAMode = "503";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(workA503Hits).toBeGreaterThanOrEqual(1);
        expect(winA().getByText(/Studio Default Visible/)).toBeVisible();
      });
      expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
      expect(winA().queryByRole("button", { name: /Retry/i })).toBeNull();

      // 5. #751 decision: with A still denied and peer offline, B also hides work fail-closed.
      peerOffline = true;
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersList());
      });
      const user = userEvent.setup();
      const bToggle = await waitFor(() =>
        winB().getByTestId("win753-b-computer-cmp_studio-toggle")
      );
      if (bToggle.getAttribute("aria-expanded") === "false") {
        await user.click(bToggle);
      }
      await waitFor(() => {
        expect(winB().getByText(/Studio Default Visible/)).toBeVisible();
      });
      expect(winB().queryByText(/Studio Work Secret/)).toBeNull();

      // 6. Reconnect + Window A's own post-denial 200 releases Window A and clears the profile.
      peerOffline = false;
      workAMode = "ok";
      await act(async () => {
        qc.setQueryData(computerRegistryKeys.list(), computersList());
      });
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(store.getDeniedCount()).toBe(0);
      });
    } finally {
      qc.clear();
    }
  });

  it("drops stale authorizations on query GC and on new 403s while keeping active authorizations intact (#757)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000 } },
    });
    const store = getLabelFacetDenialStore(qc)!;

    let failA403 = true;
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      if (url.pathname === "/c/cmp_studio/api/sessions/facets") {
        const subagents = url.searchParams.get("subagents");
        if (subagents === "exclude" && failA403) {
          return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
        }
        return jsonResp(makeFacets(1, "work", "c2"), 200);
      }
      return jsonResp({});
    });

    const baseFacet = {
      all_workspaces: true as const,
      exclude_instance_main: true as const,
      exclude_automation: true as const,
      include_labels: true as const,
      label_view: "threads" as const,
      label_catalog_revision: "c2",
      profile: "work",
      unlabeled: true as const,
    };

    try {
      // 1. Keep one denial mounted for (cmp_studio, work).
      const deniedAOpts = sessionFacetsOptions(
        { ...baseFacet, subagents: "exclude" },
        "cmp_studio"
      );
      await expect(qc.fetchQuery(deniedAOpts)).rejects.toMatchObject({ status: 403 });
      expect(store.getDeniedCount()).toBe(1);
      expect(store.getAuthorizedCount()).toBe(0);

      // 2. Vary authorized populations in B (distinct agent filters) -> each gets 200.
      const authActiveOpts = sessionFacetsOptions(
        { ...baseFacet, subagents: "include", agents: ["agent-active"] },
        "cmp_studio"
      );
      const authTemp1Opts = sessionFacetsOptions(
        { ...baseFacet, subagents: "include", agents: ["agent-temp-1"] },
        "cmp_studio"
      );
      const authTemp2Opts = sessionFacetsOptions(
        { ...baseFacet, subagents: "include", agents: ["agent-temp-2"] },
        "cmp_studio"
      );
      await qc.fetchQuery(authActiveOpts);
      await qc.fetchQuery(authTemp1Opts);
      await qc.fetchQuery(authTemp2Opts);
      expect(store.getAuthorizedCount()).toBe(3);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(false);

      // 3. GC / remove inactive temp queries -> stale authorizations drop immediately while the
      //    still-cached active authorization stays intact.
      qc.removeQueries({ queryKey: authTemp1Opts.queryKey, exact: true });
      qc.removeQueries({ queryKey: authTemp2Opts.queryKey, exact: true });
      expect(store.getAuthorizedCount()).toBe(1);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(false);

      // 4a. Repeated 403 on already-denied A does NOT clear active authorizations (#770-2).
      await expect(qc.fetchQuery(deniedAOpts)).rejects.toMatchObject({ status: 403 });
      expect(store.getAuthorizedCount()).toBe(1);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(false);

      // 4b. A transition into denied (new identity C) immediately clears earlier authorizations (#757).
      const deniedCOpts = sessionFacetsOptions(
        { ...baseFacet, subagents: "exclude", agents: ["agent-c"] },
        "cmp_studio"
      );
      await expect(qc.fetchQuery(deniedCOpts)).rejects.toMatchObject({ status: 403 });
      expect(store.getAuthorizedCount()).toBe(0);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(true);

      // 5. Re-authorizing after the transition works cleanly.
      failA403 = false;
      await qc.fetchQuery({ ...authActiveOpts, staleTime: 0 });
      expect(store.getAuthorizedCount()).toBe(1);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(false);

      // 6. Batch removal of N authorized facets does zero per-removal getAll() cache scans (#800).
      const batchCount = 20;
      for (let i = 0; i < batchCount; i++) {
        await qc.fetchQuery(
          sessionFacetsOptions(
            { ...baseFacet, subagents: "include", agents: [`agent-batch-${i}`] },
            "cmp_studio"
          )
        );
      }
      expect(store.getAuthorizedCount()).toBe(1 + batchCount);

      const getAllSpy = vi.spyOn(qc.getQueryCache(), "getAll");
      qc.removeQueries({
        predicate: q => {
          const f = q.queryKey[6] as { agents?: string[] } | undefined;
          return (
            q.queryKey[5] === "facets" &&
            Boolean(f?.agents?.some(agent => agent.startsWith("agent-batch-")))
          );
        },
      });
      // `removeQueries` itself scans once via `findAll`; the store MUST do zero extra getAll() scans.
      expect(getAllSpy.mock.calls.length).toBeLessThanOrEqual(1);
      expect(store.getAuthorizedCount()).toBe(1);
      expect(store.isDeniedKey(authActiveOpts.queryKey)).toBe(false);
    } finally {
      qc.clear();
    }
  });

  it("keeps observed c3 authorization intact when removing older c2 revision of the same identity, then clears on c3 removal (#802)", async () => {
    const scopeA = "win-802-a";
    const scopeB = "win-802-b";
    clearActiveWorkspaceSelection();

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    for (const sid of [scopeA, scopeB]) {
      sessionSidebarStore.trigger.groupByChanged({ scopeId: sid, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId: sid, computers: "together" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId: sid, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId: sid,
        viewKey: labelViewKey,
        view: unlabeledView,
      });
    }

    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
    const makeRow = (id: string, name: string, profileName: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: "ws_802",
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    let currentRev: "c2" | "c3" = "c2";
    let failA403 = false;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");

      if (url.pathname.endsWith("/api/computers")) return jsonResp(computersListResponse);
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) return jsonResp({ workspaces: [] });
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: currentRev,
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveMainShelf =
          url.searchParams.get("archive") !== "only" &&
          url.searchParams.get("later") !== "only" &&
          url.searchParams.get("pinned") !== "only";
        if (isStudio && profile === "work") {
          if (subagents === "exclude" && failA403 && isActiveMainShelf) {
            return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
          }
          if (!isActiveMainShelf && failA403) {
            return jsonResp({ error: "shelf outage" }, 503);
          }
          return jsonResp(makeFacets(1, "work", currentRev));
        }
        return jsonResp(makeFacets(1, profile, currentRev));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: currentRev,
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-work-802", "Studio Work Secret ABC", "work")]
            : [makeRow("sess-def-802", "Studio Default Visible ABC", "default")]
          : [makeRow("sess-loc-802", "Local Visible ABC", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: currentRev,
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
    const emptyIds: readonly string[] = [];

    function Window802({ search, prefix }: { search: string; prefix: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      return (
        <div data-testid={prefix}>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix={prefix}
            view={view}
          />
        </div>
      );
    }

    function Harness802({ mountB }: { mountB: boolean }) {
      return (
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeA}>
              <Window802 prefix="win802-a" search="" />
            </WindowScopeContext>
            {mountB ? (
              <WindowScopeContext value={scopeB}>
                <Window802 prefix="win802-b" search="ABC" />
              </WindowScopeContext>
            ) : null}
          </UIProvider>
        </QueryClientProvider>
      );
    }

    try {
      const { rerender } = render(<Harness802 mountB />);
      const store = getLabelFacetDenialStore(qc)!;
      const winA = () => within(screen.getByTestId("win802-a"));
      const winB = () => within(screen.getByTestId("win802-b"));

      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // 1. A gets 403 at c2 -> A and B hide work.
      failA403 = true;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "exclude";
          },
        });
      });
      await waitFor(() => {
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
        expect(winB().queryByText(/Studio Work Secret/)).toBeNull();
      });

      // 2. B gets its own post-denial 200 at c2 -> B authorized (count 1).
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | {
                  profile?: string;
                  subagents?: string;
                  later?: string;
                  archive?: string;
                  pinned?: string;
                }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "include" &&
              f.later !== "only" &&
              f.archive !== "only" &&
              f.pinned !== "only"
            );
          },
        });
      });
      await waitFor(() => {
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
        expect(store.getAuthorizedCount()).toBe(1);
      });

      // 3. Catalog revision bumps c2 -> c3 while B stays mounted: B observes c3 while c2 stays in
      //    cache (two query hashes sharing one stable identity).
      currentRev = "c3";
      await act(async () => {
        await qc.invalidateQueries({
          predicate: q => q.queryKey[3] === "label-catalog",
        });
      });
      await waitFor(() => {
        const bQueries = qc
          .getQueryCache()
          .getAll()
          .filter(q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; label_catalog_revision?: string }
              | undefined;
            return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "include";
          });
        const revs = new Set(
          bQueries.map(
            q => (q.queryKey[6] as { label_catalog_revision?: string }).label_catalog_revision
          )
        );
        expect(revs.has("c2")).toBe(true);
        expect(revs.has("c3")).toBe(true);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
        expect(store.getAuthorizedCount()).toBe(1);
      });

      // 4. Remove ONLY c2: c3 is still observed in B, so authorization MUST stay (count 1) and
      //    Window B MUST keep showing Studio Work Secret (#802).
      const c3Query = qc
        .getQueryCache()
        .getAll()
        .find(q => {
          const f = q.queryKey[6] as
            | { profile?: string; subagents?: string; label_catalog_revision?: string }
            | undefined;
          return (
            q.queryKey[5] === "facets" &&
            f?.profile === "work" &&
            f.subagents === "include" &&
            f.label_catalog_revision === "c3"
          );
        });
      expect(c3Query).toBeDefined();
      expect(c3Query!.getObserversCount()).toBeGreaterThanOrEqual(1);

      await act(async () => {
        qc.removeQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; label_catalog_revision?: string }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "include" &&
              f.label_catalog_revision === "c2"
            );
          },
        });
      });
      expect(store.getAuthorizedCount()).toBe(1);
      expect(store.isDeniedKey(c3Query!.queryKey)).toBe(false);
      expect(winB().getByText(/Studio Work Secret/)).toBeVisible();

      // 5. Unmount Window B and remove c3 -> last hash of that identity leaves cache -> count 0.
      rerender(<Harness802 mountB={false} />);
      await act(async () => {
        qc.removeQueries({
          predicate: q => {
            const f = q.queryKey[6] as
              | { profile?: string; subagents?: string; label_catalog_revision?: string }
              | undefined;
            return (
              q.queryKey[5] === "facets" &&
              f?.profile === "work" &&
              f.subagents === "include" &&
              f.label_catalog_revision === "c3"
            );
          },
        });
      });
      expect(store.getAuthorizedCount()).toBe(0);
    } finally {
      qc.clear();
    }
  });

  it("does not clear or re-deny authorized sibling Window B on repeated 403 polls of already-denied Window A (#770-2)", async () => {
    const scopeA = "win-770-a";
    const scopeB = "win-770-b";
    clearActiveWorkspaceSelection();

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    for (const sid of [scopeA, scopeB]) {
      sessionSidebarStore.trigger.groupByChanged({ scopeId: sid, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId: sid, computers: "separate" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId: sid, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId: sid,
        viewKey: labelViewKey,
        view: unlabeledView,
      });
    }

    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
    const makeRow = (id: string, name: string, profileName: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: "ws_770",
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    let modeA: "ok" | "403" = "ok";
    let a403Hits = 0;
    let a200Hits = 0;
    let b200Hits = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";
      const subagents = url.searchParams.get("subagents");

      if (url.pathname.endsWith("/api/computers")) return jsonResp(computersListResponse);
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) return jsonResp({ workspaces: [] });
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (isStudio && profile === "work" && isActiveShelf) {
          if (subagents === "exclude") {
            if (modeA === "403") {
              a403Hits += 1;
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            a200Hits += 1;
            return jsonResp(makeFacets(1, "work"));
          }
          if (subagents === "include") {
            b200Hits += 1;
            return jsonResp(makeFacets(1, "work"));
          }
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-work-770", "Studio Work Secret ABC", "work")]
            : [makeRow("sess-def-770", "Studio Default Visible ABC", "default")]
          : [makeRow("sess-loc-770", "Local Visible ABC", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) return jsonResp({ folders: [] });
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
    const emptyIds: readonly string[] = [];

    function Window770({ search, prefix }: { search: string; prefix: string }) {
      const view = useSessionListView({ scope: { kind: "all" }, search });
      return (
        <div data-testid={prefix}>
          <SessionList
            collapsedThreadIds={emptyIds}
            disconnected={false}
            onNewSession={vi.fn()}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            sessions={view.catalog?.sessions ?? []}
            subagentThreadIds={emptyIds}
            testIdPrefix={prefix}
            view={view}
          />
        </div>
      );
    }

    const refetchAWorkFacet = () =>
      qc.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
          return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "exclude";
        },
      });
    const refetchBWorkFacet = () =>
      qc.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as { profile?: string; subagents?: string } | undefined;
          return q.queryKey[5] === "facets" && f?.profile === "work" && f.subagents === "include";
        },
      });

    try {
      render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeA}>
              <Window770 prefix="win770-a" search="" />
            </WindowScopeContext>
            <WindowScopeContext value={scopeB}>
              <Window770 prefix="win770-b" search="ABC" />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const winA = () => within(screen.getByTestId("win770-a"));
      const winB = () => within(screen.getByTestId("win770-b"));
      const store = getLabelFacetDenialStore(qc)!;

      await waitFor(() => {
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // Poll 1: Window A transitions into 403 -> both A and B hide work until B gets its own 200.
      modeA = "403";
      await act(async () => {
        await refetchAWorkFacet();
      });
      await waitFor(() => {
        expect(a403Hits).toBe(1);
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
        expect(winB().queryByText(/Studio Work Secret/)).toBeNull();
      });

      const bBeforePoll1 = b200Hits;
      await act(async () => {
        await refetchBWorkFacet();
      });
      await waitFor(() => {
        expect(b200Hits).toBeGreaterThan(bBeforePoll1);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });

      // Polls 2 and 3: Window A gets repeated 403s while already denied, and Window B gets 200.
      // Window B MUST keep showing work right after each A 403 (before B even polls) with no
      // hide/show cycle (#770-2), and subsequent 200 polls of already-authorized B MUST produce
      // zero store emits / subscriber notifications (#810).
      const subscriberSpy = vi.fn();
      const unsubscribe = store.subscribe(subscriberSpy);
      const versionAfterInitialAuth = store.getVersion();
      try {
        for (const expectedA403 of [2, 3]) {
          await act(async () => {
            await refetchAWorkFacet();
          });
          expect(a403Hits).toBe(expectedA403);
          expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
          expect(winB().getByText(/Studio Work Secret/)).toBeVisible();

          const bBeforePoll = b200Hits;
          await act(async () => {
            await refetchBWorkFacet();
          });
          expect(b200Hits).toBeGreaterThan(bBeforePoll);
          expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
        }
        expect(subscriberSpy).not.toHaveBeenCalled();
        expect(store.getVersion()).toBe(versionAfterInitialAuth);
      } finally {
        unsubscribe();
      }

      // Transition check: releasing A (200) and then denying A again (403) IS a new transition into
      // denied, so B hides work until its fresh post-transition 200.
      const aBeforeRelease = a200Hits;
      modeA = "ok";
      await act(async () => {
        await refetchAWorkFacet();
      });
      await waitFor(() => {
        expect(a200Hits).toBeGreaterThan(aBeforeRelease);
        expect(winA().getByText(/Studio Work Secret/)).toBeVisible();
      });

      modeA = "403";
      await act(async () => {
        await refetchAWorkFacet();
      });
      await waitFor(() => {
        expect(a403Hits).toBe(4);
        expect(winA().queryByText(/Studio Work Secret/)).toBeNull();
        expect(winB().queryByText(/Studio Work Secret/)).toBeNull();
      });

      const bBeforeFinal = b200Hits;
      await act(async () => {
        await refetchBWorkFacet();
      });
      await waitFor(() => {
        expect(b200Hits).toBeGreaterThan(bBeforeFinal);
        expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
      });
    } finally {
      qc.clear();
    }
  });

  it("keeps a local label-authorized facet 403 sticky across 503 even when the plain local facet for the same profile returns 200 in the same window (#706)", async () => {
    const scopeId = "win-706-single";
    clearActiveWorkspaceSelection();

    const remoteOnlyRef = {
      computerId: "cmp_studio",
      profileId: "default",
      id: "lbl-remote-only",
      groupId: "grp-remote-only",
      name: "RemoteOnly",
      groupName: "Scope",
    };
    const excludeRemoteOnlyView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      exclude: [remoteOnlyRef],
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: excludeRemoteOnlyView,
    });

    const studio = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const computersListResponse = { ...DEFAULT_COMPUTERS_LIST, computers: [studio] };
    const makeRow = (id: string, name: string, profileName: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: "ws_706",
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    let localLabelFacetMode: "ok" | "403" | "503" = "ok";
    let localPlain200Hits = 0;
    let localLabel403Hits = 0;
    let localLabel503Hits = 0;
    let localLabel200Hits = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";

      if (url.pathname.endsWith("/api/computers")) {
        return jsonResp(computersListResponse);
      }
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default", default: true }]);
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({ workspaces: [] });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp(
          isStudio
            ? {
                revision: "c2",
                groups: [{ id: "grp-remote-only", name: "Scope", order: 0, multi_select: false }],
                labels: [
                  {
                    id: "lbl-remote-only",
                    group_id: "grp-remote-only",
                    name: "RemoteOnly",
                    color: "blue",
                    order: 0,
                    archived: false,
                  },
                ],
                page: { has_more: false, limit: 100 },
              }
            : {
                revision: "c2",
                groups: [],
                labels: [],
                page: { has_more: false, limit: 100 },
              }
        );
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        const isLabelAuthFacet =
          url.searchParams.has("label_catalog_revision") || url.searchParams.has("label_view");
        if (!isStudio && profile === "default" && isActiveShelf) {
          if (isLabelAuthFacet) {
            // Confirm local has no exclude_label param because only Studio owns that label.
            expect(url.searchParams.get("exclude_label")).toBeNull();
            if (localLabelFacetMode === "403") {
              localLabel403Hits += 1;
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (localLabelFacetMode === "503") {
              localLabel503Hits += 1;
              return jsonResp({ error: "temporary outage" }, 503);
            }
            localLabel200Hits += 1;
          } else {
            localPlain200Hits += 1;
          }
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        const rows = isStudio
          ? [makeRow("sess-studio-706", "Studio Visible 706", "default")]
          : [makeRow("sess-local-706", "Local Default Secret 706", "default")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) {
        return jsonResp({ folders: [] });
      }
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersListResponse);
    const emptyIds: readonly string[] = [];

    function SingleWindow706Harness() {
      const view = useSessionListView({ scope: { kind: "all" } });
      return (
        <SessionList
          collapsedThreadIds={emptyIds}
          disconnected={false}
          onNewSession={vi.fn()}
          onSelectSession={vi.fn()}
          onThreadBranchChange={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          sessions={view.catalog?.sessions ?? []}
          subagentThreadIds={emptyIds}
          testIdPrefix="win-706"
          view={view}
        />
      );
    }

    try {
      render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeId}>
              <SingleWindow706Harness />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const facetDenialStore = getLabelFacetDenialStore(qc)!;

      // 1. Both plain local facet and label-authorized local facet start at 200.
      await waitFor(() => {
        expect(screen.getByText("Local Default Secret 706")).toBeVisible();
        expect(screen.getByText("Studio Visible 706")).toBeVisible();
      });
      expect(localPlain200Hits).toBeGreaterThanOrEqual(1);
      expect(localLabel200Hits).toBeGreaterThanOrEqual(1);
      expect(facetDenialStore.getDeniedCount()).toBe(0);

      // 2. Filtered local facet gets 403 session_label_forbidden while plain local facet stays 200.
      localLabelFacetMode = "403";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(localLabel403Hits).toBeGreaterThanOrEqual(1);
        expect(screen.queryByText("Local Default Secret 706")).toBeNull();
        expect(screen.getByTestId("win-706-not-counted")).toHaveTextContent(
          "Not counted: This computer"
        );
      });
      expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
      expect(screen.getByText("Studio Visible 706")).toBeVisible();
      expect(facetDenialStore.getDeniedCount()).toBe(1);

      // 3. Plain local facet refreshes with 200 AFTER the 403, then filtered local facet gets 503
      //    while pages still return 200.
      const plainHitsBeforeRefresh = localPlain200Hits;
      await act(async () => {
        await qc.refetchQueries({
          predicate: q => {
            const key = q.queryKey;
            const filters = key[6] as
              | { label_catalog_revision?: string; label_view?: string; profile?: string }
              | undefined;
            return (
              key[1] === "local" &&
              key[5] === "facets" &&
              filters?.profile === "default" &&
              !filters.label_catalog_revision &&
              !filters.label_view
            );
          },
        });
      });
      await waitFor(() => {
        expect(localPlain200Hits).toBeGreaterThan(plainHitsBeforeRefresh);
      });
      expect(facetDenialStore.getDeniedCount()).toBe(1);

      localLabelFacetMode = "503";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(localLabel503Hits).toBeGreaterThanOrEqual(1);
      });
      // Local rows MUST remain hidden with zero Retry until the filtered facet's own 200.
      expect(screen.queryByText("Local Default Secret 706")).toBeNull();
      expect(screen.getByText("Studio Visible 706")).toBeVisible();
      expect(screen.getByTestId("win-706-not-counted")).toHaveTextContent(
        "Not counted: This computer"
      );
      expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull();
      expect(facetDenialStore.getDeniedCount()).toBe(1);

      // 4. Filtered local facet's own post-denial 200 releases the denial and restores local rows.
      localLabelFacetMode = "ok";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(screen.getByText("Local Default Secret 706")).toBeVisible();
        expect(screen.queryByTestId("win-706-not-counted")).toBeNull();
      });
      expect(facetDenialStore.getDeniedCount()).toBe(0);
    } finally {
      qc.clear();
    }
  });

  it("keeps denied profile hidden offline when switching scope from project P to All projects with an active unfiltered second window (#715)", async () => {
    const scopeId = "win-715-scope-change";
    setActiveWorkspaceId("ws_local_715");

    const unlabeledView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const labelViewKey = sessionLabelViewKey("all", "default");
    sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
    sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "separate" });
    sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
    sessionSidebarStore.trigger.labelViewChanged({
      scopeId,
      viewKey: labelViewKey,
      view: unlabeledView,
    });

    const studioConnected = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "connected",
      scopes: ["sessions:operate"],
    });
    const studioOffline = makeComputerFixture({
      id: "cmp_studio",
      name: "Studio",
      status: "offline",
      scopes: ["sessions:operate"],
    });
    let peerOffline = false;
    let workFacetsMode: "ok" | "403" = "ok";
    const computersList = () => ({
      ...DEFAULT_COMPUTERS_LIST,
      computers: [peerOffline ? studioOffline : studioConnected],
    });
    const makeRow = (id: string, name: string, profileName: string, workspaceId: string) => ({
      ...primarySessionFixture,
      id,
      name,
      state: "running" as const,
      workspace_id: workspaceId,
      profile_name: profileName,
      label_root_id: id,
      session_labels: [] as const,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
        "http://localhost"
      );
      const isStudio = url.pathname.startsWith("/c/cmp_studio/");
      const profile = url.searchParams.get("profile") ?? "default";

      if (url.pathname.endsWith("/api/computers")) {
        return jsonResp(computersList());
      }
      if (url.pathname.endsWith("/api/profiles/selection")) {
        return jsonResp({ active: "default", view: "default" });
      }
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp(
          isStudio
            ? [
                { id: "default", name: "default", default: true },
                { id: "work", name: "work" },
              ]
            : [{ id: "default", name: "default", default: true }]
        );
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({
          workspaces: isStudio
            ? [
                {
                  id: "ws_peer_715",
                  name: "Project P",
                  path: "/peer/p",
                  repository_key: "github.com/acme/project-715",
                },
              ]
            : [
                {
                  id: "ws_local_715",
                  name: "Project P",
                  path: "/local/p",
                  repository_key: "github.com/acme/project-715",
                },
              ],
        });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        return jsonResp({
          revision: "c2",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        const isActiveShelf =
          url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
        if (isStudio && profile === "work" && isActiveShelf && workFacetsMode === "403") {
          return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
        }
        return jsonResp(makeFacets(1, profile));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (url.searchParams.get("pinned") === "only") {
          return jsonResp({
            sessions: [],
            label_catalog_revision: "c2",
            page: { has_more: false, limit: 50, total: 0, unit: "thread" },
          });
        }
        if (isStudio && url.searchParams.get("all_profiles") === "true") {
          const rows = [
            makeRow("sess-studio-default-715", "Studio Default 715", "default", "ws_peer_715"),
            makeRow("sess-studio-work-715", "Studio Work Secret 715", "work", "ws_peer_715"),
          ];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 50, total: rows.length },
          });
        }
        const rows = isStudio
          ? profile === "work"
            ? [makeRow("sess-studio-work-715", "Studio Work Secret 715", "work", "ws_peer_715")]
            : [makeRow("sess-studio-default-715", "Studio Default 715", "default", "ws_peer_715")]
          : [makeRow("sess-local-715", "Local 715", "default", "ws_local_715")];
        return jsonResp({
          sessions: rows,
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
        });
      }
      if (url.pathname.endsWith("/api/settings/shell")) {
        return jsonResp({ config: { sessions: {} } });
      }
      if (url.pathname.endsWith("/session-folders")) {
        return jsonResp({ folders: [] });
      }
      return jsonResp({});
    });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
    });
    qc.setQueryData(computerRegistryKeys.list(), computersList());
    const emptyIds: readonly string[] = [];

    function Harness715({ allProjects }: { allProjects: boolean }) {
      const view = useSessionListView({
        scope: allProjects ? { kind: "all" } : { kind: "project", workspaceId: "ws_local_715" },
      });
      // Window 2: active unfiltered all_profiles List observer for project P with real active List population.
      const window2 = useInfiniteQuery(
        sessionCatalogOptions(
          {
            all_workspaces: true,
            workspace_ids: ["ws_peer_715"],
            all_profiles: true,
            exclude_instance_main: true,
            exclude_automation: true,
            pinned: "exclude",
            subagents: "exclude",
          },
          "cmp_studio"
        )
      );
      return (
        <div>
          <div data-testid="win2-rows-715">
            {(window2.data?.pages ?? [])
              .flatMap(p => p.sessions)
              .map(s => s.id)
              .join(",")}
          </div>
          <div data-testid="win1-715">
            <SessionList
              collapsedThreadIds={emptyIds}
              disconnected={false}
              onNewSession={vi.fn()}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              sessions={view.catalog?.sessions ?? []}
              subagentThreadIds={emptyIds}
              testIdPrefix="win1-715"
              view={view}
            />
          </div>
        </div>
      );
    }

    try {
      const user = userEvent.setup();
      const { rerender } = render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <WindowScopeContext value={scopeId}>
              <Harness715 allProjects={false} />
            </WindowScopeContext>
          </UIProvider>
        </QueryClientProvider>
      );
      const win1 = () => within(screen.getByTestId("win1-715"));
      const store = getLabelFacetDenialStore(qc)!;

      // 1. Under project P, both Studio default + work are visible and Window 2 holds both.
      await waitFor(() => {
        expect(win1().getByText("Studio Default 715")).toBeVisible();
        expect(win1().getByText("Studio Work Secret 715")).toBeVisible();
        expect(screen.getByTestId("win2-rows-715")).toHaveTextContent(
          "sess-studio-default-715,sess-studio-work-715"
        );
      });

      // 2. work /facets returns 403 under project P -> work hidden in Window 1, Window 2 intact.
      workFacetsMode = "403";
      await act(async () => {
        await qc.invalidateQueries();
      });
      await waitFor(() => {
        expect(win1().queryByText("Studio Work Secret 715")).toBeNull();
        expect(store.getDeniedCount()).toBe(1);
      });
      expect(screen.getByTestId("win2-rows-715")).toHaveTextContent(
        "sess-studio-default-715,sess-studio-work-715"
      );

      // 3. Peer goes offline with no 200; user switches scope from project P to All projects.
      peerOffline = true;
      await act(async () => {
        enableAllProjects();
        qc.setQueryData(computerRegistryKeys.list(), computersList());
        rerender(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <Harness715 allProjects={true} />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );
      });

      // Reopen the collapsed offline Studio section under All projects.
      const toggle = await waitFor(() => win1().getByTestId("win1-715-computer-cmp_studio-toggle"));
      if (toggle.getAttribute("aria-expanded") === "false") {
        await user.click(toggle);
      }

      // Default root from Window 2's cached project-P page IS eligible under All projects,
      // while denied work root MUST remain hidden.
      await waitFor(() => {
        expect(win1().getByText("Studio Default 715")).toBeVisible();
      });
      expect(win1().queryByText("Studio Work Secret 715")).toBeNull();
      expect(screen.getByTestId("win2-rows-715")).toHaveTextContent(
        "sess-studio-default-715,sess-studio-work-715"
      );
    } finally {
      qc.clear();
    }
  });

  it.each([true, false])(
    "keeps denied profile work cards hidden offline in Kanban Label columns with hideChildren=%s (#716)",
    async hideChildren => {
      const scopeId = `win-716-kanban-${String(hideChildren)}`;
      clearActiveWorkspaceSelection();

      const prioGroupRef = {
        computerId: "cmp_studio",
        profileId: "work",
        id: "grp-prio-work",
        name: "Priority",
      };
      const blockedLabelRef = {
        computerId: "local",
        profileId: "default",
        id: "lbl-blocked-loc",
        groupId: "grp-scope-loc",
        name: "Blocked",
        groupName: "Scope",
      };
      const boardLabelView = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        columnGroup: prioGroupRef,
        exclude: [blockedLabelRef],
      };
      const labelViewKey = sessionLabelViewKey("all", "default");
      sessionSidebarStore.trigger.groupByChanged({ scopeId, groupBy: "none" });
      sessionSidebarStore.trigger.computersChanged({ scopeId, computers: "together" });
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" });
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey: labelViewKey,
        view: boardLabelView,
      });

      const studioConnected = makeComputerFixture({
        id: "cmp_studio",
        name: "Studio",
        status: "connected",
        scopes: ["sessions:operate"],
      });
      const studioOffline = makeComputerFixture({
        id: "cmp_studio",
        name: "Studio",
        status: "offline",
        scopes: ["sessions:operate"],
      });
      let peerOffline = false;
      let workFacetsMode: "ok" | "403" | "503" = "ok";
      let workFacets503Hits = 0;
      let sawChildrenExcludeOnWorkFacet = false;
      const computersList = () => ({
        ...DEFAULT_COMPUTERS_LIST,
        computers: [peerOffline ? studioOffline : studioConnected],
      });

      const makeCatalog = (suffix: string, includePriority = true, includeScope = false) => ({
        revision: "c2",
        groups: [
          ...(includePriority
            ? [
                {
                  id: `grp-prio-${suffix}`,
                  name: "Priority",
                  name_key: "priority",
                  mode: "single",
                  position: 0,
                },
              ]
            : []),
          ...(includeScope
            ? [
                {
                  id: `grp-scope-${suffix}`,
                  name: "Scope",
                  name_key: "scope",
                  mode: "single",
                  position: 1,
                },
              ]
            : []),
        ],
        labels: [
          ...(includePriority
            ? [
                {
                  id: `lbl-urgent-${suffix}`,
                  group_id: `grp-prio-${suffix}`,
                  name: "Urgent",
                  name_key: "urgent",
                  color: "#EF4444",
                  position: 0,
                  archived: false,
                },
              ]
            : []),
          ...(includeScope
            ? [
                {
                  id: `lbl-blocked-${suffix}`,
                  group_id: `grp-scope-${suffix}`,
                  name: "Blocked",
                  name_key: "blocked",
                  color: "#3B82F6",
                  position: 0,
                  archived: false,
                },
              ]
            : []),
        ],
        page: { has_more: false, limit: 100 },
      });

      const makeBoardRow = (id: string, name: string, profileName: string, suffix: string) => ({
        ...primarySessionFixture,
        id,
        name,
        state: "running" as const,
        workspace_id: "ws_716",
        profile_name: profileName,
        label_root_id: id,
        session_labels: [
          {
            id: `lbl-urgent-${suffix}`,
            group_id: `grp-prio-${suffix}`,
            name: "Urgent",
            group_name: "Priority",
            color: "#EF4444",
          },
        ],
      });

      vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
          "http://localhost"
        );
        const isStudio = url.pathname.startsWith("/c/cmp_studio/");
        const profile = url.searchParams.get("profile") ?? "default";

        if (url.pathname.endsWith("/api/computers")) {
          return jsonResp(computersList());
        }
        if (url.pathname.endsWith("/api/profiles/selection")) {
          return jsonResp({ active: "default", view: "default" });
        }
        if (url.pathname.endsWith("/api/profiles")) {
          return jsonResp(
            isStudio
              ? [
                  { id: "default", name: "default", default: true },
                  { id: "work", name: "work" },
                ]
              : [{ id: "default", name: "default", default: true }]
          );
        }
        if (url.pathname.endsWith("/api/workspaces")) {
          return jsonResp({ workspaces: [] });
        }
        if (url.pathname.endsWith("/api/session-labels")) {
          if (!isStudio) return jsonResp(makeCatalog("loc", true, true));
          return jsonResp(
            profile === "work" ? makeCatalog("work", true, false) : makeCatalog("def", false, false)
          );
        }
        if (url.pathname.endsWith("/api/sessions/facets")) {
          const isActiveShelf =
            url.searchParams.get("archive") !== "only" && url.searchParams.get("later") !== "only";
          if (isStudio && profile === "work" && isActiveShelf) {
            if (url.searchParams.get("children") === "exclude") {
              sawChildrenExcludeOnWorkFacet = true;
            }
            if (workFacetsMode === "403") {
              return jsonResp({ code: "session_label_forbidden", error: "forbidden" }, 403);
            }
            if (workFacetsMode === "503") {
              workFacets503Hits += 1;
              return jsonResp({ code: "unavailable", error: "temporary outage" }, 503);
            }
          }
          if (isStudio && url.searchParams.get("all_profiles") === "true") {
            const base = makeFacets(2, "default");
            const single = makeFacets(1, "default").facets;
            return jsonResp({
              ...base,
              by_profile: [
                { profile_id: "default", facets: single },
                { profile_id: "work", facets: single },
              ],
            });
          }
          return jsonResp(makeFacets(1, profile));
        }
        if (url.pathname.endsWith("/api/sessions")) {
          if (isStudio && url.searchParams.get("all_profiles") === "true") {
            const rows = [
              {
                ...makeBoardRow("sess-def-716", "Studio Default Card 716", "default", "def"),
                session_labels: [],
              },
              makeBoardRow("sess-work-716", "Studio Work Secret Card 716", "work", "work"),
            ];
            return jsonResp({
              sessions: rows,
              page: { has_more: false, limit: 50, total: rows.length },
            });
          }
          const bucket = url.searchParams.get("label_bucket");
          const suffix = !isStudio ? "loc" : profile === "work" ? "work" : "def";
          const isStudioDefault = isStudio && profile !== "work";
          const matchesBucket = isStudioDefault
            ? bucket === "none" || bucket === null
            : bucket === `lbl-urgent-${suffix}` || bucket === null;
          const rows = !matchesBucket
            ? []
            : !isStudio
              ? [makeBoardRow("sess-loc-716", "Local Card 716", "default", "loc")]
              : profile === "work"
                ? [makeBoardRow("sess-work-716", "Studio Work Secret Card 716", "work", "work")]
                : [
                    {
                      ...makeBoardRow("sess-def-716", "Studio Default Card 716", "default", "def"),
                      session_labels: [],
                    },
                  ];
          return jsonResp({
            sessions: rows,
            label_catalog_revision: "c2",
            label_buckets: isStudioDefault
              ? [{ label_id: null, total: 1 }]
              : [
                  { label_id: `lbl-urgent-${suffix}`, total: 1 },
                  { label_id: null, total: 0 },
                ],
            page: { has_more: false, limit: 50, total: rows.length, unit: "thread" },
          });
        }
        if (url.pathname.endsWith("/api/settings/shell")) {
          return jsonResp({ config: { sessions: {} } });
        }
        if (url.pathname.endsWith("/session-folders")) {
          return jsonResp({ folders: [] });
        }
        return jsonResp({});
      });

      const qc = new QueryClient({
        defaultOptions: { queries: { retry: false, gcTime: 60_000, staleTime: 0 } },
      });
      qc.setQueryData(computerRegistryKeys.list(), computersList());

      function Board716Harness() {
        const board = useSessionsBoard({
          scope: { kind: "all" },
          hideChildren,
          sort: "last_activity",
          groupBy: "none",
          labelView: boardLabelView,
        });
        // Independent active all_profiles observer matching real Label columns offline population
        // (`exclude_instance_main: true`, `exclude_automation: true`) so `guardDeniedProfileSessionRows`
        // keeps this page cached across denial (#755).
        const independentObserver = useInfiniteQuery(
          sessionCatalogOptions(
            {
              all_workspaces: true,
              all_profiles: true,
              exclude_instance_main: true,
              exclude_automation: true,
            },
            "cmp_studio"
          )
        );
        return (
          <div>
            <div data-testid="independent-board-716-cache">
              {(independentObserver.data?.pages ?? [])
                .flatMap(p => p.sessions)
                .map(s => s.id)
                .join(",")}
            </div>
            <SessionsBoard
              board={board}
              labelBoard={
                board.labelSources
                  ? {
                      scope: { kind: "all" },
                      lens: { profile: "default" },
                      labelView: boardLabelView,
                      labelSources: board.labelSources,
                      onLabelViewChange: vi.fn(),
                      onToggleFold: vi.fn(),
                    }
                  : undefined
              }
              onOpen={vi.fn()}
            />
          </div>
        );
      }

      try {
        render(
          <QueryClientProvider client={qc}>
            <UIProvider reducedMotion="never" skipAnimations>
              <WindowScopeContext value={scopeId}>
                <Board716Harness />
              </WindowScopeContext>
            </UIProvider>
          </QueryClientProvider>
        );
        const store = getLabelFacetDenialStore(qc)!;

        // 1. Online 200: both Studio default + work cards render, Urgent counts Local + Work (2),
        //    and the independent observer caches both Studio roots.
        await waitFor(() => {
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
          expect(screen.getByText("Studio Work Secret Card 716")).toBeVisible();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "2"
          );
          expect(screen.getByTestId("independent-board-716-cache")).toHaveTextContent(
            "sess-def-716,sess-work-716"
          );
        });
        if (hideChildren) {
          expect(sawChildrenExcludeOnWorkFacet).toBe(true);
        }

        // 1b. Control phase (no veto, #755): disconnect with no denial and prove the independent
        //     observer's cached page actually restores Studio Work Secret Card 716 offline.
        peerOffline = true;
        await act(async () => {
          qc.setQueryData(computerRegistryKeys.list(), computersList());
        });
        await waitFor(() => {
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "1"
          );
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
          expect(screen.getByText("Studio Work Secret Card 716")).toBeVisible();
        });
        peerOffline = false;
        await act(async () => {
          qc.setQueryData(computerRegistryKeys.list(), computersList());
        });
        await waitFor(() => {
          expect(screen.getByText("Studio Work Secret Card 716")).toBeVisible();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "2"
          );
        });

        // 2. work /facets returns 403 while still online (#729): work card and its count vanish
        //    immediately, default stays visible, denial notice shows with zero Retry, while the
        //    independent observer keeps the work page cached in QueryClient (#755).
        workFacetsMode = "403";
        await act(async () => {
          await qc.invalidateQueries({
            predicate: q => q.queryKey[5] === "facets",
          });
        });
        await waitFor(() => {
          expect(store.getDeniedCount()).toBe(1);
          expect(screen.queryByText("Studio Work Secret Card 716")).toBeNull();
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "1"
          );
          expect(screen.getByTestId("board-label-source-denied")).toBeVisible();
        });
        expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
        expect(screen.getByTestId("independent-board-716-cache")).toHaveTextContent(
          "sess-def-716,sess-work-716"
        );

        // 3. Online 503 on the same facet stays denied (#729): work stays hidden, zero Retry.
        workFacetsMode = "503";
        await act(async () => {
          await qc.invalidateQueries({
            predicate: q => q.queryKey[5] === "facets",
          });
        });
        await waitFor(() => {
          expect(workFacets503Hits).toBeGreaterThanOrEqual(1);
        });
        expect(screen.queryByText("Studio Work Secret Card 716")).toBeNull();
        expect(screen.getByText("Studio Default Card 716")).toBeVisible();
        expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe("1");
        expect(screen.getByTestId("board-label-source-denied")).toBeVisible();
        expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

        // 4. Peer goes offline with no 200 (#716, #755): the independent observer's compatible page
        //    is STILL in QueryClient, default stays visible from offline cache, while denied work
        //    card MUST NOT appear regardless of hideChildren.
        expect(screen.getByTestId("independent-board-716-cache")).toHaveTextContent(
          "sess-def-716,sess-work-716"
        );
        peerOffline = true;
        await act(async () => {
          qc.setQueryData(computerRegistryKeys.list(), computersList());
        });
        await waitFor(() => {
          expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "1"
          );
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
        });
        expect(screen.queryByText("Studio Work Secret Card 716")).toBeNull();
        expect(screen.getByTestId("independent-board-716-cache")).toHaveTextContent(
          "sess-def-716,sess-work-716"
        );

        // 5. Peer reconnects and the same facet returns 200 (#729): work card and count restore.
        peerOffline = false;
        workFacetsMode = "ok";
        await act(async () => {
          qc.setQueryData(computerRegistryKeys.list(), computersList());
        });
        await act(async () => {
          await qc.invalidateQueries({
            predicate: q => q.queryKey[5] === "facets",
          });
        });
        await waitFor(() => {
          expect(store.getDeniedCount()).toBe(0);
          expect(screen.getByText("Studio Work Secret Card 716")).toBeVisible();
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "2"
          );
        });
        expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
      } finally {
        qc.clear();
      }
    }
  );
});
