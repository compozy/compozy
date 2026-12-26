// Suite: Kanban computer bands, folded facet counts and failure states (T-F13)
// Invariant: Folded bands render all 5 column counts from facets.board without issuing column
//            reads (K3, K5); failed computers render inside their own band under Separate (K6)
//            and omit counts rather than fabricating 0; offline bands dim.
// Owning layer: component (systems/session/components/session-board)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage, fetchSessionFacets } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionsBoardComputerBand } from "../../hooks/use-sessions-board-computers";
import { buildRemoteSource } from "../../lib/computer-sessions-source-helpers";
import { getUnlabeledCatalogDenialStore } from "../../lib/session-unlabeled-catalog-denial";
import { primarySessionFixture } from "../../mocks/fixtures";
import { SessionBoardCard } from "../session-board/session-board-card";
import { SessionBoardCardSlot } from "../session-board/session-board-card-slot";
import { SessionsBoardComputerBandView } from "../session-board/sessions-board-computer-band";
import type { SessionsBoardRow } from "../session-board/sessions-board-view";

function makeSource(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  const isLocal = overrides.key === LOCAL_COMPUTER_ID;
  return {
    isLocal,
    computer: LOCAL_COMPUTER,
    read: "ok",
    detail: isLocal ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 6,
    needsYou: 2,
    working: 1,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    ...overrides,
  };
}

const BASE_ROW: SessionsBoardRow = {
  currentSessionId: null,
  collapsedColumns: {},
  onColumnCollapsedChange: vi.fn(),
  onOpen: vi.fn(),
  workspaceNameOf: () => null,
};

function renderBand(band: SessionsBoardComputerBand) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <SessionsBoardComputerBandView band={band} rank={0} row={BASE_ROW} />
    </QueryClientProvider>
  );
}

