// Suite: Unified QueryClient-scoped LabeledCatalogGateStore across 7-item infinite ("page"/"board") and 8-item multi-source ("first-page"/"cursor:*") keys
// Invariant:
//   1. Key classifier matches labeled 7-item "page"/"board" keys and 8-item "first-page"/"cursor:*"
//      keys, mapping every cursor continuation to its canonical "first-page" gateHash, while ignoring
//      ordinary unfiltered reads (including plain include_labels: true).
//   2. A 403 or 503 on an 8-item cursor:* continuation synchronously purges the cached "first-page"
//      head (setting data: undefined, status: "error") and sibling cursor:* queries, and records a
//      sticky gate on the "first-page" gateHash that survives unmount/remount, manual setQueryData,
//      and late cursor:* completions.
//      A lost link of another computer is not such a failure: the cached rows stay for its offline view.
//   3. Only a genuine non-manual network "first-page" success passing the label page contract clears
//      the gate; invalid contract responses stay gated.
// Owning layer: lib (systems/session/lib)
import { hashKey, QueryClient, QueryObserver } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { SessionApiError } from "../../adapters/session-api-errors";
import { primarySessionFixture } from "../../mocks/fixtures";
import {
  sessionBoardPageOptions,
  sessionCatalogOptions,
  sessionCatalogPageQueryOptions,
} from "../session-catalog-options";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogDeniedForOfflineFallback,
  labeledCatalogDenialSelectorHash,
  labeledCatalogHeadQueryHash,
  labeledCatalogPageHeadHash,
} from "../session-labeled-catalog-gate";
import { LABELED_HEAD_QUERY_META } from "../session-labeled-head-denial";
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import { readCachedOfflineThreadsForComputer } from "../session-offline-catalog";
import {
  getUnlabeledCatalogDenialStore,
  isUnlabeledCatalogDenied,
} from "../session-unlabeled-catalog-denial";
import type { SessionCatalogPageResponse, SessionListFilters } from "../../types";

function makeValidLabeledPage(id: string, revision = "c3"): SessionCatalogPageResponse {
  return {
    sessions: [
      {
        ...primarySessionFixture,
        id,
        name: `Session ${id}`,
        workspace_id: "ws_alpha",
        profile_id: "default",
        profile_name: "default",
        lineage: undefined,
        label_root_id: id,
      },
    ],
    label_catalog_revision: revision,
    page: { has_more: true, next_cursor: "cur-2", limit: 50, total: 2, unit: "thread" },
  };
}

