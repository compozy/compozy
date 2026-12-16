// Suite: Together List flat & label-sorted multi-source pagination, cursor attribution, and invalidation (UT-009)
// Invariant: Every Together List continuation cursor is attributed to the exact `(computer, profile)`
//            source that issued it (never falling back to another profile on the same computer),
//            invalidates whenever translated filters, sort order, catalog revisions, or source
//            availability change (including disconnect/reconnect with the same revision), never
//            resets spuriously on page fetches or unrelated UI state changes, rejects invalid live
//            label projections, and preserves whole-thread global order across page boundaries.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import { getLabeledCatalogGateStore } from "../../lib/session-labeled-catalog-gate";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { getUnlabeledCatalogDenialStore } from "../../lib/session-unlabeled-catalog-denial";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { DEFAULT_SESSION_LIST_FILTERS } from "../../lib/session-list-filter";
import { sessionListGroupFiltersFor } from "../../lib/session-list-view-helpers";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../../types";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useSessionCatalog } from "../use-session-catalog";
import { useSessionListTogetherFlatPages } from "../use-session-list-together-flat-pages";

const ACTIVE_GROUP_FILTERS = sessionListGroupFiltersFor(
  "",
  undefined,
  "active",
  DEFAULT_SESSION_LIST_FILTERS
);

function createTestClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

function makeCatalogPage(
  sessions: SessionPayload[],
  options: {
    revision?: string;
    hasMore?: boolean;
    nextCursor?: string;
    limit?: number;
    total?: number;
    unit?: string;
    ancestors?: SessionPayload[];
  } = {}
): SessionCatalogPageResponse {
  return {
    sessions,
    ...(options.ancestors ? { ancestors: options.ancestors } : {}),
    ...(options.revision !== undefined ? { label_catalog_revision: options.revision } : {}),
    page: {
      has_more: options.hasMore ?? false,
      next_cursor: options.nextCursor ?? "",
      limit: options.limit ?? 1,
      ...(options.total !== undefined ? { total: options.total } : {}),
      ...(options.unit !== undefined ? { unit: options.unit } : {}),
    },
  };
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
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [{ ...primaryWorkspaceFixture, id: "ws_1", name: "compozy" }],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionPayload> & { id: string }): SessionPayload {
  return {
    ...primarySessionFixture,
    name: overrides.id,
    workspace_id: "ws_1",
    created_at: "2026-12-10T10:00:00.000Z",
    updated_at: "2026-12-10T10:00:00.000Z",
    ...overrides,
  };
}

