// Suite: Unified QueryClient-scoped LabeledCatalogGateStore across 7-item infinite ("page"/"board") and 8-item multi-source ("first-page"/"cursor:*") keys
// Invariant:
//   1. Key classifier matches labeled 7-item "page"/"board" keys and 8-item "first-page"/"cursor:*"
//      keys, mapping every cursor continuation to its canonical "first-page" gateHash, while ignoring
//      ordinary unfiltered reads (including plain include_labels: true).
//   2. A 403 or 503 on an 8-item cursor:* continuation synchronously purges the cached "first-page"
//      head (setting data: undefined, status: "error") and sibling cursor:* queries, and records a
//      sticky gate on the "first-page" gateHash that survives unmount/remount, manual setQueryData,
//      and late cursor:* completions.
//   3. Only a genuine non-manual network "first-page" success passing the label page contract clears
//      the gate; invalid contract responses stay gated.
// Owning layer: lib (systems/session/lib)
import { hashKey, QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";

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
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import { readCachedOfflineThreadsForComputer } from "../session-offline-catalog";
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

    // 3. Stale in-flight c7 200 arrives AFTER c8 403 -> MUST NOT clear denial or populate cache!
    resolveC7();
    await c7Promise;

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

    // Pre-403 head refetch resolves with 200 -> MUST stay denied with empty cache!
    resolveHeadRefetch();
    await headRefetchPromise;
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
});
