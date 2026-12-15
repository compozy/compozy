// Suite: Single-root picker stale-revision retry (#103) and bulk root cache invalidation (#114 R6).
// Invariant: A 409 session_label_stale after a prior successful edit inside the same open picker
//            clears stale optimistic state and retries against the refreshed server revision while
//            preserving external edits. Bulk apply invalidates each edited/stale root query narrowly
//            and refreshes each affected workspace catalog at most once so a follow-up single picker
//            reads fresh revisions before PATCH.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { sessionKeys } from "../../lib/query-keys";
import { sessionRootLabelsOptions } from "../../lib/session-labels-query-options";
import type {
  SessionLabelCatalogResponse,
  SessionLabelPayload,
  SessionRootLabelsPatchRequest,
  SessionRootLabelsResponse,
} from "../../lib/session-labels-types";
import { primarySessionFixture } from "../../mocks/fixtures";
import { useSessionRootLabelsMutation } from "../use-session-label-catalog";
import { useSessionLabelPicker } from "../use-session-label-picker";

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

const URGENT: SessionLabelPayload = {
  id: "ll-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-prio",
  position: 0,
  archived: false,
};
const WEB: SessionLabelPayload = {
  id: "ll-web",
  name: "Web",
  name_key: "web",
  color: "#10B981",
  group_id: "lg-area",
  position: 0,
  archived: false,
};
const API: SessionLabelPayload = {
  id: "ll-api",
  name: "API",
  name_key: "api",
  color: "#8B5CF6",
  group_id: "lg-area",
  position: 1,
  archived: false,
};

