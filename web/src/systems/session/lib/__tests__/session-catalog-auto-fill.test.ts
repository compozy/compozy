// Suite: session-catalog-auto-fill
// Invariant: bounded auto-fill advances until the thread target or safety cap without looping on
// errors, stale placeholders, repeated cursors, or zero-progress pages; accumulated catalog pages
// deduplicate rows and ancestors while preserving first-seen order and referential stability. An
// ancestor read only to hold rows is marked as list context; a row listed on any page is not.
// Owning layer: lib (systems/session/lib)
import { describe, expect, it } from "vitest";

import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { sessionCatalogPageRows, sessionCatalogPagesRows } from "../session-catalog-ancestors";
import {
  advanceCatalogAutoFill,
  initialCatalogAutoFillState,
  startCatalogLoadMoreBatch,
} from "../session-catalog-auto-fill";

function makeSession(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    ...overrides,
  };
}

describe("advanceCatalogAutoFill", () => {
  const base = {
    key: "ws_alpha",
    minThreads: 10,
    maxAutoPages: 2,
    loadedPageCount: 1,
    rowCount: 100,
    threadCount: 4,
    hasNextPage: true,
    nextCursor: "c2",
    isFetching: false,
    isError: false,
    isPlaceholderData: false,
  };

  it("Should stop at safety cap, repeated cursor, zero-progress page, placeholder, or error", () => {
    let state = initialCatalogAutoFillState();

    // Placeholder data from a previous search never triggers continuation.
    expect(advanceCatalogAutoFill(state, { ...base, isPlaceholderData: true }).shouldFetch).toBe(
      false
    );
    // Error halts continuation immediately.
    expect(advanceCatalogAutoFill(state, { ...base, isError: true }).shouldFetch).toBe(false);

    const first = advanceCatalogAutoFill(state, base);
    expect(first.shouldFetch).toBe(true);
    state = first.state;

    // Zero new rows on the next page halts auto-fill immediately.
    expect(
      advanceCatalogAutoFill(state, {
        ...base,
        loadedPageCount: 2,
        rowCount: 100,
        nextCursor: "c3",
      }).shouldFetch
    ).toBe(false);

    // Repeated cursor halts auto-fill immediately.
    expect(
      advanceCatalogAutoFill(state, {
        ...base,
        loadedPageCount: 2,
        rowCount: 150,
        nextCursor: "c2",
      }).shouldFetch
    ).toBe(false);

    // Valid progress advances up to maxAutoPages, then stops.
    const second = advanceCatalogAutoFill(state, {
      ...base,
      loadedPageCount: 2,
      rowCount: 200,
      threadCount: 7,
      nextCursor: "c3",
    });
    expect(second.shouldFetch).toBe(true);
    state = second.state;

    expect(
      advanceCatalogAutoFill(state, {
        ...base,
        loadedPageCount: 3,
        rowCount: 300,
        threadCount: 8,
        nextCursor: "c4",
      }).shouldFetch
    ).toBe(false);

    // Switching to another query key resets target and budget cleanly.
    const reset = advanceCatalogAutoFill(state, {
      ...base,
      key: "ws_beta",
      loadedPageCount: 1,
      rowCount: 50,
      threadCount: 3,
      nextCursor: "b2",
    });
    expect(reset.shouldFetch).toBe(true);
    expect(reset.state.autoPagesUsed).toBe(1);
    expect(reset.state.targetThreads).toBe(10);
  });

  it("Should start a fresh batch targeting current threads + minThreads on explicit loadMore", () => {
    const batch = startCatalogLoadMoreBatch({
      key: "ws_alpha",
      minThreads: 10,
      threadCount: 8,
      loadedPageCount: 3,
      rowCount: 300,
      nextCursor: "c4",
    });
    expect(batch.targetThreads).toBe(18);
    expect(batch.autoPagesUsed).toBe(0);
    expect(batch.lastCursor).toBe("c4");
  });
});

describe("sessionCatalogPagesRows", () => {
  it("Should deduplicate rows and ancestors across pages, keep first-seen order, respect computer scope, and preserve array identity", () => {
    const parent = makeSession({ id: "root-a", name: "Root A" });
    const childOne = makeSession({
      id: "child-1",
      lineage: {
        parent_session_id: "root-a",
        root_session_id: "root-a",
        spawn_depth: 1,
        spawn_role: "worker",
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    });
    const childTwo = makeSession({ ...childOne, id: "child-2" });
    const remoteSameId = makeSession({ id: "root-a", computerId: "cmp_remote" });

    const pages = [
      { sessions: [childOne], ancestors: [parent] },
      { sessions: [parent, childTwo, remoteSameId], ancestors: [parent] },
    ];
    const first = sessionCatalogPagesRows(pages);
    const second = sessionCatalogPagesRows(pages);

    expect(first).toBe(second);
    expect(first.map(row => `${row.computerId ?? "local"}:${row.id}`)).toEqual([
      "local:root-a",
      "local:child-1",
      "local:child-2",
      "cmp_remote:root-a",
    ]);
  });

  it("Should mark ancestor-only rows as context, never a row a page lists", () => {
    const lineage = (parent: string) => ({
      parent_session_id: parent,
      root_session_id: parent,
      spawn_depth: 1,
      auto_stop_on_parent: false,
      notify_creator: false,
      spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    });
    const root = makeSession({ id: "root", archived_at: null });
    const child = makeSession({ id: "child", lineage: lineage("root") });
    const later = makeSession({ id: "later", lineage: lineage("root") });

    const single = sessionCatalogPageRows({ sessions: [child], ancestors: [root] });
    expect(single.map(row => [row.id, row.listContext === true])).toEqual([
      ["root", true],
      ["child", false],
    ]);

    // The second page ranks the root itself: it is a listed row, not context.
    const pages = [
      { sessions: [child], ancestors: [root] },
      { sessions: [root, later], ancestors: [] },
    ];
    expect(sessionCatalogPagesRows(pages).map(row => [row.id, row.listContext === true])).toEqual([
      ["root", false],
      ["child", false],
      ["later", false],
    ]);
  });
});
