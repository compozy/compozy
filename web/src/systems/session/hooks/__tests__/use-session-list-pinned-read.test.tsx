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

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import { invalidateSessionMutationQueries } from "../../lib/session-query-invalidation";
import { sessionListGroupFiltersFor } from "../../lib/session-list-view-helpers";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { useSessionListPinnedRead } from "../use-session-list-pinned-read";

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
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => ({
      sessions: served,
      page: { has_more: false, next_cursor: "", limit: 100 },
    }));
  });

  function renderPinnedRead(shelf: SessionListShelf) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = renderHook(
      () =>
        useSessionListPinnedRead({
          scope: { kind: "project", workspaceId: WORKSPACE },
          pair: null,
          groupFilters: sessionListGroupFiltersFor("", undefined, shelf, false),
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
