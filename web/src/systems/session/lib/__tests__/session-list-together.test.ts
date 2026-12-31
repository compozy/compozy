// Suite: Together layout grouping, sorting, computer provenance and Load more selection (T-F6)
// Invariant: Together + Project builds `project · computer` groups and Together + Profile builds
//            `profile · computer` groups from per-computer facets without merging computers;
//            Together + None honors the window sort (O1, O2) and selects the newest-tail
//            connected computer for Load more (S10).
// Owning layer: unit (systems/session/lib)
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionListFilters, SessionPayload } from "../../types";
import { sessionKeys } from "../query-keys";
import { readCachedOfflineThreadsForComputer } from "../session-offline-catalog";
import { sessionListGroupRowsLogic } from "../session-list-group-rows";
import { normalizeSessionListFilters } from "../session-list-query";
import { mergeTogetherFlatSelection } from "../session-list-together-flat-pages-helpers";
import { sessionRowKey } from "../session-row-ref";
import {
  buildSharedLabelFacets,
  compileLabelReadForSource,
  matchesOfflineLabelPredicates,
  projectSortOrderForSource,
  sourceCatalogKey,
} from "../session-labels-model";
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../session-labels-view-state";
import {
  mergeTogetherLabelRows,
  mergeTogetherLabelThreads,
  sumTogetherLabelBuckets,
} from "../session-list-together-labels";
import {
  compareThreadUnits,
  groupRowsIntoThreads,
  type ThreadUnit,
} from "../session-list-multi-profile-merge";
import {
  buildTogetherComputerMap,
  buildTogetherProfileGroups,
  buildTogetherProjectGroups,
  compareSessionThreadUnits,
  mergeTogetherFlatRows,
  mergeTogetherThreadUnits,
  type TogetherFlatPageEntry,
} from "../session-list-together";
import { parseTimestampNanos } from "../session-labels-query-model";
import { togetherSourceView } from "../session-list-together-view";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";

function makeSession(overrides: Partial<SessionPayload> & { id: string }): SessionPayload {
  return {
    name: overrides.id,
    agent_name: "claude",
    state: "idle",
    badge: "idle",
    workspace_id: "ws_1",
    created_at: "2026-04-10T00:00:00.000Z",
    updated_at: "2026-04-10T00:00:00.000Z",
    pending_interactions: [],
    runtime: {},
    ...overrides,
  } as SessionPayload;
}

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

