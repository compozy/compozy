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
import { sessionCatalogOptions, sessionFacetsOptions } from "../../lib/session-catalog-options";
import {
  getLabelFacetDenialStore,
  isLabelFacetDeniedForOfflineFallback,
} from "../../lib/session-label-facet-denial";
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

function makeFacets(all: number, profileId: string): SessionCatalogFacetsPayload {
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
    label_catalog_revision: "c2",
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
      expect(winB().getByText(/Studio Work Secret/)).toBeVisible();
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

      // 3. Window B (no search, subagents=exclude) refreshes with 200 AFTER Window A's 403,
      //    then Window A receives 503 while pages still return 200.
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
      });
      expect(facetDenialStore.getDeniedCount()).toBe(countAfter403);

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
      expect(facetDenialStore.getDeniedCount()).toBe(countAfter403);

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
      expect(facetDenialStore.getDeniedCount()).toBe(countAfter403);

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

  it("matches offline fallback populations without leaking across narrower/wider subagents or unfiltered windows (#701)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 60_000 } },
    });
    const store = getLabelFacetDenialStore(qc)!;
    const forbidden = Object.assign(new Error("forbidden"), {
      status: 403,
      code: "session_label_forbidden",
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
      // Case A: 403 on subagents=exclude (normal List without search) vetoes offline body,
      // Pinned shelf, grouped list, AND offline search (subagents=include, #684), but not all_profiles.
      const excludeOpts = sessionFacetsOptions(
        { ...baseFacet, subagents: "exclude" },
        "cmp_studio"
      );
      await expect(
        qc.fetchQuery({
          queryKey: excludeOpts.queryKey,
          queryFn: async () => {
            throw forbidden;
          },
        })
      ).rejects.toThrow("forbidden");

      expect(store.getDeniedCount()).toBe(1);
      // List body offline (pinned=exclude, subagents=exclude)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          { ...baseFacet, pinned: "exclude", subagents: "exclude" },
          "cmp_studio"
        )
      ).toBe(true);
      // Offline search after 403 without search (subagents=include, #684)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          { ...baseFacet, q: "ABC", pinned: "exclude", subagents: "include" },
          "cmp_studio"
        )
      ).toBe(true);
      // Offline Pinned shelf (pinned=only, label_view omitted)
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
      // Offline grouped by label (label_group_by set)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          { ...baseFacet, pinned: "exclude", subagents: "exclude", label_group_by: "grp-priority" },
          "cmp_studio"
        )
      ).toBe(true);
      // Unfiltered all_profiles second window is never vetoed
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            all_profiles: true,
            exclude_instance_main: true,
            exclude_automation: true,
            pinned: "exclude",
            subagents: "exclude",
          },
          "cmp_studio"
        )
      ).toBe(false);

      // Post-denial 200 on subagents=exclude at revision c3 releases the denial.
      const excludeC3Opts = sessionFacetsOptions(
        { ...baseFacet, label_catalog_revision: "c3", subagents: "exclude" },
        "cmp_studio"
      );
      await qc.fetchQuery({
        queryKey: excludeC3Opts.queryKey,
        queryFn: async () => makeFacets(1, "work"),
      });
      expect(store.getDeniedCount()).toBe(0);

      // Case B: Coarse offline veto (#719, #723 Note A): while any denial exists for
      // (cmp_studio, work), every label-constrained/label-authorized offline read for that
      // profile is vetoed regardless of scope/population/sort/group, while ordinary unfiltered
      // reads (including single-profile reads with no label auth params) remain untouched.
      const includeOpts = sessionFacetsOptions(
        { ...baseFacet, workspace_ids: ["ws_peer_p"], subagents: "include" },
        "cmp_studio"
      );
      await expect(
        qc.fetchQuery({
          queryKey: includeOpts.queryKey,
          queryFn: async () => {
            throw forbidden;
          },
        })
      ).rejects.toThrow("forbidden");

      expect(store.getDeniedCount()).toBe(1);
      // Scope changed from project P to All projects (#715)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          { ...baseFacet, pinned: "exclude", subagents: "exclude" },
          "cmp_studio"
        )
      ).toBe(true);
      // Label-sort-only read (no label predicates, #723 Note A / #724)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            profile: "work",
            label_sort_group: "grp-prio",
            label_catalog_revision: "c2",
            label_view: "threads",
          },
          "cmp_studio"
        )
      ).toBe(true);
      // Group-by-only read (no label predicates, #723 Note A / #724)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            profile: "work",
            label_group_by: "grp-prio",
            label_catalog_revision: "c2",
            label_view: "threads",
          },
          "cmp_studio"
        )
      ).toBe(true);
      // Lane-bucket read (label_group_by + label_bucket, no predicates, #723 Note A / #724)
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            profile: "work",
            label_group_by: "grp-prio",
            label_bucket: "lbl-urgent",
            label_catalog_revision: "c2",
            label_view: "rows",
          },
          "cmp_studio"
        )
      ).toBe(true);
      // Ordinary unfiltered single-profile read (no label auth/filter params) stays open
      expect(
        isLabelFacetDeniedForOfflineFallback(
          qc,
          {
            all_workspaces: true,
            profile: "work",
            include_labels: true,
            exclude_instance_main: true,
            exclude_automation: true,
            pinned: "exclude",
            subagents: "exclude",
          },
          "cmp_studio"
        )
      ).toBe(false);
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
        return (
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

        // 1. Online 200: both Studio default + work cards render, and Urgent counts Local + Work (2).
        await waitFor(() => {
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
          expect(screen.getByText("Studio Work Secret Card 716")).toBeVisible();
          expect(screen.getByTestId("board-label-column-count-lbl-urgent-loc").textContent).toBe(
            "2"
          );
        });
        if (hideChildren) {
          expect(sawChildrenExcludeOnWorkFacet).toBe(true);
        }

        // 2. work /facets returns 403 while still online (#729): work card and its count vanish
        //    immediately, default stays visible, denial notice shows with zero Retry.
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

        // 4. Peer goes offline with no 200 (#716): even if a cached work pane page exists in
        //    QueryClient (e.g. from another window), default stays visible from offline cache while
        //    denied work card MUST NOT appear regardless of hideChildren.
        qc.setQueryData(
          [
            "computer",
            "cmp_studio",
            "sessions",
            "list",
            "all",
            "page",
            {
              all_workspaces: true,
              exclude_instance_main: true,
              include_labels: true,
              label_bucket: "lbl-urgent-work",
              label_catalog_revision: "c2",
              label_group_by: "grp-prio-work",
              label_view: "threads",
              limit: 50,
              profile: "work",
              skip_total: true,
              sort: "last_activity",
              status: "active",
            },
            "first-page",
          ],
          {
            sessions: [
              makeBoardRow("sess-work-716", "Studio Work Secret Card 716", "work", "work"),
            ],
            label_catalog_revision: "c2",
            label_buckets: [
              { label_id: "lbl-urgent-work", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 50, total: 1, unit: "thread" },
          }
        );
        peerOffline = true;
        await act(async () => {
          qc.setQueryData(computerRegistryKeys.list(), computersList());
        });
        await waitFor(() => {
          expect(screen.queryByText("Studio Work Secret Card 716")).toBeNull();
          expect(screen.getByText("Studio Default Card 716")).toBeVisible();
        });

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
