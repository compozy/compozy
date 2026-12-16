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
  labeledCatalogHeadQueryHash,
  labeledCatalogPageHeadHash,
} from "../session-labeled-catalog-gate";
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
});