describe("Together layout helpers (T-F6)", () => {
  it("Should build project · computer groups from per-computer facets without merging computers", () => {
    const local = makeSource({
      key: LOCAL_COMPUTER_ID,
      name: "MacBook Pro",
      workspaces: [{ id: "ws_local", name: "compozy" } as never],
      facets: {
        facets: { all: 3, needs_you: 1, working: 1, idle: 1 } as never,
        by_workspace: [
          {
            workspace_id: "ws_local",
            facets: { all: 3, needs_you: 1, working: 1, idle: 1 } as never,
          },
        ],
        by_profile: [],
        later: 0,
      },
    });
    const devbox = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      workspaces: [{ id: "ws_remote", name: "compozy" } as never],
      facets: {
        facets: { all: 2, needs_you: 0, working: 1, idle: 1 } as never,
        by_workspace: [
          {
            workspace_id: "ws_remote",
            facets: { all: 2, needs_you: 0, working: 1, idle: 1 } as never,
          },
        ],
        by_profile: [],
        later: 0,
      },
    });

    const missing = { ...devbox, workspaces: [] };
    expect(
      buildTogetherProjectGroups([missing], { profile: "default" }, "en")[0]?.badge?.name
    ).toBe("Unknown project");
    expect(
      buildTogetherProjectGroups([missing], { profile: "default" }, "pt-BR")[0]?.badge?.name
    ).toBe("Projeto desconhecido");

    const groups = buildTogetherProjectGroups([local, devbox], { profile: "default" }, "en");
    expect(groups).toHaveLength(2);
    expect(groups[0]).toMatchObject({
      key: "project:local:ws_local",
      computerName: "MacBook Pro",
      badge: { kind: "project", name: "compozy" },
      total: 3,
      needsYou: 1,
    });
    expect(groups[1]).toMatchObject({
      key: "project:cmp_devbox:ws_remote",
      computerId: "cmp_devbox",
      computerName: "devbox",
      badge: { kind: "project", name: "compozy" },
      total: 2,
      working: 1,
    });
  });

  it("Should build profile · computer groups with computer marks and qualified keys without merging computers (Opus 3 / Astra 9)", () => {
    const local = makeSource({
      key: LOCAL_COMPUTER_ID,
      name: "MacBook Pro",
      profiles: [{ id: "prof_l", name: "Work", color: "", icon: "", emoji: "", archived: false }],
      facets: {
        facets: { all: 2, needs_you: 1, working: 0, idle: 1 } as never,
        by_workspace: [],
        by_profile: [
          {
            profile_id: "prof_l",
            facets: { all: 2, needs_you: 1, working: 0, idle: 1 } as never,
          },
        ],
        later: 0,
      },
    });
    const devbox = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      profiles: [{ id: "prof_r", name: "Work", color: "", icon: "", emoji: "", archived: false }],
      facets: {
        facets: { all: 4, needs_you: 0, working: 2, idle: 2 } as never,
        by_workspace: [],
        by_profile: [
          {
            profile_id: "prof_r",
            facets: { all: 4, needs_you: 0, working: 2, idle: 2 } as never,
          },
        ],
        later: 0,
      },
    });

    const groups = buildTogetherProfileGroups([local, devbox], { kind: "all" });
    expect(groups).toHaveLength(2);
    expect(groups[0]).toMatchObject({
      key: "profile:local:prof_l",
      kind: "profile",
      computerName: "MacBook Pro",
      computerPlatform: LOCAL_COMPUTER.platform,
      computerIconKind: LOCAL_COMPUTER.iconKind,
      owner: { id: "prof_l", name: "Work" },
      total: 2,
      needsYou: 1,
    });
    expect(groups[1]).toMatchObject({
      key: "profile:cmp_devbox:prof_r",
      kind: "profile",
      computerId: "cmp_devbox",
      computerName: "devbox",
      owner: { id: "prof_r", name: "Work" },
      total: 4,
      working: 2,
    });
  });

  it("Should merge flat rows by window sort and advance the cursor at the newest tail", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const devbox = makeSource({ key: "cmp_devbox", name: "devbox" });
    const entries = [
      {
        source: local,
        sessions: [
          makeSession({
            id: "s1",
            badge: "idle",
            created_at: "2026-04-10T10:00:00.000Z",
            updated_at: "2026-04-10T12:00:00.000Z",
          }),
        ],
        hasMore: true,
        nextCursor: "cur_local",
      },
      {
        source: devbox,
        sessions: [
          makeSession({
            id: "s1",
            badge: "waiting-for-input",
            created_at: "2026-04-10T08:00:00.000Z",
            updated_at: "2026-04-10T09:00:00.000Z",
          }),
        ],
        hasMore: true,
        nextCursor: "cur_devbox",
      },
    ];

    const complete = entries.map(entry => ({ ...entry, hasMore: false, nextCursor: null }));
    const { rows: byAttention } = mergeTogetherFlatRows(complete, "attention");
    expect(byAttention.map(row => row.computerId)).toEqual(["cmp_devbox", LOCAL_COMPUTER_ID]);

    const { rows: byActivity } = mergeTogetherFlatRows(complete, "last_activity");
    expect(byActivity.map(row => row.computerId)).toEqual([LOCAL_COMPUTER_ID, "cmp_devbox"]);

    const computerMap = buildTogetherComputerMap(entries);
    expect(computerMap.has(sessionRowKey({ computerId: "cmp_devbox", sessionId: "s1" }))).toBe(
      true
    );
    expect(computerMap.has(sessionRowKey({ computerId: LOCAL_COMPUTER_ID, sessionId: "s1" }))).toBe(
      false
    );

    const activity = mergeTogetherFlatRows(entries, "last_activity");
    expect(activity.next).toEqual({
      sourceKey: LOCAL_COMPUTER_ID,
      computerId: LOCAL_COMPUTER_ID,
      computerName: "MacBook Pro",
      nextCursor: "cur_local",
    });
    expect(activity.rows.map(row => row.computerId)).toEqual([LOCAL_COMPUTER_ID]);
    const attention = mergeTogetherFlatRows(entries, "attention");
    expect(attention.next?.computerId).toBe("cmp_devbox");
    expect(attention.rows.map(row => row.computerId)).toEqual(["cmp_devbox"]);
  });

  it("Should advance an empty page without hiding loaded rows or following stale cursors", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const offline = makeSource({ key: "cmp_off", name: "Offline", read: "offline" });
    const remote = makeSource({ key: "cmp_remote", name: "Remote" });
    // A name equal to the session ID is untitled. Make ID order oppose title order.
    const first = makeSession({ id: "sess_z", name: "Alpha" });
    const cached = makeSession({ id: "sess_a", name: "Zulu" });
    const localPage = { source: local, sessions: [first], hasMore: true, nextCursor: "local-2" };
    const cachedPage = { source: offline, sessions: [cached], hasMore: true, nextCursor: "stale" };
    const empty = { source: remote, sessions: [], hasMore: true, nextCursor: "remote-2" };

    const page = mergeTogetherFlatRows([localPage, cachedPage, empty], "name");
    expect(page.rows.map(row => [row.session.id, row.offline])).toEqual([
      [first.id, false],
      [cached.id, true],
    ]);
    expect(page.next).toEqual({
      sourceKey: remote.key,
      computerId: remote.key,
      computerName: remote.name,
      nextCursor: "remote-2",
    });

    const finished = mergeTogetherFlatRows(
      [{ ...localPage, hasMore: false }, cachedPage, { ...empty, nextCursor: null }],
      "name"
    );
    expect(finished.rows.map(row => row.session)).toEqual([first, cached]);
    expect(finished.next).toBeNull();
  });

  it("Should sort a cached title before an untitled live row without advancing the offline cursor", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const offline = makeSource({ key: "cmp_off", name: "Offline", read: "offline" });
    const untitled = makeSession({ id: "Alpha", name: "Alpha" });
    const cached = makeSession({ id: "sess_b", name: "Bravo" });
    const page = mergeTogetherFlatRows(
      [
        { source: local, sessions: [untitled], hasMore: true, nextCursor: "local-2" },
        { source: offline, sessions: [cached], hasMore: true, nextCursor: "stale" },
      ],
      "name"
    );

    expect(page.rows.map(row => [row.session.id, row.offline])).toEqual([
      [cached.id, true],
      [untitled.id, false],
    ]);
    expect(page.next).toEqual({
      sourceKey: local.key,
      computerId: local.key,
      computerName: local.name,
      nextCursor: "local-2",
    });
  });

  it("Should merge by name and creation time and break ties by computer, then session id", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const devbox = makeSource({ key: "cmp_devbox", name: "devbox" });
    const same = { created_at: "2026-04-10T10:00:00.000Z", updated_at: "2026-04-10T12:00:00.000Z" };
    const entries = [
      {
        source: local,
        sessions: [
          makeSession({ id: "b", name: "beta", ...same }),
          makeSession({ id: "a", name: "Alpha", ...same }),
          makeSession({ id: "c", name: "gamma", ...same, created_at: "2026-04-11T00:00:00.000Z" }),
        ],
        hasMore: false,
        nextCursor: null,
      },
      {
        source: devbox,
        sessions: [makeSession({ id: "a", name: "ALPHA", ...same })],
        hasMore: false,
        nextCursor: null,
      },
    ];
    const keys = (sort: Parameters<typeof mergeTogetherFlatRows>[1]) =>
      mergeTogetherFlatRows(entries, sort).rows.map(row => `${row.computerId}/${row.session.id}`);

    expect(keys("name")).toEqual([
      "cmp_devbox/a",
      `${LOCAL_COMPUTER_ID}/a`,
      `${LOCAL_COMPUTER_ID}/b`,
      `${LOCAL_COMPUTER_ID}/c`,
    ]);
    expect(keys("created")).toEqual([
      `${LOCAL_COMPUTER_ID}/c`,
      "cmp_devbox/a",
      `${LOCAL_COMPUTER_ID}/a`,
      `${LOCAL_COMPUTER_ID}/b`,
    ]);
  });

  it("Should cut a name tie at the newest loaded tail and reveal deferred rows on continuation", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remote = makeSource({ key: "cmp_remote", name: "Remote" });
    const newer = makeSession({ id: "z", name: " Cafe ", updated_at: "2026-05-01T00:00:00Z" });
    const older = makeSession({ id: "a", name: "CAFÉ", updated_at: "invalid" });
    const tied = { ...newer };
    const entries = [
      { source: remote, sessions: [older], hasMore: true, nextCursor: "remote-page" },
      { source: local, sessions: [newer, tied], hasMore: true, nextCursor: "local-page" },
    ];

    const page = mergeTogetherFlatRows(entries, "name");
    expect(page.next?.nextCursor).toBe("local-page");
    expect(page.rows.map(row => row.session)).toEqual([newer, tied]);

    const later = makeSession({ id: "b", name: "Zulu" });
    entries[1] = { ...entries[1]!, sessions: [newer, tied, later], hasMore: false };
    expect(mergeTogetherFlatRows(entries, "name").rows.map(row => row.session)).toEqual([
      newer,
      tied,
      older,
    ]);
  });

  it.each(["created", "name", "last_activity", "manual", "attention"] as const)(
    "Should keep loaded rows visible when the %s cursor advances through a tie",
    sort => {
      const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
      const remote = makeSource({ key: "cmp_remote", name: "Remote" });
      // Each daemon breaks equal timestamps by descending ID. The window uses ascending ID.
      const sessions = ["z", "b", "a"].map(id => makeSession({ id, name: "Review" }));
      const later = makeSession({
        id: "later",
        name: "Zulu",
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      });
      const page = (count: number) => {
        const more = count < sessions.length;
        const entries = [
          { source: remote, sessions: [later], hasMore: false, nextCursor: null },
          {
            source: local,
            sessions: sessions.slice(0, count),
            hasMore: more,
            nextCursor: more ? `page-${count}` : null,
          },
        ];
        const { rows, next } = mergeTogetherFlatRows(entries, sort);
        return { ids: rows.map(row => row.session.id), cursor: next?.nextCursor ?? null };
      };
      expect(page(1)).toEqual({ ids: ["z"], cursor: "page-1" });
      expect(page(2)).toEqual({ ids: ["b", "z"], cursor: "page-2" });
      expect(page(3)).toEqual({ ids: ["a", "b", "z", "later"], cursor: null });
    }
  );

  it.each(["attention", "name", "last_activity", "manual"] as const)(
    "Should retain visible rows and advance the right cursor when pages invert the %s display order",
    sort => {
      const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
      const remote = makeSource({ key: "cmp_remote", name: "Remote" });
      // The daemon can put finished before running, Zulu before Álvaro, or a
      // more recently active session before a more recently edited one.
      const done = makeSession({
        id: "done",
        name: "Zulu",
        badge: "done",
        updated_at: "2026-04-10T09:00:00Z",
      });
      const running = makeSession({
        id: "running",
        name: "Álvaro",
        badge: "running",
        updated_at: "2026-04-10T12:00:00Z",
      });
      const peer = { ...running, id: "peer", name: "Middle", updated_at: "2026-04-10T10:00:00Z" };
      const later = makeSession({ id: "later", name: "Zzz", updated_at: "2026-04-09T00:00:00Z" });
      const exhausted = {
        source: remote,
        sessions: [peer, later],
        hasMore: false,
        nextCursor: null,
      };
      const first = { source: local, sessions: [done], hasMore: true, nextCursor: "page-2" };
      const second = { ...first, sessions: [done, running], nextCursor: "page-3" };

      expect(mergeTogetherFlatRows([first, exhausted], sort).rows.map(row => row.session)).toEqual([
        peer,
        done,
      ]);
      const advanced = mergeTogetherFlatRows([second, exhausted], sort);
      expect(advanced.rows.map(row => row.session)).toEqual([running, peer, done]);
      expect(advanced.next?.nextCursor).toBe("page-3");

      // An unfinished peer still bounds the merged prefix, even with a mixed local page.
      const pending = [
        second,
        { source: remote, sessions: [peer], hasMore: true, nextCursor: "peer-2" },
      ];
      const bounded = mergeTogetherFlatRows(pending, sort);
      expect(bounded.rows.map(row => row.session)).toEqual([running, peer]);
      expect(bounded.next?.nextCursor).toBe("peer-2");
    }
  );

  it.each(["flat", "grouped", "label sort"])(
    "Should settle selection for an archived child and refresh its context parent in Together (%s)",
    mode => {
      const source = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
      const parent = makeSession({ id: "parent" });
      const child = makeSession({
        id: "child",
        archived_at: "2026-04-11T00:00:00.000Z",
        lineage: { kind: "spawn", parent_session_id: parent.id } as SessionPayload["lineage"],
        label_root_id: parent.id,
        label_sort_key: {
          value_id: "urgent",
          archived: false,
          position: 0,
          root_id: parent.id,
          created_at: parent.created_at,
        },
      });
      const store = sessionListGroupRowsLogic.createStore();
      const publish = (ancestor: SessionPayload) => {
        const entries = [
          { source, sessions: [child], ancestors: [ancestor], hasMore: false, nextCursor: null },
        ];
        const merged =
          mode === "flat"
            ? mergeTogetherFlatRows(entries, "created")
            : mode === "grouped"
              ? mergeTogetherThreadUnits(entries, "created")
              : mergeTogetherLabelThreads(entries, { facet: undefined, sourceOrder: [source.key] });
        const sessions = merged.rows.map(row => row.session);
        store.trigger.published({
          key: mode,
          rows: { rank: "0000", sessions, visibleOrder: sessions.map(row => row.id), pair: null },
        });
        return store.getSnapshot().context.groups;
      };

      const initial = publish(parent);
      expect(initial[mode]?.sessions).toMatchObject([
        { id: "parent", listContext: true },
        { id: "child" },
      ]);
      expect(publish(parent)).toBe(initial);
      expect(parent.listContext).toBeUndefined();
      const refreshed = publish({ ...parent, name: "Renamed" });
      expect(refreshed[mode]?.sessions[0]?.name).toBe("Renamed");
    }
  );

  it("Should keep a remote parent behind the merge frontier as context for its visible child", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remote = makeSource({ key: "cmp_devbox", name: "Devbox" });
    const parent = makeSession({ id: "parent", computerId: remote.key });
    const child = makeSession({
      id: "child",
      computerId: remote.key,
      updated_at: "2026-04-10T13:00:00.000Z",
      lineage: { kind: "spawn", parent_session_id: parent.id } as SessionPayload["lineage"],
    });
    const entries = [
      {
        source: local,
        sessions: [makeSession({ id: "parent", updated_at: "2026-04-10T12:00:00.000Z" })],
        hasMore: true,
        nextCursor: "local-cursor",
      },
      {
        source: remote,
        sessions: [child],
        ancestors: [parent],
        hasMore: true,
        nextCursor: "remote-cursor",
      },
    ];
    const page = mergeTogetherFlatRows(entries, "last_activity");
    expect(page.next?.nextCursor).toBe("remote-cursor");
    // An ancestor the remote page sent only to hold its child is a context row; the child is not.
    const rows = page.rows.map(row => row.session);
    expect(rows).toEqual([{ ...parent, listContext: true }, child]);
    expect(rows[1]).not.toHaveProperty("listContext");
    const complete = entries.map(entry => ({ ...entry, hasMore: false, nextCursor: null }));
    const { rows: merged } = mergeTogetherFlatRows(complete, "last_activity");
    expect(merged.map(row => [row.computerId, row.session.id, row.session.listContext])).toEqual([
      [remote.key, parent.id, true],
      [remote.key, child.id, undefined],
      [local.key, parent.id, undefined],
    ]);

    const parentOnRemotePage = [
      entries[0]!,
      { ...entries[1]!, sessions: [child, parent], ancestors: [] },
    ];
    const deferred = mergeTogetherFlatRows(parentOnRemotePage, "last_activity");
    expect(deferred.next?.nextCursor).toBe("local-cursor");
    expect(deferred.rows.map(row => row.session)).toEqual([parent, child, entries[0]!.sessions[0]]);
  });

  // Invariant: an offline computer's search match keeps the cached parent that holds it in its
  // thread, as a context row. No detail read can reach the offline computer.
  it("Should keep a cached parent as context for an offline computer's search match", () => {
    const offline = makeSource({ key: "cmp_off", name: "Workstation", read: "offline" });
    const parent = makeSession({ id: "parent", name: "Ship checkout", computerId: offline.key });
    const match = makeSession({
      id: "match",
      name: "Audit the needle",
      computerId: offline.key,
      lineage: {
        kind: "spawn",
        spawn_role: "subagent",
        parent_session_id: parent.id,
      } as SessionPayload["lineage"],
    });
    const client = new QueryClient();
    client.setQueryData(
      sessionKeys.forComputer(offline.key).catalogPage({ all_workspaces: true }),
      {
        sessions: [parent, match],
        page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
      }
    );

    const read = readCachedOfflineThreadsForComputer(client, offline.key, {
      all_workspaces: true,
      q: "needle",
    });
    expect(read.sessions.map(session => session.id)).toEqual(["match"]);
    const rows = mergeTogetherFlatRows(
      [{ source: offline, ...read, hasMore: false, nextCursor: null }],
      "last_activity"
    ).rows.map(row => [row.session.id, row.session.listContext]);
    expect(rows).toEqual([
      ["parent", true],
      ["match", undefined],
    ]);
  });

  // Invariant: a search reads every worktree and shelf, so an offline computer answers it from the
  // rows a narrower list left in the cache. A list without a text keeps its own population.
  it("Should search the cached rows of a narrower list on an offline computer", () => {
    const offline = makeSource({ key: "cmp_off", name: "Workstation", read: "offline" });
    const match = makeSession({ id: "match", name: "Audit the needle", computerId: offline.key });
    const client = new QueryClient();
    client.setQueryData(
      sessionKeys.forComputer(offline.key).catalogPage(
        normalizeSessionListFilters({
          all_workspaces: true,
          pinned: "exclude",
          worktree: "wt-1",
          instance_threads: "exclude",
        })
      ),
      { sessions: [match], page: { has_more: false, next_cursor: "", limit: 50, total: 1 } }
    );
    const read = (filters: SessionListFilters) =>
      readCachedOfflineThreadsForComputer(client, offline.key, {
        all_workspaces: true,
        pinned: "exclude",
        ...filters,
      }).sessions.map(session => session.id);

    expect(read({ q: "needle", archive: "include", later: "include" })).toEqual(["match"]);
    expect(read({})).toEqual([]);
    expect(read({ worktree: "wt-1" })).toEqual([]);
    expect(read({ worktree: "wt-1", instance_threads: "exclude" })).toEqual(["match"]);
  });

  // Invariant: a read that leaves the always-on threads out never takes them from a wider list.
  it("Should keep a wider cached list out of a read without the always-on threads", () => {
    const offline = makeSource({ key: "cmp_off", name: "Workstation", read: "offline" });
    const main = makeSession({ id: "main", name: "Audit the needle", computerId: offline.key });
    const client = new QueryClient();
    client.setQueryData(
      sessionKeys.forComputer(offline.key).catalogPage({ all_workspaces: true }),
      { sessions: [main], page: { has_more: false, next_cursor: "", limit: 50, total: 1 } }
    );
    const read = (filters: SessionListFilters) =>
      readCachedOfflineThreadsForComputer(client, offline.key, {
        all_workspaces: true,
        q: "needle",
        ...filters,
      }).sessions.map(session => session.id);

    expect(read({ instance_threads: "exclude" })).toEqual([]);
    expect(read({})).toEqual(["main"]);
  });

  // UT-008: One standalone Release choice resolves to distinct per-source IDs; missing positive
  // yields impossible; missing negative removes nothing; unknown offline membership never satisfies
  // No labels or exclusions.
  it("Should resolve cross-computer label predicates per source and reject unknown offline membership (UT-008)", () => {
    const localCatalog: SessionLabelSourceCatalog = {
      computerId: "local",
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
        {
          id: "ll-rel",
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
    const omarchyCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      status: "ok",
      canManage: true,
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ol-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#F43F5E",
          group_id: "og-prio",
          position: 1,
          archived: false,
        },
        {
          id: "ol-low",
          name: "Low",
          name_key: "low",
          color: "#94A3B8",
          group_id: "og-prio",
          position: 2,
          archived: false,
        },
        {
          id: "ol-rel",
          name: "Release",
          name_key: "release",
          color: "#10B981",
          group_id: null,
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
    };
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const releaseRef = { computerId: "local" as const, profileId: "default", id: "ll-rel" };
    const lowRef = { computerId: "cmp_omarchy" as const, profileId: "default", id: "ol-low" };

    // Shared Release resolves to each source's own ID.
    const localRelease = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [releaseRef] },
      facets,
      source: localCatalog,
      mode: "list",
      useCommonSortOrder: true,
    });
    const omarchyRelease = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [releaseRef] },
      facets,
      source: omarchyCatalog,
      mode: "list",
      useCommonSortOrder: true,
    });
    expect(localRelease.params.label).toEqual(["ll-rel"]);
    expect(omarchyRelease.params.label).toEqual(["ol-rel"]);

    // Remote-only positive Low is impossible on local; remote-only exclusion removes nothing on local.
    const localMissingPos = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [lowRef] },
      facets,
      source: localCatalog,
      mode: "list",
      useCommonSortOrder: true,
    });
    expect(localMissingPos.impossible).toBe(true);

    const localMissingNeg = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, exclude: [lowRef] },
      facets,
      source: localCatalog,
      mode: "list",
      useCommonSortOrder: true,
    });
    expect(localMissingNeg.impossible).toBe(false);
    expect(localMissingNeg.params.exclude_label).toBeUndefined();

    // Offline matching: unknown session_labels satisfies neither unlabeled nor exclude_label.
    const unknownRoot = makeSession({ id: "s-unknown" });
    const emptyLabeledRoot = makeSession({ id: "s-empty", session_labels: [] });
    expect(matchesOfflineLabelPredicates(unknownRoot, { unlabeled: true }, localCatalog)).toBe(
      false
    );
    expect(
      matchesOfflineLabelPredicates(unknownRoot, { exclude_label: ["ll-urgent"] }, localCatalog)
    ).toBe(false);
    expect(matchesOfflineLabelPredicates(emptyLabeledRoot, { unlabeled: true }, localCatalog)).toBe(
      true
    );
  });

  // UT-009: Opposing-order two-computer fixture: project common order onto each source's exact IDs,
  // merge whole root threads with tied dates and duplicate session IDs, bound frontier at blocking
  // source, and sum exact per-bucket counts across responding sources.
  it("Should project common sort order per source, merge whole threads by common rank with blocking frontier, and sum bucket counts (UT-009)", () => {
    const localCatalog: SessionLabelSourceCatalog = {
      computerId: "local",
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
      archivedLabels: [],
    };
    const omarchyCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      status: "ok",
      canManage: true,
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        // Opposing order on omarchy: High (0) before Urgent (1), plus remote-only Low (2).
        {
          id: "ol-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "og-prio",
          position: 0,
          archived: false,
        },
        {
          id: "ol-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "og-prio",
          position: 1,
          archived: false,
        },
        {
          id: "ol-low",
          name: "Low",
          name_key: "low",
          color: "#94A3B8",
          group_id: "og-prio",
          position: 2,
          archived: false,
        },
      ],
      archivedLabels: [],
    };

    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const prioFacet = facets.find(f => f.group?.name_key === "priority")!;
    // Common order is Urgent -> High -> Normal -> Low; omarchy gets ONLY its own IDs in common order.
    expect(projectSortOrderForSource(prioFacet, omarchyCatalog, "og-prio")).toEqual([
      "ol-urgent",
      "ol-high",
      "ol-low",
    ]);

    const localSrc = makeSource({ key: "local", name: "This computer" });
    const omarchySrc = makeSource({ key: "cmp_omarchy", name: "omarchy" });
    const sharedDate = "2026-12-10T10:00:00Z";

    // Duplicate session ID "sess-dup" on both computers; local has Urgent + Normal (exhausted),
    // omarchy has Urgent (page 1, hasMore=true) so frontier holds back Normal until omarchy advances!
    const localUrgent = makeSession({
      id: "sess-dup",
      created_at: sharedDate,
      label_root_id: "sess-dup",
      label_sort_key: {
        value_id: "ll-urgent",
        archived: false,
        position: 0,
        root_id: "sess-dup",
        created_at: sharedDate,
      },
    });
    const localNormal = makeSession({
      id: "sess-local-normal",
      created_at: sharedDate,
      label_root_id: "sess-local-normal",
      label_sort_key: {
        value_id: "ll-normal",
        archived: false,
        position: 2,
        root_id: "sess-local-normal",
        created_at: sharedDate,
      },
    });
    const omarchyUrgent = makeSession({
      id: "sess-dup",
      computerId: "cmp_omarchy",
      created_at: sharedDate,
      label_root_id: "sess-dup",
      label_sort_key: {
        value_id: "ol-urgent",
        archived: false,
        position: 1,
        root_id: "sess-dup",
        created_at: sharedDate,
      },
    });

    const sourceOrder = [
      sourceCatalogKey("local", "default"),
      sourceCatalogKey("cmp_omarchy", "default"),
    ];
    const paged = mergeTogetherLabelThreads(
      [
        {
          source: localSrc,
          sessions: [localUrgent, localNormal],
          hasMore: false,
          nextCursor: null,
        },
        {
          source: omarchySrc,
          sessions: [omarchyUrgent],
          hasMore: true,
          nextCursor: "cur-omarchy-2",
        },
      ],
      { facet: prioFacet, sourceOrder }
    );
    // Frontier stops at cmp_omarchy's tail (cmp_omarchy:sess-dup < local:sess-dup by computerId),
    // holding back local:sess-dup and localNormal until omarchy's cursor advances.
    expect(paged.units.map(u => `${u.tuple.computerId}:${u.tuple.rootId}`)).toEqual([
      "cmp_omarchy:sess-dup",
    ]);
    expect(paged.next).toEqual({
      sourceKey: "cmp_omarchy",
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      nextCursor: "cur-omarchy-2",
    });

    // Once omarchy finishes with Low, complete order is Urgent (both) -> Normal (local) -> Low (omarchy).
    const omarchyLow = makeSession({
      id: "sess-omarchy-low",
      computerId: "cmp_omarchy",
      created_at: sharedDate,
      label_root_id: "sess-omarchy-low",
      label_sort_key: {
        value_id: "ol-low",
        archived: false,
        position: 2,
        root_id: "sess-omarchy-low",
        created_at: sharedDate,
      },
    });
    const complete = mergeTogetherLabelThreads(
      [
        {
          source: localSrc,
          sessions: [localUrgent, localNormal],
          hasMore: false,
          nextCursor: null,
        },
        {
          source: omarchySrc,
          sessions: [omarchyUrgent, omarchyLow],
          hasMore: false,
          nextCursor: null,
        },
      ],
      { facet: prioFacet, sourceOrder }
    );
    expect(complete.units.map(u => `${u.tuple.computerId}:${u.tuple.rootId}`)).toEqual([
      "cmp_omarchy:sess-dup",
      "local:sess-dup",
      "local:sess-local-normal",
      "cmp_omarchy:sess-omarchy-low",
    ]);
    expect(complete.next).toBeNull();

    // Bucket summation across responding sources (including a third source missing Priority -> added to none).
    const summed = sumTogetherLabelBuckets({
      facet: prioFacet,
      sources: [
        {
          computerId: "local",
          profileId: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-normal", total: 3 },
            { label_id: null, total: 1 },
          ],
        },
        {
          computerId: "cmp_omarchy",
          profileId: "default",
          hasGroup: true,
          buckets: [
            { label_id: "ol-urgent", total: 4 },
            { label_id: "ol-low", total: 5 },
          ],
        },
        {
          computerId: "cmp_mini",
          profileId: "default",
          hasGroup: false,
          missingAxisTotal: 7,
        },
      ],
    });
    expect(summed.map(b => [b.name, b.total])).toEqual([
      ["Urgent", 6],
      ["High", 0],
      ["Normal", 3],
      ["Low", 5],
      ["No Priority", 8],
    ]);
  });

  // UT-009: Two profiles on the same computer where profile A is exhausted and only profile B
  // has page 2 must preserve profile B's exact sourceKey/profileId in both flat and label merges.
  it("Should preserve exact (computer, profile) sourceKey when advancing page 2 of a second profile on the same computer (UT-009)", () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const profAKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-a");
    const profBKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const profACatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: localSrc.name,
      profileId: "prof-a",
      profileName: "prof-a",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
      archivedLabels: [],
    };
    const profBCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: localSrc.name,
      profileId: "prof-b",
      profileName: "prof-b",
      revision: "c2",
      status: "ok",
      canManage: true,
      groups: [
        { id: "bg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "bl-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "bg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "bl-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "bg-prio",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
    };

    const facets = buildSharedLabelFacets([profACatalog, profBCatalog]);
    const prioFacet = facets.find(f => f.group?.id === "bg-prio")!;
    const sharedDate = "2026-12-10T10:00:00Z";

    const aMissing = makeSession({
      id: "sess-a-1",
      profile_name: "prof-a",
      created_at: sharedDate,
      updated_at: "2026-12-10T08:00:00Z",
      label_root_id: "sess-a-1",
      label_sort_key: {
        value_id: null,
        position: null,
        archived: false,
        root_id: "sess-a-1",
        created_at: sharedDate,
      },
    });
    const bUrgent = makeSession({
      id: "sess-b-1",
      profile_name: "prof-b",
      created_at: sharedDate,
      updated_at: "2026-12-10T12:00:00Z",
      label_root_id: "sess-b-1",
      label_sort_key: {
        value_id: "bl-urgent",
        archived: false,
        position: 0,
        root_id: "sess-b-1",
        created_at: sharedDate,
      },
    });
    const bHigh = makeSession({
      id: "sess-b-2",
      profile_name: "prof-b",
      created_at: sharedDate,
      updated_at: "2026-12-10T10:00:00Z",
      label_root_id: "sess-b-2",
      label_sort_key: {
        value_id: "bl-high",
        archived: false,
        position: 1,
        root_id: "sess-b-2",
        created_at: sharedDate,
      },
    });

    const entriesPage1 = [
      {
        sourceKey: profAKey,
        profileId: "prof-a",
        source: localSrc,
        sessions: [aMissing],
        hasMore: false,
        nextCursor: null,
      },
      {
        sourceKey: profBKey,
        profileId: "prof-b",
        source: localSrc,
        sessions: [bUrgent],
        hasMore: true,
        nextCursor: "cur-b-2",
      },
    ];

    // Label-sorted merge keeps exact profile B target and holds back profile A missing row.
    const labelPaged = mergeTogetherLabelThreads(entriesPage1, {
      facet: prioFacet,
      sourceOrder: [profAKey, profBKey],
    });
    expect(labelPaged.units.map(u => `${u.tuple.profileId}:${u.tuple.rootId}`)).toEqual([
      "prof-b:sess-b-1",
    ]);
    expect(labelPaged.next).toEqual({
      sourceKey: profBKey,
      profileId: "prof-b",
      computerId: LOCAL_COMPUTER_ID,
      computerName: localSrc.name,
      nextCursor: "cur-b-2",
    });

    // After profile B page 2 arrives, global order matches a complete read.
    const labelComplete = mergeTogetherLabelThreads(
      [
        entriesPage1[0]!,
        { ...entriesPage1[1]!, sessions: [bUrgent, bHigh], hasMore: false, nextCursor: null },
      ],
      { facet: prioFacet, sourceOrder: [profAKey, profBKey] }
    );
    expect(labelComplete.units.map(u => `${u.tuple.profileId}:${u.tuple.rootId}`)).toEqual([
      "prof-b:sess-b-1",
      "prof-b:sess-b-2",
      "prof-a:sess-a-1",
    ]);
    expect(labelComplete.next).toBeNull();

    // Non-label-sorted flat merge also preserves exact profile B sourceKey/profileId.
    const flatPaged = mergeTogetherFlatRows(entriesPage1, "last_activity");
    expect(flatPaged.rows.map(r => r.session.id)).toEqual(["sess-b-1"]);
    expect(flatPaged.next).toEqual({
      sourceKey: profBKey,
      profileId: "prof-b",
      computerId: LOCAL_COMPUTER_ID,
      computerName: localSrc.name,
      nextCursor: "cur-b-2",
    });
  });

  it("Should preserve server nanosecond precision and code-point tie-breaks across distinct sources (UT-009)", () => {
    expect(parseTimestampNanos("2026-12-10T10:00:00.5Z")).toBe(
      parseTimestampNanos("2026-12-10T10:00:00.500000000Z")
    );
    expect(parseTimestampNanos("2026-12-10T10:00:00.000900Z")).toBeGreaterThan(
      parseTimestampNanos("2026-12-10T10:00:00.000100Z")
    );
    expect(parseTimestampNanos("2026-12-10T12:00:00.000900+02:00")).toBe(
      parseTimestampNanos("2026-12-10T10:00:00.000900Z")
    );
    expect(parseTimestampNanos("2026-12-10T10:00:00.000100123Z")).toBeGreaterThan(
      parseTimestampNanos("2026-12-10T10:00:00.000100122Z")
    );

    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remoteSrc = makeSource({ key: "cmp_omarchy", name: "omarchy" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: localSrc.name,
      profileId: "default",
      profileName: "default",
      revision: "c1",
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
    const remoteCat: SessionLabelSourceCatalog = {
      computerId: remoteSrc.key,
      computerName: remoteSrc.name,
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      canManage: true,
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ol-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "og-prio",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
    };
    const prioFacet = buildSharedLabelFacets([localCat, remoteCat])[0]!;
    const sourceOrder = [
      sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
      sourceCatalogKey(remoteSrc.key, "default"),
    ];

    // Same millisecond, sub-ms nanosecond difference: `a` (.000900Z) must precede `z` (.000100Z).
    const rootA = makeSession({
      id: "a",
      created_at: "2026-12-10T10:00:00.000900Z",
      label_root_id: "a",
      label_sort_key: {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "a",
        created_at: "2026-12-10T10:00:00.000900Z",
      },
    });
    const rootZ = makeSession({
      id: "z",
      computerId: remoteSrc.key,
      created_at: "2026-12-10T10:00:00.000100Z",
      label_root_id: "z",
      label_sort_key: {
        value_id: "ol-urgent",
        position: 0,
        archived: false,
        root_id: "z",
        created_at: "2026-12-10T10:00:00.000100Z",
      },
    });

    const page1 = mergeTogetherLabelThreads(
      [
        {
          sourceKey: sourceOrder[0],
          profileId: "default",
          source: localSrc,
          sessions: [rootA],
          hasMore: true,
          nextCursor: "local-p2",
        },
        {
          sourceKey: sourceOrder[1],
          profileId: "default",
          source: remoteSrc,
          sessions: [rootZ],
          hasMore: false,
          nextCursor: null,
        },
      ],
      { facet: prioFacet, sourceOrder }
    );
    expect(page1.units.map(unit => unit.tuple.rootId)).toEqual(["a"]);
    expect(page1.next?.sourceKey).toBe(sourceOrder[0]);

    const complete = mergeTogetherLabelThreads(
      [
        {
          sourceKey: sourceOrder[0],
          profileId: "default",
          source: localSrc,
          sessions: [rootA],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceOrder[1],
          profileId: "default",
          source: remoteSrc,
          sessions: [rootZ],
          hasMore: false,
          nextCursor: null,
        },
      ],
      { facet: prioFacet, sourceOrder }
    );
    expect(complete.units.map(unit => unit.tuple.rootId)).toEqual(["a", "z"]);
  });

  it("Should merge whole root threads under ordinary sorts with and without child-only hits", () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const peerSrc = makeSource({ key: "cmp_peer", name: "peer" });
    const localRoot = makeSession({
      id: "local-root",
      created_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "local-root",
    });
    const localChild = makeSession({
      id: "local-child",
      created_at: "2026-12-10T14:00:00.000Z",
      label_root_id: "local-root",
      lineage: { kind: "spawn", parent_session_id: "local-root" } as SessionPayload["lineage"],
    });
    const peerRoot1 = makeSession({
      id: "peer-root-1",
      computerId: peerSrc.key,
      created_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "peer-root-1",
    });
    const peerRoot2 = makeSession({
      id: "peer-root-2",
      computerId: peerSrc.key,
      created_at: "2026-12-10T08:00:00.000Z",
      label_root_id: "peer-root-2",
    });

    // Full thread match: local child (14:00) must NOT precede peer root (12:00) or split from its 10:00 root.
    const page1 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
          profileId: "default",
          source: localSrc,
          sessions: [localRoot, localChild],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceCatalogKey(peerSrc.key, "default"),
          profileId: "default",
          source: peerSrc,
          sessions: [peerRoot1],
          hasMore: true,
          nextCursor: "cur-peer-2",
        },
      ],
      "created"
    );
    expect(page1.rows.map(r => r.session.id)).toEqual(["peer-root-1"]);
    expect(page1.next?.nextCursor).toBe("cur-peer-2");

    const page2 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
          profileId: "default",
          source: localSrc,
          sessions: [localRoot, localChild],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceCatalogKey(peerSrc.key, "default"),
          profileId: "default",
          source: peerSrc,
          sessions: [peerRoot1, peerRoot2],
          hasMore: false,
          nextCursor: null,
        },
      ],
      "created"
    );
    expect(page2.rows.map(r => r.session.id)).toEqual([
      "peer-root-1",
      "local-root",
      "local-child",
      "peer-root-2",
    ]);

    // Child-only hit: localChild matched search and localRoot is in ancestors; still ranked by root (10:00).
    const childOnlyPage1 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
          profileId: "default",
          source: localSrc,
          sessions: [localChild],
          ancestors: [localRoot],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceCatalogKey(peerSrc.key, "default"),
          profileId: "default",
          source: peerSrc,
          sessions: [peerRoot1],
          hasMore: true,
          nextCursor: "cur-peer-2",
        },
      ],
      "created"
    );
    expect(childOnlyPage1.rows.map(r => r.session.id)).toEqual(["peer-root-1"]);

    const childOnlyPage2 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
          profileId: "default",
          source: localSrc,
          sessions: [localChild],
          ancestors: [localRoot],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceCatalogKey(peerSrc.key, "default"),
          profileId: "default",
          source: peerSrc,
          sessions: [peerRoot1, peerRoot2],
          hasMore: false,
          nextCursor: null,
        },
      ],
      "created"
    );
    expect(childOnlyPage2.rows.map(r => [r.session.id, r.session.listContext])).toEqual([
      ["peer-root-1", undefined],
      ["local-root", true],
      ["local-child", undefined],
      ["peer-root-2", undefined],
    ]);
  });

  it("Should skip live label-sorted rows missing label_sort_key while preserving offline fallback sorting", () => {
    const liveSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const offlineSrc = makeSource({ key: "cmp_offline", name: "Offline", read: "offline" });
    const liveCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: liveSrc.name,
      profileId: "default",
      profileName: "default",
      revision: "c1",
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
    const offlineCat: SessionLabelSourceCatalog = {
      ...liveCat,
      computerId: offlineSrc.key,
      computerName: offlineSrc.name,
      status: "offline",
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ol-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "og-prio",
          position: 0,
          archived: false,
        },
      ],
    };
    const facet = buildSharedLabelFacets([liveCat, offlineCat])[0]!;
    const sourceOrder = [
      sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
      sourceCatalogKey(offlineSrc.key, "default"),
    ];

    const liveNoKey = makeSession({
      id: "live-missing-key",
      label_root_id: "live-missing-key",
      session_labels: [...liveCat.labels],
    });
    const offlineCached = makeSession({
      id: "offline-cached",
      computerId: offlineSrc.key,
      label_root_id: "offline-cached",
      session_labels: [...offlineCat.labels],
    });

    const merged = mergeTogetherLabelThreads(
      [
        {
          sourceKey: sourceOrder[0],
          profileId: "default",
          source: liveSrc,
          sessions: [liveNoKey],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: sourceOrder[1],
          profileId: "default",
          source: offlineSrc,
          sessions: [offlineCached],
          hasMore: false,
          nextCursor: null,
        },
      ],
      { facet, sourceOrder }
    );
    expect(merged.units.map(u => u.tuple.rootId)).toEqual(["offline-cached"]);
    expect(merged.units[0]?.tuple.valueClass).toBe(0);
  });

  it("Should unify non-label thread ordering across mergeTogetherThreadUnits and compareThreadUnits for names, attention, last activity, and created nanoseconds", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const skA = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-a");
    const skB = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");

    const orderBoth = (
      items: Array<{ sourceKey: string; profileId: string; session: SessionPayload }>,
      sort: Parameters<typeof mergeTogetherThreadUnits>[1]
    ) => {
      const units: ThreadUnit[] = items.map(item => ({
        sourceKey: item.sourceKey,
        rootId: item.session.label_root_id || item.session.id,
        root: item.session,
        rows: [item.session],
        sortTuple: null,
      }));
      const byCompare = [...units]
        .sort((left, right) => compareThreadUnits(left, right, sort))
        .map(unit => `${unit.sourceKey}:${unit.rootId}`);

      const bySource = new Map<string, { profileId: string; sessions: SessionPayload[] }>();
      for (const item of items) {
        const existing = bySource.get(item.sourceKey) ?? {
          profileId: item.profileId,
          sessions: [],
        };
        existing.sessions.push(item.session);
        bySource.set(item.sourceKey, existing);
      }
      const entries: TogetherFlatPageEntry[] = [...bySource.entries()].map(
        ([sourceKey, group]) => ({
          sourceKey,
          profileId: group.profileId,
          source: local,
          sessions: group.sessions,
          hasMore: false,
          nextCursor: null,
        })
      );
      const byTogether = mergeTogetherThreadUnits(entries, sort).rows.map(
        row =>
          `${sourceCatalogKey(row.computerId, row.session.profile_id || row.session.profile_name || "default")}:${row.session.label_root_id || row.session.id}`
      );
      expect(byTogether).toEqual(byCompare);
      return byCompare;
    };

    // 1. Attention: exact 3-band server order (needs-you -> finished/done -> none),
    //    then COALESCE(attention_changed_at, updated_at) DESC (nanos), updated_at DESC, created_at DESC, ownerId DESC.
    const attnItems = [
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "sess-running-newest",
          profile_id: "prof-a",
          badge: "running",
          updated_at: "2026-12-10T15:00:00.000000999Z",
          created_at: "2026-12-10T15:00:00.000000999Z",
          label_root_id: "sess-running-newest",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "sess-done-older",
          profile_id: "prof-b",
          badge: "done",
          updated_at: "2026-12-10T11:00:00.000000000Z",
          created_at: "2026-12-10T10:00:00.000000000Z",
          label_root_id: "sess-done-older",
        }),
      },
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "sess-failed-attn-nano-low",
          profile_id: "prof-a",
          badge: "failed",
          attention_changed_at: "2026-12-10T12:00:00.123456788Z",
          updated_at: "2026-12-10T14:00:00.000000000Z",
          created_at: "2026-12-10T09:00:00.000000000Z",
          label_root_id: "sess-failed-attn-nano-low",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "sess-input-attn-nano-high",
          profile_id: "prof-b",
          badge: "waiting-for-input",
          attention_changed_at: "2026-12-10T12:00:00.123456789Z",
          updated_at: "2026-12-10T11:00:00.000000000Z",
          created_at: "2026-12-10T08:00:00.000000000Z",
          label_root_id: "sess-input-attn-nano-high",
        }),
      },
    ];
    expect(orderBoth(attnItems, "attention")).toEqual([
      `${skB}:sess-input-attn-nano-high`,
      `${skA}:sess-failed-attn-nano-low`,
      `${skB}:sess-done-older`,
      `${skA}:sess-running-newest`,
    ]);

    // 2. Last activity (and manual fallback): COALESCE(activity.last_activity_at, updated_at) DESC (nanos),
    //    then updated_at DESC, created_at DESC, ownerId DESC.
    const activityItems = [
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "act-a",
          profile_id: "prof-a",
          updated_at: "2026-12-10T10:00:00.500000100Z",
          created_at: "2026-12-10T09:00:00.000000001Z",
          label_root_id: "act-a",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "act-b",
          profile_id: "prof-b",
          updated_at: "2026-12-10T10:00:00.500000101Z",
          created_at: "2026-12-10T09:00:00.000000000Z",
          label_root_id: "act-b",
        }),
      },
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "act-live",
          profile_id: "prof-a",
          activity: {
            elapsed_ms: 100,
            elapsed_seconds: 0,
            idle_seconds: 0,
            iteration_current: 1,
            iteration_max: 5,
            last_activity_at: "2026-12-10T10:00:00.500000200Z",
          },
          updated_at: "2026-12-10T08:00:00.000000000Z",
          created_at: "2026-12-10T08:00:00.000000000Z",
          label_root_id: "act-live",
        }),
      },
    ];
    expect(orderBoth(activityItems, "last_activity")).toEqual([
      `${skA}:act-live`,
      `${skB}:act-b`,
      `${skA}:act-a`,
    ]);
    expect(orderBoth(activityItems, "manual")).toEqual([
      `${skA}:act-live`,
      `${skB}:act-b`,
      `${skA}:act-a`,
    ]);

    // 3. Name: compozy_unicode_lower(displayTitle) ASC (code-point), created_at DESC (nanos), ownerId DESC.
    const nameItems = [
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "n-untitled-by-agent",
          profile_id: "prof-a",
          name: "claude",
          agent_name: "claude",
          created_at: "2026-12-10T10:00:00.000000001Z",
          label_root_id: "n-untitled-by-agent",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "n-cafe-accent",
          profile_id: "prof-b",
          name: "CAFÉ",
          created_at: "2026-12-10T12:00:00.000000000Z",
          label_root_id: "n-cafe-accent",
        }),
      },
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "n-cafe-older",
          profile_id: "prof-a",
          name: " Cafe ",
          created_at: "2026-12-10T10:00:00.000000001Z",
          label_root_id: "n-cafe-older",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "n-cafe-newer",
          profile_id: "prof-b",
          name: "cafe",
          created_at: "2026-12-10T10:00:00.000000002Z",
          label_root_id: "n-cafe-newer",
        }),
      },
    ];
    expect(orderBoth(nameItems, "name")).toEqual([
      `${skB}:n-cafe-newer`,
      `${skA}:n-cafe-older`,
      `${skB}:n-cafe-accent`,
      `${skA}:n-untitled-by-agent`,
    ]);

    // 4. Created nanoseconds + exact same-computer ties ordered by ownerId DESC,
    //    then comparable cross-computer / cross-profile ties ordered by (computerId ASC, profileId ASC).
    const sameNano = "2026-12-10T10:00:00.123456789Z";
    const createdItems = [
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "sess-a",
          profile_id: "prof-a",
          created_at: sameNano,
          label_root_id: "sess-a",
        }),
      },
      {
        sourceKey: skA,
        profileId: "prof-a",
        session: makeSession({
          id: "sess-z",
          profile_id: "prof-a",
          created_at: sameNano,
          label_root_id: "sess-z",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "sess-b",
          profile_id: "prof-b",
          created_at: sameNano,
          label_root_id: "sess-b",
        }),
      },
      {
        sourceKey: skB,
        profileId: "prof-b",
        session: makeSession({
          id: "sess-nano-newer",
          profile_id: "prof-b",
          created_at: "2026-12-10T10:00:00.123456790Z",
          label_root_id: "sess-nano-newer",
        }),
      },
    ];
    expect(orderBoth(createdItems, "created")).toEqual([
      `${skB}:sess-nano-newer`,
      `${skA}:sess-z`,
      `${skB}:sess-b`,
      `${skA}:sess-a`,
    ]);

    // Exact same ownerId & timestamp across profiles/computers breaks by computerId ASC, then profileId ASC.
    const dupSession = makeSession({
      id: "sess-same",
      created_at: sameNano,
      updated_at: sameNano,
      label_root_id: "sess-same",
    });
    expect(
      compareSessionThreadUnits(
        { owner: dupSession, ownerId: "sess-same", computerId: "cmp_alpha", profileId: "prof-z" },
        { owner: dupSession, ownerId: "sess-same", computerId: "local", profileId: "prof-a" },
        "created"
      )
    ).toBeLessThan(0);
    expect(
      compareSessionThreadUnits(
        { owner: dupSession, ownerId: "sess-same", sourceKey: skA },
        { owner: dupSession, ownerId: "sess-same", sourceKey: skB },
        "created"
      )
    ).toBeLessThan(0);
  });

  it.each(["created", "name", "attention", "last_activity"] as const)(
    "Should produce identical thread order for paged (limit=1) and whole reads across multi-profile and remote sources under %s sort",
    sort => {
      const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
      const omarchy = makeSource({ key: "cmp_omarchy", name: "omarchy" });
      const skLocalA = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-a");
      const skLocalB = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
      const skRemote = sourceCatalogKey(omarchy.key, "default");

      const equalTs = "2026-12-10T10:00:00.123456789Z";
      const allBySource: Array<{
        sourceKey: string;
        profileId: string;
        source: ComputerSessionsSource;
        threads: Array<{ sessions: SessionPayload[]; ancestors?: SessionPayload[] }>;
      }> = [
        {
          sourceKey: skLocalA,
          profileId: "prof-a",
          source: local,
          threads: [
            // Exact timestamp tie on same computer/profile: server orders by ownerId DESC (la-z before la-a).
            {
              sessions: [
                makeSession({
                  id: "la-z",
                  profile_id: "prof-a",
                  name: "Review",
                  badge: "waiting-for-input",
                  attention_changed_at: equalTs,
                  created_at: equalTs,
                  updated_at: equalTs,
                  label_root_id: "la-z",
                }),
              ],
            },
            {
              sessions: [
                makeSession({
                  id: "la-a",
                  profile_id: "prof-a",
                  name: "Review",
                  badge: "waiting-for-input",
                  attention_changed_at: equalTs,
                  created_at: equalTs,
                  updated_at: equalTs,
                  label_root_id: "la-a",
                }),
              ],
            },
            // Child-only hit whose contextual root lives in ancestors.
            {
              sessions: [
                makeSession({
                  id: "la-child-only",
                  profile_id: "prof-a",
                  name: "AAA child name ignored for thread rank",
                  badge: "waiting-for-auth",
                  created_at: "2026-12-10T15:00:00.000000000Z",
                  updated_at: "2026-12-10T15:00:00.000000000Z",
                  label_root_id: "la-root-ctx",
                  lineage: {
                    kind: "spawn",
                    parent_session_id: "la-root-ctx",
                  } as SessionPayload["lineage"],
                }),
              ],
              ancestors: [
                makeSession({
                  id: "la-root-ctx",
                  profile_id: "prof-a",
                  name: "Zulu root",
                  badge: "idle",
                  created_at: "2026-12-10T08:00:00.000000000Z",
                  updated_at: "2026-12-10T08:00:00.000000000Z",
                  label_root_id: "la-root-ctx",
                }),
              ],
            },
          ],
        },
        {
          sourceKey: skLocalB,
          profileId: "prof-b",
          source: local,
          threads: [
            {
              sessions: [
                makeSession({
                  id: "lb-m",
                  profile_id: "prof-b",
                  name: "Review",
                  badge: "done",
                  created_at: "2026-12-10T10:00:00.123456790Z",
                  updated_at: "2026-12-10T10:00:00.123456790Z",
                  label_root_id: "lb-m",
                }),
              ],
            },
            {
              sessions: [
                makeSession({
                  id: "lb-b",
                  profile_id: "prof-b",
                  name: "Alpha",
                  badge: "failed",
                  attention_changed_at: "2026-12-10T10:00:00.123456790Z",
                  created_at: "2026-12-10T09:00:00.000000000Z",
                  updated_at: "2026-12-10T09:00:00.000000000Z",
                  label_root_id: "lb-b",
                }),
              ],
            },
          ],
        },
        {
          sourceKey: skRemote,
          profileId: "default",
          source: omarchy,
          threads: [
            {
              sessions: [
                makeSession({
                  id: "rm-k",
                  computerId: omarchy.key,
                  profile_id: "default",
                  name: "Review",
                  badge: "waiting-for-input",
                  attention_changed_at: equalTs,
                  created_at: equalTs,
                  updated_at: equalTs,
                  label_root_id: "rm-k",
                }),
              ],
            },
            {
              sessions: [
                makeSession({
                  id: "rm-c",
                  computerId: omarchy.key,
                  profile_id: "default",
                  name: "Middle",
                  badge: "running",
                  created_at: "2026-12-10T10:00:00.123456788Z",
                  updated_at: "2026-12-10T10:00:00.123456788Z",
                  label_root_id: "rm-c",
                }),
              ],
            },
          ],
        },
      ];

      // Sort each source's own pages in exact server order before simulating limit=1 paging.
      for (const src of allBySource) {
        src.threads.sort((left, right) => {
          const leftOwner = left.ancestors?.[0] ?? left.sessions[0]!;
          const rightOwner = right.ancestors?.[0] ?? right.sessions[0]!;
          return compareSessionThreadUnits(
            {
              owner: leftOwner,
              ownerId: leftOwner.label_root_id || leftOwner.id,
              sourceKey: src.sourceKey,
            },
            {
              owner: rightOwner,
              ownerId: rightOwner.label_root_id || rightOwner.id,
              sourceKey: src.sourceKey,
            },
            sort
          );
        });
      }

      const buildEntries = (loadedBySource: ReadonlyMap<string, number>): TogetherFlatPageEntry[] =>
        allBySource.map(src => {
          const count = loadedBySource.get(src.sourceKey) ?? src.threads.length;
          const slice = src.threads.slice(0, count);
          const hasMore = count < src.threads.length;
          return {
            sourceKey: src.sourceKey,
            profileId: src.profileId,
            source: src.source,
            sessions: slice.flatMap(thread => thread.sessions),
            ancestors: slice.flatMap(thread => thread.ancestors ?? []),
            hasMore,
            nextCursor: hasMore ? `cur-${count}` : null,
          };
        });

      const whole = mergeTogetherThreadUnits(buildEntries(new Map()), sort);
      const wholeIds = whole.rows.map(row => `${row.computerId}/${row.session.id}`);

      // Verify compareThreadUnits produces the exact same root order as mergeTogetherThreadUnits.
      const flatUnits = allBySource.flatMap(src =>
        src.threads.flatMap(thread => {
          const owner = thread.ancestors?.[0] ?? thread.sessions[0]!;
          return groupRowsIntoThreads([owner], src.sourceKey, () => null);
        })
      );
      const comparedRootIds = [...flatUnits]
        .sort((left, right) => compareThreadUnits(left, right, sort))
        .map(unit => unit.rootId);
      const wholeRootIds = whole.rows
        .filter(row => row.session.id === (row.session.label_root_id || row.session.id))
        .map(row => row.session.id);
      expect(comparedRootIds).toEqual(wholeRootIds);

      // Step through limit=1 pagination following next.sourceKey: emitted prefix must be monotonic
      // and finish identical to the whole read.
      const loaded = new Map(allBySource.map(src => [src.sourceKey, 1]));
      let previousPrefix: string[] = [];
      for (let step = 0; step < 10; step++) {
        const paged = mergeTogetherThreadUnits(buildEntries(loaded), sort);
        const currentIds = paged.rows.map(row => `${row.computerId}/${row.session.id}`);
        expect(currentIds.slice(0, previousPrefix.length)).toEqual(previousPrefix);
        previousPrefix = currentIds;
        if (!paged.next) break;
        loaded.set(paged.next.sourceKey, (loaded.get(paged.next.sourceKey) ?? 1) + 1);
      }
      expect(previousPrefix).toEqual(wholeIds);
    }
  );

  it("Should rank settled roots by canonical label_last_activity_at over metadata-edited updated_at (including context-only roots and page boundaries) and preserve Unicode lowercase Name parity", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const remote = makeSource({ key: "cmp_omarchy", name: "omarchy" });
    const skLocal = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const skRemote = sourceCatalogKey(remote.key, "default");

    // Settled root renamed later: updated_at (14:00) is newer than label_last_activity_at (10:00).
    // A second root with label_last_activity_at (12:00) must sort ahead of it under last_activity.
    const renamedEarlierRoot = makeSession({
      id: "root-renamed-earlier",
      label_root_id: "root-renamed-earlier",
      label_last_activity_at: "2026-12-10T10:00:00.000000100Z",
      updated_at: "2026-12-10T14:00:00.000000000Z",
      created_at: "2026-12-10T09:00:00.000000000Z",
    });
    const activeLaterRoot = makeSession({
      id: "root-active-later",
      computerId: remote.key,
      label_root_id: "root-active-later",
      label_last_activity_at: "2026-12-10T12:00:00.000000200Z",
      updated_at: "2026-12-10T12:00:00.000000200Z",
      created_at: "2026-12-10T08:00:00.000000000Z",
    });
    // Context-only root in ancestors whose child matched search.
    const ctxRoot = makeSession({
      id: "root-ctx-settled",
      label_root_id: "root-ctx-settled",
      label_last_activity_at: "2026-12-10T11:00:00.000000500Z",
      updated_at: "2026-12-10T15:00:00.000000000Z",
      created_at: "2026-12-10T07:00:00.000000000Z",
    });
    const ctxChild = makeSession({
      id: "child-hit-ctx",
      label_root_id: "root-ctx-settled",
      updated_at: "2026-12-10T16:00:00.000000000Z",
      created_at: "2026-12-10T16:00:00.000000000Z",
      lineage: {
        kind: "spawn",
        parent_session_id: "root-ctx-settled",
      } as SessionPayload["lineage"],
    });

    // Page 1 (limit=1 on local returns ctxChild/ctxRoot first at 11:00; remote is exhausted at 12:00):
    // remote (12:00) emits ahead of local's 11:00 frontier, and local advances to fetch renamedEarlierRoot (10:00).
    const page1 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: skLocal,
          profileId: "default",
          source: local,
          sessions: [ctxChild],
          ancestors: [ctxRoot],
          hasMore: true,
          nextCursor: "cur-local-2",
        },
        {
          sourceKey: skRemote,
          profileId: "default",
          source: remote,
          sessions: [activeLaterRoot],
          ancestors: [],
          hasMore: false,
          nextCursor: null,
        },
      ],
      "last_activity"
    );
    expect(page1.rows.map(row => row.session.id)).toEqual([
      "root-active-later",
      "root-ctx-settled",
      "child-hit-ctx",
    ]);
    expect(page1.next?.nextCursor).toBe("cur-local-2");

    const page2 = mergeTogetherThreadUnits(
      [
        {
          sourceKey: skLocal,
          profileId: "default",
          source: local,
          sessions: [ctxChild, renamedEarlierRoot],
          ancestors: [ctxRoot],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: skRemote,
          profileId: "default",
          source: remote,
          sessions: [activeLaterRoot],
          ancestors: [],
          hasMore: false,
          nextCursor: null,
        },
      ],
      "last_activity"
    );
    expect(page2.rows.map(row => row.session.id)).toEqual([
      "root-active-later",
      "root-ctx-settled",
      "child-hit-ctx",
      "root-renamed-earlier",
    ]);

    // ASC Name Unicode simple/full lowercase code-point parity matching Go `compozy_unicode_lower`.
    const unicodeNames = [
      makeSession({ id: "u-alvaro", name: "ÁLVARO", label_root_id: "u-alvaro" }),
      makeSession({ id: "u-sharp", name: "ẞeta", label_root_id: "u-sharp" }),
      makeSession({ id: "u-dotted", name: "İstanbul", label_root_id: "u-dotted" }),
      makeSession({ id: "u-ascii", name: "istanbul", label_root_id: "u-ascii" }),
      makeSession({ id: "u-cafe", name: "CAFÉ", label_root_id: "u-cafe" }),
    ];
    const sortedNames = mergeTogetherThreadUnits(
      [
        {
          sourceKey: skLocal,
          profileId: "default",
          source: local,
          sessions: unicodeNames,
          hasMore: false,
          nextCursor: null,
        },
      ],
      "name"
    );
    // Code-point order of lowercased titles:
    // "café" (U+0063) < "istanbul" (U+0069 U+0073) < "i\u0307stanbul" (U+0069 U+0307) < "ßeta" (U+00DF) < "álvaro" (U+00E1)
    expect(sortedNames.rows.map(row => row.session.id)).toEqual([
      "u-cafe",
      "u-ascii",
      "u-dotted",
      "u-sharp",
      "u-alvaro",
    ]);
  });

  it("Should mirror Go session_label_page.go row ordering across last_activity, attention, name, created, and manual fallback without grouping children", () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remote = makeSource({ key: "cmp_remote", name: "Remote" });
    const skLocal = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const skRemote = sourceCatalogKey("cmp_remote", "default");

    // 1. Last activity with rename: A has label_last_activity_at 12h / updated_at 12h;
    //    B has label_last_activity_at 10h / updated_at 13h (renamed later); child C has its own
    //    row activity (11h30) and label_root_id = "row-b" — must NOT group under row-b in Status!
    const rowA = makeSession({
      id: "row-a",
      name: "Alpha",
      label_root_id: "row-a",
      label_last_activity_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    });
    const rowB = makeSession({
      id: "row-b",
      name: "Renamed B",
      label_root_id: "row-b",
      label_last_activity_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T13:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    });
    const rowC = makeSession({
      id: "row-c",
      name: "Child C",
      label_root_id: "row-b",
      tree_parent_session_id: "row-b",
      label_last_activity_at: "2026-12-15T11:30:00Z",
      updated_at: "2026-12-15T11:30:00Z",
      created_at: "2026-12-15T09:00:00Z",
    });
    const remoteMid = makeSession({
      id: "row-r1",
      name: "Remote 11h",
      label_root_id: "row-r1",
      label_last_activity_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T11:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    });
    const remoteOlder = makeSession({
      id: "row-r2",
      name: "Remote 09h",
      label_root_id: "row-r2",
      label_last_activity_at: "2026-12-15T09:00:00Z",
      updated_at: "2026-12-15T14:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    });
    const localPage2Row = makeSession({
      id: "row-a2",
      name: "Local 09h30",
      label_root_id: "row-a2",
      label_last_activity_at: "2026-12-15T09:30:00Z",
      updated_at: "2026-12-15T09:30:00Z",
      created_at: "2026-12-15T08:00:00Z",
    });

    const page1 = mergeTogetherLabelRows(
      [
        {
          sourceKey: skLocal,
          profileId: "default",
          source: local,
          sessions: [rowA, rowC, rowB],
          hasMore: true,
          nextCursor: "cur-local-2",
        },
        {
          sourceKey: skRemote,
          profileId: "default",
          source: remote,
          sessions: [remoteMid, remoteOlder],
          hasMore: true,
          nextCursor: "cur-remote-2",
        },
      ],
      "last_activity"
    );
    // Frontier is local's tail (row-b at 10h), so remoteOlder (09h, even with updated_at 14h) waits!
    expect(page1.rows.map(row => row.session.id)).toEqual(["row-a", "row-c", "row-r1", "row-b"]);
    expect(page1.next?.nextCursor).toBe("cur-local-2");

    // Advancing local page 2 reveals row-a2 (09h30) and remoteOlder (09h) in exact Go order.
    const page2 = mergeTogetherLabelRows(
      [
        {
          sourceKey: skLocal,
          profileId: "default",
          source: local,
          sessions: [rowA, rowC, rowB, localPage2Row],
          hasMore: false,
          nextCursor: null,
        },
        {
          sourceKey: skRemote,
          profileId: "default",
          source: remote,
          sessions: [remoteMid, remoteOlder],
          hasMore: false,
          nextCursor: null,
        },
      ],
      "last_activity"
    );
    expect(page2.rows.map(row => row.session.id)).toEqual([
      "row-a",
      "row-c",
      "row-r1",
      "row-b",
      "row-a2",
      "row-r2",
    ]);
    expect(page2.next).toBeNull();

    // Manual fallback matches last_activity exactly.
    expect(
      mergeTogetherLabelRows(
        [
          {
            sourceKey: skLocal,
            profileId: "default",
            source: local,
            sessions: [rowB, rowA],
            hasMore: false,
            nextCursor: null,
          },
        ],
        "manual"
      ).rows.map(row => row.session.id)
    ).toEqual(["row-a", "row-b"]);

    // 2. Tie-break by descending row ID (session.id DESC, NOT label_root_id) on created & last_activity.
    const tieTs = "2026-12-15T12:00:00Z";
    const tieChildHighId = makeSession({
      id: "sess-z",
      name: "Same",
      label_root_id: "sess-a",
      created_at: tieTs,
      updated_at: tieTs,
      label_last_activity_at: tieTs,
    });
    const tieParentLowId = makeSession({
      id: "sess-a",
      name: "Same",
      label_root_id: "sess-a",
      created_at: tieTs,
      updated_at: tieTs,
      label_last_activity_at: tieTs,
    });
    for (const sort of ["created", "name", "last_activity", "attention"] as const) {
      expect(
        mergeTogetherLabelRows(
          [
            {
              sourceKey: skLocal,
              profileId: "default",
              source: local,
              sessions: [tieParentLowId, tieChildHighId],
              hasMore: false,
              nextCursor: null,
            },
          ],
          sort
        ).rows.map(row => row.session.id)
      ).toEqual(["sess-z", "sess-a"]);
    }

    // 3. Attention band matches Go sessionCatalogAttentionRankExpression (0=needs-you incl. failed, 1=done, 2=none).
    const attnFailed = makeSession({
      id: "attn-failed",
      badge: "failed",
      attention_changed_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
    });
    const attnDone = makeSession({
      id: "attn-done",
      badge: "done",
      attention_changed_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T11:00:00Z",
    });
    const attnRunning = makeSession({
      id: "attn-running",
      badge: "running",
      updated_at: "2026-12-15T14:00:00Z",
    });
    expect(
      mergeTogetherLabelRows(
        [
          {
            sourceKey: skLocal,
            profileId: "default",
            source: local,
            sessions: [attnRunning, attnDone, attnFailed],
            hasMore: false,
            nextCursor: null,
          },
        ],
        "attention"
      ).rows.map(row => row.session.id)
    ).toEqual(["attn-failed", "attn-done", "attn-running"]);

    // 4. Name matches Go compozy_unicode_lower ASC, created_at DESC, id DESC.
    const nameZulu = makeSession({
      id: "n-zulu",
      name: "Zulu",
      created_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
    });
    const nameAlvaro = makeSession({
      id: "n-alvaro",
      name: "Álvaro",
      created_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T14:00:00Z",
    });
    const nameUntitledNewer = makeSession({
      id: "n-untitled-new",
      name: "n-untitled-new",
      created_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T09:00:00Z",
    });
    expect(
      mergeTogetherLabelRows(
        [
          {
            sourceKey: skLocal,
            profileId: "default",
            source: local,
            sessions: [nameAlvaro, nameZulu, nameUntitledNewer],
            hasMore: false,
            nextCursor: null,
          },
        ],
        "name"
      ).rows.map(row => row.session.id)
    ).toEqual(["n-untitled-new", "n-zulu", "n-alvaro"]);
  });
});