describe("SessionsBoardComputerBandView (T-F13)", () => {
  it("Should show all five column facet counts and needs-you signal on a folded band (K3, K5)", () => {
    const onToggle = vi.fn();
    const source = makeSource({ key: "cmp_devbox", name: "devbox", count: 8, needsYou: 2 });
    renderBand({
      source,
      collapsed: true,
      onToggle,
      baseFilters: {},
      lanes: null,
      boardCounts: {
        needs_you: 2,
        working: 1,
        waiting: 1,
        in_review: 1,
        done: 3,
      },
      workspaceNameOf: () => null,
    });

    expect(screen.getByTestId("sessions-board-band-cmp_devbox")).toHaveAttribute(
      "data-collapsed",
      "true"
    );
    expect(screen.getByTestId("sessions-board-band-cmp_devbox-count")).toHaveTextContent("8");
    const folded = screen.getByTestId("sessions-board-band-cmp_devbox-folded-counts");
    expect(folded).toHaveTextContent("Needs you");
    expect(folded).toHaveTextContent("Working");
    expect(folded).toHaveTextContent("Waiting");
    expect(folded).toHaveTextContent("In review");
    expect(folded).toHaveTextContent("Done");
    expect(folded).toHaveTextContent("3");

    fireEvent.click(screen.getByTestId("sessions-board-band-cmp_devbox-header"));
    expect(onToggle).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["failed", "Couldn't load sessions from this computer"],
    ["denied", "Access to sessions on this computer was denied."],
  ] as const)("Should explain a local %s response without a device name", (read, text) => {
    renderBand({
      source: makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read, count: null }),
      collapsed: false,
      onToggle: vi.fn(),
      baseFilters: {},
      lanes: null,
      boardCounts: undefined,
      workspaceNameOf: () => null,
    });
    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it("Should render failed computer inline inside its band with Retry and no fabricated count (K6)", () => {
    const retry = vi.fn();
    const source = makeSource({
      key: "cmp_fail",
      name: "hetzner",
      read: "failed",
      count: null,
      needsYou: 0,
      retry,
    });
    renderBand({
      source,
      collapsed: false,
      onToggle: vi.fn(),
      baseFilters: {},
      lanes: null,
      boardCounts: undefined,
      workspaceNameOf: () => null,
    });

    expect(screen.queryByTestId("sessions-board-band-cmp_fail-count")).not.toBeInTheDocument();
    expect(screen.getByText(/Couldn't load sessions from hetzner/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("Should render denied computer inline inside its band without Retry and no fabricated count (#546)", () => {
    const retry = vi.fn();
    const source = makeSource({
      key: "cmp_denied",
      name: "locked-band",
      read: "denied",
      detail: "Access denied",
      count: null,
      needsYou: 0,
      canOperate: false,
      canCreate: false,
      retry,
    });
    renderBand({
      source,
      collapsed: false,
      onToggle: vi.fn(),
      baseFilters: {},
      lanes: null,
      boardCounts: undefined,
      workspaceNameOf: () => null,
    });

    expect(screen.queryByTestId("sessions-board-band-cmp_denied-count")).not.toBeInTheDocument();
    const deniedRow = screen.getByTestId("computer-load-denied-cmp_denied");
    expect(deniedRow).toHaveAttribute("role", "status");
    expect(deniedRow).toHaveTextContent("Access to sessions on locked-band was denied.");
    expect(deniedRow.querySelector("button")).toBeNull();
  });

  it("propagates a column-page 403 remote_scope_denied through buildRemoteSource, band header, folded counts and 503 while preserving 200 recovery (#563)", async () => {
    const peerId = "cmp_peer_sep";
    const peerComputer = makeComputerFixture({
      id: peerId,
      name: "peer-box",
      status: "connected",
    });
    const validFacets = {
      facets: {
        all: 5,
        working: 5,
        needs_you: 0,
        board: { needs_you: 0, working: 5, waiting: 0, in_review: 0, done: 0 },
      },
      later: 0,
    } as NonNullable<ComputerSessionsSource["facets"]>;
    const workingRow = {
      ...primarySessionFixture,
      id: "sess-sep-working-1",
      name: "Peer Working Session",
      board_column: "working" as const,
      created_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T10:00:00Z",
    };

    let pageMode: "ok" | "403" | "503" = "ok";
    vi.mocked(fetchSessionFacets).mockResolvedValue(validFacets);
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (pageMode === "403") {
        throw new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" });
      }
      if (pageMode === "503") {
        throw new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" });
      }
      if (filters?.board_column?.[0] === "working" || filters?.limit === 1) {
        return {
          sessions: [workingRow],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 5 },
        };
      }
      return {
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 10, total: 0 },
      };
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const buildSource = () =>
      buildRemoteSource({
        computer: peerComputer,
        facetsQuery: {
          status: "success",
          isError: false,
          error: null,
          data: validFacets,
          refetch: vi.fn(),
        } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
        wsQuery: undefined,
        profilesQuery: undefined,
        includeProfiles: false,
        scope: { kind: "all" },
        focusedRepoKey: null,
        queryClient: client,
      });

    const makeBand = (collapsed: boolean): SessionsBoardComputerBand => {
      const source = buildSource();
      return {
        source,
        collapsed,
        onToggle: vi.fn(),
        baseFilters: { exclude_instance_main: true },
        lanes: null,
        boardCounts: source.facets?.facets.board,
        workspaceNameOf: () => null,
      };
    };

    const renderWithState = (collapsed: boolean) => (
      <QueryClientProvider client={client}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SessionsBoardComputerBandView band={makeBand(collapsed)} rank={0} row={BASE_ROW} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    const rendered = render(renderWithState(false));

    // 1. Initial 200: header count = 5, Working column count = 5, card visible, buildRemoteSource = "ok".
    await waitFor(() => {
      expect(screen.getByTestId(`sessions-board-band-${peerId}-count`)).toHaveTextContent("5");
      expect(
        screen.getByTestId(`sessions-board-band-${peerId}-column-count-working`)
      ).toHaveTextContent("5");
      expect(screen.getByText("Peer Working Session")).toBeInTheDocument();
    });
    expect(buildSource().read).toBe("ok");

    // 2. Column page returns 403 remote_scope_denied while registry and facets remain 200 (Working=5):
    //    buildRemoteSource becomes read:"denied", counts disappear, denial notice renders without Retry.
    pageMode = "403";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(buildSource().read).toBe("denied");
      expect(buildSource().count).toBeNull();
      const deniedNotice = screen.getByTestId(`computer-load-denied-${peerId}`);
      expect(deniedNotice).toHaveAttribute("role", "status");
      expect(deniedNotice).toHaveTextContent("Access to sessions on peer-box was denied.");
      expect(deniedNotice.querySelector("button")).toBeNull();
    });
    expect(screen.queryByTestId(`sessions-board-band-${peerId}-count`)).not.toBeInTheDocument();
    expect(
      screen.queryByTestId(`sessions-board-band-${peerId}-column-count-working`)
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

    // 3. Collapsing the denied band MUST NOT bring back folded Working=5 or header count=5.
    rendered.rerender(renderWithState(true));
    expect(screen.queryByTestId(`sessions-board-band-${peerId}-count`)).not.toBeInTheDocument();
    expect(
      screen.queryByTestId(`sessions-board-band-${peerId}-folded-counts`)
    ).not.toBeInTheDocument();

    // 4. Re-opening and hitting 503 keeps denial without Retry or stale Working=5.
    pageMode = "503";
    rendered.rerender(renderWithState(false));
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(buildSource().read).toBe("denied");
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on peer-box was denied."
      );
    });
    expect(screen.queryByTestId(`sessions-board-band-${peerId}-count`)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

    // 5. Authorized 200 clears the denial store and restores Working=5 and the working card.
    pageMode = "ok";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(buildSource().read).toBe("ok");
    });
    rendered.rerender(renderWithState(false));
    await waitFor(() => {
      expect(screen.getByTestId(`sessions-board-band-${peerId}-count`)).toHaveTextContent("5");
      expect(
        screen.getByTestId(`sessions-board-band-${peerId}-column-count-working`)
      ).toHaveTextContent("5");
      expect(screen.getByText("Peer Working Session")).toBeInTheDocument();
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();
    });

    rendered.unmount();
    client.clear();
  });

  it("Should bound Working and probe fetches without looping when only board_column=working returns 403 while limit=1 probe returns 200, then recover when Working returns 200 (#599)", async () => {
    vi.useFakeTimers();
    try {
      const peerId = "cmp_peer_partial_403_loop";
      const peerComputer = makeComputerFixture({
        id: peerId,
        name: "peer-box",
        status: "connected",
      });
      const validFacets = {
        facets: {
          all: 5,
          working: 5,
          needs_you: 0,
          board: { needs_you: 0, working: 5, waiting: 0, in_review: 0, done: 0 },
        },
        later: 0,
      } as NonNullable<ComputerSessionsSource["facets"]>;
      const workingRow = {
        ...primarySessionFixture,
        id: "sess-sep-working-loop-1",
        name: "Peer Working Recovered",
        board_column: "working" as const,
        created_at: "2026-12-15T10:00:00Z",
        updated_at: "2026-12-15T10:00:00Z",
      };

      let workingMode: "403" | "ok" = "403";
      let workingCalls = 0;
      let probeCalls = 0;
      vi.mocked(fetchSessionFacets).mockResolvedValue(validFacets);
      vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
        if (filters?.limit === 1) {
          probeCalls += 1;
          return {
            sessions: [workingRow],
            ancestors: [],
            page: { has_more: false, limit: 1, total: 5 },
          };
        }
        if (filters?.board_column?.[0] === "working") {
          workingCalls += 1;
          if (workingMode === "403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "remote_scope_denied",
            });
          }
          return {
            sessions: [workingRow],
            ancestors: [],
            page: { has_more: false, limit: 10, total: 5 },
          };
        }
        return {
          sessions: [],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 0 },
        };
      });

      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const buildSource = () =>
        buildRemoteSource({
          computer: peerComputer,
          facetsQuery: {
            status: "success",
            isError: false,
            error: null,
            data: validFacets,
            refetch: vi.fn(),
          } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
          wsQuery: undefined,
          profilesQuery: undefined,
          includeProfiles: false,
          scope: { kind: "all" },
          focusedRepoKey: null,
          queryClient: client,
        });

      const renderBand = () => {
        const source = buildSource();
        const band: SessionsBoardComputerBand = {
          source,
          collapsed: false,
          onToggle: vi.fn(),
          baseFilters: { exclude_instance_main: true },
          lanes: null,
          boardCounts: source.facets?.facets.board,
          workspaceNameOf: () => null,
        };
        return (
          <QueryClientProvider client={client}>
            <UIProvider>
              <SessionBoardCardSlot value={SessionBoardCard}>
                <SessionsBoardComputerBandView band={band} rank={0} row={BASE_ROW} />
              </SessionBoardCardSlot>
            </UIProvider>
          </QueryClientProvider>
        );
      };

      const rendered = render(renderBand());

      // Flush initial microtasks until denial settles without Retry.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toHaveTextContent(
        "Access to sessions on peer-box was denied."
      );
      expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
      const workingAfterInit = workingCalls;
      const probeAfterInit = probeCalls;
      expect(workingAfterInit).toBeGreaterThanOrEqual(1);
      expect(workingAfterInit).toBeLessThanOrEqual(3);
      expect(probeAfterInit).toBeLessThanOrEqual(2);

      // Before the public 15s cadence elapses -> ZERO additional Working or probe reads.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(14_999);
      });
      expect(workingCalls).toBe(workingAfterInit);
      expect(probeCalls).toBe(probeAfterInit);
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toBeInTheDocument();

      // Over a longer 30s window while Working stays 403 -> call counts stay bounded to the 15s cadence.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(30_000);
      });
      expect(workingCalls - workingAfterInit).toBeGreaterThanOrEqual(1);
      expect(workingCalls - workingAfterInit).toBeLessThanOrEqual(4);
      expect(probeCalls - probeAfterInit).toBeGreaterThanOrEqual(1);
      expect(probeCalls - probeAfterInit).toBeLessThanOrEqual(4);
      expect(screen.getByTestId(`computer-load-denied-${peerId}`)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();

      // Now Working recovers with 200 -> next 15s cadence clears denial and restores Working=5 & card.
      workingMode = "ok";
      await act(async () => {
        await vi.advanceTimersByTimeAsync(15_000);
      });
      expect(buildSource().read).toBe("ok");
      rendered.rerender(renderBand());
      expect(screen.getByTestId(`sessions-board-band-${peerId}-count`)).toHaveTextContent("5");
      expect(
        screen.getByTestId(`sessions-board-band-${peerId}-column-count-working`)
      ).toHaveTextContent("5");
      expect(screen.getByText("Peer Working Recovered")).toBeInTheDocument();
      expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();

      rendered.unmount();
      client.clear();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should neither project denial nor issue session probes in Kanban Separate when a previously denied peer has no matching workspace for the focused project (#612)", async () => {
    const peerId = "cmp_peer_zero_match_board";
    const peerComputer = makeComputerFixture({
      id: peerId,
      name: "peer-box",
      status: "connected",
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = getUnlabeledCatalogDenialStore(client);
    store?.recordDenied(
      peerId,
      new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" })
    );
    expect(store?.isDenied(peerId)).toBe(true);

    vi.mocked(fetchSessionCatalogPage).mockClear();
    const zeroMatchSource = buildRemoteSource({
      computer: peerComputer,
      facetsQuery: undefined,
      wsQuery: {
        status: "success",
        isError: false,
        isLoading: false,
        data: [{ id: "ws_other", name: "other", repository_key: "repo:other" }],
        refetch: vi.fn(),
      } as unknown as Parameters<typeof buildRemoteSource>[0]["wsQuery"],
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "project", workspaceId: "ws_focus" },
      focusedRepoKey: "repo:focus",
      queryClient: client,
    });
    expect(zeroMatchSource.read).toBe("ok");
    expect(zeroMatchSource.count).toBe(0);
    expect(zeroMatchSource.matchedWorkspaceIds).toEqual([]);

    const band: SessionsBoardComputerBand = {
      source: zeroMatchSource,
      collapsed: false,
      onToggle: vi.fn(),
      baseFilters: { exclude_instance_main: true },
      emptyRemoteMatch: true,
      lanes: null,
      boardCounts: undefined,
      workspaceNameOf: () => null,
    };

    const rendered = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <SessionBoardCardSlot value={SessionBoardCard}>
            <SessionsBoardComputerBandView band={band} rank={0} row={BASE_ROW} />
          </SessionBoardCardSlot>
        </UIProvider>
      </QueryClientProvider>
    );

    await act(async () => {
      await Promise.resolve();
    });
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    expect(screen.queryByTestId(`computer-load-denied-${peerId}`)).not.toBeInTheDocument();

    rendered.unmount();
    client.clear();
  });
});