function makeLabelSources(catalogs: readonly SessionLabelSourceCatalog[]) {
  const facets = buildSharedLabelFacets(catalogs);
  return {
    sources: [...catalogs],
    facets,
    bySourceKey: new Map(
      catalogs.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
    ),
    isLoading: catalogs.some(catalog => catalog.status === "loading"),
    hasAnySupportedSource: catalogs.some(
      catalog => catalog.status === "ok" || catalog.status === "offline"
    ),
    allUnsupported:
      catalogs.length > 0 && catalogs.every(catalog => catalog.status === "unsupported"),
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

function makePriorityCatalog(input: {
  computerId: string;
  computerName: string;
  profileId: string;
  revision: string;
  groupId: string;
  labels: Array<{ id: string; name: string; position: number; color?: string }>;
  status?: SessionLabelSourceCatalog["status"];
}): SessionLabelSourceCatalog {
  return {
    computerId: input.computerId,
    computerName: input.computerName,
    profileId: input.profileId,
    profileName: input.profileId,
    revision: input.revision,
    status: input.status ?? "ok",
    canManage: true,
    groups:
      input.labels.length > 0
        ? [
            {
              id: input.groupId,
              name: "Priority",
              name_key: "priority",
              mode: "single",
              position: 0,
            },
          ]
        : [],
    labels: input.labels.map(label => ({
      id: label.id,
      name: label.name,
      name_key: label.name.toLowerCase(),
      color: label.color ?? "#EF4444",
      group_id: input.groupId,
      position: label.position,
      archived: false,
    })),
    archivedLabels: [],
  };
}

function cursorBindingFingerprint(filters: SessionListFilters | undefined, computerId?: string) {
  return JSON.stringify({
    computerId: computerId ?? LOCAL_COMPUTER_ID,
    profile: filters?.profile ?? "",
    all_profiles: filters?.all_profiles ?? false,
    label: filters?.label ?? [],
    exclude_label: filters?.exclude_label ?? [],
    unlabeled: filters?.unlabeled ?? false,
    without_label_group: filters?.without_label_group ?? [],
    label_sort_group: filters?.label_sort_group ?? "",
    label_sort_order: filters?.label_sort_order ?? [],
    label_catalog_revision: filters?.label_catalog_revision ?? "",
    sort: filters?.sort ?? "",
  });
}

describe("useSessionListTogetherFlatPages (UT-009)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should attribute page-2 cursors and retries to the exact profile on the same computer when profile A is exhausted and only profile B has page 2", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const profACatalog = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [],
    });
    const profBCatalog = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [
        { id: "bl-urgent", name: "Urgent", position: 0 },
        { id: "bl-high", name: "High", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([profACatalog, profBCatalog]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bg-prio" },
    };

    // Real backend (`internal/session/catalog_page.go`) binds cursors to profile + query fingerprint.
    const cursorOwners = new Map<string, string>();
    let failProfBPage2Once = true;
    let profBHeadGeneration = 0;

    const profAMissing = makeSession({
      id: "sess-a-missing",
      profile_name: "prof-a",
      created_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "sess-a-missing",
      label_sort_key: {
        value_id: null,
        position: null,
        archived: false,
        root_id: "sess-a-missing",
        created_at: "2026-12-10T12:00:00.000Z",
      },
    });
    const profBUrgent = makeSession({
      id: "sess-b-urgent",
      profile_name: "prof-b",
      created_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "sess-b-urgent",
      label_sort_key: {
        value_id: "bl-urgent",
        archived: false,
        position: 0,
        root_id: "sess-b-urgent",
        created_at: "2026-12-10T11:00:00.000Z",
      },
    });
    const profBHigh = makeSession({
      id: "sess-b-high",
      profile_name: "prof-b",
      created_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "sess-b-high",
      label_sort_key: {
        value_id: "bl-high",
        archived: false,
        position: 1,
        root_id: "sess-b-high",
        created_at: "2026-12-10T09:00:00.000Z",
      },
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const fp = cursorBindingFingerprint(filters, computerId);
        if (filters?.cursor) {
          const expectedFp = cursorOwners.get(filters.cursor);
          if (!expectedFp || expectedFp !== fp) {
            throw new Error(
              `invalid_cursor: cursor ${filters.cursor} bound to ${expectedFp}, got ${fp}`
            );
          }
        }
        if (filters?.profile === "prof-a") {
          return {
            sessions: [profAMissing],
            label_catalog_revision: "c1",
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          };
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            profBHeadGeneration += 1;
            const nextCursor = profBHeadGeneration === 1 ? "cur-b-2" : "cur-b-2-fresh";
            cursorOwners.set(nextCursor, fp);
            return {
              sessions: [profBUrgent],
              label_catalog_revision: "c2",
              page: { has_more: true, next_cursor: nextCursor, limit: 1, unit: "thread" },
            };
          }
          if (filters.cursor === "cur-b-2") {
            if (failProfBPage2Once) {
              failProfBPage2Once = false;
              throw new Error("transient network error on prof-b page 2");
            }
            throw new Error("failed cursor cur-b-2 must never be replayed");
          }
          if (filters.cursor === "cur-b-2-fresh") {
            return {
              sessions: [profBHigh],
              label_catalog_revision: "c2",
              page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
            };
          }
        }
        throw new Error(`unexpected query: ${fp}`);
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );

    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    // Page 1: prof-b Urgent is emitted; prof-a missing-value row is held behind prof-b's frontier.
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-urgent"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-2");
    });
    expect(result.current.nextToLoad?.sourceKey).toBe(
      sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b")
    );

    // First Load More hits prof-b (NOT prof-a!) and experiences a transient error.
    // Per combined-read failure isolation, prof-b is removed immediately from the live merge
    // while healthy sibling prof-a stays visible, and Retry is scoped to prof-b alone.
    const profACallsBeforeFailure = vi
      .mocked(fetchSessionCatalogPage)
      .mock.calls.filter(([req]) => req?.profile === "prof-a").length;
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.failed).toHaveLength(1);
      expect(result.current.failed[0]).toMatchObject({
        id: sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"),
        specKey: sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"),
        name: "MacBook Pro · prof-b",
      });
      expect(result.current.denied).toEqual([]);
      expect([...result.current.unavailableSpecKeys]).toEqual([
        sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"),
      ]);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-missing"]);
      expect(result.current.nextToLoad).toBeNull();
    });
    const cursorCallsAfterFirst = vi
      .mocked(fetchSessionCatalogPage)
      .mock.calls.filter(([req]) => req?.cursor === "cur-b-2");
    expect(cursorCallsAfterFirst).toHaveLength(1);
    expect(cursorCallsAfterFirst[0]?.[0]?.profile).toBe("prof-b");

    // Retry rebuilds ONLY prof-b from fresh page 1 (never replaying failed cur-b-2 and never refetching prof-a).
    act(() => result.current.failed[0]!.retry());
    await waitFor(() => {
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-urgent"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-2-fresh");
    });
    expect(
      vi.mocked(fetchSessionCatalogPage).mock.calls.filter(([req]) => req?.cursor === "cur-b-2")
    ).toHaveLength(1);
    expect(
      vi.mocked(fetchSessionCatalogPage).mock.calls.filter(([req]) => req?.profile === "prof-a")
    ).toHaveLength(profACallsBeforeFailure);

    // Advancing with the fresh page-1 cursor completes the global order cleanly.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-b-urgent",
        "sess-b-high",
        "sess-a-missing",
      ]);
      expect(result.current.nextToLoad).toBeNull();
      expect(result.current.failed).toEqual([]);
    });

    // Verify prof-a NEVER received prof-b's cursor.
    const profACursorCalls = vi
      .mocked(fetchSessionCatalogPage)
      .mock.calls.filter(([req]) => req?.profile === "prof-a" && Boolean(req.cursor));
    expect(profACursorCalls).toEqual([]);
  });

  it("Should attribute page-2 cursors to the exact profile on the same computer when filtering by labels without label sort", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const profACatalog = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [],
    });
    const profBCatalog = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [],
    });
    const labelSources = makeLabelSources([profACatalog, profBCatalog]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const cursorOwners = new Map<string, string>();
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const fp = cursorBindingFingerprint(filters, computerId);
        if (filters?.cursor && cursorOwners.get(filters.cursor) !== fp) {
          throw new Error(`invalid_cursor for ${filters.profile}`);
        }
        if (filters?.profile === "prof-a") {
          return makeCatalogPage(
            [
              makeSession({
                id: "sess-a-older",
                profile_name: "prof-a",
                label_root_id: "sess-a-older",
                updated_at: "2026-12-10T08:00:00.000Z",
              }),
            ],
            { revision: "c1", unit: "thread" }
          );
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            cursorOwners.set("cur-unlabeled-b-2", fp);
            return makeCatalogPage(
              [
                makeSession({
                  id: "sess-b-newest",
                  profile_name: "prof-b",
                  label_root_id: "sess-b-newest",
                  updated_at: "2026-12-10T12:00:00.000Z",
                }),
              ],
              { revision: "c2", hasMore: true, nextCursor: "cur-unlabeled-b-2", unit: "thread" }
            );
          }
          return makeCatalogPage(
            [
              makeSession({
                id: "sess-b-mid",
                profile_name: "prof-b",
                label_root_id: "sess-b-mid",
                updated_at: "2026-12-10T10:00:00.000Z",
              }),
            ],
            { revision: "c2", unit: "thread" }
          );
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );

    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-newest"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-unlabeled-b-2");
    });

    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-b-newest",
        "sess-b-mid",
        "sess-a-older",
      ]);
      expect(result.current.nextToLoad).toBeNull();
      expect(result.current.failed).toEqual([]);
    });
  });

  it("Should invalidate loaded cursors when translated sort order or catalog revision changes without labelView changing, and never spuriously reset on page fetches or fold changes (UT-009)", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const omarchy = makeSource({ key: "cmp_omarchy", name: "omarchy" });

    const localCatV1 = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c3",
      groupId: "lg-prio",
      labels: [
        { id: "ll-urgent", name: "Urgent", position: 0 },
        { id: "ll-high", name: "High", position: 1 },
      ],
    });
    const omarchyProfA = makePriorityCatalog({
      computerId: "cmp_omarchy",
      computerName: omarchy.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "oag-prio",
      labels: [],
    });
    const omarchyProfB = makePriorityCatalog({
      computerId: "cmp_omarchy",
      computerName: omarchy.name,
      profileId: "prof-b",
      revision: "c7",
      groupId: "obg-prio",
      labels: [
        { id: "ol-high", name: "High", position: 0 },
        { id: "ol-urgent", name: "Urgent", position: 1 },
      ],
    });

    // Reordered local catalog: High (0) before Urgent (1), revision c4.
    // Note: omarchyProfB's OWN revision stays c7, only its projected `label_sort_order` flips!
    const localCatV2 = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c4",
      groupId: "lg-prio",
      labels: [
        { id: "ll-high", name: "High", position: 0 },
        { id: "ll-urgent", name: "Urgent", position: 1 },
      ],
    });

    const cursorOwners = new Map<string, string>();
    const staleCursorRejections: string[] = [];

    const localUrgent = makeSession({
      id: "sess-local-urgent",
      profile_name: "default",
      created_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "sess-local-urgent",
      label_sort_key: {
        value_id: "ll-urgent",
        archived: false,
        position: 0,
        root_id: "sess-local-urgent",
        created_at: "2026-12-10T10:00:00.000Z",
      },
    });
    const omarchyAUntagged = makeSession({
      id: "sess-oa-none",
      computerId: "cmp_omarchy",
      profile_name: "prof-a",
      created_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "sess-oa-none",
      label_sort_key: {
        value_id: null,
        position: null,
        archived: false,
        root_id: "sess-oa-none",
        created_at: "2026-12-10T10:00:00.000Z",
      },
    });
    const omarchyBUrgent = makeSession({
      id: "sess-ob-urgent",
      computerId: "cmp_omarchy",
      profile_name: "prof-b",
      created_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "sess-ob-urgent",
      label_sort_key: {
        value_id: "ol-urgent",
        archived: false,
        position: 0,
        root_id: "sess-ob-urgent",
        created_at: "2026-12-10T11:00:00.000Z",
      },
    });
    const omarchyBHigh = makeSession({
      id: "sess-ob-high",
      computerId: "cmp_omarchy",
      profile_name: "prof-b",
      created_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "sess-ob-high",
      label_sort_key: {
        value_id: "ol-high",
        archived: false,
        position: 1,
        root_id: "sess-ob-high",
        created_at: "2026-12-10T09:00:00.000Z",
      },
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const fp = cursorBindingFingerprint(filters, computerId);
        if (filters?.cursor) {
          const expectedFp = cursorOwners.get(filters.cursor);
          if (!expectedFp || expectedFp !== fp) {
            staleCursorRejections.push(`${filters.cursor}@${fp}`);
            throw new Error(`stale_cursor: ${filters.cursor}`);
          }
        }
        if (!computerId || computerId === LOCAL_COMPUTER_ID) {
          return {
            sessions: [localUrgent],
            label_catalog_revision: filters?.label_catalog_revision,
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          };
        }
        if (computerId === "cmp_omarchy" && filters?.profile === "prof-a") {
          return {
            sessions: [omarchyAUntagged],
            label_catalog_revision: "c1",
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          };
        }
        if (computerId === "cmp_omarchy" && filters?.profile === "prof-b") {
          const highFirst = filters.label_sort_order?.[0] === "ol-high";
          if (!highFirst) {
            if (!filters.cursor) {
              cursorOwners.set("cur-ob-v1-p2", fp);
              return {
                sessions: [omarchyBUrgent],
                label_catalog_revision: "c7",
                page: { has_more: true, next_cursor: "cur-ob-v1-p2", limit: 1, unit: "thread" },
              };
            }
            return {
              sessions: [omarchyBHigh],
              label_catalog_revision: "c7",
              page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
            };
          }
          // After reorder (High before Urgent), page 1 starts with High and issues a fresh v2 cursor.
          if (!filters.cursor) {
            cursorOwners.set("cur-ob-v2-p2", fp);
            return {
              sessions: [
                {
                  ...omarchyBHigh,
                  label_sort_key: { ...omarchyBHigh.label_sort_key!, position: 0 },
                },
              ],
              label_catalog_revision: "c7",
              page: { has_more: true, next_cursor: "cur-ob-v2-p2", limit: 1, unit: "thread" },
            };
          }
          return {
            sessions: [
              {
                ...omarchyBUrgent,
                label_sort_key: { ...omarchyBUrgent.label_sort_key!, position: 1 },
              },
            ],
            label_catalog_revision: "c7",
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          };
        }
        throw new Error(`unexpected call ${fp}`);
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const { result, rerender } = renderHook(
      ({
        catalogs,
        lv,
      }: {
        catalogs: readonly SessionLabelSourceCatalog[];
        lv: SessionLabelViewState;
      }) =>
        useSessionListTogetherFlatPages({
          sources: [local, omarchy],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters,
            labelView: lv,
            labelSources: makeLabelSources(catalogs),
          },
        }),
      {
        initialProps: {
          catalogs: [localCatV1, omarchyProfA, omarchyProfB],
          lv: labelView,
        },
        wrapper: wrap(client),
      }
    );

    // Load page 1, then advance omarchy prof-b to page 2.
    await waitFor(() => expect(result.current.nextToLoad?.nextCursor).toBe("cur-ob-v1-p2"));
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-ob-urgent",
        "sess-local-urgent",
        "sess-ob-high",
        "sess-oa-none",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // Unrelated UI state changes (folds / columnGroup / fresh object refs) must NOT reset cursors.
    const callCountBeforeFold = vi.mocked(fetchSessionCatalogPage).mock.calls.length;
    rerender({
      catalogs: [localCatV1, omarchyProfA, omarchyProfB],
      lv: { ...labelView, folds: { "group:lg-prio:ll-urgent": true } },
    });
    expect(result.current.rows.map(row => row.session.id)).toEqual([
      "sess-ob-urgent",
      "sess-local-urgent",
      "sess-ob-high",
      "sess-oa-none",
    ]);
    expect(vi.mocked(fetchSessionCatalogPage).mock.calls.length).toBe(callCountBeforeFold);

    // Reorder local Priority (High before Urgent, c3 -> c4) while keeping labelView unchanged!
    rerender({
      catalogs: [localCatV2, omarchyProfA, omarchyProfB],
      lv: labelView,
    });

    // Must invalidate cur-ob-v1-p2 immediately (zero stale cursor calls!) and render High first.
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-ob-high"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-ob-v2-p2");
    });
    expect(staleCursorRejections).toEqual([]);
    expect(result.current.failed).toEqual([]);

    // Advance with the fresh v2 cursor to complete the reordered list.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-ob-high",
        "sess-ob-urgent",
        "sess-local-urgent",
        "sess-oa-none",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });
    expect(staleCursorRejections).toEqual([]);
  });

  it("Should drop loaded cursors on source disappearance or offline disconnect and never resurrect them on reconnect with the same revision (UT-009)", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const omarchyOnline = makeSource({ key: "cmp_omarchy", name: "omarchy", read: "ok" });
    const omarchyOffline = makeSource({ key: "cmp_omarchy", name: "omarchy", read: "offline" });

    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c1",
      groupId: "lg-prio",
      labels: [{ id: "ll-urgent", name: "Urgent", position: 0 }],
    });
    const omarchyCatOk = makePriorityCatalog({
      computerId: "cmp_omarchy",
      computerName: omarchyOnline.name,
      profileId: "default",
      revision: "c7",
      groupId: "og-prio",
      labels: [
        { id: "ol-urgent", name: "Urgent", position: 0 },
        { id: "ol-low", name: "Low", position: 1 },
      ],
      status: "ok",
    });
    const omarchyCatOffline: SessionLabelSourceCatalog = { ...omarchyCatOk, status: "offline" };

    let reconnectGeneration = 1;
    const cursorCalls: Array<{ gen: number; cursor?: string }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        if (!computerId || computerId === LOCAL_COMPUTER_ID) {
          return {
            sessions: [
              makeSession({
                id: "sess-local-u",
                created_at: "2026-12-10T10:00:00.000Z",
                label_root_id: "sess-local-u",
                label_sort_key: {
                  value_id: "ll-urgent",
                  archived: false,
                  position: 0,
                  root_id: "sess-local-u",
                  created_at: "2026-12-10T10:00:00.000Z",
                },
              }),
            ],
            label_catalog_revision: "c1",
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          };
        }
        cursorCalls.push({ gen: reconnectGeneration, cursor: filters?.cursor });
        if (!filters?.cursor) {
          return {
            sessions: [
              makeSession({
                id: "sess-remote-u",
                computerId: "cmp_omarchy",
                created_at: "2026-12-10T11:00:00.000Z",
                label_root_id: "sess-remote-u",
                label_sort_key: {
                  value_id: "ol-urgent",
                  archived: false,
                  position: 0,
                  root_id: "sess-remote-u",
                  created_at: "2026-12-10T11:00:00.000Z",
                },
              }),
            ],
            label_catalog_revision: "c7",
            page: {
              has_more: true,
              next_cursor: `cur-gen-${reconnectGeneration}`,
              limit: 1,
              unit: "thread",
            },
          };
        }
        return {
          sessions: [
            makeSession({
              id: "sess-remote-low",
              computerId: "cmp_omarchy",
              created_at: "2026-12-10T09:00:00.000Z",
              label_root_id: "sess-remote-low",
              label_sort_key: {
                value_id: "ol-low",
                archived: false,
                position: 1,
                root_id: "sess-remote-low",
                created_at: "2026-12-10T09:00:00.000Z",
              },
            }),
          ],
          label_catalog_revision: "c7",
          page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
        };
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const { result, rerender } = renderHook(
      ({
        sources,
        catalogs,
      }: {
        sources: readonly ComputerSessionsSource[];
        catalogs: readonly SessionLabelSourceCatalog[];
      }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters,
            labelView,
            labelSources: makeLabelSources(catalogs),
          },
        }),
      {
        initialProps: {
          sources: [local, omarchyOnline] as readonly ComputerSessionsSource[],
          catalogs: [localCat, omarchyCatOk] as readonly SessionLabelSourceCatalog[],
        },
        wrapper: wrap(client),
      }
    );

    // Advance page 2 on omarchy before disconnect.
    await waitFor(() => expect(result.current.nextToLoad?.nextCursor).toBe("cur-gen-1"));
    act(() => result.current.handleLoadMore());
    await waitFor(() =>
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-remote-u",
        "sess-local-u",
        "sess-remote-low",
      ])
    );

    // Disconnect omarchy -> offline.
    rerender({
      sources: [local, omarchyOffline],
      catalogs: [localCat, omarchyCatOffline],
    });
    expect(result.current.nextToLoad).toBeNull();

    // Reconnect omarchy with the EXACT same revision c7. Old cur-gen-1 MUST NOT resurrect!
    reconnectGeneration = 2;
    rerender({
      sources: [local, omarchyOnline],
      catalogs: [localCat, omarchyCatOk],
    });
    await waitFor(() => {
      // Back on page 1 (bounded by omarchy's page-1 frontier), NOT resurrecting page 2!
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-remote-u"]);
      expect(result.current.nextToLoad).not.toBeNull();
    });
    expect(cursorCalls.filter(call => call.gen === 2 && call.cursor === "cur-gen-1")).toEqual([]);
  });

  it("Should paginate and invalidate cleanly without label constraints", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const devboxOnline = makeSource({ key: "cmp_devbox", name: "devbox", read: "ok" });
    const devboxOffline = makeSource({ key: "cmp_devbox", name: "devbox", read: "offline" });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        if (!computerId || computerId === LOCAL_COMPUTER_ID) {
          return {
            sessions: [makeSession({ id: "local-old", updated_at: "2026-12-10T08:00:00.000Z" })],
            page: { has_more: false, next_cursor: "", limit: 1 },
          };
        }
        if (!filters?.cursor) {
          return {
            sessions: [
              makeSession({
                id: "dev-new",
                computerId: "cmp_devbox",
                updated_at: "2026-12-10T12:00:00.000Z",
              }),
            ],
            page: { has_more: true, next_cursor: "cur-dev-2", limit: 1 },
          };
        }
        return {
          sessions: [
            makeSession({
              id: "dev-mid",
              computerId: "cmp_devbox",
              updated_at: "2026-12-10T10:00:00.000Z",
            }),
          ],
          page: { has_more: false, next_cursor: "", limit: 1 },
        };
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );

    const { result, rerender } = renderHook(
      ({ sources }: { sources: readonly ComputerSessionsSource[] }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters,
          },
        }),
      {
        initialProps: { sources: [local, devboxOnline] as readonly ComputerSessionsSource[] },
        wrapper: wrap(client),
      }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["dev-new"]);
      expect(result.current.nextToLoad?.sourceKey).toBe("cmp_devbox");
    });

    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "dev-new",
        "dev-mid",
        "local-old",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // Disconnect and reconnect resets continuation cleanly.
    rerender({ sources: [local, devboxOffline] });
    rerender({ sources: [local, devboxOnline] });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["dev-new"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-dev-2");
    });
  });

  it("Should reject responses with missing or mismatched label_catalog_revision or missing live label_sort_key and recover on retry", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c4",
      groupId: "lg-prio",
      labels: [{ id: "ll-urgent", name: "Urgent", position: 0 }],
    });

    const responses: SessionCatalogPageResponse[] = [
      // 1. Missing revision (legacy HTTP 200 peer).
      makeCatalogPage([makeSession({ id: "legacy-row", label_root_id: "legacy-row" })], {
        hasMore: true,
        nextCursor: "legacy-cur",
      }),
      // 2. Mismatched revision (stale c3 vs requested c4).
      makeCatalogPage([makeSession({ id: "stale-row", label_root_id: "stale-row" })], {
        revision: "c3",
        hasMore: true,
        nextCursor: "stale-cur",
      }),
      // 3. Matching revision but missing live label_sort_key.
      makeCatalogPage(
        [
          makeSession({
            id: "no-sort-key",
            label_root_id: "no-sort-key",
            session_labels: [...localCat.labels],
          }),
        ],
        { revision: "c4", unit: "thread" }
      ),
      // 4. Compliant recovery response.
      makeCatalogPage(
        [
          makeSession({
            id: "valid-row",
            label_root_id: "valid-row",
            label_sort_key: {
              value_id: "ll-urgent",
              position: 0,
              archived: false,
              root_id: "valid-row",
              created_at: "2026-12-10T10:00:00.000Z",
            },
          }),
        ],
        { revision: "c4", unit: "thread" }
      ),
    ];
    let attempt = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async () => responses[Math.min(attempt++, responses.length - 1)]!
    );

    const client = createTestClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources: makeLabelSources([localCat]),
          },
        }),
      { wrapper: wrap(client) }
    );

    for (const expectedAttempts of [1, 2, 3]) {
      await waitFor(() => {
        expect(attempt).toBe(expectedAttempts);
        expect(result.current.failed).toHaveLength(1);
      });
      expect(result.current.rows).toEqual([]);
      expect(result.current.nextToLoad).toBeNull();
      act(() => result.current.failed[0]!.retry());
    }

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["valid-row"]);
      expect(result.current.failed).toEqual([]);
    });
  });

  it("Should merge whole root threads under ordinary sorts when label filters are active without splitting children across the frontier", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const peer = makeSource({ key: "cmp_peer", name: "peer" });
    const makeReleaseCatalog = (
      computerId: string,
      computerName: string,
      labelId: string,
      revision: string
    ): SessionLabelSourceCatalog => ({
      computerId,
      computerName,
      profileId: "default",
      profileName: "default",
      revision,
      status: "ok",
      canManage: true,
      groups: [],
      labels: [
        {
          id: labelId,
          name: "Release",
          name_key: "release",
          color: "#22C55E",
          group_id: null,
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
    });
    const localCat = makeReleaseCatalog(LOCAL_COMPUTER_ID, local.name, "ll-rel", "c1");
    const peerCat = makeReleaseCatalog(peer.key, peer.name, "pl-rel", "c2");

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
      computerId: peer.key,
      created_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "peer-root-1",
    });
    const peerRoot2 = makeSession({
      id: "peer-root-2",
      computerId: peer.key,
      created_at: "2026-12-10T08:00:00.000Z",
      label_root_id: "peer-root-2",
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      if (!computerId || computerId === LOCAL_COMPUTER_ID) {
        return makeCatalogPage([localRoot, localChild], { revision: "c1", unit: "thread" });
      }
      if (!filters?.cursor) {
        return makeCatalogPage([peerRoot1], {
          revision: "c2",
          hasMore: true,
          nextCursor: "cur-peer-2",
          unit: "thread",
        });
      }
      return makeCatalogPage([peerRoot2], { revision: "c2", unit: "thread" });
    });

    const client = createTestClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-rel" }],
    };

    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local, peer],
          scope: { kind: "all" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources: makeLabelSources([localCat, peerCat]),
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["peer-root-1"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-peer-2");
    });

    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "peer-root-1",
        "local-root",
        "local-child",
        "peer-root-2",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });
  });

  it("Should skip failed or forbidden label catalogs without unfiltered fallback and restart cleanly from page 1 on catalog recovery", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remote = makeSource({ key: "cmp_remote", name: "remote" });
    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c1",
      groupId: "lg-prio",
      labels: [
        { id: "ll-urgent", name: "Urgent", position: 0 },
        { id: "ll-high", name: "High", position: 1 },
      ],
    });
    const remoteFailedCat = makePriorityCatalog({
      computerId: remote.key,
      computerName: remote.name,
      profileId: "default",
      revision: "",
      groupId: "rg-prio",
      labels: [],
      status: "error",
    });
    const remoteRecoveredCat = makePriorityCatalog({
      computerId: remote.key,
      computerName: remote.name,
      profileId: "default",
      revision: "c2",
      groupId: "rg-prio",
      labels: [{ id: "rl-urgent", name: "Urgent", position: 0 }],
      status: "ok",
    });

    const remoteCalls: Array<{ cursor?: string; rev?: string }> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      if (!computerId || computerId === LOCAL_COMPUTER_ID) {
        if (!filters?.cursor) {
          return makeCatalogPage(
            [
              makeSession({
                id: "local-u",
                created_at: "2026-12-10T10:00:00.000Z",
                label_root_id: "local-u",
                label_sort_key: {
                  value_id: "ll-urgent",
                  position: 0,
                  archived: false,
                  root_id: "local-u",
                  created_at: "2026-12-10T10:00:00.000Z",
                },
              }),
            ],
            { revision: "c1", hasMore: true, nextCursor: "cur-local-2", unit: "thread" }
          );
        }
        return makeCatalogPage(
          [
            makeSession({
              id: "local-h",
              created_at: "2026-12-10T09:00:00.000Z",
              label_root_id: "local-h",
              label_sort_key: {
                value_id: "ll-high",
                position: 1,
                archived: false,
                root_id: "local-h",
                created_at: "2026-12-10T09:00:00.000Z",
              },
            }),
          ],
          { revision: "c1", unit: "thread" }
        );
      }
      remoteCalls.push({ cursor: filters?.cursor, rev: filters?.label_catalog_revision });
      return makeCatalogPage(
        [
          makeSession({
            id: "remote-u",
            computerId: remote.key,
            created_at: "2026-12-10T12:00:00.000Z",
            label_root_id: "remote-u",
            label_sort_key: {
              value_id: "rl-urgent",
              position: 0,
              archived: false,
              root_id: "remote-u",
              created_at: "2026-12-10T12:00:00.000Z",
            },
          }),
        ],
        { revision: "c2", unit: "thread" }
      );
    });

    const client = createTestClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const { result, rerender } = renderHook(
      ({ catalogs }: { catalogs: readonly SessionLabelSourceCatalog[] }) =>
        useSessionListTogetherFlatPages({
          sources: [local, remote],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources: makeLabelSources(catalogs),
          },
        }),
      {
        initialProps: {
          catalogs: [localCat, remoteFailedCat] as readonly SessionLabelSourceCatalog[],
        },
        wrapper: wrap(client),
      }
    );

    // While remote's catalog is failed, remote gets ZERO unfiltered requests; local advances page 2.
    await waitFor(() => expect(result.current.nextToLoad?.nextCursor).toBe("cur-local-2"));
    expect(remoteCalls).toEqual([]);
    act(() => result.current.handleLoadMore());
    await waitFor(() =>
      expect(result.current.rows.map(row => row.session.id)).toEqual(["local-u", "local-h"])
    );

    // Once remote's catalog recovers, loaded cursors reset so the merge restarts from page 1 cleanly.
    rerender({ catalogs: [localCat, remoteRecoveredCat] });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["remote-u", "local-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-local-2");
    });
    expect(remoteCalls).toEqual([{ cursor: undefined, rev: "c2" }]);
  });

  it("Should scope per-profile label bucket queries with empty filters, include missing-axis sources only in the missing bucket, advance independent bucket cursors, and skip reads when disabled", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const omarchy = makeSource({ key: "cmp_omarchy", name: "omarchy" });
    const plain = makeSource({ key: "cmp_plain", name: "plain-box" });

    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c3",
      groupId: "lg-prio",
      labels: [{ id: "ll-urgent", name: "Urgent", position: 0 }],
    });
    const omarchyCat = makePriorityCatalog({
      computerId: omarchy.key,
      computerName: omarchy.name,
      profileId: "default",
      revision: "c7",
      groupId: "og-prio",
      labels: [{ id: "ol-urgent", name: "Urgent", position: 0 }],
    });
    const plainCat: SessionLabelSourceCatalog = {
      computerId: plain.key,
      computerName: plain.name,
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };

    const observed: Array<{
      computerId: string;
      filters: SessionListFilters & { cursor?: string };
    }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        observed.push({ computerId: cid, filters: req });

        if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "ll-urgent") {
          return {
            sessions: [
              makeSession({
                id: "lu-1",
                updated_at: "2026-12-10T10:00:00.000Z",
                label_root_id: "lu-1",
              }),
            ],
            label_catalog_revision: "c3",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          };
        }
        if (cid === omarchy.key && req.label_bucket === "ol-urgent") {
          if (!req.cursor) {
            return {
              sessions: [
                makeSession({
                  id: "ru-1",
                  computerId: omarchy.key,
                  updated_at: "2026-12-10T12:00:00.000Z",
                  label_root_id: "ru-1",
                }),
              ],
              label_catalog_revision: "c7",
              label_buckets: [
                { label_id: "ol-urgent", total: 2 },
                { label_id: null, total: 0 },
              ],
              page: { has_more: true, next_cursor: "cur-ru-2", limit: 1, total: 2, unit: "thread" },
            };
          }
          return {
            sessions: [
              makeSession({
                id: "ru-2",
                computerId: omarchy.key,
                updated_at: "2026-12-10T09:00:00.000Z",
                label_root_id: "ru-2",
              }),
            ],
            label_catalog_revision: "c7",
            label_buckets: [
              { label_id: "ol-urgent", total: 2 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, next_cursor: "", limit: 1, total: 2, unit: "thread" },
          };
        }
        if (cid === LOCAL_COMPUTER_ID && req.label_bucket === "none") {
          return {
            sessions: [
              makeSession({
                id: "ln-1",
                updated_at: "2026-12-10T11:00:00.000Z",
                label_root_id: "ln-1",
              }),
            ],
            label_catalog_revision: "c3",
            label_buckets: [{ label_id: null, total: 1 }],
            page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          };
        }
        if (cid === plain.key && !req.label_group_by && !req.label_bucket) {
          return {
            sessions: [
              makeSession({
                id: "pn-1",
                computerId: plain.key,
                updated_at: "2026-12-10T13:00:00.000Z",
                label_root_id: "pn-1",
              }),
            ],
            label_catalog_revision: "c1",
            page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          };
        }
        return {
          sessions: [],
          page: { has_more: false, next_cursor: "", limit: 1, total: 0, unit: "thread" },
        };
      }
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const groupFilters = sessionListGroupFiltersFor(
      "",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };
    const labelSources = makeLabelSources([localCat, omarchyCat, plainCat]);

    const urgentBucket = {
      key: `${LOCAL_COMPUTER_ID}:default:ll-urgent`,
      isMissing: false,
      labelIdBySource: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "ll-urgent"],
        [sourceCatalogKey(omarchy.key, "default"), "ol-urgent"],
      ]),
    };
    const missingBucket = {
      key: "none",
      isMissing: true,
      labelIdBySource: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), null],
        [sourceCatalogKey(omarchy.key, "default"), null],
        [sourceCatalogKey(plain.key, "default"), null],
      ]),
    };

    // 1. Disabled (collapsed) bucket issues zero requests.
    const disabledHook = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local, omarchy, plain],
          scope: { kind: "all" },
          view: { sort: "last_activity", shelf: "active", groupFilters, labelView, labelSources },
          labelBucket: urgentBucket,
          enabled: false,
        }),
      { wrapper: wrap(client) }
    );
    expect(observed).toHaveLength(0);
    expect(disabledHook.result.current.rows).toEqual([]);
    expect(disabledHook.result.current.nextToLoad).toBeNull();
    disabledHook.unmount();

    // 2. Active Urgent bucket queries ONLY local & omarchy (skips plain-box) and advances omarchy page 2.
    const { result, rerender } = renderHook(
      ({ bucket }: { bucket: typeof urgentBucket }) =>
        useSessionListTogetherFlatPages({
          sources: [local, omarchy, plain],
          scope: { kind: "all" },
          view: { sort: "last_activity", shelf: "active", groupFilters, labelView, labelSources },
          labelBucket: bucket,
          enabled: true,
        }),
      { initialProps: { bucket: urgentBucket }, wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["ru-1"]);
      expect(result.current.nextToLoad).toEqual({
        computerId: omarchy.key,
        computerName: omarchy.name,
        sourceKey: sourceCatalogKey(omarchy.key, "default"),
        profileId: "default",
        nextCursor: "cur-ru-2",
      });
    });

    // plain-box was never queried for Urgent, and no request carried all_profiles.
    expect(observed.some(call => call.computerId === plain.key)).toBe(false);
    for (const call of observed) {
      expect(call.filters.all_profiles).toBeUndefined();
      expect(call.filters.profile).toBe("default");
      expect(call.filters.skip_total).toBe(false);
    }

    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["ru-1", "lu-1", "ru-2"]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // 3. Switching to Missing bucket resets cursor state cleanly and includes plain-box without label_group_by.
    rerender({ bucket: missingBucket });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["pn-1", "ln-1"]);
    });
    const plainCall = observed.find(call => call.computerId === plain.key)!;
    expect(plainCall.filters.label_group_by).toBeUndefined();
    expect(plainCall.filters.label_bucket).toBeUndefined();
    expect(plainCall.filters.label_catalog_revision).toBe("c1");
    expect(plainCall.filters.all_profiles).toBeUndefined();
  });

  it("Should drop stale cached rows immediately on 403 during head or continuation refresh, keep healthy same-computer siblings intact, exclude 403 from retryable failures, and recover on fresh page 1", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const profACat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [{ id: "al-urgent", name: "Urgent", position: 0 }],
    });
    const profBCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [
        { id: "bl-urgent", name: "Urgent", position: 0 },
        { id: "bl-high", name: "High", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([profACat, profBCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bg-prio" },
    };

    let profBHeadMode: "ok" | "deny" = "ok";
    let profBPage2Mode: "ok" | "deny" = "deny";
    let profBHeadGeneration = 0;

    const profARow = makeSession({
      id: "sess-a-u",
      profile_name: "prof-a",
      created_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "sess-a-u",
      label_sort_key: {
        value_id: "al-urgent",
        position: 0,
        archived: false,
        root_id: "sess-a-u",
        created_at: "2026-12-10T10:00:00.000Z",
      },
    });
    const profBPage1 = makeSession({
      id: "sess-b-u",
      profile_name: "prof-b",
      created_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "sess-b-u",
      label_sort_key: {
        value_id: "bl-urgent",
        position: 0,
        archived: false,
        root_id: "sess-b-u",
        created_at: "2026-12-10T11:00:00.000Z",
      },
    });
    const profBPage2 = makeSession({
      id: "sess-b-h",
      profile_name: "prof-b",
      created_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "sess-b-h",
      label_sort_key: {
        value_id: "bl-high",
        position: 1,
        archived: false,
        root_id: "sess-b-h",
        created_at: "2026-12-10T09:00:00.000Z",
      },
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        if (filters?.profile === "prof-a") {
          return makeCatalogPage([profARow], { revision: "c1", unit: "thread" });
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            if (profBHeadMode === "deny") {
              throw new SessionApiError("Forbidden", 403, undefined, {
                code: "session_label_forbidden",
              });
            }
            profBHeadGeneration += 1;
            return makeCatalogPage([profBPage1], {
              revision: "c2",
              hasMore: true,
              nextCursor: `cur-b-gen-${profBHeadGeneration}`,
              unit: "thread",
            });
          }
          if (profBPage2Mode === "deny") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          if (filters.cursor === "cur-b-gen-2") {
            throw new Error("denied cursor cur-b-gen-2 must never be replayed");
          }
          return makeCatalogPage([profBPage2], { revision: "c2", unit: "thread" });
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    // Initial page 1 succeeds for both profiles (prof-b holds frontier ahead of prof-a).
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-gen-1");
    });

    // Phase 1: 403 during head refresh with cached query.data drops prof-b immediately,
    // keeps prof-a intact, reports prof-b in denied + unavailableSpecKeys, and omits it from failed.
    const profBSpecKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    profBHeadMode = "deny";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-u"]);
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toEqual([
        { id: profBSpecKey, specKey: profBSpecKey, name: "MacBook Pro · prof-b" },
      ]);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // Access returns -> head refetch recovers prof-b on fresh page 1 (gen-2).
    profBHeadMode = "ok";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-gen-2");
    });

    // Phase 2: 403 during page-2 continuation removes ALL of prof-b (including cached page-1 rows),
    // keeps prof-a visible, reports prof-b in denied + unavailableSpecKeys, and drops cur-b-gen-2 permanently.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-u"]);
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toEqual([
        { id: profBSpecKey, specKey: profBSpecKey, name: "MacBook Pro · prof-b" },
      ]);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // When access returns later, head refresh recovers prof-b on fresh page 1 (gen-3) without replaying cur-b-gen-2.
    profBPage2Mode = "ok";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-gen-3");
    });
    expect(
      vi.mocked(fetchSessionCatalogPage).mock.calls.filter(([req]) => req?.cursor === "cur-b-gen-2")
    ).toHaveLength(1);

    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-b-u",
        "sess-a-u",
        "sess-b-h",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });
  });

  it("Should isolate transient failure and 403 denial per profile inside a labelBucket section read and retry only the failed profile from fresh page 1", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const profACat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [{ id: "al-urgent", name: "Urgent", position: 0 }],
    });
    const profBCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [],
    });
    const labelSources = makeLabelSources([profACat, profBCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: { computerId: LOCAL_COMPUTER_ID, profileId: "prof-a", id: "ag-prio" },
    };
    // Both same-computer profiles participate in the Missing ("No Priority") bucket:
    // prof-a reads label_bucket="none", while prof-b lacks Priority and contributes all threads.
    const missingBucket = {
      key: "none",
      isMissing: true,
      labelIdBySource: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-a"), null],
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"), null],
      ]),
    };

    let profBMode: "ok" | "fail-page2" | "deny-head" = "fail-page2";
    let profBGeneration = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        if (filters?.profile === "prof-a") {
          return {
            sessions: [
              makeSession({
                id: "bucket-a-1",
                profile_name: "prof-a",
                updated_at: "2026-12-10T10:00:00.000Z",
                label_root_id: "bucket-a-1",
              }),
            ],
            label_catalog_revision: "c1",
            label_buckets: [{ label_id: null, total: 1 }],
            page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          };
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            if (profBMode === "deny-head") {
              throw new SessionApiError("Forbidden", 403, undefined, {
                code: "session_label_forbidden",
              });
            }
            profBGeneration += 1;
            return {
              sessions: [
                makeSession({
                  id: "bucket-b-1",
                  profile_name: "prof-b",
                  updated_at: "2026-12-10T12:00:00.000Z",
                  label_root_id: "bucket-b-1",
                }),
              ],
              label_catalog_revision: "c2",
              page: {
                has_more: true,
                next_cursor: `cur-bucket-b-${profBGeneration}`,
                limit: 1,
                total: 2,
                unit: "thread",
              },
            };
          }
          if (profBMode === "fail-page2") {
            profBMode = "ok";
            throw new Error("transient bucket page-2 failure");
          }
          if (filters.cursor === "cur-bucket-b-1") {
            throw new Error("failed bucket cursor cur-bucket-b-1 must never be replayed");
          }
          return {
            sessions: [
              makeSession({
                id: "bucket-b-2",
                profile_name: "prof-b",
                updated_at: "2026-12-10T09:00:00.000Z",
                label_root_id: "bucket-b-2",
              }),
            ],
            label_catalog_revision: "c2",
            page: { has_more: false, next_cursor: "", limit: 1, total: 2, unit: "thread" },
          };
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
          labelBucket: missingBucket,
          enabled: true,
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["bucket-b-1"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-bucket-b-1");
    });

    // Transient page-2 failure removes prof-b from the bucket while prof-a stays visible.
    const profBSpecKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const profACallsBefore = vi
      .mocked(fetchSessionCatalogPage)
      .mock.calls.filter(([req]) => req?.profile === "prof-a").length;
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["bucket-a-1"]);
      expect(result.current.failed).toHaveLength(1);
      expect(result.current.failed[0]).toMatchObject({
        id: profBSpecKey,
        specKey: profBSpecKey,
        name: "MacBook Pro · prof-b",
      });
      expect(result.current.denied).toEqual([]);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });

    // Retry rebuilds ONLY prof-b from fresh page 1 without touching prof-a or replaying cur-bucket-b-1.
    act(() => result.current.failed[0]!.retry());
    await waitFor(() => {
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["bucket-b-1"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-bucket-b-2");
    });
    expect(
      vi.mocked(fetchSessionCatalogPage).mock.calls.filter(([req]) => req?.profile === "prof-a")
    ).toHaveLength(profACallsBefore);

    // 403 on head refresh hides prof-b cleanly with denied + unavailableSpecKeys and no Retry entry.
    profBMode = "deny-head";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["bucket-a-1"]);
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toEqual([
        { id: profBSpecKey, specKey: profBSpecKey, name: "MacBook Pro · prof-b" },
      ]);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });
  });

  it("Should validate contextual root sort keys on a child-only search sorted by label and accept the thread once valid", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c4",
      groupId: "lg-prio",
      labels: [{ id: "ll-urgent", name: "Urgent", position: 0 }],
    });
    const labelSources = makeLabelSources([localCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const childSession = makeSession({
      id: "sess-child-hit",
      lineage: { kind: "spawn", parent_session_id: "sess-root-ctx" } as SessionPayload["lineage"],
      created_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "sess-root-ctx",
      label_sort_key: {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "sess-root-ctx",
        created_at: "2026-12-10T11:00:00.000Z",
      },
    });
    const rootWithoutSortKey = makeSession({
      id: "sess-root-ctx",
      created_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "sess-root-ctx",
    });
    const rootWithSortKey = {
      ...rootWithoutSortKey,
      label_sort_key: {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "sess-root-ctx",
        created_at: "2026-12-10T11:00:00.000Z",
      },
    };

    let returnValidOwner = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async () => ({
      sessions: [childSession],
      ancestors: [returnValidOwner ? rootWithSortKey : rootWithoutSortKey],
      label_catalog_revision: "c4",
      page: { has_more: false, next_cursor: "", limit: 10, unit: "thread" },
    }));

    const searchGroupFilters = sessionListGroupFiltersFor(
      "child-hit",
      undefined,
      "active",
      DEFAULT_SESSION_LIST_FILTERS
    );
    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: searchGroupFilters,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    // Contextual root missing label_sort_key fails closed and exposes Retry.
    await waitFor(() => {
      expect(result.current.rows).toEqual([]);
      expect(result.current.failed).toHaveLength(1);
    });

    // Once the server returns the valid contextual root with label_sort_key, Retry renders root + child.
    returnValidOwner = true;
    act(() => result.current.failed[0]!.retry());
    await waitFor(() => {
      expect(result.current.failed).toEqual([]);
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-root-ctx",
        "sess-child-hit",
      ]);
      expect(result.current.rows[0]?.session.listContext).toBe(true);
    });
  });

  it("Should recover cleanly on a byte-identical page-1 response with unchanged cursor after deferred Retry or background invalidation", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "MacBook Pro" });
    const profACat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [],
    });
    const profBCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [
        { id: "bl-urgent", name: "Urgent", position: 0 },
        { id: "bl-high", name: "High", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([profACat, profBCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bg-prio" },
    };

    const identicalProfBPage1 = (): SessionCatalogPageResponse => ({
      sessions: [
        makeSession({
          id: "sess-b-u",
          profile_name: "prof-b",
          created_at: "2026-12-10T11:00:00.000Z",
          label_root_id: "sess-b-u",
          label_sort_key: {
            value_id: "bl-urgent",
            position: 0,
            archived: false,
            root_id: "sess-b-u",
            created_at: "2026-12-10T11:00:00.000Z",
          },
        }),
      ],
      label_catalog_revision: "c2",
      page: { has_more: true, next_cursor: "cur-b-stable", limit: 1, unit: "thread" },
    });

    const profARow = makeSession({
      id: "sess-a-none",
      profile_name: "prof-a",
      created_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "sess-a-none",
      label_sort_key: {
        value_id: null,
        position: null,
        archived: false,
        root_id: "sess-a-none",
        created_at: "2026-12-10T12:00:00.000Z",
      },
    });
    const profBPage2Row = makeSession({
      id: "sess-b-h",
      profile_name: "prof-b",
      created_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "sess-b-h",
      label_sort_key: {
        value_id: "bl-high",
        position: 1,
        archived: false,
        root_id: "sess-b-h",
        created_at: "2026-12-10T09:00:00.000Z",
      },
    });

    let page2Mode: "503" | "403" | "ok" = "503";
    let deferNextProfBHead = false;
    let resolveDeferredHead: ((page: SessionCatalogPageResponse) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        if (filters?.profile === "prof-a") {
          return makeCatalogPage([profARow], { revision: "c1", unit: "thread" });
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            if (deferNextProfBHead) {
              deferNextProfBHead = false;
              return new Promise<SessionCatalogPageResponse>(resolve => {
                resolveDeferredHead = resolve;
              });
            }
            return identicalProfBPage1();
          }
          if (page2Mode === "503") {
            throw new SessionApiError("Unavailable", 503);
          }
          if (page2Mode === "403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          return makeCatalogPage([profBPage2Row], { revision: "c2", unit: "thread" });
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const profBSpecKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-stable");
    });

    // 1. Page-2 503 gates prof-b while keeping prof-a visible.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
      expect(result.current.failed).toHaveLength(1);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });

    // 2. Deferred Retry stays gated while in-flight (zero stale page-1 flash), then recovers
    //    when the server returns a byte-identical page 1 with the exact same cursor.
    deferNextProfBHead = true;
    act(() => result.current.failed[0]!.retry());
    await waitFor(() => expect(resolveDeferredHead).not.toBeNull());
    expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
    expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);

    await act(async () => {
      resolveDeferredHead!(identicalProfBPage1());
      resolveDeferredHead = null;
    });
    await waitFor(() => {
      expect(result.current.failed).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-stable");
    });

    // 3. Page-2 403 denies prof-b, and a background invalidation returning the exact same
    //    byte-identical page 1 recovers cleanly without manual Retry.
    page2Mode = "403";
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
      expect(result.current.failed).toEqual([]);
      expect(result.current.denied).toHaveLength(1);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });

    page2Mode = "ok";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-stable");
    });

    // Advancing with the unchanged cursor completes page 2 in global order.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual([
        "sess-b-u",
        "sess-b-h",
        "sess-a-none",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });
  });

  it("Should ignore manual setQueryData writes on gated failed or forbidden heads while recovering on real network fetches", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const profACat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [],
    });
    const profBCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [
        { id: "bl-urgent", name: "Urgent", position: 0 },
        { id: "bl-high", name: "High", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([profACat, profBCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bg-prio" },
    };

    const identicalProfBPage1 = (): SessionCatalogPageResponse => ({
      sessions: [
        makeSession({
          id: "sess-b-u",
          profile_name: "prof-b",
          created_at: "2026-12-10T11:00:00.000Z",
          label_root_id: "sess-b-u",
          label_sort_key: {
            value_id: "bl-urgent",
            position: 0,
            archived: false,
            root_id: "sess-b-u",
            created_at: "2026-12-10T11:00:00.000Z",
          },
        }),
      ],
      label_catalog_revision: "c2",
      page: { has_more: true, next_cursor: "cur-b-stable", limit: 1, unit: "thread" },
    });
    const profARow = makeSession({
      id: "sess-a-none",
      profile_name: "prof-a",
      created_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "sess-a-none",
      label_sort_key: {
        value_id: null,
        position: null,
        archived: false,
        root_id: "sess-a-none",
        created_at: "2026-12-10T12:00:00.000Z",
      },
    });

    let profBHeadMode: "ok" | "403" = "ok";
    let profBPage2Mode: "503" | "ok" = "503";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        if (filters?.profile === "prof-a") {
          return makeCatalogPage([profARow], { revision: "c1", unit: "thread" });
        }
        if (filters?.profile === "prof-b") {
          if (!filters.cursor) {
            if (profBHeadMode === "403") {
              throw new SessionApiError("Forbidden", 403, undefined, {
                code: "session_label_forbidden",
              });
            }
            return identicalProfBPage1();
          }
          if (profBPage2Mode === "503") {
            throw new SessionApiError("Unavailable", 503);
          }
          return makeCatalogPage([], { revision: "c2", unit: "thread" });
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const profBSpecKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-stable");
    });

    const findProfBHeadQuery = () =>
      client
        .getQueryCache()
        .getAll()
        .find(query => {
          const key = query.queryKey;
          const filters = key[key.length - 2] as SessionListFilters | undefined;
          return key[key.length - 1] === "first-page" && filters?.profile === "prof-b";
        });
    const profBHeadQuery = findProfBHeadQuery();
    expect(profBHeadQuery).toBeDefined();

    // 1. Page-2 503 gates prof-b. A manual setQueryData write on the head query increments
    //    dataUpdateCount and publishes action.manual=true, but MUST NOT ungate prof-b.
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
      expect(result.current.failed).toHaveLength(1);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });

    const countBeforeManual1 = profBHeadQuery!.state.dataUpdateCount;
    act(() => {
      client.setQueryData(profBHeadQuery!.queryKey, identicalProfBPage1());
    });
    expect(profBHeadQuery!.state.dataUpdateCount).toBe(countBeforeManual1 + 1);
    expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
    expect(result.current.failed).toHaveLength(1);
    expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);

    // Real Retry returning byte-identical page 1 DOES recover cleanly.
    profBPage2Mode = "ok";
    act(() => result.current.failed[0]!.retry());
    await waitFor(() => {
      expect(result.current.failed).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
    });

    // 2. Head 403 denies prof-b. A manual setQueryData write is purged immediately by the
    //    shared QueryClient gate (leaving status=error and data=undefined) and MUST NOT restore forbidden rows.
    profBHeadMode = "403";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
      expect(result.current.denied).toHaveLength(1);
      expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });

    act(() => {
      client.setQueryData(profBHeadQuery!.queryKey, identicalProfBPage1());
    });
    expect(profBHeadQuery!.state.status).toBe("error");
    expect(profBHeadQuery!.state.data).toBeUndefined();
    expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-a-none"]);
    expect(result.current.denied).toHaveLength(1);
    expect([...result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);

    // Subsequent genuine network invalidation returning byte-identical page 1 DOES recover.
    profBHeadMode = "ok";
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.unavailableSpecKeys.size).toBe(0);
      expect(result.current.rows.map(row => row.session.id)).toEqual(["sess-b-u"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-b-stable");
    });
  });

  it("Should keep page-2 403 and 503 gated across unmount/remount, second window, A->B->A filter toggle, manual setQueryData, and pending head refetch on the same QueryClient while preserving healthy profiles", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const profACat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-a",
      revision: "c1",
      groupId: "ag-prio",
      labels: [{ id: "al-urgent", name: "Urgent", position: 0 }],
    });
    const profBCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "prof-b",
      revision: "c2",
      groupId: "bg-prio",
      labels: [
        { id: "bl-urgent", name: "Urgent", position: 0 },
        { id: "bl-high", name: "High", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([profACat, profBCat]);
    const filterA: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const filterB: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bl-urgent" }],
    };

    const profARow = makeSession({
      id: "sess-a-healthy",
      profile_name: "prof-a",
      updated_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "sess-a-healthy",
    });
    const profBPage1 = (): SessionCatalogPageResponse => ({
      sessions: [
        makeSession({
          id: "sess-b-p1",
          profile_name: "prof-b",
          updated_at: "2026-12-10T12:00:00.000Z",
          label_root_id: "sess-b-p1",
        }),
      ],
      label_catalog_revision: "c2",
      page: { has_more: true, next_cursor: "cur-b-2", limit: 1, unit: "thread" },
    });
    const profBPage2 = makeSession({
      id: "sess-b-p2",
      profile_name: "prof-b",
      updated_at: "2026-12-10T09:00:00.000Z",
      label_root_id: "sess-b-p2",
    });

    let profBHeadCalls = 0;
    let profBPage2Calls = 0;
    let profBHeadMode: "ok" | "403" = "ok";
    let profBPage2Mode: "403" | "503" | "ok" = "403";
    let deferProfBHead = false;
    let releaseProfBHead: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        if (filters?.profile === "prof-a") {
          return makeCatalogPage([profARow], { revision: "c1", unit: "thread" });
        }
        if (filters?.profile === "prof-b") {
          if (filters.label?.includes("bl-urgent")) {
            return makeCatalogPage(
              [
                makeSession({
                  id: "sess-b-filter-b",
                  profile_name: "prof-b",
                  updated_at: "2026-12-10T11:00:00.000Z",
                  label_root_id: "sess-b-filter-b",
                }),
              ],
              { revision: "c2", unit: "thread" }
            );
          }
          if (!filters.cursor) {
            profBHeadCalls += 1;
            if (deferProfBHead) {
              await new Promise<void>(resolve => {
                releaseProfBHead = resolve;
              });
            }
            if (profBHeadMode === "403") {
              throw new SessionApiError("Forbidden", 403, undefined, {
                code: "session_label_forbidden",
              });
            }
            return profBPage1();
          }
          profBPage2Calls += 1;
          if (profBPage2Mode === "403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          if (profBPage2Mode === "503") {
            throw new SessionApiError("Unavailable", 503);
          }
          return makeCatalogPage([profBPage2], { revision: "c2", unit: "thread" });
        }
        throw new Error(`unexpected profile ${filters?.profile}`);
      }
    );

    const profBSpecKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const client = createTestClient();
    const useTogetherHook = (labelView: SessionLabelViewState) =>
      useSessionListTogetherFlatPages({
        sources: [local],
        scope: { kind: "all" },
        view: {
          sort: "last_activity",
          shelf: "active",
          groupFilters: ACTIVE_GROUP_FILTERS,
          labelView,
          labelSources,
        },
      });

    // 1. Page 1 succeeds (cached fresh within 5s staleTime); page 2 returns 403 -> gates prof-b.
    const first = renderHook(({ labelView }) => useTogetherHook(labelView), {
      initialProps: { labelView: filterA },
      wrapper: wrap(client),
    });
    await waitFor(() => {
      expect(first.result.current.rows.map(r => r.session.id)).toEqual(["sess-b-p1"]);
      expect(first.result.current.nextToLoad?.nextCursor).toBe("cur-b-2");
    });

    const profBHeadKey = client
      .getQueryCache()
      .getAll()
      .find(q => {
        const key = q.queryKey;
        const f = key[key.length - 2] as SessionListFilters | undefined;
        return key[key.length - 1] === "first-page" && f?.profile === "prof-b";
      })?.queryKey;
    expect(profBHeadKey).toBeDefined();

    act(() => first.result.current.handleLoadMore());
    await waitFor(() => {
      expect(first.result.current.denied).toHaveLength(1);
      expect(first.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
      expect([...first.result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    });
    const headCallsAfterDeny = profBHeadCalls;
    const page2CallsAfterDeny = profBPage2Calls;

    // 2. Filter toggle A -> B -> A within <5s staleTime: returning to A MUST stay denied (0 stale rows, 0 auto fetches).
    first.rerender({ labelView: filterB });
    await waitFor(() => {
      expect(first.result.current.rows.map(r => r.session.id)).toContain("sess-b-filter-b");
    });
    first.rerender({ labelView: filterA });
    expect(first.result.current.denied).toHaveLength(1);
    expect(first.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    expect([...first.result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    expect(profBHeadCalls).toBe(headCallsAfterDeny);

    // 3. Complete unmount -> manual setQueryData while unmounted -> immediate remount on SAME QueryClient (<5s):
    //    prof-b MUST stay denied with 0 old rows and 0 automatic fetches, while prof-a stays healthy.
    first.unmount();
    act(() => {
      client.setQueryData(profBHeadKey!, profBPage1());
    });
    const remounted = renderHook(() => useTogetherHook(filterA), { wrapper: wrap(client) });
    expect(remounted.result.current.denied).toHaveLength(1);
    expect(remounted.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    expect([...remounted.result.current.unavailableSpecKeys]).toEqual([profBSpecKey]);
    expect(profBHeadCalls).toBe(headCallsAfterDeny);

    // 4. Second window mounted concurrently on the SAME QueryClient + pending authorized head refetch:
    //    neither window leaks old rows while the head refetch is in flight; both recover cleanly on settlement.
    const secondWindow = renderHook(() => useTogetherHook(filterA), { wrapper: wrap(client) });
    expect(secondWindow.result.current.denied).toHaveLength(1);
    expect(secondWindow.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    expect(profBHeadCalls).toBe(headCallsAfterDeny);

    deferProfBHead = true;
    profBHeadMode = "ok";
    profBPage2Mode = "ok";
    let pendingInvalidate: Promise<void> | undefined;
    act(() => {
      pendingInvalidate = client.invalidateQueries({ queryKey: profBHeadKey! });
    });
    await waitFor(() => expect(releaseProfBHead).not.toBeNull());
    // Still blocked in BOTH windows while head refetch is pending!
    expect(remounted.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    expect(secondWindow.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);

    await act(async () => {
      releaseProfBHead?.();
      releaseProfBHead = null;
      await pendingInvalidate;
    });
    await waitFor(() => {
      expect(remounted.result.current.denied).toEqual([]);
      expect(secondWindow.result.current.denied).toEqual([]);
      expect(remounted.result.current.rows.map(r => r.session.id)).toEqual(["sess-b-p1"]);
      expect(secondWindow.result.current.rows.map(r => r.session.id)).toEqual(["sess-b-p1"]);
    });
    expect(profBPage2Calls).toBe(page2CallsAfterDeny);

    // 5. Continuation works again after genuine recovery.
    act(() => remounted.result.current.handleLoadMore());
    await waitFor(() => {
      expect(remounted.result.current.rows.map(r => r.session.id)).toEqual([
        "sess-b-p1",
        "sess-a-healthy",
        "sess-b-p2",
      ]);
    });
    remounted.unmount();
    secondWindow.unmount();

    // 6. Page-2 503 also persists across unmount/remount and second window without leaking stale rows,
    //    and explicit Retry rebuilds from page 1 cleanly!
    const client503 = createTestClient();
    deferProfBHead = false;
    profBPage2Mode = "503";
    const first503 = renderHook(() => useTogetherHook(filterA), { wrapper: wrap(client503) });
    await waitFor(() => {
      expect(first503.result.current.rows.map(r => r.session.id)).toEqual(["sess-b-p1"]);
      expect(first503.result.current.nextToLoad?.nextCursor).toBe("cur-b-2");
    });
    act(() => first503.result.current.handleLoadMore());
    await waitFor(() => {
      expect(first503.result.current.failed).toHaveLength(1);
      expect(first503.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    });
    const headCallsAfter503 = profBHeadCalls;
    first503.unmount();

    const remount503 = renderHook(() => useTogetherHook(filterA), { wrapper: wrap(client503) });
    expect(remount503.result.current.failed).toHaveLength(1);
    expect(remount503.result.current.rows.map(r => r.session.id)).toEqual(["sess-a-healthy"]);
    expect(profBHeadCalls).toBe(headCallsAfter503);

    profBPage2Mode = "ok";
    act(() => remount503.result.current.failed[0]!.retry());
    await waitFor(() => {
      expect(remount503.result.current.failed).toEqual([]);
      expect(remount503.result.current.rows.map(r => r.session.id)).toEqual(["sess-b-p1"]);
    });
    remount503.unmount();
  });

  it("Should drop a divergent cursor tail on page-1 refetch after membership change and rebuild from the new predecessor without losing R2", async () => {
    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: local.name,
      profileId: "default",
      revision: "c2",
      groupId: "lg-prio",
      labels: [{ id: "ll-high", name: "High", position: 0 }],
    });
    const labelSources = makeLabelSources([localCat]);
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };

    const rowX = makeSession({
      id: "r-x",
      created_at: "2026-12-10T15:00:00.000Z",
      updated_at: "2026-12-10T15:00:00.000Z",
      label_root_id: "r-x",
    });
    const row1 = makeSession({
      id: "r-1",
      created_at: "2026-12-10T14:00:00.000Z",
      updated_at: "2026-12-10T14:00:00.000Z",
      label_root_id: "r-1",
    });
    const row2 = makeSession({
      id: "r-2",
      created_at: "2026-12-10T13:00:00.000Z",
      updated_at: "2026-12-10T13:00:00.000Z",
      label_root_id: "r-2",
    });
    const row3 = makeSession({
      id: "r-3",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "r-3",
    });
    const row4 = makeSession({
      id: "r-4",
      created_at: "2026-12-10T11:00:00.000Z",
      updated_at: "2026-12-10T11:00:00.000Z",
      label_root_id: "r-4",
    });

    let membershipAddedX = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        const cursor = (filters as { cursor?: string } | undefined)?.cursor;
        if (!membershipAddedX) {
          if (!cursor) {
            return makeCatalogPage([row1, row2], {
              revision: "c2",
              hasMore: true,
              nextCursor: "cur-r2",
              total: 4,
              unit: "thread",
            });
          }
          if (cursor === "cur-r2") {
            return makeCatalogPage([row3, row4], {
              revision: "c2",
              hasMore: false,
              total: 4,
              unit: "thread",
            });
          }
        }
        // After X gets High (same catalog revision c2!):
        // Page 1 shifts to [X, R1] with next_cursor="cur-r1".
        // Stale cursor "cur-r2" STILL returns 200 [R3, R4] (has_more=false), dropping R2 if kept!
        // Rebuilt predecessor "cur-r1" returns [R2, R3] (next_cursor="cur-r3"), then "cur-r3" returns [R4].
        if (!cursor) {
          return makeCatalogPage([rowX, row1], {
            revision: "c2",
            hasMore: true,
            nextCursor: "cur-r1",
            total: 5,
            unit: "thread",
          });
        }
        if (cursor === "cur-r2") {
          return makeCatalogPage([row3, row4], {
            revision: "c2",
            hasMore: false,
            total: 5,
            unit: "thread",
          });
        }
        if (cursor === "cur-r1") {
          return makeCatalogPage([row2, row3], {
            revision: "c2",
            hasMore: true,
            nextCursor: "cur-r3",
            total: 5,
            unit: "thread",
          });
        }
        if (cursor === "cur-r3") {
          return makeCatalogPage([row4], {
            revision: "c2",
            hasMore: false,
            total: 5,
            unit: "thread",
          });
        }
        throw new Error(`unexpected cursor ${cursor}`);
      }
    );

    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local],
          scope: { kind: "all" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
        }),
      { wrapper: wrap(client) }
    );

    // 1. Load both initial pages [r-1, r-2] + [r-3, r-4].
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["r-1", "r-2"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-r2");
    });
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["r-1", "r-2", "r-3", "r-4"]);
      expect(result.current.nextToLoad).toBeNull();
    });

    // 2. X gets High (same revision c2), both pages refetch 200 -> stale cur-r2 tail MUST be
    //    invalidated and rebuilt from cur-r1 so r-2 is present and hasMore points to cur-r3!
    membershipAddedX = true;
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["r-x", "r-1", "r-2", "r-3"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-r3");
    });

    // 3. Advancing cur-r3 reaches all 5 unique roots (count === total === 5).
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual([
        "r-x",
        "r-1",
        "r-2",
        "r-3",
        "r-4",
      ]);
      expect(result.current.nextToLoad).toBeNull();
    });
  });

  it("Should keep a 403-denied label selector blocked across offline cache fallback from another sort and pending reconnect until the first authorized 200", async () => {
    const localOnline = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const remoteOnline = makeSource({ key: "cmp_peer", name: "Studio", read: "ok" });
    const remoteOffline = makeSource({ key: "cmp_peer", name: "Studio", read: "offline" });

    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: localOnline.name,
      profileId: "default",
      revision: "c1",
      groupId: "lg-prio",
      labels: [
        { id: "ll-high", name: "High", position: 0 },
        { id: "ll-urgent", name: "Urgent", position: 1 },
      ],
    });
    const remoteCat = makePriorityCatalog({
      computerId: "cmp_peer",
      computerName: "Studio",
      profileId: "default",
      revision: "c7",
      groupId: "rg-prio",
      labels: [
        { id: "rl-high", name: "High", position: 0 },
        { id: "rl-urgent", name: "Urgent", position: 1 },
      ],
    });
    const labelSources = makeLabelSources([localCat, remoteCat]);
    const highView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };
    const urgentView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-urgent" }],
    };

    const localHigh = makeSession({
      id: "local-high",
      created_at: "2026-12-10T10:00:00.000Z",
      updated_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "local-high",
    });
    const remoteHigh1 = makeSession({
      id: "remote-high-1",
      computerId: "cmp_peer",
      profile_name: "default",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "remote-high-1",
      session_labels: [
        {
          id: "rl-high",
          group_id: "rg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    });
    const remoteUrgent = makeSession({
      id: "remote-urgent-ok",
      computerId: "cmp_peer",
      profile_name: "default",
      created_at: "2026-12-10T13:00:00.000Z",
      updated_at: "2026-12-10T13:00:00.000Z",
      label_root_id: "remote-urgent-ok",
      session_labels: [
        {
          id: "rl-urgent",
          group_id: "rg-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
    });

    let remoteHighPage2Denied = true;
    let deferRemoteReconnect = false;
    let releaseRemoteReconnect: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
        if (cid === LOCAL_COMPUTER_ID) {
          return makeCatalogPage([localHigh], { revision: "c1", unit: "thread" });
        }
        if (req.label?.includes("rl-urgent")) {
          return makeCatalogPage([remoteUrgent], { revision: "c7", unit: "thread" });
        }
        if (req.cursor === "cur-rh-2" && remoteHighPage2Denied) {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (deferRemoteReconnect) {
          await new Promise<void>(resolve => {
            releaseRemoteReconnect = resolve;
          });
        }
        return makeCatalogPage([remoteHigh1], {
          revision: "c7",
          hasMore: req.sort === "last_activity" && !req.cursor,
          nextCursor: req.sort === "last_activity" && !req.cursor ? "cur-rh-2" : "",
          unit: "thread",
        });
      }
    );

    const client = createTestClient();
    const { result, rerender } = renderHook(
      ({
        sources,
        sort,
        labelView,
      }: {
        sources: ComputerSessionsSource[];
        sort: "created" | "last_activity";
        labelView: SessionLabelViewState;
      }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort,
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView,
            labelSources,
          },
        }),
      {
        initialProps: {
          sources: [localOnline, remoteOnline],
          sort: "created" as "created" | "last_activity",
          labelView: highView,
        },
        wrapper: wrap(client),
      }
    );

    // 1. Load High by Created (populates compatible cache for cmp_peer) and verify offline fallback
    //    is genuinely eligible before any denial occurs.
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-high-1", "local-high"]);
    });
    rerender({ sources: [localOnline, remoteOffline], sort: "last_activity", labelView: highView });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-high-1", "local-high"]);
    });
    expect(result.current.denied).toEqual([]);

    // 2. Switch to High by Last activity -> page 2 returns 403!
    rerender({ sources: [localOnline, remoteOnline], sort: "last_activity", labelView: highView });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-high-1"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-rh-2");
    });
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.denied).toHaveLength(1);
      expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    });

    // 3. Peer goes offline BEFORE any authorized 200 -> MUST NOT resurface remote-high-1 from the
    //    compatible Created cache! Denial notice stays active, local-high stays intact.
    rerender({ sources: [localOnline, remoteOffline], sort: "last_activity", labelView: highView });
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    expect(result.current.denied).toHaveLength(1);
    // Also check switching back to Created while offline stays blocked for that same selector!
    rerender({ sources: [localOnline, remoteOffline], sort: "created", labelView: highView });
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    expect(result.current.denied).toHaveLength(1);

    // Unrelated authorized selector (Urgent) on the same peer is NOT affected online or offline!
    rerender({ sources: [localOnline, remoteOnline], sort: "created", labelView: urgentView });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.rows.map(r => r.session.id)).toContain("remote-urgent-ok");
    });
    rerender({ sources: [localOnline, remoteOffline], sort: "created", labelView: urgentView });
    expect(result.current.denied).toEqual([]);
    expect(result.current.rows.map(r => r.session.id)).toContain("remote-urgent-ok");

    // 4. Return to High (last_activity) -> reconnect pending (deferred) -> still 0 remote rows
    //    until the first authorized 200 settles!
    rerender({ sources: [localOnline, remoteOffline], sort: "last_activity", labelView: highView });
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    expect(result.current.denied).toHaveLength(1);

    deferRemoteReconnect = true;
    remoteHighPage2Denied = false;
    rerender({ sources: [localOnline, remoteOnline], sort: "last_activity", labelView: highView });
    let pendingReauth: Promise<void> | undefined;
    act(() => {
      pendingReauth = client.invalidateQueries();
    });
    await waitFor(() => expect(releaseRemoteReconnect).not.toBeNull());
    // Still hidden while reconnection head fetch is pending!
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    expect(result.current.denied).toHaveLength(1);

    // First genuine authorized 200 releases the denial cleanly.
    await act(async () => {
      releaseRemoteReconnect?.();
      releaseRemoteReconnect = null;
      await pendingReauth;
    });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-high-1"]);
    });
  });

  it("Should keep ordinary unlabeled Together reads unchanged: show settled local rows while peer first page is pending and preserve cached rows on a failed head refetch", async () => {
    const localOnline = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const remoteOnline = makeSource({ key: "cmp_peer", name: "Studio", read: "ok" });

    const localRow = makeSession({
      id: "local-plain",
      created_at: "2026-12-10T10:00:00.000Z",
      updated_at: "2026-12-10T10:00:00.000Z",
    });
    const remoteRow = makeSession({
      id: "remote-plain",
      computerId: "cmp_peer",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
    });

    let resolveRemoteFirstPage: ((page: SessionCatalogPageResponse) => void) | null = null;
    let remoteShouldFailRefetch = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) {
          return makeCatalogPage([localRow]);
        }
        if (remoteShouldFailRefetch) {
          throw new Error("503 transient poll error");
        }
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          resolveRemoteFirstPage = resolve;
        });
      }
    );

    const client = createTestClient();
    const { result, rerender } = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
          },
        }),
      { initialProps: { sources: [localOnline, remoteOnline] }, wrapper: wrap(client) }
    );

    // (a) Peer first page is still pending -> ordinary unlabeled read MUST show settled local rows at once.
    await waitFor(() => {
      expect(resolveRemoteFirstPage).not.toBeNull();
      expect(result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);
    });

    // Resolve peer first page -> both rows appear in created-desc order.
    await act(async () => {
      resolveRemoteFirstPage?.(makeCatalogPage([remoteRow]));
      resolveRemoteFirstPage = null;
    });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-plain", "local-plain"]);
    });

    // (b) Subsequent peer head refetch fails with transient 503 while cached data exists ->
    //     cached peer rows MUST stay visible with Retry.
    remoteShouldFailRefetch = true;
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.failed.map(item => item.id)).toContain("cmp_peer");
    });
    expect(result.current.denied).toEqual([]);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-plain", "local-plain"]);

    // (c) Subsequent peer head refetch returns 403 remote_scope_denied while registry & facets stay ok ->
    //     peer rows MUST drop immediately with denial notice and NO Retry; local rows stay intact.
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        throw new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" });
      }
    );
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    });
    expect(result.current.failed).toEqual([]);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // (c2) 200 -> 403 -> 503 without any 200: denied data MUST NOT come back and NO Retry offered.
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        throw new Error("503 after denial");
      }
    );
    await act(async () => {
      await client.invalidateQueries();
    });
    expect(result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    expect(result.current.failed).toEqual([]);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // (c3) 200 -> 403 -> offline without any 200: offline cache MUST NOT resurface denied peer rows.
    const remoteOffline = makeSource({ key: "cmp_peer", name: "Studio", read: "offline" });
    rerender({ sources: [localOnline, remoteOffline] });
    expect(result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    expect(result.current.failed).toEqual([]);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // (c4) New authorized 200 head releases denial cleanly.
    const remoteRecovered = makeSession({
      id: "remote-plain-recovered",
      computerId: "cmp_peer",
      created_at: "2026-12-10T13:00:00.000Z",
      updated_at: "2026-12-10T13:00:00.000Z",
    });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        return makeCatalogPage([remoteRecovered]);
      }
    );
    rerender({ sources: [localOnline, remoteOnline] });
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.rows.map(r => r.session.id)).toEqual([
        "remote-plain-recovered",
        "local-plain",
      ]);
    });

    // (d) Unlabeled continuation returns 403 remote_scope_denied -> peer page-1 cached row drops immediately,
    //     stays hidden across offline & 503, NO Retry offered, local row stays intact until a new 200.
    const peerCont1 = makeSession({
      id: "remote-cont-1",
      computerId: "cmp_peer",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
    });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        if (req.cursor === "cur-plain-2") {
          throw new SessionApiError("Forbidden", 403, undefined, { code: "remote_scope_denied" });
        }
        return makeCatalogPage([peerCont1], { hasMore: true, nextCursor: "cur-plain-2" });
      }
    );
    const contClient = createTestClient();
    const cont = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
          },
        }),
      { initialProps: { sources: [localOnline, remoteOnline] }, wrapper: wrap(contClient) }
    );
    await waitFor(() => {
      expect(cont.result.current.rows.map(r => r.session.id)).toEqual(["remote-cont-1"]);
      expect(cont.result.current.nextToLoad?.nextCursor).toBe("cur-plain-2");
    });
    act(() => cont.result.current.handleLoadMore());
    await waitFor(() => {
      expect(cont.result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    });
    expect(cont.result.current.failed).toEqual([]);
    expect(cont.result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // Going offline after continuation 403 MUST NOT resurface page-1 cached row.
    cont.rerender({ sources: [localOnline, remoteOffline] });
    expect(cont.result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    expect(cont.result.current.failed).toEqual([]);
    expect(cont.result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // Subsequent 503 online poll MUST keep denial active without Retry.
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        throw new Error("503 after continuation denial");
      }
    );
    cont.rerender({ sources: [localOnline, remoteOnline] });
    await act(async () => {
      await contClient.invalidateQueries();
    });
    expect(cont.result.current.denied.map(item => item.id)).toEqual(["cmp_peer"]);
    expect(cont.result.current.failed).toEqual([]);
    expect(cont.result.current.rows.map(r => r.session.id)).toEqual(["local-plain"]);

    // New authorized 200 head recovers cleanly without replaying the stale continuation cursor.
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid === LOCAL_COMPUTER_ID) return makeCatalogPage([localRow]);
        return makeCatalogPage([remoteRecovered]);
      }
    );
    await act(async () => {
      await contClient.invalidateQueries();
    });
    await waitFor(() => {
      expect(cont.result.current.denied).toEqual([]);
      expect(cont.result.current.rows.map(r => r.session.id)).toEqual([
        "remote-plain-recovered",
        "local-plain",
      ]);
    });
    cont.unmount();
  });

  it("Should keep loaded page-2 and page-3 rows visible during and after an unlabeled head refetch with a new next_cursor", async () => {
    const localOnline = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const p1a = makeSession({
      id: "u-1",
      created_at: "2026-12-10T16:00:00.000Z",
      updated_at: "2026-12-10T16:00:00.000Z",
    });
    const p1b = makeSession({
      id: "u-2",
      created_at: "2026-12-10T15:00:00.000Z",
      updated_at: "2026-12-10T15:00:00.000Z",
    });
    const p2a = makeSession({
      id: "u-3",
      created_at: "2026-12-10T14:00:00.000Z",
      updated_at: "2026-12-10T14:00:00.000Z",
    });
    const p2b = makeSession({
      id: "u-4",
      created_at: "2026-12-10T13:00:00.000Z",
      updated_at: "2026-12-10T13:00:00.000Z",
    });
    const p3a = makeSession({
      id: "u-5",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
    });
    const p3b = makeSession({
      id: "u-6",
      created_at: "2026-12-10T11:00:00.000Z",
      updated_at: "2026-12-10T11:00:00.000Z",
    });
    const freshTop = makeSession({
      id: "u-0",
      created_at: "2026-12-10T17:00:00.000Z",
      updated_at: "2026-12-10T17:00:00.000Z",
    });

    let shiftedHead = false;
    let deferShiftedHead = false;
    let releaseShiftedHead: (() => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters): Promise<SessionCatalogPageResponse> => {
        const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
        if (req.cursor === "cur-2") {
          return makeCatalogPage([p2a, p2b], { hasMore: true, nextCursor: "cur-3" });
        }
        if (req.cursor === "cur-3") {
          return makeCatalogPage([p3a, p3b], { hasMore: false, nextCursor: "" });
        }
        if (shiftedHead) {
          if (deferShiftedHead) {
            await new Promise<void>(resolve => {
              releaseShiftedHead = resolve;
            });
          }
          return makeCatalogPage([freshTop, p1a], { hasMore: true, nextCursor: "cur-new" });
        }
        return makeCatalogPage([p1a, p1b], { hasMore: true, nextCursor: "cur-2" });
      }
    );

    const client = createTestClient();
    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [localOnline],
          scope: { kind: "all" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
          },
        }),
      { wrapper: wrap(client) }
    );

    // Load 3 pages: [u-1, u-2], [u-3, u-4], [u-5, u-6].
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["u-1", "u-2"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-2");
    });
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["u-1", "u-2", "u-3", "u-4"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-3");
    });
    act(() => result.current.handleLoadMore());
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual([
        "u-1",
        "u-2",
        "u-3",
        "u-4",
        "u-5",
        "u-6",
      ]);
    });

    // Refetch head with a shifted next_cursor ("cur-new" !== "cur-2"):
    // Page 2 and page 3 rows MUST stay visible both during and after the reload.
    shiftedHead = true;
    deferShiftedHead = true;
    let refetchPromise: Promise<void> | undefined;
    act(() => {
      refetchPromise = client.invalidateQueries();
    });
    await waitFor(() => expect(releaseShiftedHead).not.toBeNull());
    expect(result.current.rows.map(r => r.session.id)).toEqual([
      "u-1",
      "u-2",
      "u-3",
      "u-4",
      "u-5",
      "u-6",
    ]);

    await act(async () => {
      releaseShiftedHead?.();
      releaseShiftedHead = null;
      await refetchPromise;
    });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual([
        "u-0",
        "u-1",
        "u-3",
        "u-4",
        "u-5",
        "u-6",
      ]);
    });
  });

  it("Should keep denial intact when a pre-403 first-page refetch resolves 200 after a concurrent continuation 403, releasing only on a new post-403 authorized head", async () => {
    const localOnline = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const remoteOnline = makeSource({ key: "cmp_peer", name: "Studio", read: "ok" });
    const remoteOffline = makeSource({ key: "cmp_peer", name: "Studio", read: "offline" });

    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c1",
      groupId: "lg-prio",
      labels: [{ id: "ll-high", name: "High", position: 0 }],
    });
    const remoteCat = makePriorityCatalog({
      computerId: "cmp_peer",
      computerName: "Studio",
      profileId: "default",
      revision: "c7",
      groupId: "rg-prio",
      labels: [{ id: "rl-high", name: "High", position: 0 }],
    });
    const labelSources = makeLabelSources([localCat, remoteCat]);
    const highView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };

    const localHigh = makeSession({
      id: "local-high",
      created_at: "2026-12-10T10:00:00.000Z",
      updated_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "local-high",
    });
    const remoteHigh1 = makeSession({
      id: "remote-high-1",
      computerId: "cmp_peer",
      profile_name: "default",
      created_at: "2026-12-10T12:00:00.000Z",
      updated_at: "2026-12-10T12:00:00.000Z",
      label_root_id: "remote-high-1",
      session_labels: [
        {
          id: "rl-high",
          group_id: "rg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    });
    const remoteHighFresh = makeSession({
      id: "remote-high-fresh",
      computerId: "cmp_peer",
      profile_name: "default",
      created_at: "2026-12-10T13:00:00.000Z",
      updated_at: "2026-12-10T13:00:00.000Z",
      label_root_id: "remote-high-fresh",
      session_labels: [
        {
          id: "rl-high",
          group_id: "rg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    });

    let remoteHeadCalls = 0;
    let releaseInFlightPre403Head: ((page: SessionCatalogPageResponse) => void) | null = null;
    let releaseContinuation403: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
        if (cid === LOCAL_COMPUTER_ID) {
          return makeCatalogPage([localHigh], { revision: "c1", unit: "thread" });
        }
        if (req.cursor === "cur-race-2") {
          await new Promise<void>(resolve => {
            releaseContinuation403 = resolve;
          });
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        remoteHeadCalls += 1;
        if (remoteHeadCalls === 1) {
          return makeCatalogPage([remoteHigh1], {
            revision: "c7",
            hasMore: true,
            nextCursor: "cur-race-2",
            unit: "thread",
          });
        }
        if (remoteHeadCalls === 2) {
          // Concurrent head refetch started BEFORE the continuation 403 settles.
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            releaseInFlightPre403Head = resolve;
          });
        }
        // Post-403 fresh authorized head.
        return makeCatalogPage([remoteHighFresh], { revision: "c7", unit: "thread" });
      }
    );

    const client = createTestClient();
    const { result, rerender } = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "all" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView: highView,
            labelSources,
          },
        }),
      { initialProps: { sources: [localOnline, remoteOnline] }, wrapper: wrap(client) }
    );

    // 1. Page 1 settles with next_cursor "cur-race-2".
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["remote-high-1"]);
      expect(result.current.nextToLoad?.nextCursor).toBe("cur-race-2");
    });

    // 2. Start continuation ("cur-race-2") AND concurrent first-page refetch BEFORE 403 arrives.
    act(() => result.current.handleLoadMore());
    await waitFor(() => expect(releaseContinuation403).not.toBeNull());
    let refetchPromise: Promise<void> | undefined;
    act(() => {
      refetchPromise = client.invalidateQueries();
    });
    await waitFor(() => expect(releaseInFlightPre403Head).not.toBeNull());

    // 3. Continuation 403 lands first -> peer is denied immediately.
    await act(async () => {
      releaseContinuation403?.();
      releaseContinuation403 = null;
    });
    await waitFor(() => {
      expect(result.current.denied).toHaveLength(1);
      expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);
    });

    // 4. Stale pre-403 first-page 200 now resolves -> MUST be dropped; denial stays active
    //    both online AND offline!
    await act(async () => {
      releaseInFlightPre403Head?.(
        makeCatalogPage([remoteHigh1], { revision: "c7", hasMore: false, unit: "thread" })
      );
      releaseInFlightPre403Head = null;
      await refetchPromise;
    });
    expect(result.current.denied).toHaveLength(1);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);

    rerender({ sources: [localOnline, remoteOffline] });
    expect(result.current.denied).toHaveLength(1);
    expect(result.current.rows.map(r => r.session.id)).toEqual(["local-high"]);

    // 5. New post-403 authorized first page releases the denial cleanly.
    rerender({ sources: [localOnline, remoteOnline] });
    await act(async () => {
      await client.invalidateQueries();
    });
    await waitFor(() => {
      expect(result.current.denied).toEqual([]);
      expect(result.current.rows.map(r => r.session.id)).toEqual([
        "remote-high-fresh",
        "local-high",
      ]);
    });
  });

  it("Should release local rows immediately on project scope when peer workspaces settle with confirmed zero match despite pending profiles or catalog, while holding while workspace discovery is pending", async () => {
    const localOnline = makeSource({
      key: LOCAL_COMPUTER_ID,
      name: "This computer",
      read: "ok",
      matchedWorkspaceIds: ["ws_1"],
    });
    const peerWorkspacesPending = makeSource({
      key: "cmp_peer",
      name: "Studio",
      read: "connecting",
      workspacesLoading: true,
      workspacesError: false,
      matchedWorkspaceIds: [],
      profilesStatus: "loading",
    });
    const peerConfirmedEmpty = makeSource({
      key: "cmp_peer",
      name: "Studio",
      read: "ok",
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: [],
      profilesStatus: "loading",
    });

    const localCat = makePriorityCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c1",
      groupId: "lg-prio",
      labels: [{ id: "ll-high", name: "High", position: 0 }],
    });
    const peerLoadingCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Studio",
      profileId: "default",
      profileName: "default",
      revision: "",
      groups: [],
      labels: [],
      status: "loading",
    };
    const labelSources = makeLabelSources([localCat, peerLoadingCat]);
    const sortView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const localHigh = makeSession({
      id: "local-proj-high",
      workspace_id: "ws_1",
      created_at: "2026-12-10T10:00:00.000Z",
      updated_at: "2026-12-10T10:00:00.000Z",
      label_root_id: "local-proj-high",
      label_sort_key: {
        value_id: "ll-high",
        position: 0,
        archived: false,
        root_id: "local-proj-high",
        created_at: "2026-12-10T10:00:00.000Z",
      },
    });

    let remoteSessionCalls = 0;
    let localSettled = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async (_filters, _signal, computerId): Promise<SessionCatalogPageResponse> => {
        const cid = computerId ?? LOCAL_COMPUTER_ID;
        if (cid !== LOCAL_COMPUTER_ID) {
          remoteSessionCalls += 1;
          return makeCatalogPage([], { revision: "c7", unit: "thread" });
        }
        localSettled = true;
        return makeCatalogPage([localHigh], { revision: "c1", unit: "thread" });
      }
    );

    const client = createTestClient();
    const { result, rerender } = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useSessionListTogetherFlatPages({
          sources,
          scope: { kind: "project", workspaceId: "ws_1" },
          view: {
            sort: "created",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
            labelView: sortView,
            labelSources,
          },
        }),
      { initialProps: { sources: [localOnline, peerWorkspacesPending] }, wrapper: wrap(client) }
    );

    // 1. Peer workspaces still pending -> local rows MUST stay held, zero remote session calls.
    await waitFor(() => expect(localSettled).toBe(true));
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 25));
    });
    expect(result.current.rows).toEqual([]);
    expect(result.current.initialLoading).toBe(true);
    expect(remoteSessionCalls).toBe(0);

    // 2. Peer workspaces settle with confirmed zero match (`matchedWorkspaceIds: []`), even while
    //    peer profiles and label catalog are STILL loading -> local rows show immediately!
    rerender({ sources: [localOnline, peerConfirmedEmpty] });
    await waitFor(() => {
      expect(result.current.rows.map(r => r.session.id)).toEqual(["local-proj-high"]);
      expect(result.current.initialLoading).toBe(false);
    });
    expect(remoteSessionCalls).toBe(0);
  });

  it("Should not persist link-wide remote_scope_denied as a selector denial when useSessionCatalog is mounted, allowing High reads after ordinary 200 recovery (#570)", async () => {
    const peerId = "cmp_peer_hook_link_denial";
    const client = createTestClient();
    const gateStore = getLabeledCatalogGateStore(client)!;
    const denialStore = getUnlabeledCatalogDenialStore(client)!;
    const highFilters: SessionListFilters = {
      profile: "default",
      label_catalog_revision: "c7",
      label: ["ol-high"],
      label_view: "threads",
      sort: "created",
    };
    const plainFilters: SessionListFilters = {
      profile: "default",
      include_labels: true,
      sort: "created",
    };
    const highSession = makeSession({
      id: "peer-high-recovered",
      computerId: peerId,
      profile_name: "default",
      label_root_id: "peer-high-recovered",
    });

    let highMode: "remote_scope_denied" | "ok" | "label_forbidden" = "remote_scope_denied";
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      if (cid === peerId && filters?.label?.includes("ol-high")) {
        if (highMode === "remote_scope_denied") {
          throw Object.assign(new Error("Scope denied"), {
            status: 403,
            code: "remote_scope_denied",
          });
        }
        if (highMode === "label_forbidden") {
          throw Object.assign(new Error("Label forbidden"), {
            status: 403,
            code: "session_label_forbidden",
          });
        }
        return makeCatalogPage([highSession], { revision: "c7", unit: "thread" });
      }
      return makeCatalogPage([makeSession({ id: "peer-plain-ok", computerId: peerId })]);
    });

    const { result } = renderHook(
      () =>
        useSessionCatalog({ kind: "all" }, highFilters, true, {
          computerId: peerId,
          lens: { profile: "default" },
        }),
      { wrapper: wrap(client) }
    );

    // 1. High receives 403 remote_scope_denied and useSessionCatalog's effect runs ->
    //    computer is denied, High is denied, and NO selector-specific denial was persisted.
    await waitFor(() => expect(result.current.denied).toBe(true));
    expect(denialStore.isDenied(peerId)).toBe(true);
    expect(gateStore.getForFilters(highFilters, peerId)?.kind).toBe("denied");
    expect(gateStore.trackedPrefixCount).toBe(0);

    // 2. An ordinary authorized 200 on plain releases the computer-wide denial ->
    //    getForFilters(High, peer) MUST immediately return null (not stuck in deniedSelectors).
    const plainOpts = sessionCatalogPageQueryOptions(plainFilters, undefined, peerId);
    await client.fetchQuery({
      queryKey: plainOpts.queryKey,
      queryFn: async () =>
        makeCatalogPage([makeSession({ id: "peer-plain-recovered", computerId: peerId })]),
    });
    expect(denialStore.isDenied(peerId)).toBe(false);
    expect(gateStore.getForFilters(highFilters, peerId)).toBeNull();

    // 3. A new High read on the mounted hook succeeds cleanly after link recovery.
    highMode = "ok";
    await client.refetchQueries({ queryKey: sessionKeys.forComputer(peerId).lists() });
    await waitFor(() => {
      expect(result.current.denied).toBeFalsy();
      expect(result.current.sessions.map(s => s.id)).toEqual(["peer-high-recovered"]);
    });

    // 4. Genuine selector-specific 403 (session_label_forbidden) STILL persists in deniedSelectors
    //    without denying unlabeled plain reads.
    highMode = "label_forbidden";
    await client.refetchQueries({ queryKey: sessionKeys.forComputer(peerId).lists() });
    await waitFor(() => expect(result.current.denied).toBe(true));
    expect(denialStore.isDenied(peerId)).toBe(false);
    expect(gateStore.getForFilters(highFilters, peerId)?.kind).toBe("denied");
  });

  it("Should keep a confirmed zero-match peer out of unlabeled Together denial notes in project scope (#579)", async () => {
    const client = createTestClient();
    const denialStore = getUnlabeledCatalogDenialStore(client)!;
    denialStore.recordDenied(
      "cmp_devbox",
      Object.assign(new Error("Scope denied"), { status: 403, code: "remote_scope_denied" })
    );
    expect(denialStore.isDenied("cmp_devbox")).toBe(true);

    const local = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const zeroMatchPeer = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      read: "ok",
      matchedWorkspaceIds: [],
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, cid) => {
      if (!cid || cid === LOCAL_COMPUTER_ID) {
        return makeCatalogPage([makeSession({ id: "local-proj-1" })]);
      }
      throw new Error("Should not fetch zero-match peer");
    });

    const { result } = renderHook(
      () =>
        useSessionListTogetherFlatPages({
          sources: [local, zeroMatchPeer],
          scope: { kind: "project", workspaceId: "ws_1" },
          view: {
            sort: "last_activity",
            shelf: "active",
            groupFilters: ACTIVE_GROUP_FILTERS,
          },
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() =>
      expect(result.current.rows.map(r => r.session.id)).toEqual(["local-proj-1"])
    );
    expect(result.current.denied).toEqual([]);
    expect(result.current.failed).toEqual([]);
    expect(result.current.unavailableSpecKeys.has("cmp_devbox")).toBe(false);
  });
});
