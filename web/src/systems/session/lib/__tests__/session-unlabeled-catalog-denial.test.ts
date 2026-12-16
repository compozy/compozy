// Suite: Shared QueryClient-scoped unlabeled catalog denial store (_spec.md:225, _uiux.md:80)
// Invariant:
//   1. An unlabeled 403 purges cached list queries for that computer immediately, keeping
//      offline fallback empty and staying denied across subsequent 503 polls without Retry.
//   2. Only a genuine post-403 authorized head 200 clears denial; pre-403 in-flight 200s
//      are dropped even if they arrive after recovery.
//   3. Plain 200 -> 503 transient errors keep cached data untouched and never trigger denial.
// Owning layer: lib (systems/session/lib)
import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse } from "../../types";
import { sessionCatalogPageQueryOptions } from "../session-catalog-options";
import { readCachedOfflineThreadsForComputer } from "../session-offline-catalog";
import {
  getUnlabeledCatalogDenialStore,
  isUnlabeledCatalogDenied,
} from "../session-unlabeled-catalog-denial";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
}));

function makePage(id: string): SessionCatalogPageResponse {
  return {
    sessions: [
      {
        ...primarySessionFixture,
        id,
        created_at: "2026-12-10T12:00:00.000Z",
        updated_at: "2026-12-10T12:00:00.000Z",
      },
    ],
    page: {
      has_more: false,
      next_cursor: "",
      limit: 50,
      total: 1,
      working: 0,
      needs_you: 0,
    },
  };
}

describe("UnlabeledCatalogDenialStore", () => {
  beforeEach(() => {
    vi.mocked(fetchSessionCatalogPage).mockReset();
  });

  it("Should preserve cached data on plain 200 -> 503, purge and stay denied on 200 -> 403 -> 503 and offline, and drop late pre-403 200s", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client)!;
    const headOpts = {
      ...sessionCatalogPageQueryOptions(
        { archive: "exclude", later: "exclude", pinned: "exclude", sort: "created" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };
    const otherSortOpts = {
      ...sessionCatalogPageQueryOptions(
        { archive: "exclude", later: "exclude", pinned: "exclude", sort: "last_activity" },
        undefined,
        "cmp_peer"
      ),
      staleTime: 0,
    };

    // 1. Plain 200 -> 503 keeps cached data and never denies.
    vi.mocked(fetchSessionCatalogPage).mockResolvedValueOnce(makePage("peer-1"));
    await client.fetchQuery(headOpts);
    expect(isUnlabeledCatalogDenied(client, "cmp_peer")).toBe(false);

    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(new Error("503 transient"));
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("503 transient");
    expect(isUnlabeledCatalogDenied(client, "cmp_peer")).toBe(false);
    expect(client.getQueryData(headOpts.queryKey)).toBeDefined();

    // 2. Start a pre-403 request on another sort, then get 403 on headOpts.
    let resolvePre403: ((page: SessionCatalogPageResponse) => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementationOnce(
      () =>
        new Promise<SessionCatalogPageResponse>(resolve => {
          resolvePre403 = resolve;
        })
    );
    const pre403Promise = client.fetchQuery(otherSortOpts);
    await Promise.resolve();

    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(
      new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
    );
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("Forbidden");
    expect(store.isDenied("cmp_peer")).toBe(true);
    expect(client.getQueryData(headOpts.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(client, "cmp_peer", {
        archive: "exclude",
        later: "exclude",
        pinned: "exclude",
        sort: "created",
      }).sessions
    ).toEqual([]);

    // 3. Subsequent 503 poll keeps denial sticky and cache purged.
    vi.mocked(fetchSessionCatalogPage).mockRejectedValueOnce(new Error("503 after 403"));
    await expect(client.fetchQuery(headOpts)).rejects.toThrow("503 after 403");
    expect(store.isDenied("cmp_peer")).toBe(true);
    expect(client.getQueryData(headOpts.queryKey)).toBeUndefined();

    // 4. Genuine post-403 authorized head 200 clears denial.
    vi.mocked(fetchSessionCatalogPage).mockResolvedValueOnce(makePage("peer-fresh"));
    await client.fetchQuery(headOpts);
    expect(store.isDenied("cmp_peer")).toBe(false);
    expect(
      (client.getQueryData(headOpts.queryKey) as SessionCatalogPageResponse).sessions[0]?.id
    ).toBe("peer-fresh");

    // 5. Late pre-403 200 arriving AFTER recovery is still dropped and purged from cache.
    resolvePre403!(makePage("peer-stale-pre403"));
    await pre403Promise;
    expect(client.getQueryData(otherSortOpts.queryKey)).toBeUndefined();
    expect(
      readCachedOfflineThreadsForComputer(client, "cmp_peer", {
        archive: "exclude",
        later: "exclude",
        pinned: "exclude",
        sort: "created",
      }).sessions.map(s => s.id)
    ).toEqual(["peer-fresh"]);
  });
});