const CATALOG: SessionLabelCatalogResponse = {
  revision: "c3",
  groups: [
    { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
    { id: "lg-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
  ],
  labels: [URGENT, WEB, API],
};

function makeWrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

describe("useSessionLabelPicker stale retry (#103) and bulk root invalidation (#114 R6)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should clear stale optimistic state after a 409 conflict and retry against fresh server revision preserving external edits (#103)", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const serverState: SessionRootLabelsResponse = {
      root_id: "sess-103",
      revision: "r0",
      catalog_revision: "c3",
      label_ids: [],
    };
    const patchBodies: SessionRootLabelsPatchRequest[] = [];
    let rootGets = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        return jsonResp(CATALOG);
      }
      if (url.pathname === "/api/workspaces/ws-103/sessions/sess-103/labels") {
        if (method === "GET") {
          rootGets += 1;
          return jsonResp({ ...serverState });
        }
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          patchBodies.push(body);
          if (body.expected_revision !== serverState.revision) {
            return jsonResp(
              {
                code: "session_label_stale",
                error: "Labels changed in another window.",
                current_revision: serverState.revision,
              },
              409
            );
          }
          const next = new Set(serverState.label_ids);
          for (const id of body.remove ?? []) next.delete(id);
          for (const id of body.add ?? []) next.add(id);
          serverState.label_ids = [...next];
          serverState.revision = `r${Number(serverState.revision.slice(1)) + 1}`;
          return jsonResp({ ...serverState });
        }
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const target = {
      ...primarySessionFixture,
      id: "sess-103",
      workspace_id: "ws-103",
      profile_name: "default",
      label_revision: "r0",
      session_labels: [],
    };

    const { result } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [target],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );

    await waitFor(() => expect(result.current.catalog.labels).toHaveLength(3));
    await waitFor(() => expect(rootGets).toBeGreaterThanOrEqual(1));

    // 1. First edit inside open picker succeeds: r0 -> r1 with Urgent.
    await act(async () => {
      await result.current.applySingleChange([{ label: URGENT, add: true }]);
    });
    expect(patchBodies[0]).toMatchObject({ expected_revision: "r0", add: ["ll-urgent"] });
    expect(result.current.allSelected(URGENT.id)).toBe(true);

    // 2. External window edits the same root: r1 -> r2 adding Web.
    serverState.revision = "r2";
    serverState.label_ids = [URGENT.id, WEB.id];

    // 3. Second edit inside the SAME open picker hits 409 because expected_revision is still r1.
    await act(async () => {
      await result.current.applySingleChange([{ label: API, add: true }]);
    });
    expect(patchBodies[1]).toMatchObject({ expected_revision: "r1", add: ["ll-api"] });
    expect(result.current.applyFailure?.retryPatch).toEqual([{ label: API, add: true }]);

    // After 409 refetch settles, picker shows the external edit (Web) rather than stale optimistic state.
    await waitFor(() => expect(result.current.allSelected(WEB.id)).toBe(true));
    expect(result.current.allSelected(URGENT.id)).toBe(true);

    // 4. Retry inside the same open picker uses refreshed r2 and preserves external Web.
    await act(async () => {
      await result.current.applySingleChange(
        result.current.applyFailure!.retryPatch!,
        result.current.applyFailure!.retryCatalogRevision,
        { refetchBeforeApply: true }
      );
    });
    expect(patchBodies[2]).toMatchObject({ expected_revision: "r2", add: ["ll-api"] });
    expect(patchBodies[2]?.remove ?? []).toEqual([]);
    expect(result.current.applyFailure).toBeNull();
    expect(serverState.revision).toBe("r3");
    expect(serverState.label_ids).toEqual([URGENT.id, WEB.id, API.id]);
    expect(result.current.allSelected(URGENT.id)).toBe(true);
    expect(result.current.allSelected(WEB.id)).toBe(true);
    expect(result.current.allSelected(API.id)).toBe(true);
  });

  it("Should invalidate each edited and stale bulk root narrowly, refresh workspace list once, and trigger a fresh GET before next single PATCH (#114 R6)", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const scopes = {
      a: { workspaceId: "ws-bulk", sessionId: "sess-a", profile: "default" },
      b: { workspaceId: "ws-bulk", sessionId: "sess-b", profile: "default" },
      c: { workspaceId: "ws-bulk", sessionId: "sess-c", profile: "default" },
      other: { workspaceId: "ws-bulk", sessionId: "sess-other", profile: "default" },
    };

    for (const scope of Object.values(scopes)) {
      client.setQueryData(sessionRootLabelsOptions(scope, LOCAL_COMPUTER_ID).queryKey, {
        root_id: scope.sessionId,
        revision: "r1",
        catalog_revision: "c3",
        label_ids: [],
      } satisfies SessionRootLabelsResponse);
    }

    const invalidateSpy = vi.spyOn(client, "invalidateQueries");
    let rootAGets = 0;
    const rootAPatches: SessionRootLabelsPatchRequest[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = new URL(String(input), "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.pathname === "/api/session-labels" && method === "GET") {
        return jsonResp(CATALOG);
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-c/labels" && method === "PATCH") {
        return jsonResp({ code: "session_label_stale", error: "Stale root C" }, 409);
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-a/labels") {
        if (method === "GET") {
          rootAGets += 1;
          return jsonResp({
            session_id: "sess-a",
            revision: "r2",
            catalog_revision: "c3",
            label_ids: [URGENT.id],
            labels: [URGENT],
          });
        }
        if (method === "PATCH") {
          const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
          rootAPatches.push(body);
          return jsonResp({
            session_id: "sess-a",
            revision: body.expected_revision === "r1" ? "r2" : "r3",
            catalog_revision: "c3",
            label_ids: body.add ?? [],
            labels: [],
          });
        }
      }
      if (url.pathname === "/api/workspaces/ws-bulk/sessions/sess-b/labels" && method === "PATCH") {
        const body = JSON.parse(String(init?.body ?? "{}")) as SessionRootLabelsPatchRequest;
        return jsonResp({
          session_id: "sess-b",
          revision: "r2",
          catalog_revision: "c3",
          label_ids: body.add ?? [],
          labels: [],
        });
      }
      return jsonResp({ error: { message: `unexpected ${method} ${url.pathname}` } }, 404);
    });

    const { result: mutHook } = renderHook(() => useSessionRootLabelsMutation(), {
      wrapper: makeWrapper(client),
    });

    let outcome: Awaited<ReturnType<typeof mutHook.current.patchBulkRoots>> | undefined;
    await act(async () => {
      outcome = await mutHook.current.patchBulkRoots(
        [
          {
            scope: scopes.a,
            title: "Root A",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
          {
            scope: scopes.b,
            title: "Root B",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
          {
            scope: scopes.c,
            title: "Root C",
            body: { expected_revision: "r1", catalog_revision: "c3", add: [URGENT.id] },
          },
        ],
        LOCAL_COMPUTER_ID
      );
    });

    expect(outcome?.succeededIds).toEqual(["sess-a", "sess-b"]);
    expect(outcome?.failures).toHaveLength(1);
    expect(outcome?.failures[0]?.sessionId).toBe("sess-c");

    // Edited roots A & B plus stale root C are invalidated; unrelated root Other stays untouched.
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.a, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.b, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.c, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(true);
    expect(
      client.getQueryState(sessionRootLabelsOptions(scopes.other, LOCAL_COMPUTER_ID).queryKey)
        ?.isInvalidated
    ).toBe(false);

    // Workspace list invalidation ran ONCE for ws-bulk (not repeated per root).
    const keys = sessionKeys.forComputer(LOCAL_COMPUTER_ID);
    const wsListKey = JSON.stringify(keys.workspaceLists("ws-bulk"));
    const wsListInvalidations = invalidateSpy.mock.calls.filter(
      ([filters]) => JSON.stringify(filters?.queryKey) === wsListKey
    );
    expect(wsListInvalidations).toHaveLength(1);

    // Opening a single-root picker on A next triggers a fresh GET (r2) before PATCH sends expected_revision: "r2".
    const staleCardProp = {
      ...primarySessionFixture,
      id: "sess-a",
      workspace_id: "ws-bulk",
      profile_name: "default",
      label_revision: "r1",
      session_labels: [],
    };
    const { result: picker } = renderHook(
      () =>
        useSessionLabelPicker({
          targets: [staleCardProp],
          computerId: LOCAL_COMPUTER_ID,
          profileName: "default",
          onClose: vi.fn(),
        }),
      { wrapper: makeWrapper(client) }
    );

    await waitFor(() => expect(rootAGets).toBe(1));
    await waitFor(() => expect(picker.current.allSelected(URGENT.id)).toBe(true));

    await act(async () => {
      await picker.current.applySingleChange([{ label: WEB, add: true }]);
    });
    expect(rootAPatches.at(-1)).toMatchObject({ expected_revision: "r2", add: [WEB.id] });
  });
});
