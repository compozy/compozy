// Suite: Kanban board label gating, multi-profile/peer Status + Later/Archive reads, sort, Hide children split, and label swimlanes
// Invariant: Kanban Status + Later/Archive never fall back to unfiltered reads or cached ordinary cards when
//            catalogs are loading/failed/denied/impossible; multi-profile local and isolated remote peers
//            read per-profile without all_profiles or local-lens leakage; sort propagates on labelReadContext;
//            Hide children suspends in Label Columns and restores in Status; label swimlanes
//            stay mutually exclusive with conventional grouping for both label modes.
// Owning layer: hooks & lib (systems/session/hooks, systems/session/lib)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { resetProfileViews, setProfileView } from "@/systems/profiles/stores/profile-view-store";
import { SHELL_WORKTREE_SCOPE, type DataScope } from "@/systems/workspace";

import { SessionApiError } from "../../adapters/session-api-errors";
import { SessionBoardCard } from "../../components/session-board/session-board-card";
import { SessionBoardCardSlot } from "../../components/session-board/session-board-card-slot";
import { SessionsBoard } from "../../components/session-board/sessions-board";
import { SessionsBoardComputerBandView } from "../../components/session-board/sessions-board-computer-band";
import { SessionsBoardSwimlane } from "../../components/session-board/sessions-board-swimlane";
import { buildComputerBands } from "../../lib/session-board-computer-lanes";
import { buildBoardLabelLaneRead, gatedBoardColumns } from "../../lib/session-board-label-status";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import { getUnlabeledCatalogDenialStore } from "../../lib/session-unlabeled-catalog-denial";
import { sessionKeys } from "../../lib/query-keys";
import { isSessionBoardQueryKey } from "../../lib/session-catalog-options";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import type { SessionLabelRef, SessionLabelViewState } from "../../lib/session-labels-types";
import type { SessionListGroupBy, SessionListSort } from "../../lib/session-list-preferences";
import { sessionSidebarStore } from "../use-session-sidebar-state";
import { useComputerSessionsSources } from "../use-computer-sessions-sources";
import { useSessionsBoard } from "../use-sessions-board";
import { useDeniedComputerSource } from "../use-unlabeled-catalog-denial";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
}

function makeSession(
  id: string,
  title: string,
  opts: {
    profile?: string;
    workspaceId?: string;
    computerId?: string;
    archived?: boolean;
    labels?: Array<{
      id: string;
      group_id: string | null;
      name: string;
      name_key: string;
      color: string;
      position: number;
      archived: boolean;
    }>;
  } = {}
) {
  return {
    id,
    name: title,
    title,
    agent_name: "claude",
    status: "working",
    board_column: "working",
    workspace_id: opts.workspaceId ?? "ws_alpha",
    profile_id: opts.profile ?? "default",
    profile_name: opts.profile ?? "default",
    created_at: "2026-12-15T10:00:00Z",
    updated_at: "2026-12-15T10:00:00Z",
    last_activity_at: "2026-12-15T10:00:00Z",
    archived_at: opts.archived ? "2026-12-15T10:00:00Z" : null,
    label_root_id: id,
    labels: opts.labels ?? [],
    ...(opts.computerId ? { computerId: opts.computerId } : {}),
  };
}

function makeCatalog(revision: string, prefix: string, includeMultiple = false) {
  const groups = [
    {
      id: `${prefix}-grp-prio`,
      name: "Priority",
      name_key: "priority",
      mode: "single" as const,
      position: 0,
    },
    ...(includeMultiple
      ? [
          {
            id: `${prefix}-grp-area`,
            name: "Area",
            name_key: "area",
            mode: "multiple" as const,
            position: 1,
          },
        ]
      : []),
  ];
  const labels = [
    {
      id: `${prefix}-lbl-urgent`,
      group_id: `${prefix}-grp-prio`,
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      position: 0,
      archived: false,
    },
    ...(includeMultiple
      ? [
          {
            id: `${prefix}-lbl-web`,
            group_id: `${prefix}-grp-area`,
            name: "Web",
            name_key: "web",
            color: "#3B82F6",
            position: 0,
            archived: false,
          },
        ]
      : []),
  ];
  return { revision, groups, labels };
}

function makeFacetsBody(working: number, revision?: string) {
  const counts = {
    all: working,
    working,
    needs_you: 0,
    idle: 0,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working, waiting: 0, in_review: 0, done: 0 },
  };
  return {
    facets: counts,
    by_workspace: [{ workspace_id: "ws_alpha", facets: counts }],
    by_profile: [],
    later: 0,
    ...(revision ? { label_catalog_revision: revision } : {}),
  };
}

const SCOPE_ALL: DataScope = { kind: "all" };

function defaultShellSettingsResponse(
  url: URL,
  computers: "separate" | "together" = "separate"
): Response | null {
  if (url.pathname === "/api/settings/shell") {
    return jsonResp({
      config: {
        sessions: { sort: "created", group_by: "project", computers },
      },
    });
  }
  if (url.pathname.endsWith("/api/agents") || url.pathname.endsWith("/api/agents/instances")) {
    return jsonResp({ agents: [], instances: [] });
  }
  if (
    url.pathname.endsWith("/api/workspaces/layout") ||
    url.pathname.endsWith("/api/workspace-folders")
  ) {
    return jsonResp({ folders: [], placements: [] });
  }
  return null;
}

afterEach(() => {
  vi.restoreAllMocks();
  resetProfileViews();
  sessionSidebarStore.trigger.computerScopeChanged({
    scopeId: SHELL_WORKTREE_SCOPE,
    computerScope: "all",
  });
  sessionSidebarStore.trigger.groupByChanged({
    scopeId: SHELL_WORKTREE_SCOPE,
    groupBy: "project",
  });
});

