import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { companionFollowUpsFixture } from "../../mocks/companion-follow-ups";
import { useCompanionFollowUps } from "../use-companion-follow-ups";

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
}));

const target = { id: "ainst-1", profile_name: "work", follow_ups_enabled: true };
const scope = {
  instance: agentInstanceFixture(target),
  computerId: "cmp_studio",
  readOnly: false,
  archived: false,
};
const path = "/c/cmp_studio/api/agent-instances/ainst-1";
const followUps = path + "/follow-ups";
const due = companionFollowUpsFixture.due.map(item => ({
  ...item,
  due_at: "2000-01-01T00:00:00Z",
}));
const done = { type: "update", id: "overdue", body: { state: "done" } } as const;

function setup(overrides: Partial<typeof scope> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(() => useCompanionFollowUps({ ...scope, ...overrides }), { wrapper });
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Companion follow-up sync", () => {
  it("Should route a source turn through the session permalink", async () => {
    mockJsonResponse({ follow_ups: due });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    result.current.onOpenMessage?.("session-1", { turn: "turn-1", computer: scope.computerId });
    expect(navigate).toHaveBeenCalledWith({
      to: "/session/$id",
      params: { id: "session-1" },
      search: { turn: "turn-1", computer: scope.computerId },
    });
  });

  it("Should write once on the selected computer and refresh the same profile", async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(Response.json({ follow_ups: due }))
      .mockResolvedValueOnce(Response.json({ follow_up: { state: "done" } }));
    mockJsonResponse({ follow_ups: [] });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    await act(async () => {
      const first = result.current.onAction(done);
      expect(await result.current.onAction(done)).toBe(false);
      expect(await first).toBe(true);
    });
    await waitFor(() => expect(result.current.pendingCount).toBe(0));
    await expectFetchRequest({ path: followUps + "?profile=work" });
    await expectFetchRequest({
      callIndex: 1,
      path: followUps + "/overdue?profile=work",
      method: "PATCH",
      body: done.body,
    });
    await expectFetchRequest({ callIndex: 2, path: followUps + "?profile=work" });
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it("Should re-read the winning state after a conflict", async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(Response.json({ follow_ups: due }))
      .mockResolvedValueOnce(Response.json({ error: "Conflict" }, { status: 409 }));
    mockJsonResponse({ follow_ups: [] });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    await act(async () => {
      expect(await result.current.onAction(done)).toBe(false);
    });
    await waitFor(() => expect(result.current.saveFailed).toBe(true));
    expect(result.current.pendingCount).toBe(0);
  });

  it.each([{ readOnly: true }, { archived: true }])(
    "Should block writes for %o",
    async overrides => {
      mockJsonResponse({ follow_ups: [] });
      const { result } = setup(overrides);
      await waitFor(() => expect(result.current.loading).toBe(false));
      expect(await result.current.onAction({ type: "toggle", enabled: false })).toBe(false);
      expect(await result.current.onAction(done)).toBe(false);
      expect(fetch).toHaveBeenCalledTimes(1);
    }
  );
});