// Invariant (#2471 review): under All projects a Together source names a row's project from its
// own computer's workspaces, so a remote drawer row never shows a raw workspace id.
describe("togetherSourceView", () => {
  it("Should name a remote source's projects from that computer and keep the local resolver", () => {
    const localBadge = (session: SessionPayload) => ({
      kind: "project" as const,
      name: `local:${session.workspace_id}`,
    });
    const view = sessionListViewFixture({ badgeOf: localBadge, allProjects: true });
    const remote = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      workspaces: [{ id: "ws_remote", name: "Remote docs" } as never],
    });
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const row = makeSession({ id: "agent-main", workspace_id: "ws_remote" });

    expect(togetherSourceView(view, remote, "en").badgeOf?.(row)).toEqual({
      kind: "project",
      name: "Remote docs",
    });
    expect(togetherSourceView(view, local, "en").badgeOf).toBe(localBadge);
    // A focused project shows no badge on any computer.
    expect(
      togetherSourceView(sessionListViewFixture({ badgeOf: undefined }), remote, "en").badgeOf
    ).toBeUndefined();
  });
});

// Invariant (#2471 US-003 EC-3): under Strip or Drawer a computer's profile whose only residents
// are always-on agents keeps its Together profile group, as the single-computer list does.
describe("buildTogetherProfileGroups residents", () => {
  it("Should keep a remote profile holding only agents, and drop an empty one", () => {
    const owner = (id: string, name: string) => ({
      id,
      name,
      color: "",
      icon: "",
      emoji: "",
      archived: false,
    });
    const devbox = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      profiles: [owner("prof_agents", "Agents"), owner("prof_empty", "Empty")],
      residentProfileIds: ["prof_agents"],
      facets: {
        facets: { all: 0, needs_you: 0, working: 0, idle: 0 } as never,
        by_workspace: [],
        by_profile: [],
        later: 0,
      },
    });

    const groups = buildTogetherProfileGroups([devbox], { kind: "all" });
    expect(groups.map(group => [group.owner?.id, group.total, group.hasResident])).toEqual([
      ["prof_agents", 0, true],
    ]);
  });

  // CodeRabbit full review: a Pinned label read pages rows (`pinned=only` refuses threads), so two
  // pinned siblings sharing an unpinned parent's `label_root_id` merge row by row in the sort.
  it("Should merge a Together Pinned label read row by row and an Active one by thread", () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const pin = (id: string, created: string, root: string) =>
      makeSession({ id, created_at: created, label_root_id: root, pinned_at: created });
    const sessions = [
      pin("C", "2026-01-30T00:00:00.000Z", "parent"),
      pin("D", "2026-01-10T00:00:00.000Z", "parent"),
      pin("B", "2026-01-20T00:00:00.000Z", "B"),
    ];
    const merge = (
      pinned: SessionListFilters["pinned"],
      rows: SessionPayload[] = sessions,
      sort: "created" | "last_activity" = "created"
    ) =>
      mergeTogetherFlatSelection(
        {
          hasLabelConstraints: true,
          frontiersKnown: true,
          sortGroup: null,
          entries: [
            {
              sourceKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
              profileId: "default",
              source: localSrc,
              sessions: rows,
              hasMore: false,
              nextCursor: null,
            },
          ],
          labelSortFacet: undefined,
          querySpecs: [
            {
              specKey: "local",
              source: localSrc,
              filters: { pinned, label_view: "threads", label: ["ll-urgent"] },
              emptyRemoteMatch: false,
            },
          ],
          sort,
        },
        "en"
      ).rows.map(row => row.session.id);

    expect(merge("only")).toEqual(["C", "B", "D"]);
    expect(merge("exclude")).toEqual(["C", "D", "B"]);

    // Greptile: under Last activity the daemon pages label rows by activity time first, not by
    // `updated_at`, so a later page never lands ahead of rows already shown.
    const busy = makeSession({
      id: "busy",
      updated_at: "2026-01-15T00:00:00.000Z",
      label_last_activity_at: "2026-01-25T00:00:00.000Z",
      label_root_id: "busy",
    });
    const touched = makeSession({
      id: "touched",
      updated_at: "2026-02-01T00:00:00.000Z",
      label_last_activity_at: "2026-01-05T00:00:00.000Z",
      label_root_id: "touched",
    });
    expect(merge("only", [touched, busy], "last_activity")).toEqual(["busy", "touched"]);
  });

  // CodeRabbit: an offline computer's cached Pinned page holds a matching pinned child and its
  // nonmatching parent as an ancestor; the row merge keeps that parent as context.
  it("Should keep an offline entry's cached ancestor when a Pinned label read merges by row", () => {
    const offlineSrc = makeSource({ key: "cmp_off", name: "off", read: "offline" });
    const parent = makeSession({ id: "parent", computerId: "cmp_off", label_root_id: "parent" });
    const child = makeSession({
      id: "child",
      computerId: "cmp_off",
      pinned_at: "2026-01-02T00:00:00.000Z",
      label_root_id: "parent",
      parent_session_id: "parent",
      tree_parent_session_id: "parent",
    } as Partial<SessionPayload> & { id: string });
    const rows = mergeTogetherFlatSelection(
      {
        hasLabelConstraints: true,
        frontiersKnown: true,
        sortGroup: null,
        entries: [
          {
            sourceKey: sourceCatalogKey("cmp_off", "default"),
            profileId: "default",
            source: offlineSrc,
            sessions: [child],
            ancestors: [parent],
            hasMore: false,
            nextCursor: null,
          },
        ],
        labelSortFacet: undefined,
        querySpecs: [
          {
            specKey: "off",
            source: offlineSrc,
            filters: { pinned: "only", label_view: "threads", label: ["ll-urgent"] },
            emptyRemoteMatch: false,
          },
        ],
        sort: "created",
      },
      "en"
    ).rows;

    expect(rows.map(row => [row.session.id, row.session.listContext === true])).toEqual([
      ["parent", true],
      ["child", false],
    ]);
  });

  // CodeRabbit: an offline page that holds a matching pinned parent and its child leaves the parent
  // out of `ancestors`; when the shared frontier defers that parent, it still nests the child.
  it("Should keep a frontier-deferred parent as context for its emitted child in a Pinned row merge", () => {
    const offlineSrc = makeSource({ key: "cmp_off", name: "off", read: "offline" });
    const peerSrc = makeSource({ key: "cmp_peer", name: "peer" });
    const parent = makeSession({
      id: "parent",
      computerId: "cmp_off",
      created_at: "2026-01-01T00:00:00.000Z",
      pinned_at: "2026-01-01T00:00:00.000Z",
      label_root_id: "parent",
    });
    const child = makeSession({
      id: "child",
      computerId: "cmp_off",
      created_at: "2026-01-30T00:00:00.000Z",
      pinned_at: "2026-01-30T00:00:00.000Z",
      label_root_id: "parent",
      parent_session_id: "parent",
      tree_parent_session_id: "parent",
    } as Partial<SessionPayload> & { id: string });
    const peer = makeSession({
      id: "peer",
      computerId: "cmp_peer",
      created_at: "2026-01-20T00:00:00.000Z",
      pinned_at: "2026-01-20T00:00:00.000Z",
      label_root_id: "peer",
    });
    const spec = (specKey: string, source: ComputerSessionsSource) => ({
      specKey,
      source,
      filters: { pinned: "only" as const, label_view: "threads" as const, label: ["ll-urgent"] },
      emptyRemoteMatch: false,
    });
    const rows = mergeTogetherFlatSelection(
      {
        hasLabelConstraints: true,
        frontiersKnown: true,
        sortGroup: null,
        entries: [
          {
            sourceKey: sourceCatalogKey("cmp_off", "default"),
            profileId: "default",
            source: offlineSrc,
            sessions: [child, parent],
            ancestors: [],
            hasMore: false,
            nextCursor: null,
          },
          {
            sourceKey: sourceCatalogKey("cmp_peer", "default"),
            profileId: "default",
            source: peerSrc,
            sessions: [peer],
            hasMore: true,
            nextCursor: "cur-peer-2",
          },
        ],
        labelSortFacet: undefined,
        querySpecs: [spec("off", offlineSrc), spec("peer", peerSrc)],
        sort: "created",
      },
      "en"
    ).rows;

    // The child nests under its deferred parent; the frontier still holds back unrelated rows.
    expect(rows.map(row => row.session.id)).toEqual(["parent", "child", "peer"]);
  });
});