describe("Kanban board label gating, multi-profile/peer reads, sort, Hide children, and Status swimlanes", () => {
  it("Should gate single-profile No labels against 503/403 catalog refreshes with zero unfiltered fetches or cached leaks, recover on 503 retry, and return true empty on impossible filters", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });

    let catalogMode: "ok" | "503" | "403" = "ok";
    const recordedUrls: string[] = [];

    const labeledSession = makeSession("sess-labeled", "Labeled Root", {
      labels: [
        {
          id: "local-lbl-urgent",
          group_id: "local-grp-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
      ],
    });
    const unlabeledSession = makeSession("sess-unlabeled", "Unlabeled Root");
    const laterLabeled = makeSession("sess-later-labeled", "Later Labeled");
    const laterUnlabeled = makeSession("sess-later-unlabeled", "Later Unlabeled");
    const archLabeled = makeSession("sess-arch-labeled", "Arch Labeled", { archived: true });
    const archUnlabeled = makeSession("sess-arch-unlabeled", "Arch Unlabeled", { archived: true });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      recordedUrls.push(url.pathname + url.search);

      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        if (catalogMode === "503") return jsonResp({ error: "outage" }, 503);
        if (catalogMode === "403")
          return jsonResp({ error: "denied", code: "remote_scope_denied" }, 403);
        return jsonResp(makeCatalog("c1", "local"));
      }
      if (url.pathname === "/api/sessions/facets") {
        const unlabeled = url.searchParams.get("unlabeled") === "true";
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        return jsonResp(makeFacetsBody(unlabeled ? 1 : 2, rev));
      }
      if (url.pathname === "/api/sessions") {
        const unlabeled = url.searchParams.get("unlabeled") === "true";
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};
        if (url.searchParams.get("later") === "only") {
          const rows = unlabeled ? [laterUnlabeled] : [laterLabeled, laterUnlabeled];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 50, total: rows.length },
            ...revMeta,
          });
        }
        if (url.searchParams.get("archive") === "only") {
          const rows = unlabeled ? [archUnlabeled] : [archLabeled, archUnlabeled];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 50, total: rows.length },
            ...revMeta,
          });
        }
        if (url.searchParams.get("board_column") === "working") {
          const rows = unlabeled ? [unlabeledSession] : [labeledSession, unlabeledSession];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 50, total: rows.length },
            ...revMeta,
          });
        }
        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 50, total: 0 },
          ...revMeta,
        });
      }
      return jsonResp({});
    });

    const { result, rerender } = renderHook(
      ({ labelView, sort }: { labelView: SessionLabelViewState; sort: SessionListSort }) =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort,
          groupBy: "none",
          labelView,
        }),
      {
        initialProps: {
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
          sort: "name" as SessionListSort,
        },
        wrapper: wrap(qc),
      }
    );

    const workingCol = () => result.current.columns.find(c => c.id === "working")!;

    // 1. Ordinary browsing primes cache with both labeled + unlabeled cards in Status, Later, and Archive.
    await waitFor(() => {
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-labeled", "sess-unlabeled"]);
      expect(result.current.later.sessions.map(s => s.id)).toEqual([
        "sess-later-labeled",
        "sess-later-unlabeled",
      ]);
      expect(result.current.archive.sessions.map(s => s.id)).toEqual([
        "sess-arch-labeled",
        "sess-arch-unlabeled",
      ]);
    });

    // 2. Enable `No labels`: Status, Later, and Archive send unlabeled=true + rev=c1 + sort=name.
    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    rerender({ labelView: noLabelsView, sort: "name" });
    await waitFor(() => {
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-unlabeled"]);
      expect(workingCol().count).toBe(1);
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["sess-later-unlabeled"]);
      expect(result.current.archive.sessions.map(s => s.id)).toEqual(["sess-arch-unlabeled"]);
    });
    expect(
      recordedUrls.some(
        u =>
          u.startsWith("/api/sessions?") &&
          u.includes("unlabeled=true") &&
          u.includes("label_catalog_revision=c1") &&
          u.includes("sort=name")
      )
    ).toBe(true);

    // 3. Catalog refresh fails with 503: zero unfiltered session/facets fetches, zero cached leaks, failure="initial".
    catalogMode = "503";
    const before503 = recordedUrls.length;
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(workingCol().failure).toBe("initial");
      expect(workingCol().sessions).toEqual([]);
      expect(workingCol().count).toBeUndefined();
      expect(result.current.later.failure).toBe("initial");
      expect(result.current.later.sessions).toEqual([]);
      expect(result.current.archive.failure).toBe("initial");
      expect(result.current.archive.sessions).toEqual([]);
    });
    const during503 = recordedUrls.slice(before503);
    expect(
      during503.filter(u => u.startsWith("/api/sessions") && !u.includes("unlabeled=true"))
    ).toEqual([]);

    // 4. Retry on 503 recovers catalog and restores constrained `No labels` reads.
    catalogMode = "ok";
    act(() => {
      workingCol().retry();
    });
    await waitFor(() => {
      expect(workingCol().failure).toBeNull();
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-unlabeled"]);
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["sess-later-unlabeled"]);
    });

    // 5. Catalog refresh fails with 403: zero leaks and retry is a non-retryable NOOP.
    catalogMode = "403";
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(workingCol().failure).toBe("initial");
      expect(workingCol().sessions).toEqual([]);
      expect(result.current.later.failure).toBe("initial");
    });
    const beforeDeniedRetry = recordedUrls.length;
    act(() => {
      workingCol().retry();
    });
    expect(recordedUrls.slice(beforeDeniedRetry)).toEqual([]);

    // 6. Clearing the filter restores ordinary browsing immediately even while catalog stays 403.
    rerender({ labelView: DEFAULT_SESSION_LABEL_VIEW_STATE, sort: "name" });
    await waitFor(() => {
      expect(workingCol().failure).toBeNull();
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-labeled", "sess-unlabeled"]);
    });

    // 7. Proven impossible positive filter (catalog ok, label from another source): true empty, zero session fetches.
    catalogMode = "ok";
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(result.current.labelSources?.sources[0]?.status).toBe("ok");
    });
    const beforeImpossible = recordedUrls.length;
    const impossibleView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: "cmp_other",
          profileId: "work",
          id: "lbl-nonexistent",
          fallbackName: "Nonexistent",
          fallbackNameKey: "nonexistent",
        },
      ],
    };
    rerender({ labelView: impossibleView, sort: "name" });
    await waitFor(() => {
      expect(workingCol().failure).toBeNull();
      expect(workingCol().loading).toBe(false);
      expect(workingCol().sessions).toEqual([]);
      expect(workingCol().count).toBe(0);
      expect(result.current.later.count).toBe(0);
      expect(result.current.archive.count).toBe(0);
    });
    expect(recordedUrls.slice(beforeImpossible).filter(u => u.startsWith("/api/sessions"))).toEqual(
      []
    );

    qc.clear();
  });

  it("Should route 2-profile local All profiles Status + Later/Archive through per-profile reads (zero all_profiles with predicates), isolate 403 partial profile, and gate all-blocked 503 with retry", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "aggregate" });

    let defaultCatStatus: "ok" | "503" = "ok";
    let workCatStatus: "ok" | "403" | "503" = "ok";
    const sessionRequests: URL[] = [];

    const defSession = makeSession("sess-def-b", "Beta Default", { profile: "default" });
    const workSession = makeSession("sess-work-a", "Alpha Work", { profile: "work" });
    const defLater = makeSession("sess-def-later", "Later Default", { profile: "default" });
    const workArch = makeSession("sess-work-arch", "Arch Work", {
      profile: "work",
      archived: true,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const profile = url.searchParams.get("profile");

      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
          {
            id: "work",
            name: "work",
            is_default: false,
            color: "#10B981",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        if (profile === "work") {
          if (workCatStatus === "403") return jsonResp({ error: "denied" }, 403);
          if (workCatStatus === "503") return jsonResp({ error: "outage" }, 503);
          return jsonResp(makeCatalog("c2", "work"));
        }
        if (defaultCatStatus === "503") return jsonResp({ error: "outage" }, 503);
        return jsonResp(makeCatalog("c1", "default"));
      }
      if (url.pathname === "/api/sessions") {
        sessionRequests.push(url);
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};
        if (url.searchParams.get("later") === "only") {
          const rows = profile === "default" ? [defLater] : [];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        if (url.searchParams.get("archive") === "only") {
          const rows = profile === "work" ? [workArch] : [];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        if (url.searchParams.get("board_column") === "working") {
          const rows = profile === "work" ? [workSession] : [defSession];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 40, total: 0 },
          ...revMeta,
        });
      }
      return jsonResp(makeFacetsBody(0));
    });

    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const { result } = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "name",
          groupBy: "none",
          labelView: noLabelsView,
        }),
      { wrapper: wrap(qc) }
    );

    const workingCol = () => result.current.columns.find(c => c.id === "working")!;

    // 1. Merges both local profiles in Name order (Alpha Work before Beta Default) with exact combined totals.
    await waitFor(() => {
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-work-a", "sess-def-b"]);
      expect(workingCol().count).toBe(2);
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["sess-def-later"]);
      expect(result.current.later.count).toBe(1);
      expect(result.current.archive.sessions.map(s => s.id)).toEqual(["sess-work-arch"]);
      expect(result.current.archive.count).toBe(1);
    });

    // Zero all_profiles=true requests were ever issued; both profiles sent their exact revisions + sort=name.
    expect(sessionRequests.some(u => u.searchParams.get("all_profiles") === "true")).toBe(false);
    expect(
      sessionRequests.some(
        u =>
          u.searchParams.get("profile") === "default" &&
          u.searchParams.get("label_catalog_revision") === "c1" &&
          u.searchParams.get("sort") === "name"
      )
    ).toBe(true);
    expect(
      sessionRequests.some(
        u =>
          u.searchParams.get("profile") === "work" &&
          u.searchParams.get("label_catalog_revision") === "c2" &&
          u.searchParams.get("sort") === "name"
      )
    ).toBe(true);

    // 2. Partial denial (work 403, default ok): default stays visible with its accessible partial total (1), work cards never leak.
    workCatStatus = "403";
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-def-b"]);
      expect(workingCol().count).toBe(1);
      expect(result.current.archive.sessions).toEqual([]);
      expect(result.current.archive.count).toBe(0);
    });

    // 3. All profiles blocked (503): columns + Later/Archive show failure="initial" and retry recovers both.
    defaultCatStatus = "503";
    workCatStatus = "503";
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer(LOCAL_COMPUTER_ID).labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(workingCol().failure).toBe("initial");
      expect(workingCol().sessions).toEqual([]);
      expect(result.current.later.failure).toBe("initial");
      expect(result.current.archive.failure).toBe("initial");
    });

    defaultCatStatus = "ok";
    workCatStatus = "ok";
    act(() => {
      workingCol().retry();
    });
    await waitFor(() => {
      expect(workingCol().failure).toBeNull();
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-work-a", "sess-def-b"]);
      expect(workingCol().count).toBe(2);
    });

    qc.clear();
  });

  it("Should scope an isolated single remote peer to the peer's own profiles without local-lens leakage or all_profiles label reads", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Local lens is a profile that does NOT exist on the remote peer!
    setProfileView({ kind: "profile", profile: "local-only" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "cmp_studio",
    });

    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: "cmp_studio",
          name: "Studio",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    const remoteSessionUrls: URL[] = [];
    const peerDefaultSession = makeSession("sess-peer-def", "Peer Default", {
      profile: "default",
      computerId: "cmp_studio",
    });
    const peerWorkSession = makeSession("sess-peer-work", "Alpha Peer Work", {
      profile: "work",
      computerId: "cmp_studio",
    });
    const peerLater = makeSession("sess-peer-later", "Peer Later", {
      profile: "work",
      computerId: "cmp_studio",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const profile = url.searchParams.get("profile");

      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/c/cmp_studio/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/c/cmp_studio/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
          {
            id: "work",
            name: "work",
            is_default: false,
            color: "#10B981",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "local-only",
            name: "local-only",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/c/cmp_studio/api/session-labels") {
        return jsonResp(
          profile === "work" ? makeCatalog("r2", "peer-work") : makeCatalog("r1", "peer-def")
        );
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("l1", "local"));
      }
      if (url.pathname === "/c/cmp_studio/api/sessions") {
        remoteSessionUrls.push(url);
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};
        if (url.searchParams.get("later") === "only") {
          const rows = profile === "work" ? [peerLater] : [];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        if (url.searchParams.get("board_column") === "working") {
          const rows = profile === "work" ? [peerWorkSession] : [peerDefaultSession];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 40, total: 0 },
          ...revMeta,
        });
      }
      return jsonResp(makeFacetsBody(0));
    });

    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const { result } = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "name",
          groupBy: "none",
          labelView: noLabelsView,
        }),
      { wrapper: wrap(qc) }
    );

    const workingCol = () => result.current.columns.find(c => c.id === "working")!;

    await waitFor(() => {
      expect(workingCol().sessions.map(s => s.id)).toEqual(["sess-peer-work", "sess-peer-def"]);
      expect(workingCol().count).toBe(2);
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["sess-peer-later"]);
      expect(result.current.later.count).toBe(1);
    });

    // Never leaks local-only lens or sends all_profiles=true on the peer!
    expect(remoteSessionUrls.some(u => u.searchParams.get("profile") === "local-only")).toBe(false);
    expect(remoteSessionUrls.some(u => u.searchParams.get("all_profiles") === "true")).toBe(false);
    expect(
      remoteSessionUrls.some(
        u =>
          u.searchParams.get("profile") === "default" &&
          u.searchParams.get("label_catalog_revision") === "r1" &&
          u.searchParams.get("sort") === "name"
      )
    ).toBe(true);
    expect(
      remoteSessionUrls.some(
        u =>
          u.searchParams.get("profile") === "work" &&
          u.searchParams.get("label_catalog_revision") === "r2" &&
          u.searchParams.get("sort") === "name"
      )
    ).toBe(true);

    qc.clear();
  });

  it("Should propagate effective board sort on labelReadContext, suspend Hide children only in Label Columns, and suspend conventional grouping for both label modes", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });

    const test4Urls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      test4Urls.push(url.pathname + url.search);
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("c1", "local", true));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(0));
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const priorityGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "local-grp-prio",
      fallbackName: "Priority",
      fallbackGroupMode: "single",
    };
    const areaMultipleRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "local-grp-area",
      fallbackName: "Area",
    };

    const { result, rerender } = renderHook(
      ({
        hideChildren,
        sort,
        groupBy,
        labelView,
      }: {
        hideChildren: boolean;
        sort: SessionListSort;
        groupBy: SessionListGroupBy;
        labelView: SessionLabelViewState;
      }) =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren,
          sort,
          groupBy,
          labelView,
        }),
      {
        initialProps: {
          hideChildren: true,
          sort: "name" as SessionListSort,
          groupBy: "project" as SessionListGroupBy,
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
        },
        wrapper: wrap(qc),
      }
    );

    // Wait for catalog to load so Area's multiple mode is known.
    await waitFor(() => {
      expect({
        sources: result.current.labelSources?.sources.map(s => [
          s.profileId,
          s.status,
          s.groups.length,
          s.error,
        ]),
        urls: test4Urls.filter(u => u.includes("label") || u.includes("profile")),
      }).toEqual({
        sources: [["default", "ok", 2, undefined]],
        urls: expect.arrayContaining([expect.stringContaining("/api/session-labels")]),
      });
      expect(result.current.labelSources?.facets.length).toBeGreaterThanOrEqual(2);
    });

    // 1. Status + Hide children ON + Sort Name + Group by Project:
    expect(result.current.groupBy).toBe("project");
    expect(result.current.labelReadContext?.baseFilters.children).toBe("exclude");
    expect(result.current.labelReadContext?.baseFilters.sort).toBe("name");
    expect(result.current.labelReadContext?.sort).toBe("name");

    // 2. Manual sort maps via sessionBoardSort to last_activity on labelReadContext.
    rerender({
      hideChildren: true,
      sort: "manual",
      groupBy: "project",
      labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
    });
    expect(result.current.labelReadContext?.baseFilters.sort).toBe("last_activity");

    // 3. Label Columns (`columnGroup: Priority`): suspends Hide children AND conventional groupBy, keeps sort Name.
    rerender({
      hideChildren: true,
      sort: "name",
      groupBy: "project",
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: priorityGroupRef },
    });
    expect(result.current.groupBy).toBe("none");
    expect(result.current.columns).toEqual([]);
    expect(result.current.lanes).toBeNull();
    expect(result.current.labelReadContext?.baseFilters.children).toBeUndefined();
    expect(result.current.labelReadContext?.baseFilters.sort).toBe("name");

    // 4. Returning to Status (`columnGroup: null`) restores Hide children AND Project grouping.
    rerender({
      hideChildren: true,
      sort: "name",
      groupBy: "project",
      labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
    });
    expect(result.current.groupBy).toBe("project");
    expect(result.current.labelReadContext?.baseFilters.children).toBe("exclude");

    // 5. Status Single-group swimlanes (`groupBy: Priority`, `columnGroup: null`): mutually exclusive with Project, keeps Hide children!
    rerender({
      hideChildren: true,
      sort: "name",
      groupBy: "project",
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: priorityGroupRef },
    });
    expect(result.current.groupBy).toBe("none");
    expect(result.current.columns).toEqual([]);
    expect(result.current.lanes).toBeNull();
    expect(result.current.labelReadContext?.baseFilters.children).toBe("exclude");
    expect(result.current.labelReadContext?.baseFilters.sort).toBe("name");

    // 6. A saved Multiple group without a cached mode still overrides Project grouping.
    rerender({
      hideChildren: true,
      sort: "name",
      groupBy: "project",
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: areaMultipleRef },
    });
    expect(result.current.groupBy).toBe("none");
    expect(result.current.columns).toEqual([]);
    expect(result.current.lanes).toBeNull();
    expect(result.current.labelReadContext?.baseFilters.sort).toBe("name");
    expect(result.current.labelReadContext?.baseFilters.children).toBe("exclude");

    qc.clear();
  });

  it("Should read remote Project and Profile swimlanes per eligible profile under label sort/filter without all_profiles+label_sort_group 400s, honoring blocked/impossible gates", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "together",
    });

    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: "cmp_remote",
          name: "Studio",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    const remoteLaneSessionUrls: URL[] = [];
    let remoteWorkCatStatus: "ok" | "503" = "ok";
    const remoteDefaultSession = {
      ...makeSession("sess-rem-def", "Storefront Default", {
        profile: "default",
        workspaceId: "ws_storefront",
        computerId: "cmp_remote",
      }),
      label_root_id: "sess-rem-def",
      label_sort_key: {
        value_class: 0,
        value_id: "rem-def-lbl-urgent",
        position: 0,
        archived: false,
        created_at: "2026-12-15T10:00:00Z",
        root_id: "sess-rem-def",
      },
    };
    const remoteWorkSession = {
      ...makeSession("sess-rem-work", "Storefront Work", {
        profile: "work",
        workspaceId: "ws_storefront",
        computerId: "cmp_remote",
      }),
      label_root_id: "sess-rem-work",
      label_sort_key: {
        value_class: 0,
        value_id: "rem-work-lbl-urgent",
        position: 0,
        archived: false,
        created_at: "2026-12-15T11:00:00Z",
        root_id: "sess-rem-work",
      },
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const profile = url.searchParams.get("profile");

      const shellResp = defaultShellSettingsResponse(url, "together");
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_local", name: "LocalApp" }] });
      }
      if (url.pathname === "/c/cmp_remote/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_storefront", name: "storefront" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/c/cmp_remote/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
          {
            id: "work",
            name: "work",
            is_default: false,
            color: "#10B981",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("l1", "local"));
      }
      if (url.pathname === "/c/cmp_remote/api/session-labels") {
        if (profile === "work") {
          if (remoteWorkCatStatus === "503") return jsonResp({ error: "outage" }, 503);
          return jsonResp({
            revision: "rw1",
            groups: [
              {
                id: "rem-work-grp-stage",
                name: "Stage",
                name_key: "stage",
                mode: "single",
                position: 0,
              },
            ],
            labels: [
              {
                id: "rem-work-lbl-qa",
                group_id: "rem-work-grp-stage",
                name: "QA",
                name_key: "qa",
                color: "#10B981",
                position: 0,
                archived: false,
              },
            ],
          });
        }
        return jsonResp(makeCatalog("rd1", "rem-def"));
      }
      if (url.pathname === "/c/cmp_remote/api/sessions/facets") {
        const counts = {
          all: 2,
          working: 2,
          needs_you: 0,
          idle: 0,
          finished: 0,
          terminal_approvals: 0,
          instances_needing_attention: 0,
          board: { needs_you: 0, working: 2, waiting: 0, in_review: 0, done: 0 },
        };
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        return jsonResp({
          facets: counts,
          by_workspace: [{ workspace_id: "ws_storefront", facets: counts }],
          by_profile: [
            { profile_id: "default", facets: { ...counts, all: 1, working: 1 } },
            { profile_id: "work", facets: { ...counts, all: 1, working: 1 } },
          ],
          later: 0,
          ...(rev ? { label_catalog_revision: rev } : {}),
        });
      }
      if (url.pathname === "/api/sessions/facets") {
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        return jsonResp(makeFacetsBody(1, rev));
      }
      if (url.pathname === "/c/cmp_remote/api/sessions") {
        remoteLaneSessionUrls.push(url);
        // Simulate real Go server 400 when all_profiles is mixed with label_sort_group!
        if (
          url.searchParams.get("all_profiles") === "true" &&
          url.searchParams.get("label_sort_group")
        ) {
          return jsonResp({ error: "incompatible scope, bucket, view or order" }, 400);
        }
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};
        if (url.searchParams.get("board_column") === "working") {
          const rows = profile === "work" ? [remoteWorkSession] : [remoteDefaultSession];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 40, total: 0 },
          ...revMeta,
        });
      }
      const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
      return jsonResp({
        sessions: [],
        page: { has_more: false, limit: 40, total: 0 },
        ...(rev ? { label_catalog_revision: rev } : {}),
      });
    });

    const sortPriorityView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: {
        computerId: LOCAL_COMPUTER_ID,
        profileId: "default",
        id: "local-grp-prio",
        fallbackGroupName: "Priority",
        fallbackGroupNameKey: "priority",
        fallbackGroupMode: "single",
      },
    };

    function BoardProjectSwimlaneHarness({
      labelView,
      groupBy,
    }: {
      labelView: SessionLabelViewState;
      groupBy: SessionListGroupBy;
    }) {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "created",
        groupBy,
        labelView,
      });
      const remoteLane = (board.lanes ?? []).find(lane => lane.group.computerId === "cmp_remote");
      if (!remoteLane) return <div data-testid="waiting-remote-lane" />;
      return (
        <SessionBoardCardSlot value={SessionBoardCard}>
          <SessionsBoardSwimlane
            collapsedColumns={{}}
            currentSessionId={null}
            lane={remoteLane}
            onColumnCollapsedChange={() => undefined}
            onOpen={() => undefined}
            selectionRow={{ key: "lane:remote", rank: 0 }}
            workspaceNameOf={board.workspaceNameOf}
          />
        </SessionBoardCardSlot>
      );
    }

    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <BoardProjectSwimlaneHarness groupBy="project" labelView={sortPriorityView} />
        </UIProvider>
      </QueryClientProvider>
    );

    // Both remote profiles' cards in `storefront` render without dropping profile 2 (`work`).
    await waitFor(() => {
      expect(screen.getByText("Storefront Default")).toBeVisible();
      expect(screen.getByText("Storefront Work")).toBeVisible();
    });

    // Zero all_profiles=true requests with label_sort_group; both profiles scoped to ws_storefront.
    expect(
      remoteLaneSessionUrls.some(
        u =>
          u.searchParams.get("all_profiles") === "true" &&
          Boolean(u.searchParams.get("label_sort_group"))
      )
    ).toBe(false);
    expect(
      remoteLaneSessionUrls.some(
        u =>
          u.searchParams.get("profile") === "default" &&
          (u.searchParams.get("workspace_id") === "ws_storefront" ||
            u.searchParams.get("workspace_ids") === "ws_storefront") &&
          u.searchParams.get("label_sort_group") === "rem-def-grp-prio" &&
          u.searchParams.get("sort") === "label"
      )
    ).toBe(true);
    expect(
      remoteLaneSessionUrls.some(
        u =>
          u.searchParams.get("profile") === "work" &&
          (u.searchParams.get("workspace_id") === "ws_storefront" ||
            u.searchParams.get("workspace_ids") === "ws_storefront") &&
          u.searchParams.get("label_catalog_revision") === "rw1"
      )
    ).toBe(true);

    // Partial failure (work catalog 503): healthy sibling `default` card remains visible, zero 400s.
    remoteWorkCatStatus = "503";
    await act(async () => {
      await qc.invalidateQueries({
        queryKey: sessionKeys.forComputer("cmp_remote").labelCatalogs(),
      });
    });
    await waitFor(() => {
      expect(screen.getByText("Storefront Default")).toBeVisible();
      expect(screen.queryByText("Storefront Work")).toBeNull();
    });

    // Switching to Group by Profile (with All profiles active) isolates the remote profile lane to its own profile only.
    remoteWorkCatStatus = "ok";
    const beforeProfileSwitch = remoteLaneSessionUrls.length;
    act(() => {
      setProfileView({ kind: "aggregate" });
    });
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <BoardProjectSwimlaneHarness groupBy="profile" labelView={sortPriorityView} />
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByText("Storefront Default")).toBeVisible();
    });
    const profileLaneCalls = remoteLaneSessionUrls
      .slice(beforeProfileSwitch)
      .filter(u => u.searchParams.get("board_column") === "working");
    expect(profileLaneCalls.length).toBeGreaterThan(0);
    expect(profileLaneCalls.every(u => u.searchParams.get("profile") === "default")).toBe(true);
    expect(profileLaneCalls.some(u => u.searchParams.get("all_profiles") === "true")).toBe(false);

    qc.clear();
  });

  it("Should read Separate ungrouped computer bands per eligible profile under label sort/filter and return true empty on emptyRemoteMatch without remote session fetches", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "separate",
    });

    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: "cmp_band",
          name: "BandStudio",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    const remoteBandUrls: URL[] = [];
    const bandDefaultSession = makeSession("sess-band-def", "Band Default Card", {
      profile: "default",
      workspaceId: "ws_remote_app",
      computerId: "cmp_band",
    });
    const bandWorkSession = makeSession("sess-band-work", "Band Work Card", {
      profile: "work",
      workspaceId: "ws_remote_app",
      computerId: "cmp_band",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const profile = url.searchParams.get("profile");

      const shellResp = defaultShellSettingsResponse(url, "separate");
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [
            { id: "ws_local_only", name: "LocalOnly" },
            { id: "ws_shared", name: "SharedApp" },
          ],
        });
      }
      if (url.pathname === "/c/cmp_band/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_remote_app", name: "SharedApp" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/c/cmp_band/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
          {
            id: "work",
            name: "work",
            is_default: false,
            color: "#10B981",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("l1", "local"));
      }
      if (url.pathname === "/c/cmp_band/api/session-labels") {
        return jsonResp(profile === "work" ? makeCatalog("bw1", "bw") : makeCatalog("bd1", "bd"));
      }
      if (url.pathname === "/c/cmp_band/api/sessions/facets") {
        const counts = {
          all: 1,
          working: 1,
          needs_you: 0,
          idle: 0,
          finished: 0,
          terminal_approvals: 0,
          instances_needing_attention: 0,
          board: { needs_you: 0, working: 1, waiting: 0, in_review: 0, done: 0 },
        };
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        return jsonResp({
          facets: counts,
          by_workspace: [{ workspace_id: "ws_remote_app", facets: counts }],
          by_profile: [{ profile: profile ?? "default", facets: counts }],
          later: 0,
          ...(rev ? { label_catalog_revision: rev } : {}),
        });
      }
      if (url.pathname === "/c/cmp_band/api/sessions") {
        remoteBandUrls.push(url);
        if (url.searchParams.get("all_profiles") === "true") {
          return jsonResp({ error: "all_profiles forbidden with label predicates" }, 400);
        }
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};
        if (url.searchParams.get("board_column") === "working") {
          const rows = profile === "work" ? [bandWorkSession] : [bandDefaultSession];
          return jsonResp({
            sessions: rows,
            page: { has_more: false, limit: 40, total: rows.length },
            ...revMeta,
          });
        }
        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 40, total: 0 },
          ...revMeta,
        });
      }
      if (url.pathname === "/api/sessions/facets") {
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        return jsonResp(makeFacetsBody(0, rev));
      }
      const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
      return jsonResp({
        sessions: [],
        page: { has_more: false, limit: 40, total: 0 },
        ...(rev ? { label_catalog_revision: rev } : {}),
      });
    });

    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    function SeparateBandHarness({ scope }: { scope: DataScope }) {
      const board = useSessionsBoard({
        scope,
        hideChildren: false,
        sort: "name",
        groupBy: "none",
        labelView: noLabelsView,
      });
      const remoteBand = (board.computerBands ?? []).find(band => band.source.key === "cmp_band");
      if (!remoteBand) return <div data-testid="waiting-remote-band" />;
      return (
        <SessionBoardCardSlot value={SessionBoardCard}>
          <SessionsBoardComputerBandView
            band={remoteBand}
            rank={0}
            row={{
              collapsedColumns: {},
              currentSessionId: null,
              onColumnCollapsedChange: () => undefined,
              onOpen: () => undefined,
              workspaceNameOf: remoteBand.workspaceNameOf,
            }}
          />
        </SessionBoardCardSlot>
      );
    }

    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SeparateBandHarness scope={SCOPE_ALL} />
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByText("Band Default Card")).toBeVisible();
      expect(screen.getByText("Band Work Card")).toBeVisible();
    });
    expect(remoteBandUrls.some(u => u.searchParams.get("all_profiles") === "true")).toBe(false);
    expect(
      remoteBandUrls.some(
        u =>
          u.searchParams.get("profile") === "default" &&
          u.searchParams.get("unlabeled") === "true" &&
          u.searchParams.get("label_catalog_revision") === "bd1"
      )
    ).toBe(true);
    expect(
      remoteBandUrls.some(
        u =>
          u.searchParams.get("profile") === "work" &&
          u.searchParams.get("unlabeled") === "true" &&
          u.searchParams.get("label_catalog_revision") === "bw1"
      )
    ).toBe(true);

    // Focus a local-only project absent on `cmp_band`: emptyRemoteMatch -> true empty, zero new remote session fetches!
    const beforeLocalOnly = remoteBandUrls.length;
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SeparateBandHarness scope={{ kind: "project", workspaceId: "ws_local_only" }} />
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.queryByText("Band Default Card")).toBeNull();
      expect(screen.queryByText("Band Work Card")).toBeNull();
    });
    expect(remoteBandUrls.slice(beforeLocalOnly)).toEqual([]);

    qc.clear();
  });

  it("Should keep This computer local-only in Kanban Columns Priority and Status Group by Priority when an eligible peer is connected, while All computers still includes the peer", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerId = "cmp_peer_scope_iso";
    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Studio Peer",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "together",
    });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "local",
    });

    const localCat = makeCatalog("lc-iso-1", "loc");
    const peerCatBase = makeCatalog("pc-iso-1", "peer");
    const peerCat = {
      ...peerCatBase,
      labels: [
        ...peerCatBase.labels,
        {
          id: "peer-lbl-exclusive",
          group_id: "peer-grp-prio",
          name: "PeerExclusive",
          name_key: "peerexclusive",
          color: "#0EA5E9",
          position: 1,
          archived: false,
        },
      ],
    };

    const localUrgent = makeSession("s-local-prio", "Local Priority Card", {
      profile: "default",
      labels: [localCat.labels[0]!],
    });
    const peerUrgent = makeSession("s-peer-prio", "Peer Priority Card", {
      profile: "default",
      computerId: peerId,
      labels: [peerCat.labels[0]!],
    });

    const peerSessionUrls: URL[] = [];
    const peerCatalogUrls: URL[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url,
        "http://localhost"
      );
      const common = defaultShellSettingsResponse(url, "together");
      if (common) return common;

      const isPeer = url.pathname.startsWith(`/c/${peerId}/`);
      if (url.pathname.endsWith("/api/profiles")) {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname.endsWith("/api/workspaces")) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname.endsWith("/api/session-labels")) {
        if (isPeer) {
          peerCatalogUrls.push(url);
          if (url.searchParams.get("archived") === "true") {
            return jsonResp({ revision: "pc-iso-1", groups: [], labels: [], has_more: false });
          }
          return jsonResp(peerCat);
        }
        if (url.searchParams.get("archived") === "true") {
          return jsonResp({ revision: "lc-iso-1", groups: [], labels: [], has_more: false });
        }
        return jsonResp(localCat);
      }
      if (url.pathname.endsWith("/api/sessions/facets")) {
        return jsonResp(makeFacetsBody(1, isPeer ? "pc-iso-1" : "lc-iso-1"));
      }
      if (url.pathname.endsWith("/api/sessions")) {
        if (isPeer) peerSessionUrls.push(url);
        const catRev = isPeer ? "pc-iso-1" : "lc-iso-1";
        const urgentId = isPeer ? "peer-lbl-urgent" : "loc-lbl-urgent";
        const row = isPeer ? peerUrgent : localUrgent;
        const bucket = url.searchParams.get("label_bucket");
        const isHead =
          url.searchParams.get("limit") === "1" && url.searchParams.has("label_group_by");
        const view = url.searchParams.get("label_view");
        const unit = view === "threads" ? "thread" : "row";
        const buckets = isPeer
          ? [
              { label_id: urgentId, total: 1 },
              { label_id: "peer-lbl-exclusive", total: 0 },
              { label_id: null, total: 0 },
            ]
          : [
              { label_id: urgentId, total: 1 },
              { label_id: null, total: 0 },
            ];
        if (isHead) {
          return jsonResp({
            sessions: [],
            ancestors: [],
            label_catalog_revision: catRev,
            label_buckets: buckets,
            page: { has_more: false, limit: 1, total: 1, unit },
          });
        }
        if (bucket === urgentId) {
          const col = url.searchParams.get("board_column");
          const matchesCol = !col || col === "working";
          return jsonResp({
            sessions: matchesCol ? [row] : [],
            ancestors: [],
            label_catalog_revision: catRev,
            label_buckets: buckets,
            page: { has_more: false, limit: 40, total: matchesCol ? 1 : 0, unit },
          });
        }
        return jsonResp({
          sessions: [],
          ancestors: [],
          label_catalog_revision: catRev,
          label_buckets: buckets,
          page: { has_more: false, limit: 40, total: 0, unit },
        });
      }
      return jsonResp({});
    });

    const priorityRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "loc-grp-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };

    const columnsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: priorityRef,
    };
    const swimlanesView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: priorityRef,
    };

    function BoardScopeHarness({ labelView }: { labelView: SessionLabelViewState }) {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "created",
        groupBy: "none",
        labelView,
      });
      const facetOptionNames = (board.labelSources?.facets ?? []).flatMap(f =>
        f.options.map(o => o.label.name)
      );
      return (
        <div>
          <output data-testid="board-together-flag">{String(Boolean(board.together))}</output>
          <output data-testid="board-label-source-computers">
            {(board.labelSources?.sources ?? []).map(s => s.computerId).join(",")}
          </output>
          <output data-testid="board-facet-options">{facetOptionNames.join(",")}</output>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SessionsBoard
              board={board}
              labelBoard={
                board.labelSources
                  ? {
                      scope: SCOPE_ALL,
                      lens: { profile: "default" },
                      labelView,
                      labelSources: board.labelSources,
                      onLabelViewChange: () => undefined,
                      onToggleFold: () => undefined,
                    }
                  : undefined
              }
              onOpen={() => undefined}
            />
          </SessionBoardCardSlot>
        </div>
      );
    }

    // 1. This computer + All projects + Columns: Priority -> local only (zero peer cards/counts/queries/choices).
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <BoardScopeHarness labelView={columnsView} />
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByText("Local Priority Card")).toBeVisible();
    });
    expect(screen.getByTestId("board-together-flag")).toHaveTextContent("false");
    expect(screen.getByTestId("board-label-source-computers")).toHaveTextContent(LOCAL_COMPUTER_ID);
    expect(screen.getByTestId("board-facet-options")).not.toHaveTextContent("PeerExclusive");
    expect(screen.getByTestId("board-label-column-count-loc-lbl-urgent")).toHaveTextContent("1");
    expect(screen.queryByText("Peer Priority Card")).toBeNull();
    expect(peerSessionUrls).toEqual([]);
    expect(peerCatalogUrls).toEqual([]);

    // 2. This computer + All projects + Status -> Group by: Priority -> local only (zero peer cards/counts/queries).
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <BoardScopeHarness labelView={swimlanesView} />
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-label-lane-loc-lbl-urgent")).toBeVisible();
      expect(screen.getByText("Local Priority Card")).toBeVisible();
    });
    expect(screen.getByTestId("board-together-flag")).toHaveTextContent("false");
    expect(screen.getByTestId("sessions-board-label-lane-loc-lbl-urgent-count")).toHaveTextContent(
      "1"
    );
    expect(screen.queryByText("Peer Priority Card")).toBeNull();
    expect(peerSessionUrls).toEqual([]);
    expect(peerCatalogUrls).toEqual([]);

    // 3. Switch to All computers (Together) -> both Columns Priority and Status Group by Priority include the peer.
    act(() => {
      sessionSidebarStore.trigger.computerScopeChanged({
        scopeId: SHELL_WORKTREE_SCOPE,
        computerScope: "all",
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("board-together-flag")).toHaveTextContent("true");
      expect(screen.getByText("Local Priority Card")).toBeVisible();
      expect(screen.getByText("Peer Priority Card")).toBeVisible();
    });
    expect(screen.getByTestId("board-facet-options")).toHaveTextContent("PeerExclusive");
    expect(screen.getByTestId("sessions-board-label-lane-urgent-count")).toHaveTextContent("2");
    expect(peerSessionUrls.length).toBeGreaterThan(0);

    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <BoardScopeHarness labelView={columnsView} />
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByTestId("board-label-column-count-loc-lbl-urgent")).toHaveTextContent("2");
      expect(screen.getByText("Local Priority Card")).toBeVisible();
      expect(screen.getByText("Peer Priority Card")).toBeVisible();
    });

    qc.clear();
  });

  it("Should drop cards and totals on labeled single-profile continuation 503/403, restart Retry at page 1 across delayed/second failure, and keep unfiltered paging unchanged (#335)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });

    const laterCalls: Array<string | null> = [];
    const workingCalls: Array<string | null> = [];
    const archiveCalls: Array<string | null> = [];
    let laterPage1Attempt = 0;
    let workingPage1Attempt = 0;
    let resolveDelayedLaterRetry: ((resp: Response) => void) | null = null;
    let workingFacetCount = 4;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("c3", "loc"));
      }
      if (url.pathname === "/api/sessions/facets") {
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const counts = {
          all: workingFacetCount + 1,
          working: workingFacetCount,
          needs_you: 0,
          idle: 1,
          finished: 0,
          terminal_approvals: 0,
          instances_needing_attention: 0,
          board: { needs_you: 0, working: workingFacetCount, waiting: 0, in_review: 0, done: 1 },
        };
        return jsonResp({
          facets: counts,
          by_workspace: [{ workspace_id: "ws_alpha", facets: counts }],
          by_profile: [{ profile: "default", facets: counts }],
          later: 0,
          ...(rev ? { label_catalog_revision: rev } : {}),
        });
      }
      if (url.pathname === "/api/sessions") {
        const cursor = url.searchParams.get("cursor");
        const rev = url.searchParams.get("label_catalog_revision") ?? undefined;
        const revMeta = rev ? { label_catalog_revision: rev } : {};

        if (url.searchParams.get("later") === "only") {
          laterCalls.push(cursor);
          if (cursor === "later-c2") {
            return jsonResp({ error: "temporary outage" }, 503);
          }
          laterPage1Attempt += 1;
          if (laterPage1Attempt === 1) {
            return jsonResp({
              sessions: [makeSession("later-1", "Later One")],
              page: { has_more: true, next_cursor: "later-c2", limit: 50, total: 5 },
              ...revMeta,
            });
          }
          if (laterPage1Attempt === 2) {
            return await new Promise<Response>(resolve => {
              resolveDelayedLaterRetry = resolve;
            });
          }
          return jsonResp({
            sessions: [makeSession("later-fresh", "Later Fresh")],
            page: { has_more: false, limit: 50, total: 2 },
            ...revMeta,
          });
        }

        if (url.searchParams.get("archive") === "only") {
          archiveCalls.push(cursor);
          if (cursor === "arch-c2") {
            return jsonResp({ error: "forbidden", code: "session_label_forbidden" }, 403);
          }
          return jsonResp({
            sessions: [makeSession("arch-1", "Archived One", { archived: true })],
            page: { has_more: true, next_cursor: "arch-c2", limit: 50, total: 3 },
            ...revMeta,
          });
        }

        if (url.searchParams.get("board_column") === "working") {
          workingCalls.push(cursor);
          if (cursor === "work-c2") {
            return jsonResp({ error: "temporary outage" }, 503);
          }
          workingPage1Attempt += 1;
          if (workingPage1Attempt === 1) {
            return jsonResp({
              sessions: [makeSession("work-1", "Working One")],
              page: { has_more: true, next_cursor: "work-c2", limit: 50, total: 4 },
              ...revMeta,
            });
          }
          return jsonResp({
            sessions: [makeSession("work-fresh", "Working Fresh")],
            page: { has_more: false, limit: 50, total: 2 },
            ...revMeta,
          });
        }

        if (url.searchParams.get("board_column") === "done") {
          return jsonResp({
            sessions: [makeSession("done-1", "Done One")],
            page: { has_more: false, limit: 50, total: 1 },
            ...revMeta,
          });
        }

        return jsonResp({
          sessions: [],
          page: { has_more: false, limit: 50, total: 0 },
          ...revMeta,
        });
      }
      return jsonResp({});
    });

    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const { result, unmount } = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "last_activity",
          groupBy: "none",
          labelView: noLabelsView,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["later-1"]);
      expect(result.current.later.count).toBe(5);
      expect(result.current.later.hasMore).toBe(true);
      expect(result.current.archive.sessions.map(s => s.id)).toEqual(["arch-1"]);
      expect(result.current.archive.count).toBe(3);
      const workingCol = result.current.columns.find(c => c.id === "working");
      expect(workingCol?.sessions.map(s => s.id)).toEqual(["work-1"]);
      expect(workingCol?.count).toBe(4);
      const doneCol = result.current.columns.find(c => c.id === "done");
      expect(doneCol?.sessions.map(s => s.id)).toEqual(["done-1"]);
      expect(doneCol?.count).toBe(1);
    });

    // 1. Later page 2 fails with 503 -> immediately drops stale cards & total/count.
    act(() => {
      result.current.later.loadMore();
    });
    await waitFor(() => {
      expect(result.current.later.failure).toBe("initial");
      expect(result.current.later.sessions).toEqual([]);
      expect(result.current.later.total).toBeUndefined();
      expect(result.current.later.count).toBeUndefined();
      expect(result.current.later.hasMore).toBe(false);
    });
    expect(laterCalls).toEqual([null, "later-c2"]);

    // 2. Delayed Retry hits page 1 (cursor === null), keeping 0 stale cards/totals while pending.
    act(() => {
      result.current.later.retry();
    });
    await waitFor(() => {
      expect(laterCalls).toEqual([null, "later-c2", null]);
      expect(result.current.later.retrying).toBe(true);
    });
    expect(result.current.later.sessions).toEqual([]);
    expect(result.current.later.total).toBeUndefined();
    expect(result.current.later.count).toBeUndefined();

    // 3. Second failure (503) before real success -> stays empty with no stale cards/totals.
    await act(async () => {
      resolveDelayedLaterRetry?.(jsonResp({ error: "still down" }, 503));
    });
    await waitFor(() => {
      expect(result.current.later.retrying).toBe(false);
      expect(result.current.later.failure).toBe("initial");
    });
    expect(result.current.later.sessions).toEqual([]);
    expect(result.current.later.total).toBeUndefined();
    expect(result.current.later.count).toBeUndefined();

    // 4. Subsequent Retry succeeds from page 1 -> fresh cards & total appear cleanly.
    act(() => {
      result.current.later.retry();
    });
    await waitFor(() => {
      expect(result.current.later.failure).toBeNull();
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["later-fresh"]);
      expect(result.current.later.total).toBe(2);
      expect(result.current.later.count).toBe(2);
    });
    expect(laterCalls).toEqual([null, "later-c2", null, null]);

    // 5. Status column (`working`) page 2 fails 503 -> drops cards & hides stale facets.board.working count, while `done` stays intact.
    act(() => {
      result.current.columns.find(c => c.id === "working")!.loadMore();
    });
    await waitFor(() => {
      const workingCol = result.current.columns.find(c => c.id === "working")!;
      expect(workingCol.failure).toBe("initial");
      expect(workingCol.sessions).toEqual([]);
      expect(workingCol.count).toBeUndefined();
      expect(workingCol.hasMore).toBe(false);
    });
    expect(result.current.columns.find(c => c.id === "done")?.count).toBe(1);
    expect(result.current.columns.find(c => c.id === "done")?.sessions.map(s => s.id)).toEqual([
      "done-1",
    ]);

    workingFacetCount = 2;
    act(() => {
      result.current.columns.find(c => c.id === "working")!.retry();
    });
    await waitFor(() => {
      const workingCol = result.current.columns.find(c => c.id === "working")!;
      expect(workingCol.failure).toBeNull();
      expect(workingCol.sessions.map(s => s.id)).toEqual(["work-fresh"]);
      expect(workingCol.count).toBe(2);
    });
    expect(workingCalls).toEqual([null, "work-c2", null]);

    // 6. Archive page 2 returns 403 -> drops cards/total, marks denied without Retry, persists across remount on same QueryClient!
    act(() => {
      result.current.archive.loadMore();
    });
    await waitFor(() => {
      expect(result.current.archive.denied).toBe(true);
      expect(result.current.archive.failure).toBeNull();
      expect(result.current.archive.sessions).toEqual([]);
      expect(result.current.archive.count).toBeUndefined();
    });
    const archiveCallsAtDenial = archiveCalls.length;
    act(() => {
      result.current.archive.retry();
    });
    expect(archiveCalls.length).toBe(archiveCallsAtDenial);

    unmount();
    const remounted = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "last_activity",
          groupBy: "none",
          labelView: noLabelsView,
        }),
      { wrapper: wrap(qc) }
    );
    expect(remounted.result.current.archive.denied).toBe(true);
    expect(remounted.result.current.archive.failure).toBeNull();
    expect(remounted.result.current.archive.sessions).toEqual([]);
    expect(remounted.result.current.archive.count).toBeUndefined();
    expect(archiveCalls.length).toBe(archiveCallsAtDenial);

    remounted.unmount();
    qc.clear();
  });

  it("Should preserve ordinary unfiltered single-profile board continuation paging and cursor Retry (#335)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });

    const laterCalls: Array<string | null> = [];
    let failPage2Once = true;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("c3", "loc"));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(0));
      }
      if (url.pathname === "/api/sessions" && url.searchParams.get("later") === "only") {
        const cursor = url.searchParams.get("cursor");
        laterCalls.push(cursor);
        if (cursor === "plain-c2") {
          if (failPage2Once) {
            failPage2Once = false;
            return jsonResp({ error: "transient" }, 503);
          }
          return jsonResp({
            sessions: [makeSession("plain-later-2", "Plain Later Two")],
            page: { has_more: false, limit: 50, total: 5 },
          });
        }
        return jsonResp({
          sessions: [makeSession("plain-later-1", "Plain Later One")],
          page: { has_more: true, next_cursor: "plain-c2", limit: 50, total: 5 },
        });
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const { result, unmount } = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "last_activity",
          groupBy: "none",
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["plain-later-1"]);
      expect(result.current.later.count).toBe(5);
      expect(result.current.later.hasMore).toBe(true);
    });

    // Unfiltered page-2 503 keeps page-1 cards/total and failure === "more".
    const callsBeforeLoadMore = laterCalls.length;
    act(() => {
      result.current.later.loadMore();
    });
    await waitFor(() => {
      expect(result.current.later.failure).toBe("more");
      expect(result.current.later.sessions.map(s => s.id)).toEqual(["plain-later-1"]);
      expect(result.current.later.count).toBe(5);
      expect(result.current.later.hasMore).toBe(true);
    });

    // Retry resumes from the exact same cursor `plain-c2`.
    act(() => {
      result.current.later.retry();
    });
    await waitFor(() => {
      expect(result.current.later.failure).toBeNull();
      expect(result.current.later.sessions.map(s => s.id)).toEqual([
        "plain-later-1",
        "plain-later-2",
      ]);
      expect(result.current.later.count).toBe(5);
    });
    expect(laterCalls.slice(callsBeforeLoadMore)).toEqual(["plain-c2", "plain-c2"]);

    unmount();
    qc.clear();
  });

  it("Should send the filters and the search of the window on every read of the board", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    const reads: URLSearchParams[] = [];
    const facetReads: URLSearchParams[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: null,
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") return jsonResp(makeCatalog("c1", "loc"));
      if (url.pathname === "/api/sessions/facets") {
        facetReads.push(url.searchParams);
        return jsonResp(makeFacetsBody(9));
      }
      if (url.pathname === "/api/sessions") reads.push(url.searchParams);
      const isWorking = url.searchParams.get("board_column") === "working";
      const sessions = isWorking ? [makeSession("fix", "Fix it")] : [];
      return jsonResp({ sessions, page: { has_more: false, limit: 50, total: sessions.length } });
    });
    const { result, unmount } = renderHook(
      () =>
        useSessionsBoard({
          scope: SCOPE_ALL,
          hideChildren: false,
          sort: "last_activity",
          groupBy: "none",
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
          filterParams: { q: "fix", search_fields: "title_agent", agents: ["claude"] },
        }),
      { wrapper: wrap(qc) }
    );
    await waitFor(() => {
      const working = result.current.columns.find(({ id }) => id === "working");
      expect(working?.sessions.map(({ id }) => id)).toEqual(["fix"]);
    });
    expect(reads.map(query => [query.get("q"), query.get("agents")])).toEqual(
      reads.map(() => ["fix", "claude"])
    );
    // The daemon counts with the filters but without the search, so the board shows no such count.
    await waitFor(() => expect(facetReads.length).toBeGreaterThan(0));
    expect(facetReads.every(query => query.get("agents") === "claude")).toBe(true);
    expect(result.current.columns.map(({ count }) => count)).toEqual(
      result.current.columns.map(() => undefined)
    );
    unmount();
    qc.clear();
  });

  it("Should propagate denied gate without Retry or totals for a single denied remote peer under Unlabeled Kanban Status while keeping Retry working for 503 (#608)", async () => {
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    function LiveBoardHarness({ labelView }: { labelView: SessionLabelViewState }) {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "last_activity",
        groupBy: "none",
        labelView,
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    const makePeerRegistry = (peerId: string, name: string) => ({
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name,
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    // 1. 403 remote_scope_denied on the sole scoped remote peer with Unlabeled filter active:
    //    denial notice appears, columns/shelves drop counts, and ZERO Retry buttons exist in DOM.
    const qc403 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "cmp_studio_608",
    });
    qc403.setQueryData(
      computersListOptions(true).queryKey,
      makePeerRegistry("cmp_studio_608", "Studio")
    );

    const fetch403Spy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (
        url.pathname === "/api/workspaces" ||
        url.pathname === "/c/cmp_studio_608/api/workspaces"
      ) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles" || url.pathname === "/c/cmp_studio_608/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("c1", "loc"));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(0));
      }
      if (url.pathname === "/c/cmp_studio_608/api/sessions/facets") {
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      if (url.pathname === "/c/cmp_studio_608/api/session-labels") {
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const deniedRender = render(
      <QueryClientProvider client={qc403}>
        <UIProvider>
          <LiveBoardHarness labelView={unlabeledView} />
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      const stripNotice = screen.getByTestId("computer-load-denied-cmp_studio_608");
      expect(stripNotice).toHaveAttribute("role", "status");
      expect(stripNotice).toHaveTextContent("Access to sessions on Studio was denied.");
      expect(screen.getByTestId("sessions-board-column-denied-working")).toHaveAttribute(
        "role",
        "status"
      );
    });
    expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);
    expect(screen.queryByTestId("sessions-board-column-count-working")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-later-retry")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-archive-retry")).not.toBeInTheDocument();

    deniedRender.unmount();
    fetch403Spy.mockRestore();
    qc403.clear();

    // 2. 503 transport failure on the sole scoped remote peer with Unlabeled filter active:
    //    Retry stays visible and clicking it refetches facets and recovers the peer's session card.
    const qc503 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "cmp_studio_503",
    });
    qc503.setQueryData(
      computersListOptions(true).queryKey,
      makePeerRegistry("cmp_studio_503", "FlakyStudio")
    );

    let peerFacetsStatus: 503 | 200 = 503;
    let peerFacetsCalls = 0;
    const recoveredSession = makeSession("sess-peer-503-ok", "Recovered Peer Session", {
      profile: "default",
      computerId: "cmp_studio_503",
    });

    const fetch503Spy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (
        url.pathname === "/api/workspaces" ||
        url.pathname === "/c/cmp_studio_503/api/workspaces"
      ) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles" || url.pathname === "/c/cmp_studio_503/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (
        url.pathname === "/api/session-labels" ||
        url.pathname === "/c/cmp_studio_503/api/session-labels"
      ) {
        return jsonResp(makeCatalog("c1", "peer"));
      }
      if (url.pathname === "/c/cmp_studio_503/api/sessions/facets") {
        peerFacetsCalls += 1;
        if (peerFacetsStatus === 503) {
          return jsonResp({ error: "unavailable" }, 503);
        }
        return jsonResp(makeFacetsBody(1));
      }
      if (url.pathname === "/c/cmp_studio_503/api/sessions") {
        const col = url.searchParams.get("board_column");
        if (col === "working") {
          return jsonResp({
            sessions: [recoveredSession],
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 50, total: 1 },
          });
        }
        return jsonResp({
          sessions: [],
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 50, total: 0 },
        });
      }
      return jsonResp(makeFacetsBody(0));
    });

    const failedRender = render(
      <QueryClientProvider client={qc503}>
        <UIProvider>
          <LiveBoardHarness labelView={unlabeledView} />
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-column-error-working")).toHaveAttribute(
        "role",
        "alert"
      );
    });
    const retryButtons = screen.getAllByRole("button", { name: /^retry$/i });
    expect(retryButtons.length).toBeGreaterThan(0);

    const callsBeforeRetry = peerFacetsCalls;
    peerFacetsStatus = 200;
    fireEvent.click(retryButtons[0]!);

    await waitFor(() => {
      expect(peerFacetsCalls).toBeGreaterThan(callsBeforeRetry);
      expect(screen.getByText("Recovered Peer Session")).toBeInTheDocument();
      expect(screen.getByTestId("sessions-board-column-count-working")).toHaveTextContent("1");
    });

    failedRender.unmount();
    fetch503Spy.mockRestore();
    qc503.clear();
  });

  it("Should evict once per denial transition without refetch-looping facets or probe across 5 host rerenders (#615)", async () => {
    const peerId = "cmp_peer_615";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Peer615",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });
    // Pre-seed a non-list cached query for the peer to confirm one-time eviction on denial.
    const staleDetailKey = sessionKeys.forComputer(peerId).detail("ws_alpha", "stale-sess-615");
    qc.setQueryData(staleDetailKey, { id: "stale-sess-615", name: "Stale" });

    let facetsFetches = 0;
    let probeFetches = 0;
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces" || url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(1));
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        facetsFetches += 1;
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        probeFetches += 1;
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const hostHook = renderHook(
      ({ tick }: { tick: number }) => {
        const sources = useComputerSessionsSources({
          scope: SCOPE_ALL,
          lens: { profile: "default" },
          shelf: "active",
          showAutomation: false,
        });
        const peer = sources.sources.find(s => s.key === peerId);
        const effectivePeer = useDeniedComputerSource(
          peer ?? sources.sources[0]!,
          { limit: 1, all_profiles: true },
          Boolean(peer)
        );
        return { tick, peer, effectivePeer };
      },
      { initialProps: { tick: 0 }, wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(hostHook.result.current.peer?.read).toBe("denied");
      expect(hostHook.result.current.effectivePeer.read).toBe("denied");
      expect(facetsFetches).toBe(1);
      expect(probeFetches).toBe(1);
      expect(qc.getQueryData(staleDetailKey)).toBeUndefined();
    });

    // Rerender the host 5 times: must NOT recreate/refetch facets or probe.
    for (let tick = 1; tick <= 5; tick += 1) {
      hostHook.rerender({ tick });
      await act(async () => {
        await Promise.resolve();
      });
    }

    expect(facetsFetches).toBe(1);
    expect(probeFetches).toBe(1);
    expect(hostHook.result.current.peer?.read).toBe("denied");
    expect(hostHook.result.current.peer?.count).toBeNull();
    expect(hostHook.result.current.peer?.facets).toBeUndefined();

    hostHook.unmount();
    fetchSpy.mockRestore();
    qc.clear();
  });

  it("Should keep Kanban Separate Working-403 + probe-200 bounded across eviction and unmount orders with real useSessionsBoard, SessionsBoard, and useComputerSessionsSources, then recover on Working 200 (#627/#628)", async () => {
    vi.useFakeTimers();
    const peerId = "cmp_peer_sep_loop_627";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "separate",
    });
    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Studio",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    let workingMode: "403" | "ok" = "403";
    let workingFetches = 0;
    let probeFetches = 0;
    const peerWorkingRow = makeSession("sess-peer-627-working", "Studio Working Recovered", {
      profile: "default",
      computerId: peerId,
    });

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces" || url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (
        url.pathname === "/api/session-labels" ||
        url.pathname === `/c/${peerId}/api/session-labels`
      ) {
        return jsonResp(makeCatalog("c1", "peer"));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(0));
      }
      if (url.pathname === `/c/${peerId}/api/sessions/facets`) {
        return jsonResp({
          facets: {
            all: 5,
            working: 5,
            needs_you: 0,
            board: { needs_you: 0, working: 5, waiting: 0, in_review: 0, done: 0 },
          },
          later: 0,
        });
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        const limit = url.searchParams.get("limit");
        const col = url.searchParams.get("board_column");
        if (limit === "1" && !col) {
          probeFetches += 1;
          return jsonResp({
            sessions: [peerWorkingRow],
            ancestors: [],
            page: { has_more: false, limit: 1, total: 5 },
          });
        }
        if (col === "working") {
          workingFetches += 1;
          if (workingMode === "403") {
            return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
          }
          return jsonResp({
            sessions: [peerWorkingRow],
            ancestors: [],
            page: { has_more: false, limit: 50, total: 5 },
          });
        }
        return jsonResp({
          sessions: [],
          ancestors: [],
          page: { has_more: false, limit: 50, total: 0 },
        });
      }
      return jsonResp({
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    function RealSeparateBoardHarness() {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "last_activity",
        groupBy: "none",
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    const flushAsync = async (ms = 0) => {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });
      for (let step = 0; step < 4; step += 1) {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(0);
        });
      }
    };

    const isPeerWorkingBoardQuery = (queryKey: readonly unknown[]) => {
      if (!isSessionBoardQueryKey(queryKey) || queryKey[1] !== peerId) return false;
      const filters = queryKey[6];
      if (typeof filters !== "object" || filters === null) return false;
      const col = Reflect.get(filters, "board_column");
      return Array.isArray(col) ? col.includes("working") : col === "working";
    };
    const hasCachedWorkingQuery = () =>
      qc
        .getQueryCache()
        .getAll()
        .some(query => isPeerWorkingBoardQuery(query.queryKey));
    let workingQueryAdded = 0;
    let workingQueryRemoved = 0;
    const unsubscribeWorkingWatch = qc.getQueryCache().subscribe(event => {
      if (!isPeerWorkingBoardQuery(event.query.queryKey)) return;
      if (event.type === "added") workingQueryAdded += 1;
      if (event.type === "removed") workingQueryRemoved += 1;
    });

    try {
      let rendered!: ReturnType<typeof render>;
      await act(async () => {
        rendered = render(
          <QueryClientProvider client={qc}>
            <UIProvider>
              <RealSeparateBoardHarness />
            </UIProvider>
          </QueryClientProvider>
        );
      });

      // Flush initial render: Working hits 403, Band unmounts columns, #615 eviction removes inactive
      // Working board query, probe returns 200 -> Working re-403s -> 15s cooldown stops any further loop.
      await flushAsync(50);
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on Studio was denied."
      );
      expect(screen.queryByRole("button", { name: /retry/i })).not.toBeInTheDocument();
      expect(workingQueryAdded).toBeGreaterThanOrEqual(1);
      expect(workingQueryRemoved).toBeGreaterThanOrEqual(1);
      expect(hasCachedWorkingQuery()).toBe(false);
      const workingAddedAfterInit = workingQueryAdded;
      const workingRemovedAfterInit = workingQueryRemoved;
      const workingAfterInit = workingFetches;
      const probeAfterInit = probeFetches;
      expect(workingAfterInit).toBeGreaterThanOrEqual(1);
      expect(workingAfterInit).toBeLessThanOrEqual(3);
      expect(probeAfterInit).toBeGreaterThanOrEqual(1);
      expect(probeAfterInit).toBeLessThanOrEqual(2);

      // Advance almost the full first 15s interval -> ZERO additional fetches (no hot loop).
      await flushAsync(14_900);
      expect(workingFetches).toBe(workingAfterInit);
      expect(probeFetches).toBe(probeAfterInit);

      // Cross the first 15s boundary while Working is STILL 403 (also exercises second-cycle
      // eviction-before-unmount order from #628) -> bounded single re-check, then another 15s quiet window.
      await flushAsync(200);
      const workingAfterCycle1 = workingFetches;
      const probeAfterCycle1 = probeFetches;
      expect(workingAfterCycle1 - workingAfterInit).toBeGreaterThanOrEqual(1);
      expect(workingAfterCycle1 - workingAfterInit).toBeLessThanOrEqual(2);
      expect(probeAfterCycle1 - probeAfterInit).toBeLessThanOrEqual(2);
      expect(workingQueryAdded).toBeGreaterThan(workingAddedAfterInit);
      expect(workingQueryRemoved).toBeGreaterThan(workingRemovedAfterInit);
      expect(hasCachedWorkingQuery()).toBe(false);
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /retry/i })).not.toBeInTheDocument();

      await flushAsync(14_700);
      expect(workingFetches).toBe(workingAfterCycle1);
      expect(probeFetches).toBe(probeAfterCycle1);

      // Now Working returns 200 -> next 15s tick clears denial and restores Studio's Working column & card.
      workingMode = "ok";
      await flushAsync(400);
      expect(hasCachedWorkingQuery()).toBe(true);
      expect(screen.getByText("Studio Working Recovered")).toBeInTheDocument();
      expect(
        screen.getByTestId(`sessions-board-band-${peerId}-column-count-working`)
      ).toHaveTextContent("5");
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();

      rendered.unmount();
    } finally {
      unsubscribeWorkingWatch();
      vi.useRealTimers();
      fetchSpy.mockRestore();
      qc.clear();
    }
  });

  it("Should show denied columns without Retry or totals when positive filter Urgent is forbidden on work and impossible on default, while keeping Retry working for 503 (#636)", async () => {
    const makeUrgentFilterView = (peerId: string): SessionLabelViewState => ({
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: peerId,
          profileId: "work",
          id: "wrk-lbl-urgent",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
          fallbackColor: "#EF4444",
          fallbackGroupMode: "single",
        },
      ],
    });
    const twoProfilesPayload = [
      {
        id: "default",
        name: "default",
        is_default: true,
        color: "#3B82F6",
        icon: null,
        emoji: null,
        archived_at: null,
      },
      {
        id: "work",
        name: "work",
        is_default: false,
        color: "#22C55E",
        icon: null,
        emoji: null,
        archived_at: null,
      },
    ];
    const catalogWithoutUrgent = (revision: string, prefix: string) => ({
      revision,
      groups: [
        {
          id: `${prefix}-grp-prio`,
          name: "Priority",
          name_key: "priority",
          mode: "single" as const,
          position: 0,
        },
      ],
      labels: [
        {
          id: `${prefix}-lbl-normal`,
          group_id: `${prefix}-grp-prio`,
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          position: 0,
          archived: false,
        },
      ],
    });
    const makePeerRegistry = (peerId: string, name: string) => ({
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name,
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    function LiveBoardHarness({
      labelView,
      groupBy = "none",
    }: {
      labelView?: SessionLabelViewState;
      groupBy?: SessionListGroupBy;
    }) {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "last_activity",
        groupBy,
        labelView,
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    // 1. Remote computer selected, Urgent only on work: work's /session-labels returns 403
    //    session_label_forbidden while default returns 200 without Urgent (impossible).
    //    Must show denied columns with no Retry and no totals anywhere in the DOM.
    const qc403 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "cmp_studio_636",
    });
    qc403.setQueryData(
      computersListOptions(true).queryKey,
      makePeerRegistry("cmp_studio_636", "Studio636")
    );

    let peerFacetsDenied = false;
    const fetch403Spy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (
        url.pathname === "/api/workspaces" ||
        url.pathname === "/c/cmp_studio_636/api/workspaces"
      ) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([twoProfilesPayload[0]]);
      }
      if (url.pathname === "/c/cmp_studio_636/api/profiles") {
        return jsonResp(twoProfilesPayload);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(catalogWithoutUrgent("loc1", "loc"));
      }
      if (url.pathname === "/c/cmp_studio_636/api/session-labels") {
        if (url.searchParams.get("profile") === "work") {
          return jsonResp({ code: "session_label_forbidden", error: "Labels denied" }, 403);
        }
        return jsonResp(catalogWithoutUrgent("def1", "def"));
      }
      if (url.pathname === "/c/cmp_studio_636/api/sessions/facets") {
        if (peerFacetsDenied) {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        return jsonResp(makeFacetsBody(1));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(1));
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const deniedRender = render(
      <QueryClientProvider client={qc403}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <LiveBoardHarness labelView={makeUrgentFilterView("cmp_studio_636")} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      const deniedWorking = screen.getByTestId("sessions-board-column-denied-working");
      expect(deniedWorking).toHaveAttribute("role", "status");
      expect(deniedWorking).toHaveTextContent("Access to working sessions was denied.");
    });
    expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);
    expect(screen.queryByTestId("sessions-board-column-count-working")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-later-retry")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-archive-retry")).not.toBeInTheDocument();

    // 1b. Grouped scoped board with forbidden+impossible label gate shows denial without "No sessions yet." (#647).
    deniedRender.rerender(
      <QueryClientProvider client={qc403}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <LiveBoardHarness
              groupBy="project"
              labelView={makeUrgentFilterView("cmp_studio_636")}
            />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      const lanesDenied = screen.getByTestId("sessions-board-lanes-denied");
      expect(lanesDenied).toHaveAttribute("role", "status");
      expect(lanesDenied).toHaveTextContent("Access to sessions on Studio636 was denied.");
    });
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();
    expect(screen.queryByText("No sessions yet.")).not.toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);

    // 1c. Grouped scoped board with peer-wide denial shows the denial strip only, without "No sessions yet." (#647).
    peerFacetsDenied = true;
    await act(async () => {
      await qc403.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_studio_636").all });
    });
    deniedRender.rerender(
      <QueryClientProvider client={qc403}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <LiveBoardHarness groupBy="project" />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByTestId("computer-load-denied-cmp_studio_636")).toHaveTextContent(
        "Access to sessions on Studio636 was denied."
      );
    });
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();
    expect(screen.queryByText("No sessions yet.")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-lanes-denied")).not.toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);

    deniedRender.unmount();
    fetch403Spy.mockRestore();
    qc403.clear();

    // 2. Same 2-profile setup with 503 on work's /session-labels while default returns 200 without
    //    Urgent: Retry stays visible, clicking it refetches work's catalog and renders the Urgent card.
    const qc503 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "cmp_studio_636_503",
    });
    qc503.setQueryData(
      computersListOptions(true).queryKey,
      makePeerRegistry("cmp_studio_636_503", "FlakyStudio636")
    );

    let workLabelsStatus: 503 | 200 = 503;
    let workLabelsCalls = 0;
    const recoveredUrgentSession = makeSession("sess-work-urgent-636", "Recovered Work Urgent", {
      profile: "work",
      workspaceId: "ws_alpha",
      computerId: "cmp_studio_636_503",
      labels: [
        {
          id: "wrk-lbl-urgent",
          group_id: "wrk-grp-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "red",
          position: 0,
          archived: false,
        },
      ],
    });

    const fetch503Spy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (
        url.pathname === "/api/workspaces" ||
        url.pathname === "/c/cmp_studio_636_503/api/workspaces"
      ) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([twoProfilesPayload[0]]);
      }
      if (url.pathname === "/c/cmp_studio_636_503/api/profiles") {
        return jsonResp(twoProfilesPayload);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(catalogWithoutUrgent("loc1", "loc"));
      }
      if (url.pathname === "/c/cmp_studio_636_503/api/session-labels") {
        if (url.searchParams.get("profile") === "work") {
          workLabelsCalls += 1;
          if (workLabelsStatus === 503) {
            return jsonResp({ error: "temporary outage" }, 503);
          }
          return jsonResp(makeCatalog("wrk1", "wrk"));
        }
        return jsonResp(catalogWithoutUrgent("def1", "def"));
      }
      if (
        url.pathname === "/api/sessions/facets" ||
        url.pathname === "/c/cmp_studio_636_503/api/sessions/facets"
      ) {
        return jsonResp(makeFacetsBody(1));
      }
      if (url.pathname === "/c/cmp_studio_636_503/api/sessions") {
        if (
          url.searchParams.get("profile") === "work" &&
          url.searchParams.get("board_column") === "working"
        ) {
          return jsonResp({
            sessions: [recoveredUrgentSession],
            label_catalog_revision: "wrk1",
            page: { has_more: false, limit: 50, total: 1 },
          });
        }
        return jsonResp({
          sessions: [],
          label_catalog_revision: "wrk1",
          page: { has_more: false, limit: 50, total: 0 },
        });
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const retryRender = render(
      <QueryClientProvider client={qc503}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <LiveBoardHarness labelView={makeUrgentFilterView("cmp_studio_636_503")} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-column-error-working")).toBeInTheDocument();
      expect(workLabelsCalls).toBeGreaterThanOrEqual(1);
    });
    const retryButtons = screen.getAllByRole("button", { name: /retry/i });
    expect(retryButtons.length).toBeGreaterThan(0);

    workLabelsStatus = 200;
    const callsBeforeRetry = workLabelsCalls;
    fireEvent.click(retryButtons[0]!);

    await waitFor(() => {
      expect(workLabelsCalls).toBeGreaterThan(callsBeforeRetry);
      expect(screen.getByText("Recovered Work Urgent")).toBeInTheDocument();
    });

    retryRender.unmount();
    fetch503Spy.mockRestore();
    qc503.clear();
  });

  it("Should show count 0 with zero peer reads and no denied notice in Kanban Separate when switching from All projects (facets 403) to a zero-match project with or without Unlabeled, while registry revocation still shows denied (#631)", async () => {
    const peerId = "cmp_peer_631_board";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "separate",
    });

    const makeRegistry = (overrides: Record<string, unknown> = {}) => ({
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "PeerBoard631",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
          ...overrides,
        },
      ],
    });
    qc.setQueryData(computersListOptions(true).queryKey, makeRegistry());

    const peerSessionUrls: string[] = [];
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url, "separate");
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({
          workspaces: [{ id: "ws_other", name: "Other", repository_key: "repo:other" }],
        });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (
        url.pathname === "/api/session-labels" ||
        url.pathname === `/c/${peerId}/api/session-labels`
      ) {
        return jsonResp(makeCatalog("c1", "cat"));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(1));
      }
      if (
        url.pathname === `/c/${peerId}/api/sessions/facets` ||
        url.pathname === `/c/${peerId}/api/sessions`
      ) {
        peerSessionUrls.push(`${url.pathname}${url.search}`);
        return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    function SeparateBoardHarness({
      scope,
      labelView,
    }: {
      scope: DataScope;
      labelView?: SessionLabelViewState;
    }) {
      const board = useSessionsBoard({
        scope,
        hideChildren: false,
        sort: "last_activity",
        groupBy: "none",
        labelView,
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    const rendered = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SeparateBoardHarness scope={SCOPE_ALL} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    // 1. In All projects, facets 403 denies the peer band while registry stays connected.
    await waitFor(() => {
      const notice = screen.getByTestId(`computer-load-denied-${peerId}`);
      expect(notice).toHaveTextContent("Access to sessions on PeerBoard631 was denied.");
    });
    expect(
      qc
        .getQueryCache()
        .findAll({ queryKey: sessionKeys.forComputer(peerId).all })
        .some(q => q.state.status === "error")
    ).toBe(true);

    // 2. Switch to a project with no matching workspace on peer (WITHOUT Unlabeled):
    //    count 0, zero new peer reads, and no access-denied notice.
    const readsBeforeProject = peerSessionUrls.length;
    rendered.rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SeparateBoardHarness scope={{ kind: "project", workspaceId: "ws_focus" }} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
      expect(screen.getByTestId(`sessions-board-band-${peerId}-header`)).toHaveTextContent("0");
    });
    expect(peerSessionUrls.slice(readsBeforeProject)).toEqual([]);

    // 3. Turn ON Unlabeled under the same zero-match project:
    //    must STILL show count 0, zero new peer reads, and no access-denied notice.
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const readsBeforeUnlabeled = peerSessionUrls.length;
    rendered.rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SeparateBoardHarness
              labelView={unlabeledView}
              scope={{ kind: "project", workspaceId: "ws_focus" }}
            />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
      expect(screen.getByTestId(`sessions-board-band-${peerId}-header`)).toHaveTextContent("0");
    });
    expect(peerSessionUrls.slice(readsBeforeUnlabeled)).toEqual([]);

    // 4. Registry revocation (connected peer loses sessions:operate scope) under the same
    //    zero-match project MUST STILL win and show denied (both with Unlabeled and without).
    act(() => {
      qc.setQueryData(
        computersListOptions(true).queryKey,
        makeRegistry({ scopes: ["settings:write"] })
      );
    });
    await waitFor(() => {
      const notice = screen.getByTestId(`computer-load-denied-${peerId}`);
      expect(notice).toHaveTextContent("Access to sessions on PeerBoard631 was denied.");
      expect(screen.getByTestId(`sessions-board-band-${peerId}-header`)).not.toHaveTextContent("0");
    });

    // Also verify device_revoked without Unlabeled still shows denied under zero-match project.
    act(() => {
      qc.setQueryData(
        computersListOptions(true).queryKey,
        makeRegistry({
          status: "needs_attention",
          scopes: [],
          diagnosis: {
            failingStep: "computer",
            code: "device_revoked",
            message: "Revoked",
            at: "2026-12-15T10:00:00Z",
            steps: [],
          },
        })
      );
    });
    rendered.rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SeparateBoardHarness scope={{ kind: "project", workspaceId: "ws_focus" }} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => {
      const notice = screen.getByTestId(`computer-load-denied-${peerId}`);
      expect(notice).toHaveTextContent("Access to sessions on PeerBoard631 was denied.");
    });
    expect(peerSessionUrls.slice(readsBeforeProject)).toEqual([]);

    rendered.unmount();
    fetchSpy.mockRestore();
    qc.clear();
  });

  it("Should show blocked state without an inert Retry button when catalogs are only unsupported (#658)", async () => {
    const peerId = "cmp_studio_658_unsupported";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: peerId,
    });
    qc.setQueryData(computersListOptions(true).queryKey, {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "OldDaemon658",
          platform: "darwin_arm64",
          version: "0.9.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    });

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url);
      if (shellResp) return shellResp;
      if (url.pathname === "/api/workspaces" || url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({ workspaces: [{ id: "ws_alpha", name: "Alpha" }] });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp([
          {
            id: "default",
            name: "default",
            is_default: true,
            color: "#3B82F6",
            icon: null,
            emoji: null,
            archived_at: null,
          },
        ]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("loc1", "loc"));
      }
      if (url.pathname === `/c/${peerId}/api/session-labels`) {
        return jsonResp({ error: "not found" }, 404);
      }
      if (
        url.pathname === "/api/sessions/facets" ||
        url.pathname === `/c/${peerId}/api/sessions/facets`
      ) {
        return jsonResp(makeFacetsBody(1));
      }
      return jsonResp({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });
    });

    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    function UnsupportedBoardHarness({ groupBy }: { groupBy: SessionListGroupBy }) {
      const board = useSessionsBoard({
        scope: SCOPE_ALL,
        hideChildren: false,
        sort: "last_activity",
        groupBy,
        labelView: unlabeledView,
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    try {
      const rendered = render(
        <QueryClientProvider client={qc}>
          <UIProvider>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <UnsupportedBoardHarness groupBy="none" />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await waitFor(() => {
        expect(screen.getByTestId("sessions-board-column-error-working")).toHaveTextContent(
          "Couldn't load the “Working” column."
        );
      });
      expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);
      expect(screen.queryByTestId("sessions-board-later-retry")).not.toBeInTheDocument();
      expect(screen.queryByTestId("sessions-board-archive-retry")).not.toBeInTheDocument();

      rendered.rerender(
        <QueryClientProvider client={qc}>
          <UIProvider>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <UnsupportedBoardHarness groupBy="project" />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await waitFor(() => {
        expect(screen.getByTestId("sessions-board-lanes-error")).toHaveTextContent(
          "Couldn't load sessions."
        );
      });
      expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);

      rendered.unmount();
    } finally {
      fetchSpy.mockRestore();
      qc.clear();
    }
  });

  it("Should return non-retryable blocked gates without inert Retry buttons from buildBoardLabelLaneRead defensive fallbacks (#672)", () => {
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const dummySource = {
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "This computer",
      computer: LOCAL_COMPUTER,
      read: "ok" as const,
      detail: "",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: null,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    };
    const projectGroup = {
      key: "project:ws_alpha",
      kind: "project" as const,
      label: "Alpha",
      scope: { kind: "project" as const, workspaceId: "ws_alpha" },
      lens: { profile: "default" },
      total: 0,
      working: 0,
      needsYou: 0,
      instancesNeedingAttention: 0,
      pair: null,
    };
    const missingProfileGroup = {
      key: "profile:missing",
      kind: "profile" as const,
      label: "Missing",
      scope: SCOPE_ALL,
      lens: { all_profiles: true as const },
      total: 2,
      working: 1,
      needsYou: 0,
      instancesNeedingAttention: 0,
      pair: null,
    };
    const emptyLabelSources = {
      sources: [],
      bySourceKey: new Map(),
      facets: [],
      hasAnySupportedSource: false,
      allUnsupported: false,
      isLoading: false,
      retrySource: vi.fn(),
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    // 1. Defensive !labelSources fallback
    const noSourcesLane = buildBoardLabelLaneRead({
      group: projectGroup,
      source: dummySource,
      boardScope: SCOPE_ALL,
      localLens: { profile: "default" },
      shared: {},
      sort: "last_activity",
      labelView: unlabeledView,
      labelSources: undefined,
    });
    expect(noSourcesLane?.gate).toEqual({ kind: "blocked" });
    expect(
      noSourcesLane?.gate.kind === "blocked" ? noSourcesLane.gate.retry : "unexpected"
    ).toBeUndefined();
    const noSourcesCols = gatedBoardColumns(noSourcesLane!.gate, []);
    expect(noSourcesCols.every(col => col.failure === "initial" && col.canRetry === false)).toBe(
      true
    );

    // 2. Defensive profile lane without profileId fallback
    const missingProfileLane = buildBoardLabelLaneRead({
      group: missingProfileGroup,
      source: dummySource,
      boardScope: SCOPE_ALL,
      localLens: { all_profiles: true },
      shared: {},
      sort: "last_activity",
      labelView: unlabeledView,
      labelSources: emptyLabelSources,
    });
    expect(missingProfileLane?.gate).toEqual({ kind: "blocked" });
    expect(
      missingProfileLane?.gate.kind === "blocked" ? missingProfileLane.gate.retry : "unexpected"
    ).toBeUndefined();

    // Render swimlane with the non-retryable blocked gate: shows blocked copy and zero Retry buttons.
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const rendered = render(
      <QueryClientProvider client={qc}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SessionsBoardSwimlane
              collapsedColumns={{}}
              currentSessionId={null}
              lane={{
                group: missingProfileGroup,
                filters: {},
                labelRead: missingProfileLane,
                collapsed: false,
                onToggle: vi.fn(),
              }}
              onColumnCollapsedChange={vi.fn()}
              onOpen={vi.fn()}
              workspaceNameOf={() => null}
            />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );
    expect(screen.getByText("Couldn't load the “Working” column.")).toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: /retry/i })).toHaveLength(0);

    rendered.unmount();
    qc.clear();
  });

  it("Should scope Kanban Separate band limit=1 recovery probes per profile with Unlabeled, revision, and project workspace_ids, skip probes without a valid catalog, and recover on 200 (#686/#695)", async () => {
    const peerId = "cmp_studio_686";
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "separate",
    });

    const registry = {
      local: {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 1,
      },
      computers: [
        {
          id: peerId,
          name: "Studio686",
          platform: "darwin_arm64",
          version: "1.0.0",
          status: "connected",
          enabled: true,
          scopes: ["sessions:operate", "settings:write"],
          diagnosis: null,
          account_id: "acct_1",
          added_at: "2026-12-15T00:00:00Z",
          last_connected_at: "2026-12-15T10:00:00Z",
          load_balancing_weight: 1,
          plan_state: "ok",
          protocol: { min: 1, max: 1 },
          route_in_use: null,
          routes: [],
        },
      ],
    };
    qc.setQueryData(computersListOptions(true).queryKey, registry);

    const peerTwoProfiles = [
      {
        id: "default",
        name: "default",
        is_default: true,
        color: "#3B82F6",
        icon: null,
        emoji: null,
        archived_at: null,
      },
      {
        id: "work",
        name: "work",
        is_default: false,
        color: "#22C55E",
        icon: null,
        emoji: null,
        archived_at: null,
      },
    ];
    const unlabeledRoot = {
      ...makeSession("sess-686-unlabeled", "Unlabeled Peer Root", {
        profile: "default",
        workspaceId: "ws_peer_focus",
        computerId: peerId,
      }),
      session_labels: [],
    };
    const labeledRoot = {
      ...makeSession("sess-686-labeled", "Labeled Peer Root", {
        profile: "default",
        workspaceId: "ws_peer_focus",
        computerId: peerId,
        labels: [
          {
            id: "peer-lbl-urgent",
            group_id: "peer-grp-prio",
            name: "Urgent",
            name_key: "urgent",
            color: "#EF4444",
            position: 0,
            archived: false,
          },
        ],
      }),
      session_labels: [
        {
          id: "peer-lbl-urgent",
          group_id: "peer-grp-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
      ],
    };

    let peerSessionsDenied = true;
    const limitOnePeerUrls: URL[] = [];

    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url, "separate");
      if (shellResp) return shellResp;
      if (url.pathname === "/api/computers") {
        return jsonResp(registry);
      }
      if (url.pathname === "/api/workspaces") {
        return jsonResp({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === `/c/${peerId}/api/workspaces`) {
        return jsonResp({
          workspaces: [{ id: "ws_peer_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === "/api/profiles") {
        return jsonResp([peerTwoProfiles[0]]);
      }
      if (url.pathname === `/c/${peerId}/api/profiles`) {
        return jsonResp(peerTwoProfiles);
      }
      if (
        url.pathname === "/api/session-labels" ||
        url.pathname === `/c/${peerId}/api/session-labels`
      ) {
        return jsonResp(makeCatalog("c1", "peer"));
      }
      if (
        url.pathname === "/api/sessions/facets" ||
        url.pathname === `/c/${peerId}/api/sessions/facets`
      ) {
        return jsonResp(makeFacetsBody(1, "c1"));
      }
      if (url.pathname === `/c/${peerId}/api/sessions`) {
        if (url.searchParams.get("limit") === "1") {
          limitOnePeerUrls.push(url);
        }
        if (peerSessionsDenied) {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        const isUnlabeled = url.searchParams.get("unlabeled") === "true";
        const isDefault = url.searchParams.get("profile") === "default";
        const col = url.searchParams.get("board_column");
        const sessions = isUnlabeled
          ? isDefault && (col === null || col === "working")
            ? [unlabeledRoot]
            : []
          : [labeledRoot, unlabeledRoot];
        return jsonResp({
          sessions,
          label_catalog_revision: "c1",
          page: {
            has_more: false,
            limit: Number(url.searchParams.get("limit") ?? 50),
            total: sessions.length,
          },
        });
      }
      return jsonResp({
        sessions: [],
        label_catalog_revision: "c1",
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    function SeparateUnlabeledBoardHarness({ scope }: { scope: DataScope }) {
      const board = useSessionsBoard({
        scope,
        hideChildren: false,
        sort: "last_activity",
        groupBy: "none",
        labelView: unlabeledView,
      });
      return <SessionsBoard board={board} onOpen={vi.fn()} />;
    }

    const assertEveryLimitOneIsScoped = (urls: readonly URL[], expectedWorkspaceId?: string) => {
      for (const u of urls) {
        expect(u.searchParams.get("all_profiles")).toBeNull();
        expect(u.searchParams.get("unlabeled")).toBe("true");
        expect(u.searchParams.get("label_catalog_revision")).toBe("c1");
        expect(["default", "work"]).toContain(u.searchParams.get("profile"));
        if (expectedWorkspaceId) {
          expect(u.searchParams.getAll("workspace_ids")).toEqual([expectedWorkspaceId]);
          expect(u.searchParams.get("workspace_id")).toBeNull();
        }
      }
    };

    try {
      // 1. All projects + Unlabeled + Working 403 remote_scope_denied:
      //    band denial shows and ZERO unfiltered limit=1 probes are issued.
      const rendered = render(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SeparateUnlabeledBoardHarness scope={SCOPE_ALL} />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
          "Access to sessions on Studio686 was denied."
        );
      });
      await act(async () => {
        await Promise.resolve();
      });
      assertEveryLimitOneIsScoped(limitOnePeerUrls);

      // 2. Select matching project while still denied: zero wide limit=1 probes without workspace_ids/label params.
      const beforeProjectIdx = limitOnePeerUrls.length;
      rendered.rerender(
        <QueryClientProvider client={qc}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SeparateUnlabeledBoardHarness scope={{ kind: "project", workspaceId: "ws_focus" }} />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await act(async () => {
        await Promise.resolve();
      });
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on Studio686 was denied."
      );
      assertEveryLimitOneIsScoped(limitOnePeerUrls.slice(beforeProjectIdx), "ws_peer_focus");

      // 3. Recovery via authorized facets 200: Unlabeled Peer Root appears, Labeled Peer Root
      //    stays excluded, and every project-scope limit=1 URL (including recovery) keeps workspace_ids.
      const beforeRecoveryIdx = limitOnePeerUrls.length;
      peerSessionsDenied = false;
      await act(async () => {
        await qc.invalidateQueries({ queryKey: sessionKeys.forComputer(peerId).all });
      });

      await waitFor(() => {
        expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
        expect(screen.getByText("Unlabeled Peer Root")).toBeInTheDocument();
      });
      expect(screen.queryByText("Labeled Peer Root")).not.toBeInTheDocument();
      assertEveryLimitOneIsScoped(limitOnePeerUrls.slice(0, beforeProjectIdx));
      assertEveryLimitOneIsScoped(limitOnePeerUrls.slice(beforeProjectIdx), "ws_peer_focus");
      assertEveryLimitOneIsScoped(limitOnePeerUrls.slice(beforeRecoveryIdx), "ws_peer_focus");

      rendered.unmount();
    } finally {
      fetchSpy.mockRestore();
      qc.clear();
    }

    // 3b. Direct buildComputerBands + SessionsBoardComputerBandView with valid "ok" catalogs while
    //     store-denied: proves per-profile translated limit=1 probes (default & work, unlabeled=true,
    //     revision=c1, project workspace_ids=ws_peer_focus, zero all_profiles) and 200 recovery.
    const bandPeerId = "cmp_band_probe_686";
    const qcBand = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const bandStore = getUnlabeledCatalogDenialStore(qcBand);
    bandStore?.recordDenied(
      bandPeerId,
      new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
    );
    let bandProbeDenied = true;
    const bandLimitOneUrls: URL[] = [];
    const bandFetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      if (url.pathname === `/c/${bandPeerId}/api/sessions`) {
        if (url.searchParams.get("limit") === "1") bandLimitOneUrls.push(url);
        if (bandProbeDenied) {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        return jsonResp({
          sessions: [],
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 1, total: 0 },
        });
      }
      return jsonResp({
        sessions: [],
        label_catalog_revision: "c1",
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    try {
      const okCatalogs = ["default", "work"].map(profileId => ({
        computerId: bandPeerId,
        computerName: "BandProbe686",
        profileId,
        profileName: profileId,
        revision: "c1",
        status: "ok" as const,
        canManage: true,
        groups: [],
        labels: [],
      }));
      const bandLabelSources = {
        sources: okCatalogs,
        bySourceKey: new Map(
          okCatalogs.map(catalog => [
            sourceCatalogKey(catalog.computerId, catalog.profileId),
            catalog,
          ])
        ),
        facets: [],
        hasAnySupportedSource: true,
        allUnsupported: false,
        isLoading: false,
        retrySource: vi.fn(),
        confirmedGroupInvalidation: () => ({ invalid: false }),
      };
      const buildBandFor = (scope: DataScope, matchedWorkspaceIds: string[] | null) => {
        const bands = buildComputerBands({
          locale: "en",
          enabled: true,
          sources: [
            {
              key: bandPeerId,
              isLocal: false,
              name: "BandProbe686",
              computer: makeComputerFixture({
                id: bandPeerId,
                name: "BandProbe686",
                status: "connected",
              }),
              read: "ok",
              detail: "Connected",
              canOperate: true,
              canCreate: true,
              facets: undefined,
              count: 1,
              needsYou: 0,
              working: 1,
              laterCount: 0,
              workspaces: [
                {
                  id: "ws_peer_focus",
                  name: "Focus",
                  repository_key: "repo:focus",
                  root_dir: "/tmp/focus",
                  add_dirs: [],
                  created_at: "2026-12-15T00:00:00Z",
                  updated_at: "2026-12-15T00:00:00Z",
                },
              ],
              workspacesLoading: false,
              workspacesError: false,
              profilesStatus: "ok",
              matchedWorkspaceIds,
              retry: vi.fn(),
            },
          ],
          scope,
          shared: { exclude_instance_main: true },
          sort: "last_activity",
          localLens: { profile: "default" },
          groupBy: "none",
          foldLens: "all",
          sidebar: {
            groupFlag: () => undefined,
            foldAll: null,
            toggleGroup: vi.fn(),
          } as unknown as Parameters<typeof buildComputerBands>[0]["sidebar"],
          allProjects: scope.kind === "all",
          labelView: unlabeledView,
          labelSources: bandLabelSources,
        });
        return bands![0]!;
      };

      const bandRow = {
        currentSessionId: null,
        collapsedColumns: {},
        onColumnCollapsedChange: vi.fn(),
        onOpen: vi.fn(),
        workspaceNameOf: () => null,
      };

      const bandRender = render(
        <QueryClientProvider client={qcBand}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SessionsBoardComputerBandView
                band={buildBandFor(SCOPE_ALL, null)}
                rank={0}
                row={bandRow}
              />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await waitFor(() => {
        const seenProfiles = new Set(bandLimitOneUrls.map(u => u.searchParams.get("profile")));
        expect(seenProfiles).toEqual(new Set(["default", "work"]));
      });
      assertEveryLimitOneIsScoped(bandLimitOneUrls);

      const beforeBandProjectIdx = bandLimitOneUrls.length;
      bandRender.rerender(
        <QueryClientProvider client={qcBand}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SessionsBoardComputerBandView
                band={buildBandFor({ kind: "project", workspaceId: "ws_focus" }, ["ws_peer_focus"])}
                rank={0}
                row={bandRow}
              />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      await waitFor(() => {
        const projectProfiles = new Set(
          bandLimitOneUrls.slice(beforeBandProjectIdx).map(u => u.searchParams.get("profile"))
        );
        expect(projectProfiles).toEqual(new Set(["default", "work"]));
      });
      assertEveryLimitOneIsScoped(bandLimitOneUrls.slice(beforeBandProjectIdx), "ws_peer_focus");

      const beforeBandRecoveryIdx = bandLimitOneUrls.length;
      bandProbeDenied = false;
      await act(async () => {
        await qcBand.invalidateQueries({ queryKey: sessionKeys.forComputer(bandPeerId).all });
      });
      await waitFor(() => {
        expect(bandStore?.isDenied(bandPeerId)).toBe(false);
        expect(bandLimitOneUrls.length).toBeGreaterThan(beforeBandRecoveryIdx);
      });
      const recoveryUrls = bandLimitOneUrls.slice(beforeBandRecoveryIdx);
      expect(new Set(recoveryUrls.map(u => u.searchParams.get("profile")))).toEqual(
        new Set(["default", "work"])
      );
      assertEveryLimitOneIsScoped(bandLimitOneUrls.slice(0, beforeBandProjectIdx));
      assertEveryLimitOneIsScoped(bandLimitOneUrls.slice(beforeBandProjectIdx), "ws_peer_focus");
      assertEveryLimitOneIsScoped(recoveryUrls, "ws_peer_focus");

      bandRender.unmount();
    } finally {
      bandFetchSpy.mockRestore();
      qcBand.clear();
    }

    // 4. No valid catalog (peer /session-labels returns 503) while peer is denied:
    //    band MUST send ZERO limit=1 probes, and recovery comes from authorized facets 200.
    const peerNoCatId = "cmp_studio_686_nocat";
    const qcNoCat = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    setProfileView({ kind: "profile", profile: "default" });
    sessionSidebarStore.trigger.computerScopeChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computerScope: "all",
    });
    sessionSidebarStore.trigger.computersChanged({
      scopeId: SHELL_WORKTREE_SCOPE,
      computers: "separate",
    });
    const noCatRegistry = {
      local: registry.local,
      computers: [{ ...registry.computers[0]!, id: peerNoCatId, name: "StudioNoCat686" }],
    };
    qcNoCat.setQueryData(computersListOptions(true).queryKey, noCatRegistry);

    let noCatLabelsStatus: 503 | 200 = 503;
    let noCatLabels503Hits = 0;
    let noCatFacetsDenied = false;
    const noCatLimitOneUrls: URL[] = [];

    const noCatFetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const rawUrl =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const url = new URL(rawUrl, "http://localhost");
      const shellResp = defaultShellSettingsResponse(url, "separate");
      if (shellResp) return shellResp;
      if (url.pathname === "/api/computers") return jsonResp(noCatRegistry);
      if (
        url.pathname === "/api/workspaces" ||
        url.pathname === `/c/${peerNoCatId}/api/workspaces`
      ) {
        return jsonResp({
          workspaces: [{ id: "ws_focus", name: "Focus", repository_key: "repo:focus" }],
        });
      }
      if (url.pathname === "/api/profiles" || url.pathname === `/c/${peerNoCatId}/api/profiles`) {
        return jsonResp([peerTwoProfiles[0]]);
      }
      if (url.pathname === "/api/session-labels") {
        return jsonResp(makeCatalog("c1", "loc"));
      }
      if (url.pathname === `/c/${peerNoCatId}/api/session-labels`) {
        if (noCatLabelsStatus === 503) {
          noCatLabels503Hits += 1;
          return jsonResp({ error: "catalog down" }, 503);
        }
        return jsonResp(makeCatalog("c1", "peer"));
      }
      if (url.pathname === "/api/sessions/facets") {
        return jsonResp(makeFacetsBody(0, "c1"));
      }
      if (url.pathname === `/c/${peerNoCatId}/api/sessions/facets`) {
        if (noCatFacetsDenied) {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        return jsonResp(makeFacetsBody(1, "c1"));
      }
      if (url.pathname === `/c/${peerNoCatId}/api/sessions`) {
        if (url.searchParams.get("limit") === "1") {
          noCatLimitOneUrls.push(url);
        }
        if (noCatFacetsDenied) {
          return jsonResp({ code: "remote_scope_denied", error: "Scope denied" }, 403);
        }
        const recovered = {
          ...unlabeledRoot,
          id: "sess-686-nocat-ok",
          name: "Recovered NoCat Root",
          title: "Recovered NoCat Root",
          computerId: peerNoCatId,
        };
        const col = url.searchParams.get("board_column");
        const sessions = col === null || col === "working" ? [recovered] : [];
        return jsonResp({
          sessions,
          label_catalog_revision: "c1",
          page: { has_more: false, limit: 50, total: sessions.length },
        });
      }
      return jsonResp({
        sessions: [],
        label_catalog_revision: "c1",
        page: { has_more: false, limit: 50, total: 0 },
      });
    });

    try {
      const noCatRender = render(
        <QueryClientProvider client={qcNoCat}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionBoardCardSlot value={SessionBoardCard}>
              <SeparateUnlabeledBoardHarness scope={SCOPE_ALL} />
            </SessionBoardCardSlot>
          </UIProvider>
        </QueryClientProvider>
      );

      // First prove the simulated 503 from /session-labels genuinely arrives and settles in QueryClient
      // before the peer enters the denied state (#738).
      await waitFor(() => {
        expect(noCatLabels503Hits).toBeGreaterThanOrEqual(1);
        const catalogQueries = qcNoCat
          .getQueryCache()
          .findAll({ queryKey: sessionKeys.forComputer(peerNoCatId).labelCatalogs() });
        expect(catalogQueries.some(q => q.state.status === "error")).toBe(true);
      });

      // Now peer facets return 403 remote_scope_denied while the catalog remains failed (503).
      noCatFacetsDenied = true;
      await act(async () => {
        await qcNoCat.invalidateQueries({
          predicate: q => q.queryKey[1] === peerNoCatId && q.queryKey[5] === "facets",
        });
      });

      await waitFor(() => {
        expect(screen.getByTestId(`computer-load-denied-${peerNoCatId}`)).toHaveTextContent(
          "Access to sessions on StudioNoCat686 was denied."
        );
      });
      await act(async () => {
        await Promise.resolve();
      });
      // ZERO limit=1 probes while denied with a settled 503 catalog error.
      expect(noCatLimitOneUrls).toEqual([]);

      // Authorized facets 200 + catalog 200 recover cleanly without any wide probe.
      noCatLabelsStatus = 200;
      noCatFacetsDenied = false;
      await act(async () => {
        await qcNoCat.invalidateQueries();
      });

      await waitFor(() => {
        expect(screen.queryByTestId(`computer-load-denied-${peerNoCatId}`)).not.toBeInTheDocument();
        expect(screen.getByText("Recovered NoCat Root")).toBeInTheDocument();
      });
      for (const u of noCatLimitOneUrls) {
        expect(u.searchParams.get("all_profiles")).toBeNull();
        expect(u.searchParams.get("unlabeled")).toBe("true");
        expect(u.searchParams.get("label_catalog_revision")).toBe("c1");
      }

      noCatRender.unmount();
    } finally {
      noCatFetchSpy.mockRestore();
      qcNoCat.clear();
    }
  });
});