describe("LabeledCatalogGateStore unified key matching and multi-page gating", () => {
  it("Should classify labeled 7-item page/board keys and 8-item first-page/cursor keys onto canonical head hashes while ignoring unfiltered reads", () => {
    const labeledFilters: SessionListFilters = {
      profile: "default",
      unlabeled: true,
      label_catalog_revision: "c3",
      label_view: "threads",
    };
    const boardLabeledFilters: SessionListFilters = {
      profile: "default",
      unlabeled: true,
      label_catalog_revision: "c3",
      label_view: "rows",
      board_column: ["working"],
    };
    const plainFilters: SessionListFilters = {
      profile: "default",
      include_labels: true,
    };

    const listInfKey = sessionCatalogOptions(labeledFilters, LOCAL_COMPUTER_ID).queryKey;
    const boardInfKey = sessionBoardPageOptions(boardLabeledFilters, LOCAL_COMPUTER_ID).queryKey;
    const head8Key = sessionCatalogPageQueryOptions(
      { ...labeledFilters, skip_total: false },
      undefined,
      LOCAL_COMPUTER_ID
    ).queryKey;
    const cursor8Key = sessionCatalogPageQueryOptions(
      { ...labeledFilters, skip_total: true },
      "cur-2",
      LOCAL_COMPUTER_ID
    ).queryKey;
    const plain8Key = sessionCatalogPageQueryOptions(
      plainFilters,
      undefined,
      LOCAL_COMPUTER_ID
    ).queryKey;

    expect(labeledCatalogHeadQueryHash(listInfKey)).toBe(hashKey(listInfKey));
    expect(labeledCatalogHeadQueryHash(boardInfKey)).toBe(hashKey(boardInfKey));
    const canonicalHead8Hash = labeledCatalogHeadQueryHash(head8Key);
    expect(canonicalHead8Hash).not.toBeNull();
    expect(labeledCatalogHeadQueryHash(cursor8Key)).toBe(canonicalHead8Hash);
    expect(labeledCatalogPageHeadHash(labeledFilters, LOCAL_COMPUTER_ID)).toBe(canonicalHead8Hash);
    expect(
      labeledCatalogPageHeadHash({ ...labeledFilters, skip_total: false }, LOCAL_COMPUTER_ID)
    ).toBe(canonicalHead8Hash);
    expect(labeledCatalogHeadQueryHash(plain8Key)).toBeNull();
    expect(labeledCatalogPageHeadHash(plainFilters, LOCAL_COMPUTER_ID)).toBeNull();
  });

  it("Should remove abandoned searches, preserve denied observers, and avoid cache scans on clear", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peer = "cmp_clean";
    const filters: SessionListFilters = {
      profile: "default",
      label: ["high"],
      label_view: "threads",
    };
    const keys = Array.from(
      { length: 20 },
      (_, i) =>
        sessionCatalogPageQueryOptions({ ...filters, q: "term" + i }, undefined, peer).queryKey
    );
    for (const key of keys) qc.setQueryData(key, makeValidLabeledPage("old"));
    const denied = new SessionApiError("Forbidden", 403, "session_label_forbidden");
    const observed = sessionCatalogPageQueryOptions(filters, undefined, peer);
    const subscriber = new QueryObserver(qc, { ...observed, enabled: false });
    const stop = subscriber.subscribe(() => undefined);
    const fail = async () => {
      throw denied;
    };
    await expect(qc.fetchQuery({ queryKey: observed.queryKey, queryFn: fail })).rejects.toBe(
      denied
    );
    const profile = sessionCatalogPageQueryOptions(
      { profile: "default", label_group_by: "priority", limit: 1 },
      undefined,
      peer
    );
    await expect(
      qc.fetchQuery({ queryKey: profile.queryKey, meta: LABELED_HEAD_QUERY_META, queryFn: fail })
    ).rejects.toBe(denied);
    expect(store.isHeadDenied(peer, "default")).toBe(true);
    expect(keys.every(key => qc.getQueryState(key) === undefined)).toBe(true);
    expect(subscriber.getCurrentResult()).toMatchObject({
      status: "error",
      error: denied,
      fetchStatus: "idle",
    });
    for (let i = 0; i < 100; i++) qc.setQueryData(["other", i], i);
    const scans = vi.spyOn(qc.getQueryCache(), "getAll");
    stop();
    qc.clear();
    await Promise.resolve();
    // QueryCache.clear itself iterates once.
    expect(scans.mock.calls.length).toBeLessThanOrEqual(2);
    scans.mockRestore();
    store.dispose();
  });

  it("Should keep an independent recovery fetch alive across repeated head denials", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const filters: SessionListFilters = {
      profile: "default",
      label: ["high"],
      label_catalog_revision: "c3",
      label_view: "threads",
    };
    const old = sessionCatalogPageQueryOptions(filters).queryKey;
    const fresh = sessionCatalogPageQueryOptions({
      ...filters,
      label_catalog_revision: "c4",
    }).queryKey;
    const deny = () =>
      qc.fetchQuery({
        queryKey: old,
        queryFn: async () => {
          throw new SessionApiError("Forbidden", 403, "session_label_forbidden");
        },
      });
    await expect(deny()).rejects.toThrow();
    let complete!: (data: SessionCatalogPageResponse) => void;
    const recovery = qc.fetchQuery({
      queryKey: fresh,
      queryFn: () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          complete = resolve;
        }),
    });
    await expect(deny()).rejects.toThrow();
    const row = makeValidLabeledPage("new", "c4");
    complete(row);
    await expect(recovery).resolves.toEqual(row);
    expect(store.getForFilters(filters)).toBeNull();
    expect(qc.getQueryData(fresh)).toEqual(row);
    qc.clear();
  });

  it("Should refetch restored stale data and retain valid results from the same millisecond", async () => {
    const now = vi.spyOn(Date, "now").mockReturnValue(10_000);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const filters: SessionListFilters = {
      profile: "default",
      label: ["high"],
      label_view: "threads",
    };
    const options = sessionCatalogPageQueryOptions(filters);
    const old = makeValidLabeledPage("old");
    const fresh = makeValidLabeledPage("new");
    const queryFn = vi.fn(async () => fresh);
    qc.setQueryData(options.queryKey, old);
    const observer = new QueryObserver(qc, { ...options, queryFn });
    const stop = observer.subscribe(() => undefined);
    try {
      const profile = sessionCatalogPageQueryOptions({
        profile: "default",
        label_group_by: "priority",
        limit: 1,
      });
      await expect(
        qc.fetchQuery({
          queryKey: profile.queryKey,
          meta: LABELED_HEAD_QUERY_META,
          queryFn: async () => {
            throw new SessionApiError("Forbidden", 403, "session_label_forbidden");
          },
        })
      ).rejects.toThrow();
      const query = observer.getCurrentQuery();
      query.setState({ data: old, dataUpdatedAt: 10_000, status: "success" });
      expect(query.state.data).toBeUndefined();
      await query.promise;
      expect(queryFn).toHaveBeenCalledTimes(1);
      expect(query.state.data).toEqual(fresh);
      query.setState({ data: query.state.data, dataUpdatedAt: 10_000, fetchStatus: "idle" });
      expect(query.state.data).toEqual(fresh);
      expect(queryFn).toHaveBeenCalledTimes(1);
    } finally {
      stop();
      store.dispose();
      qc.clear();
      now.mockRestore();
    }
  });

  it("Should purge cached first-page on 8-item cursor 403, block manual setQueryData and late cursor success, and clear only on genuine valid head success", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const filters: SessionListFilters = {
      profile: "default",
      unlabeled: true,
      label_catalog_revision: "c3",
      label_view: "threads",
    };
    const headOpts = sessionCatalogPageQueryOptions(
      { ...filters, skip_total: false },
      undefined,
      LOCAL_COMPUTER_ID
    );
    const cursorOpts = sessionCatalogPageQueryOptions(
      { ...filters, skip_total: true },
      "cur-2",
      LOCAL_COMPUTER_ID
    );
    const headHash = labeledCatalogPageHeadHash(
      { ...filters, skip_total: false },
      LOCAL_COMPUTER_ID
    )!;

    // 1. Seed a healthy first-page via genuine non-manual fetch.
    await qc.fetchQuery({
      queryKey: headOpts.queryKey,
      queryFn: async () => makeValidLabeledPage("s1"),
    });
    expect(qc.getQueryData(headOpts.queryKey)).toBeDefined();
    expect(store.get(headHash)).toBeNull();

    // 2. Continuation cursor:cur-2 fails with 403 -> synchronously purges first-page & records denied gate.
    const err403 = new SessionApiError("forbidden", 403, "session_label_forbidden");
    await expect(
      qc.fetchQuery({
        queryKey: cursorOpts.queryKey,
        queryFn: async () => {
          throw err403;
        },
      })
    ).rejects.toThrow();

    expect(store.get(headHash)).toEqual({ kind: "denied", retrying: false, fromHead: false });
    const headStateAfter403 = qc.getQueryState(headOpts.queryKey);
    expect(headStateAfter403?.data).toBeUndefined();
    expect(headStateAfter403?.status).toBe("error");
    expect(headStateAfter403?.dataUpdatedAt).toBe(0);

    // 3. Manual setQueryData must NOT resurrect rows or clear the gate.
    qc.setQueryData(headOpts.queryKey, makeValidLabeledPage("s-forged"));
    expect(qc.getQueryState(headOpts.queryKey)?.data).toBeUndefined();
    expect(qc.getQueryState(headOpts.queryKey)?.status).toBe("error");
    expect(store.get(headHash)?.kind).toBe("denied");

    // 4. Late cursor:* network success while gated must NOT clear the gate or leave cached cursor rows.
    await qc.fetchQuery({
      queryKey: cursorOpts.queryKey,
      queryFn: async () => makeValidLabeledPage("s-late-cursor"),
    });
    expect(store.get(headHash)?.kind).toBe("denied");
    expect(qc.getQueryState(cursorOpts.queryKey)?.data).toBeUndefined();

    // 5. Invalid contract head response (mismatched revision) must NOT clear the gate.
    await qc.fetchQuery({
      queryKey: headOpts.queryKey,
      queryFn: async () => makeValidLabeledPage("s-bad-rev", "c999"),
    });
    expect(store.get(headHash)?.kind).toBe("denied");
    expect(qc.getQueryState(headOpts.queryKey)?.data).toBeUndefined();

    // 6. Genuine valid non-manual first-page network success clears the gate!
    await qc.fetchQuery({
      queryKey: headOpts.queryKey,
      queryFn: async () => makeValidLabeledPage("s-recovered", "c3"),
    });
    expect(store.get(headHash)).toBeNull();
    expect(
      (qc.getQueryData(headOpts.queryKey) as SessionCatalogPageResponse).sessions.map(s => s.id)
    ).toEqual(["s-recovered"]);

    qc.clear();
  });

  it("Should keep the cached rows of a linked computer when a read finds its link lost", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_link_lost";
    const filters: SessionListFilters = {
      profile: "default",
      label: ["pl-high"],
      label_catalog_revision: "c7",
      label_view: "threads",
      sort: "created",
    };
    const options = sessionCatalogPageQueryOptions(filters, undefined, peerId);
    const read = (queryFn: () => Promise<SessionCatalogPageResponse>) =>
      qc.fetchQuery({ queryKey: options.queryKey, queryFn, staleTime: 0 });
    const rows = () => qc.getQueryData<SessionCatalogPageResponse>(options.queryKey)?.sessions;

    await read(async () => makeValidLabeledPage("sess-kept", "c7"));
    const offline = new SessionApiError("offline", 503, undefined, { code: "computer_offline" });
    await expect(read(() => Promise.reject(offline))).rejects.toBe(offline);
    expect(rows()?.map(row => row.id)).toEqual(["sess-kept"]);
    expect(store.getForFilters(filters, peerId)).toBeNull();

    const refused = new SessionApiError("refused", 503);
    await expect(read(() => Promise.reject(refused))).rejects.toBe(refused);
    expect(rows()).toBeUndefined();
    expect(store.getForFilters(filters, peerId)?.kind).toBe("retryable");
  });

  it("Should scope 403 denials across sorts and offline fallback without blocking other selectors or sources (#421)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer" as const;
    const highCreated: SessionListFilters = {
      profile: "default",
      label: ["pl-high"],
      label_catalog_revision: "c7",
      label_view: "threads",
      sort: "created",
    };
    const highLastActivity: SessionListFilters = {
      profile: "default",
      label: ["pl-high"],
      label_catalog_revision: "c7",
      label_view: "threads",
      sort: "last_activity",
    };
    const bugCreated: SessionListFilters = {
      profile: "default",
      label: ["pl-bug"],
      label_catalog_revision: "c7",
      label_view: "threads",
      sort: "created",
    };
    const peerCatalog = {
      computerId: peerId,
      computerName: "peer-box",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      status: "offline" as const,
      canManage: false,
      groups: [],
      labels: [
        {
          id: "pl-high",
          group_id: null,
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
        {
          id: "pl-bug",
          group_id: null,
          name: "Bug",
          name_key: "bug",
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified" as const,
      archivedLabelsRevision: "c7",
    };

    expect(labeledCatalogDenialSelectorHash(highCreated, peerId)).toBe(
      labeledCatalogDenialSelectorHash(highLastActivity, peerId)
    );
    expect(labeledCatalogDenialSelectorHash(highCreated, peerId)).not.toBe(
      labeledCatalogDenialSelectorHash(bugCreated, peerId)
    );
    expect(labeledCatalogDenialSelectorHash(highCreated, peerId)).not.toBe(
      labeledCatalogDenialSelectorHash(highCreated, LOCAL_COMPUTER_ID)
    );

    const createdOpts = sessionCatalogPageQueryOptions(highCreated, undefined, peerId);
    const lastActHeadOpts = sessionCatalogPageQueryOptions(highLastActivity, undefined, peerId);
    const lastActCur2Opts = sessionCatalogPageQueryOptions(highLastActivity, "cur-2", peerId);
    const bugOpts = sessionCatalogPageQueryOptions(bugCreated, undefined, peerId);
    const plainOpts = sessionCatalogPageQueryOptions(
      { profile: "default", include_labels: true, sort: "created" },
      undefined,
      peerId
    );

    const highSession = {
      ...makeValidLabeledPage("peer-high-1", "c7").sessions[0]!,
      session_labels: [peerCatalog.labels[0]!],
    };
    const bugSession = {
      ...makeValidLabeledPage("peer-bug-1", "c7").sessions[0]!,
      session_labels: [peerCatalog.labels[1]!],
    };

    await qc.fetchQuery({
      queryKey: createdOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: lastActHeadOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: bugOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-bug-1", "c7"),
        sessions: [bugSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: plainOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession, bugSession],
      }),
    });

    // Page 2 of Last activity returns 403 -> purges BOTH Last activity and Created for High,
    // blocks offline fallback even with compatible unfiltered cache, leaves Bug untouched.
    await expect(
      qc.fetchQuery({
        queryKey: lastActCur2Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();

    expect(store.getForFilters(highLastActivity, peerId)?.kind).toBe("denied");
    expect(store.getForFilters(highCreated, peerId)?.kind).toBe("denied");
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highCreated, peerId)).toBe(true);
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highLastActivity, peerId)).toBe(true);
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, bugCreated, peerId)).toBe(false);
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highCreated, LOCAL_COMPUTER_ID)).toBe(
      false
    );

    // Created cache purged & offline fallback returns empty for High, while Bug still reads offline!
    expect(qc.getQueryState(createdOpts.queryKey)?.data).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, highCreated, peerCatalog).sessions
    ).toEqual([]);
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, highLastActivity, peerCatalog).sessions
    ).toEqual([]);
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, bugCreated, peerCatalog).sessions.map(
        s => s.id
      )
    ).toEqual(["peer-bug-1"]);

    // First genuine authorized 200 head for High (even on Created sort) releases the denial!
    await qc.fetchQuery({
      queryKey: createdOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    expect(store.getForFilters(highCreated, peerId)).toBeNull();
    expect(store.getForFilters(highLastActivity, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highCreated, peerId)).toBe(false);

    qc.clear();
  });

  it("lets selector 403 denial override an earlier retryable 503 on another sort of the same source without affecting Bug (#464)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_retry_then_deny";
    const peerCatalog: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      status: "ok",
      canManage: false,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "l-high",
          group_id: "g-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
        {
          id: "l-bug",
          group_id: "g-prio",
          name: "Bug",
          name_key: "bug",
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c7",
    };

    const highCreated: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const highLastActivity: SessionListFilters = {
      ...highCreated,
      sort: "last_activity",
    };
    const bugCreated: SessionListFilters = {
      ...highCreated,
      label: ["l-bug"],
    };

    const createdHeadOpts = sessionCatalogPageQueryOptions(highCreated, undefined, peerId);
    const createdCur2Opts = sessionCatalogPageQueryOptions(highCreated, "cur-c2", peerId);
    const lastActHeadOpts = sessionCatalogPageQueryOptions(highLastActivity, undefined, peerId);
    const lastActCur2Opts = sessionCatalogPageQueryOptions(highLastActivity, "cur-l2", peerId);
    const bugOpts = sessionCatalogPageQueryOptions(bugCreated, undefined, peerId);
    const plainOpts = sessionCatalogPageQueryOptions(
      { profile: "default", include_labels: true, sort: "created" },
      undefined,
      peerId
    );

    const highSession = {
      ...makeValidLabeledPage("peer-high-1", "c7").sessions[0]!,
      session_labels: [peerCatalog.labels[0]!],
    };
    const bugSession = {
      ...makeValidLabeledPage("peer-bug-1", "c7").sessions[0]!,
      session_labels: [peerCatalog.labels[1]!],
    };

    await qc.fetchQuery({
      queryKey: createdHeadOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: lastActHeadOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: bugOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-bug-1", "c7"),
        sessions: [bugSession],
      }),
    });
    await qc.fetchQuery({
      queryKey: plainOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession, bugSession],
      }),
    });

    // 1. Continuation of highCreated hits transient 503 -> records retryable for Created.
    await expect(
      qc.fetchQuery({
        queryKey: createdCur2Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("unavailable", 503, "unavailable");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highCreated, peerId)?.kind).toBe("retryable");

    // 2. Later, continuation of highLastActivity hits 403 -> denial MUST override the earlier
    //    retryable entry on highCreated in getForFilters, get, markRetrying, and offline fallback!
    await expect(
      qc.fetchQuery({
        queryKey: lastActCur2Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();

    const createdGateHash = labeledCatalogHeadQueryHash(createdHeadOpts.queryKey)!;
    expect(store.getForFilters(highCreated, peerId)?.kind).toBe("denied");
    expect(store.getForFilters(highLastActivity, peerId)?.kind).toBe("denied");
    expect(store.get(createdGateHash)?.kind).toBe("denied");
    expect(store.markRetrying(createdGateHash)).toBe(false);
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highCreated, peerId)).toBe(true);
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highLastActivity, peerId)).toBe(true);
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, highCreated, peerCatalog).sessions
    ).toEqual([]);
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, highLastActivity, peerCatalog).sessions
    ).toEqual([]);

    // Bug selector remains completely unaffected.
    expect(store.getForFilters(bugCreated, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, bugCreated, peerId)).toBe(false);
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, bugCreated, peerCatalog).sessions.map(
        s => s.id
      )
    ).toEqual(["peer-bug-1"]);

    // Genuine authorized 200 head releases the denial.
    await qc.fetchQuery({
      queryKey: createdHeadOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });
    expect(store.getForFilters(highCreated, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highCreated, peerId)).toBe(false);

    qc.clear();
  });

  it("excludes label_catalog_revision from denial identity so a catalog bump alone never releases 403 until a valid c8 page arrives (#466)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_rev_bump";
    const mkCatalog = (revision: string, bugName: string): SessionLabelSourceCatalog => ({
      computerId: peerId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision,
      status: "ok",
      canManage: false,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "l-high",
          group_id: "g-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
        {
          id: "l-bug",
          group_id: "g-prio",
          name: bugName,
          name_key: bugName.toLowerCase(),
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: revision,
    });
    const catalogC7 = mkCatalog("c7", "Bug");
    const catalogC8 = mkCatalog("c8", "Defect");

    const highC7: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const highC8: SessionListFilters = {
      ...highC7,
      label_catalog_revision: "c8",
    };

    const headC7Opts = sessionCatalogPageQueryOptions(highC7, undefined, peerId);
    const headC8Opts = sessionCatalogPageQueryOptions(highC8, undefined, peerId);
    const plainOpts = sessionCatalogPageQueryOptions(
      { profile: "default", include_labels: true, sort: "created" },
      undefined,
      peerId
    );
    const highSession = {
      ...makeValidLabeledPage("peer-high-1", "c7").sessions[0]!,
      session_labels: [catalogC7.labels[0]!],
    };

    // Query identity preserves revision, while denial selector identity excludes revision.
    expect(labeledCatalogHeadQueryHash(headC7Opts.queryKey)).not.toBe(
      labeledCatalogHeadQueryHash(headC8Opts.queryKey)
    );
    expect(labeledCatalogDenialSelectorHash(highC7, peerId)).toBe(
      labeledCatalogDenialSelectorHash(highC8, peerId)
    );

    await qc.fetchQuery({
      queryKey: plainOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });

    // 403 for High at c7.
    await expect(
      qc.fetchQuery({
        queryKey: headC7Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();

    // Catalog moves to c8 (only Bug renamed; same High ID) and goes offline with NO 200 for c8:
    // High MUST remain blocked!
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(true);
    expect(readCachedOfflineThreadsForComputer(qc, peerId, highC8, catalogC8).sessions).toEqual([]);

    // First valid authorized 200 page at c8 releases the denial for High.
    await qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c8"),
        sessions: [highSession],
      }),
    });
    expect(store.getForFilters(highC8, peerId)).toBeNull();
    expect(store.getForFilters(highC7, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(false);

    qc.clear();
  });

  it("ignores in-flight pre-denial 200 responses from an earlier revision or concurrent head refetch after 403 (#487)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_concurrent_403";
    const mkCatalog = (revision: string): SessionLabelSourceCatalog => ({
      computerId: peerId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision,
      status: "ok",
      canManage: false,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "l-high",
          group_id: "g-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: revision,
    });
    const catalogC7 = mkCatalog("c7");
    const catalogC8 = mkCatalog("c8");

    const highC7: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const highC8: SessionListFilters = {
      ...highC7,
      label_catalog_revision: "c8",
    };
    const headC7Opts = sessionCatalogPageQueryOptions(highC7, undefined, peerId);
    const headC8Opts = sessionCatalogPageQueryOptions(highC8, undefined, peerId);
    const cur2C8Opts = sessionCatalogPageQueryOptions(highC8, "cur-2", peerId);
    const plainOpts = sessionCatalogPageQueryOptions(
      { profile: "default", include_labels: true, sort: "created" },
      undefined,
      peerId
    );
    const highSession = {
      ...makeValidLabeledPage("peer-high-1", "c7").sessions[0]!,
      session_labels: [catalogC7.labels[0]!],
    };

    await qc.fetchQuery({
      queryKey: plainOpts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c7"),
        sessions: [highSession],
      }),
    });

    // 1. Start c7 head request before access loss (held on controlled promise).
    let resolveC7!: () => void;
    const c7Promise = qc.fetchQuery({
      queryKey: headC7Opts.queryKey,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolveC7 = resolve;
        });
        return {
          ...makeValidLabeledPage("peer-high-1", "c7"),
          sessions: [highSession],
        };
      },
    });

    // 2. Catalog advances to c8 and headC8Opts receives 403 BEFORE c7 settles.
    await expect(
      qc.fetchQuery({
        queryKey: headC8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    // 3. Stale in-flight c7 was cancelled by `#857` selector purge -> MUST NOT clear denial or populate cache!
    resolveC7();
    await expect(c7Promise).rejects.toThrow();

    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");
    expect(store.getForFilters(highC7, peerId)?.kind).toBe("denied");
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(true);
    expect(qc.getQueryState(headC7Opts.queryKey)?.data).toBeUndefined();
    expect(qc.getQueryState(headC8Opts.queryKey)?.data).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qc, peerId, highC8, catalogC8).sessions).toEqual([]);

    // 4. Only a NEW authorized c8 head fetch started AFTER the 403 releases the denial.
    await qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-1", "c8"),
        sessions: [highSession],
      }),
    });
    expect(store.getForFilters(highC8, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(false);

    // 5. Same race on concurrent head refetch + continuation 403 on c8:
    let resolveHeadRefetch!: () => void;
    const headRefetchPromise = qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      staleTime: 0,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolveHeadRefetch = resolve;
        });
        return {
          ...makeValidLabeledPage("peer-high-1", "c8"),
          sessions: [highSession],
        };
      },
    });
    await expect(
      qc.fetchQuery({
        queryKey: cur2C8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    // Pre-403 head refetch was cancelled by `#857` purge -> MUST stay denied with empty cache!
    resolveHeadRefetch();
    await expect(headRefetchPromise).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(true);
    expect(qc.getQueryState(headC8Opts.queryKey)?.data).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qc, peerId, highC8, catalogC8).sessions).toEqual([]);

    // Fresh post-403 head 200 clears the denial cleanly even if an observer effect re-syncs
    // store.set(denied) while the post-denial refetch is in flight (#313 + #487).
    let resolvePostDenialHead!: () => void;
    const postDenialHeadPromise = qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolvePostDenialHead = resolve;
        });
        return {
          ...makeValidLabeledPage("peer-high-1", "c8"),
          sessions: [highSession],
        };
      },
    });
    const headC8GateHash = labeledCatalogHeadQueryHash(headC8Opts.queryKey)!;
    store.set(headC8GateHash, { kind: "denied", retrying: false, fromHead: true });
    resolvePostDenialHead();
    await postDenialHeadPromise;
    expect(store.getForFilters(highC8, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(false);

    qc.clear();
  });

  it("keeps pre-denial c7 permanently invalidated even after post-403 c8 recovery (#512)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_late_c7_after_recovery";
    const mkCatalog = (revision: string): SessionLabelSourceCatalog => ({
      computerId: peerId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision,
      status: "ok",
      canManage: false,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "l-high",
          group_id: "g-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: revision,
    });
    const catalogC7 = mkCatalog("c7");
    const catalogC8 = mkCatalog("c8");
    const highC7: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const highC8: SessionListFilters = { ...highC7, label_catalog_revision: "c8" };
    const headC7Opts = sessionCatalogPageQueryOptions(highC7, undefined, peerId);
    const headC8Opts = sessionCatalogPageQueryOptions(highC8, undefined, peerId);
    const oldRootC7 = {
      ...makeValidLabeledPage("peer-old-c7-root", "c7").sessions[0]!,
      session_labels: [catalogC7.labels[0]!],
    };

    // 1. Start pre-denial c7 request carrying an old root absent from c8 (no plainOpts).
    let resolveC7!: () => void;
    const c7Promise = qc.fetchQuery({
      queryKey: headC7Opts.queryKey,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolveC7 = resolve;
        });
        return {
          ...makeValidLabeledPage("peer-old-c7-root", "c7"),
          sessions: [oldRootC7],
        };
      },
    });

    // 2. c8 hits 403 -> permanently invalidates in-flight c7 request.
    await expect(
      qc.fetchQuery({
        queryKey: headC8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    // 3. Post-denial authorized c8 arrives EMPTY -> clears active denial.
    await qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      queryFn: async () => ({
        sessions: [],
        ancestors: [],
        label_catalog_revision: "c8",
        page: { has_more: false, limit: 50, total: 0, unit: "thread" as const },
      }),
    });
    expect(store.getForFilters(highC8, peerId)).toBeNull();
    expect(isLabeledCatalogDeniedForOfflineFallback(qc, highC8, peerId)).toBe(false);

    // 4. Late pre-denial c7 was cancelled by `#857` purge -> MUST stay purged!
    resolveC7();
    await expect(c7Promise).rejects.toThrow();
    expect(qc.getQueryState(headC7Opts.queryKey)?.data).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qc, peerId, highC8, catalogC8).sessions).toEqual([]);

    // Fresh authorized c8 data with a new root works cleanly and is NOT blocked.
    const newRootC8 = {
      ...makeValidLabeledPage("peer-new-c8-root", "c8").sessions[0]!,
      session_labels: [catalogC8.labels[0]!],
    };
    await qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      staleTime: 0,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-new-c8-root", "c8"),
        sessions: [newRootC8],
      }),
    });
    expect(
      readCachedOfflineThreadsForComputer(qc, peerId, highC8, catalogC8).sessions.map(s => s.id)
    ).toEqual(["peer-new-c8-root"]);

    qc.clear();
  });

  it("does not advance denial epoch on a late transient 503, while a real second 403 invalidates pending authorized c8 (#513)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_late_503_vs_403";
    const highC7: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const highC8: SessionListFilters = { ...highC7, label_catalog_revision: "c8" };
    const headC7Opts = sessionCatalogPageQueryOptions(highC7, undefined, peerId);
    const headC8Opts = sessionCatalogPageQueryOptions(highC8, undefined, peerId);
    const cur2C8Opts = sessionCatalogPageQueryOptions(highC8, "cur-2", peerId);

    // 1. Start pre-denial c7 request, then c8 hits 403.
    let rejectC7!: (err: Error) => void;
    const c7Promise = qc.fetchQuery({
      queryKey: headC7Opts.queryKey,
      queryFn: async () =>
        new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
          rejectC7 = reject;
        }),
    });
    await expect(
      qc.fetchQuery({
        queryKey: headC8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    // 2. Start post-403 authorized c8 read and hold it pending.
    let resolveC8!: () => void;
    const c8Promise = qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolveC8 = resolve;
        });
        return makeValidLabeledPage("peer-c8-ok", "c8");
      },
    });

    // 3. Old c7 rejects with transient 503 BEFORE c8 resolves -> denial stays active, epoch does NOT advance!
    rejectC7(new SessionApiError("unavailable", 503, "unavailable"));
    await expect(c7Promise).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    // 4. Pending post-403 c8 resolves 200 -> MUST succeed and clear the denial!
    resolveC8();
    await c8Promise;
    expect(store.getForFilters(highC8, peerId)).toBeNull();
    expect(qc.getQueryState(headC8Opts.queryKey)?.data).toBeDefined();

    // 5. Variant: a REAL second 403 DOES advance the denial epoch and invalidates a pending c8 read!
    await expect(
      qc.fetchQuery({
        queryKey: cur2C8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");

    let resolveC8BeforeSecond403!: () => void;
    const pendingC8 = qc.fetchQuery({
      queryKey: headC8Opts.queryKey,
      staleTime: 0,
      queryFn: async () => {
        await new Promise<void>(resolve => {
          resolveC8BeforeSecond403 = resolve;
        });
        return makeValidLabeledPage("peer-c8-stale", "c8");
      },
    });
    // Real second 403 arrives while pendingC8 is in flight -> invalidates pendingC8!
    await expect(
      qc.fetchQuery({
        queryKey: cur2C8Opts.queryKey,
        queryFn: async () => {
          throw new SessionApiError("forbidden", 403, "session_label_forbidden");
        },
      })
    ).rejects.toThrow();

    resolveC8BeforeSecond403();
    await expect(pendingC8).rejects.toThrow();
    expect(store.getForFilters(highC8, peerId)?.kind).toBe("denied");
    expect(qc.getQueryState(headC8Opts.queryKey)?.data).toBeUndefined();

    qc.clear();
  });

  it("does not leak lastHeadFetchEpoch across distinct label-filtered 200 searches and clears tracked fetch epochs on removeQueries (#520)", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getLabeledCatalogGateStore(qc)!;
    const peerId = "cmp_peer_epoch_gc";

    for (const q of ["alpha", "beta", "gamma"]) {
      const opts = sessionCatalogPageQueryOptions(
        {
          profile: "default",
          label_catalog_revision: "c7",
          label: ["l-high"],
          label_view: "threads",
          q,
        },
        undefined,
        peerId
      );
      await qc.fetchQuery({
        queryKey: opts.queryKey,
        queryFn: async () => makeValidLabeledPage(`sess-${q}`, "c7"),
      });
    }

    // Successful ungated 200 searches never populate lastHeadFetchEpoch.
    expect(store.trackedHeadFetchEpochCount).toBe(0);
    expect(store.trackedActiveFetchEpochCount).toBe(3);

    // Removing queries clears active fetch epoch tracking too.
    qc.removeQueries();
    expect(store.trackedHeadFetchEpochCount).toBe(0);
    expect(store.trackedActiveFetchEpochCount).toBe(0);

    // Even after repeated 403 -> recovery -> removeQueries across distinct q values (#548/#549),
    // lastDenialEpoch, lastHeadFetchEpoch, and activeFetchEpoch all release back to zero.
    for (const q of ["delta", "epsilon", "zeta"]) {
      const deniedOpts = sessionCatalogPageQueryOptions(
        {
          profile: "default",
          label_catalog_revision: "c7",
          label: ["l-high"],
          label_view: "threads",
          q,
        },
        undefined,
        peerId
      );
      await expect(
        qc.fetchQuery({
          queryKey: deniedOpts.queryKey,
          queryFn: async () => {
            throw new SessionApiError("forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          },
        })
      ).rejects.toThrow();
      expect(store.trackedLastDenialEpochCount).toBe(1);
      await qc.fetchQuery({
        queryKey: deniedOpts.queryKey,
        queryFn: async () => makeValidLabeledPage(`sess-${q}`, "c7"),
      });
      expect(store.trackedHeadFetchEpochCount).toBe(0);
      qc.removeQueries();
      expect(store.trackedActiveFetchEpochCount).toBe(0);
      expect(store.trackedLastDenialEpochCount).toBe(0);
      expect(store.trackedPrefixCount).toBe(0);
    }

    // Repeated link-wide 403 (remote_scope_denied) + transient 503 during denial -> valid 200 ->
    // removeQueries across distinct q values MUST NOT retain prefixes (#572).
    for (const q of ["eta", "theta", "iota"]) {
      const linkOpts = sessionCatalogPageQueryOptions(
        {
          profile: "default",
          label_catalog_revision: "c7",
          label: ["l-high"],
          label_view: "threads",
          q,
        },
        undefined,
        peerId
      );
      await expect(
        qc.fetchQuery({
          queryKey: linkOpts.queryKey,
          queryFn: async () => {
            throw new SessionApiError("scope denied", 403, undefined, {
              code: "remote_scope_denied",
            });
          },
        })
      ).rejects.toThrow();
      await expect(
        qc.fetchQuery({
          queryKey: linkOpts.queryKey,
          queryFn: async () => {
            throw new Error("503 during link denial");
          },
        })
      ).rejects.toThrow();
      await qc.fetchQuery({
        queryKey: linkOpts.queryKey,
        queryFn: async () => makeValidLabeledPage(`sess-${q}`, "c7"),
      });
      qc.removeQueries();
      expect(store.trackedHeadFetchEpochCount).toBe(0);
      expect(store.trackedActiveFetchEpochCount).toBe(0);
      expect(store.trackedLastDenialEpochCount).toBe(0);
      expect(store.trackedPrefixCount).toBe(0);
    }

    qc.clear();
  });

  it("Should share link-wide 403 denial and pre-denial invalidation across labeled and unlabeled stores in both orders while keeping label-specific 403s isolated", async () => {
    const peerId = "cmp_peer_link_scope_shared";
    const catalogC7: SessionLabelSourceCatalog = {
      computerId: peerId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      status: "ok",
      canManage: false,
      groups: [
        { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "l-high",
          group_id: "g-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const highFilters: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["l-high"],
      label_view: "threads",
      sort: "created",
    };
    const plainFilters: SessionListFilters = {
      profile: "default",
      include_labels: true,
      sort: "created",
    };
    const highSession = {
      ...makeValidLabeledPage("peer-high-link", "c7").sessions[0]!,
      session_labels: [catalogC7.labels[0]!],
    };

    // Order A: plain cached 200 -> labeled High returns 403 remote_scope_denied ->
    // plain cache MUST be purged immediately, stay denied across 503 & offline, and clear on new 200.
    const qcA = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labeledA = getLabeledCatalogGateStore(qcA)!;
    const unlabeledA = getUnlabeledCatalogDenialStore(qcA)!;
    const plainOptsA = sessionCatalogPageQueryOptions(plainFilters, undefined, peerId);
    const highOptsA = sessionCatalogPageQueryOptions(highFilters, undefined, peerId);

    await qcA.fetchQuery({
      queryKey: plainOptsA.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-high-link", "c7"),
        sessions: [highSession],
      }),
    });
    expect(qcA.getQueryData(plainOptsA.queryKey)).toBeDefined();

    await expect(
      qcA.fetchQuery({
        queryKey: highOptsA.queryKey,
        queryFn: async () => {
          throw new SessionApiError("Scope denied", 403, undefined, {
            code: "remote_scope_denied",
          });
        },
      })
    ).rejects.toThrow();

    expect(labeledA.getForFilters(highFilters, peerId)?.kind).toBe("denied");
    expect(unlabeledA.isDenied(peerId)).toBe(true);
    expect(isUnlabeledCatalogDenied(qcA, peerId)).toBe(true);
    expect(qcA.getQueryData(plainOptsA.queryKey)).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qcA, peerId, plainFilters).sessions).toEqual([]);
    expect(
      readCachedOfflineThreadsForComputer(qcA, peerId, highFilters, catalogC7).sessions
    ).toEqual([]);

    // Subsequent 503 on plain keeps denial & empty cache (no Retry / no resurrection).
    await expect(
      qcA.fetchQuery({
        queryKey: plainOptsA.queryKey,
        queryFn: async () => {
          throw new Error("503 after link-wide 403");
        },
      })
    ).rejects.toThrow();
    expect(unlabeledA.isDenied(peerId)).toBe(true);
    expect(qcA.getQueryData(plainOptsA.queryKey)).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qcA, peerId, plainFilters).sessions).toEqual([]);

    // New post-403 authorized plain 200 releases the computer-wide denial cleanly.
    await qcA.fetchQuery({
      queryKey: plainOptsA.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-plain-recovered", "c7"),
        sessions: [
          {
            ...makeValidLabeledPage("peer-plain-recovered", "c7").sessions[0]!,
            session_labels: [catalogC7.labels[0]!],
          },
        ],
      }),
    });
    expect(unlabeledA.isDenied(peerId)).toBe(false);
    expect(labeledA.getForFilters(highFilters, peerId)).toBeNull();
    expect(
      readCachedOfflineThreadsForComputer(qcA, peerId, plainFilters).sessions.map(s => s.id)
    ).toEqual(["peer-plain-recovered"]);
    qcA.clear();

    // Order B: labeled High starts BEFORE unlabeled 403 -> unlabeled 403 purges cache ->
    // late pre-denial labeled High 200 resolves (both while denied and after recovery) ->
    // MUST be dropped and purged from both online and offline caches!
    const qcB = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labeledB = getLabeledCatalogGateStore(qcB)!;
    const unlabeledB = getUnlabeledCatalogDenialStore(qcB)!;
    const plainOptsB = sessionCatalogPageQueryOptions(plainFilters, undefined, peerId);
    const highOptsB = sessionCatalogPageQueryOptions(highFilters, undefined, peerId);

    const highSortUpdated: SessionListFilters = { ...highFilters, sort: "last_activity" };
    const highOptsB2 = sessionCatalogPageQueryOptions(highSortUpdated, undefined, peerId);

    let resolvePreDenialHigh: ((page: SessionCatalogPageResponse) => void) | null = null;
    const preDenialHighPromise = qcB.fetchQuery({
      queryKey: highOptsB.queryKey,
      queryFn: () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          resolvePreDenialHigh = resolve;
        }),
    });
    let resolvePreDenialHighAfterRecovery: ((page: SessionCatalogPageResponse) => void) | null =
      null;
    const preDenialHighAfterRecoveryPromise = qcB.fetchQuery({
      queryKey: highOptsB2.queryKey,
      queryFn: () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          resolvePreDenialHighAfterRecovery = resolve;
        }),
    });
    await Promise.resolve();

    await expect(
      qcB.fetchQuery({
        queryKey: plainOptsB.queryKey,
        queryFn: async () => {
          throw new SessionApiError("Scope denied", 403, undefined, {
            code: "remote_scope_denied",
          });
        },
      })
    ).rejects.toThrow();
    expect(unlabeledB.isDenied(peerId)).toBe(true);
    expect(labeledB.getForFilters(highFilters, peerId)?.kind).toBe("denied");
    expect(labeledB.get(labeledCatalogHeadQueryHash(highOptsB.queryKey)!)?.kind).toBe("denied");

    // Late pre-denial labeled High 200 resolves while denied -> dropped & purged!
    resolvePreDenialHigh!({
      ...makeValidLabeledPage("peer-stale-pre403-high", "c7"),
      sessions: [
        {
          ...makeValidLabeledPage("peer-stale-pre403-high", "c7").sessions[0]!,
          session_labels: [catalogC7.labels[0]!],
        },
      ],
    });
    await preDenialHighPromise;
    expect(unlabeledB.isDenied(peerId)).toBe(true);
    expect(qcB.getQueryData(highOptsB.queryKey)).toBeUndefined();
    expect(readCachedOfflineThreadsForComputer(qcB, peerId, plainFilters).sessions).toEqual([]);
    expect(
      readCachedOfflineThreadsForComputer(qcB, peerId, highFilters, catalogC7).sessions
    ).toEqual([]);

    // Post-403 authorized plain 200 recovers link, THEN second pre-denial labeled 200 arrives ->
    // monotonic lastDeniedEpoch MUST still drop & purge the stale pre-denial labeled response!
    await qcB.fetchQuery({
      queryKey: plainOptsB.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-plain-post403", "c7"),
        sessions: [
          {
            ...makeValidLabeledPage("peer-plain-post403", "c7").sessions[0]!,
            session_labels: [catalogC7.labels[0]!],
          },
        ],
      }),
    });
    expect(unlabeledB.isDenied(peerId)).toBe(false);
    resolvePreDenialHighAfterRecovery!({
      ...makeValidLabeledPage("peer-stale-after-recovery", "c7"),
      sessions: [
        {
          ...makeValidLabeledPage("peer-stale-after-recovery", "c7").sessions[0]!,
          session_labels: [catalogC7.labels[0]!],
        },
      ],
    });
    await preDenialHighAfterRecoveryPromise;
    expect(qcB.getQueryData(highOptsB2.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(qcB, peerId, plainFilters).sessions.map(s => s.id)
    ).toEqual(["peer-plain-post403"]);
    qcB.clear();

    // Label-specific 403 (session_label_forbidden) stays isolated: unlabeled plain cache untouched.
    const qcC = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labeledC = getLabeledCatalogGateStore(qcC)!;
    const unlabeledC = getUnlabeledCatalogDenialStore(qcC)!;
    const plainOptsC = sessionCatalogPageQueryOptions(plainFilters, undefined, peerId);
    const highOptsC = sessionCatalogPageQueryOptions(highFilters, undefined, peerId);

    await qcC.fetchQuery({
      queryKey: plainOptsC.queryKey,
      queryFn: async () => ({
        ...makeValidLabeledPage("peer-plain-ok", "c7"),
        sessions: [
          {
            ...makeValidLabeledPage("peer-plain-ok", "c7").sessions[0]!,
            session_labels: [catalogC7.labels[0]!],
          },
        ],
      }),
    });
    await expect(
      qcC.fetchQuery({
        queryKey: highOptsC.queryKey,
        queryFn: async () => {
          throw new SessionApiError("Label forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        },
      })
    ).rejects.toThrow();

    expect(labeledC.getForFilters(highFilters, peerId)?.kind).toBe("denied");
    expect(unlabeledC.isDenied(peerId)).toBe(false);
    expect(qcC.getQueryData(plainOptsC.queryKey)).toBeDefined();
    expect(
      readCachedOfflineThreadsForComputer(qcC, peerId, plainFilters).sessions.map(s => s.id)
    ).toEqual(["peer-plain-ok"]);
    expect(
      readCachedOfflineThreadsForComputer(qcC, peerId, highFilters, catalogC7).sessions
    ).toEqual([]);
    qcC.clear();
  });
});
