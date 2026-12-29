import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { UIProvider } from "@compozy/ui";
import { SessionHeldActions } from "../../components/session-held-actions";
import { heldReceiptOptions } from "../../lib/session-component-query-options";
import { sessionHeldActionsOptions } from "../../lib/query-options";
import { sessionMessageWake } from "../../lib/session-message-wakes";
import { useHeldActionDecision, useHeldActionQueue } from "../use-held-actions";

const scope = {
  computerId: "cmp_studio",
  profile: "work",
  workspaceId: "project",
  sessionId: "session",
};
vi.mock("../use-held-scope", () => ({ useHeldScope: () => scope }));
const relay = vi.hoisted(() =>
  vi.fn(() => ({ asks: [] as { session_id: string; interaction_id: string }[] }))
);
vi.mock("../use-relayed-asks", () => ({
  useRelayedAsks: relay,
}));

const pending = {
  approval_id: "apr_1",
  approval_status: "pending",
  session_id: scope.sessionId,
  origin: "hosted_tool",
  input: { to: "old@example.com" },
};
const decided = {
  ...pending,
  approval_status: "approved",
  execution_status: "completed",
  edited: true,
  input: { to: "new@example.com" },
};
const edit = { decision: "approved", edits: { "/to": "new@example.com" } } as const;
const path = "/c/cmp_studio/api/tools/approvals";
function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { wrapper, client };
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  relay.mockReset();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("held actions in the decision dock", () => {
  it("Should keep the active ID when another client removes it and isolate the next session", async () => {
    const { client, wrapper } = setup();
    mockJsonResponse({ approvals: [pending] });
    const { result } = renderHook(() => useHeldActionQueue(scope), { wrapper });
    await waitFor(() => expect(result.current.id).toBe("apr_1"));
    expect(result.current.announce).toBe(false);
    await expectFetchRequest({ path: path + "?profile=work&session_id=session&state=pending" });
    const next = { ...pending, approval_id: "apr_2" };
    act(() => {
      client.setQueryData(sessionHeldActionsOptions(scope).queryKey, { approvals: [next] });
    });
    await waitFor(() => expect(result.current.pending).toBeUndefined());
    expect(result.current.id).toBe("apr_1");
    expect(result.current.hasNext).toBe(true);
    act(() => result.current.dismiss());
    await waitFor(() => expect(result.current.id).toBe("apr_2"));
    expect(result.current.announce).toBe(true);
    for (const override of [
      { sessionId: "other" },
      { workspaceId: "other" },
      { profile: "other" },
      { computerId: "local" },
    ]) {
      expect(
        client.getQueryData(sessionHeldActionsOptions({ ...scope, ...override }).queryKey)
      ).toBeUndefined();
    }
  });

  it("Should advance three local decisions and reveal a child relay without closing receipts", async () => {
    const { client, wrapper } = setup();
    const requests = [1, 2, 3].map(index => ({
      ...pending,
      approval_id: `apr_${index}`,
      title: `Request ${index}`,
    }));
    const submitted: string[] = [];
    vi.mocked(fetch).mockImplementation(async input => {
      const request = new Request(input);
      const id = new URL(request.url).pathname.split("/approvals/")[1]?.split("/")[0];
      // The list can lag the resolve response. A stale row must never reappear.
      if (!id) return Response.json({ approvals: requests });
      if (request.method === "POST") submitted.push(id);
      return Response.json({
        ...decided,
        approval_id: id,
        execution_status: id === "apr_1" ? "dispatching" : "completed",
      });
    });
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionHeldActions enabled sessionId={scope.sessionId} workspaceId={scope.workspaceId}>
          <span>Child approval</span>
        </SessionHeldActions>
      </UIProvider>,
      { wrapper }
    );
    for (const request of requests) {
      expect(await screen.findByText(request.title)).toBeVisible();
      if (request.approval_id === "apr_3") {
        relay.mockReturnValue({ asks: [{ session_id: "child", interaction_id: "relay" }] });
      }
      fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    }
    expect(await screen.findByText("Child approval")).toBeVisible();
    expect(submitted).toEqual(["apr_1", "apr_2", "apr_3"]);
    for (const id of submitted) {
      expect(client.getQueryData(heldReceiptOptions(scope, id).queryKey)).toMatchObject({
        approval_id: id,
        execution_status: id === "apr_1" ? "dispatching" : "completed",
      });
    }
  });

  it.each([
    { ...pending, approval_status: "denied" },
    { ...decided, execution_status: "dispatching" },
    { ...pending, origin: "provider_request", approval_status: "approved", grant_state: "waiting" },
  ])(
    "Should briefly keep a local $approval_status receipt when the queue is empty",
    async status => {
      vi.useFakeTimers();
      const { wrapper } = setup();
      const dismiss = vi.fn();
      vi.mocked(fetch).mockImplementation(async () => Response.json(status));
      const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, dismiss), {
        wrapper,
      });
      act(() =>
        result.current.decide({
          decision: status.approval_status === "denied" ? "denied" : "approved",
        })
      );
      await act(async () => {
        await vi.advanceTimersByTimeAsync(50);
      });
      expect(result.current.approval).toEqual(status);
      expect(dismiss).not.toHaveBeenCalled();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(2000);
      });
      expect(dismiss).toHaveBeenCalledTimes(1);
    }
  );

  it("Should advance a running action when a child permission arrives later", async () => {
    const { wrapper } = setup();
    const dismiss = vi.fn();
    const running = { ...decided, execution_status: "dispatching" };
    vi.mocked(fetch).mockImplementation(async () => Response.json(running));
    const { result, rerender } = renderHook(
      (hasNext: boolean) => useHeldActionDecision(scope, "apr_1", pending, dismiss, hasNext),
      { initialProps: false, wrapper }
    );
    act(() => result.current.decide(edit));
    await waitFor(() => expect(result.current.approval).toEqual(running));
    expect(dismiss).not.toHaveBeenCalled();
    rerender(true);
    expect(dismiss).toHaveBeenCalledTimes(1);
  });

  it.each(["failed", "uncertain"])(
    "Should keep a %s receipt even with another request waiting",
    async execution_status => {
      vi.useFakeTimers();
      const { wrapper } = setup();
      const dismiss = vi.fn();
      const status = { ...decided, execution_status };
      vi.mocked(fetch).mockImplementation(async () => Response.json(status));
      const { result } = renderHook(
        () => useHeldActionDecision(scope, "apr_1", pending, dismiss, true),
        { wrapper }
      );
      act(() => result.current.decide(edit));
      await act(async () => {
        await vi.advanceTimersByTimeAsync(50);
      });
      expect(result.current.approval).toEqual(status);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(6000);
      });
      expect(dismiss).not.toHaveBeenCalled();
    }
  );

  it("Should keep a local receipt when dispatch fails before the dismissal deadline", async () => {
    vi.useFakeTimers();
    const { wrapper, client } = setup();
    const dismiss = vi.fn();
    const running = { ...decided, execution_status: "dispatching" };
    vi.mocked(fetch).mockImplementation(async () => Response.json(running));
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, dismiss), {
      wrapper,
    });
    act(() => result.current.decide(edit));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(result.current.approval).toEqual(running);
    await act(async () => {
      client.setQueryData(heldReceiptOptions(scope, "apr_1").queryKey, {
        ...running,
        execution_status: "failed",
      });
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(result.current.approval?.execution_status).toBe("failed");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6000);
    });
    expect(dismiss).not.toHaveBeenCalled();
  });

  it("Should cancel automatic dismissal if the other device reports an uncertain result", async () => {
    vi.useFakeTimers();
    const { wrapper, client } = setup();
    const dismiss = vi.fn();
    vi.mocked(fetch).mockImplementation(async () => Response.json(decided));
    const { result } = renderHook(
      () => useHeldActionDecision(scope, "apr_1", undefined, dismiss, true),
      { wrapper }
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(result.current.decidedElsewhere).toBe(true);
    await act(async () => {
      client.setQueryData(heldReceiptOptions(scope, "apr_1").queryKey, {
        ...decided,
        execution_status: "uncertain",
      });
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(result.current.approval?.execution_status).toBe("uncertain");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6000);
    });
    expect(dismiss).not.toHaveBeenCalled();
  });

  it("Should read the final decision after another client removes the request during an edit", async () => {
    const { wrapper } = setup();
    const dismiss = vi.fn();
    const { result, rerender } = renderHook(
      (visible: boolean) =>
        useHeldActionDecision(scope, "apr_1", visible ? pending : undefined, dismiss),
      { initialProps: true, wrapper }
    );
    mockJsonResponse(decided);
    rerender(false);
    await waitFor(() => expect(result.current.decidedElsewhere).toBe(true));
    expect(result.current.approval).toEqual(decided);
    expect(fetch).toHaveBeenCalledTimes(1);
    await expectFetchRequest({ path: path + "/apr_1?profile=work" });
  });

  it("Should submit one version once and replace a dispatching answer with its result", async () => {
    const { wrapper } = setup();
    vi.mocked(fetch).mockResolvedValueOnce(
      Response.json({ ...decided, execution_status: "dispatching" })
    );
    mockJsonResponse(decided);
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, vi.fn()), {
      wrapper,
    });
    act(() => {
      result.current.decide(edit);
      result.current.decide(edit);
    });
    await waitFor(() => expect(result.current.approval).toEqual(decided));
    expect(result.current.decidedElsewhere).toBe(false);
    expect(fetch).toHaveBeenCalledTimes(2);
    await expectFetchRequest({
      method: "POST",
      path: path + "/apr_1/resolve?profile=work",
      body: edit,
    });
    await expectFetchRequest({ callIndex: 1, path: path + "/apr_1?profile=work" });
  });

  it("Should keep an invalid edit open and remove its fields when another decision wins", async () => {
    const { wrapper } = setup();
    mockJsonResponse(
      { error: "approval_edit_not_allowed", fields: { "/to": "approval_edit_not_allowed" } },
      { status: 400 }
    );
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, vi.fn()), {
      wrapper,
    });
    act(() => result.current.decide(edit));
    await waitFor(() =>
      expect(result.current.fieldErrors).toEqual({ "/to": "approval_edit_not_allowed" })
    );
    expect(result.current.approval).toEqual(pending);
    vi.mocked(fetch).mockResolvedValueOnce(
      Response.json(
        { error: "approval_terminal", approval_status: "approved", edited: true },
        { status: 409 }
      )
    );
    mockJsonResponse(decided);
    const deny = { decision: "denied", note: "Use a different address" } as const;
    act(() => result.current.decide(deny));
    await waitFor(() => expect(result.current.approval).toEqual(decided));
    expect(result.current.decidedElsewhere).toBe(true);
    expect(result.current.fieldErrors).toBeUndefined();
    await expectFetchRequest({
      method: "POST",
      callIndex: 1,
      path: path + "/apr_1/resolve?profile=work",
      body: deny,
    });
  });

  it("Should show a policy change as a failed action and never offer a second decision", async () => {
    const { wrapper } = setup();
    const failure = { error: "approval_no_longer_valid", approval_status: "approved" };
    vi.mocked(fetch).mockResolvedValueOnce(Response.json(failure, { status: 409 }));
    mockJsonResponse(failure, { status: 409 });
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, vi.fn()), {
      wrapper,
    });
    act(() => result.current.decide(edit));
    await waitFor(() => expect(result.current.receipt.isSuccess).toBe(true));
    expect(result.current.approval).toMatchObject({
      execution_status: "failed",
      error: { code: failure.error },
    });
    expect(result.current.decidedElsewhere).toBe(false);
    act(() => result.current.decide(edit));
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("Should identify a result turn by its synthetic wake, never by its text", () => {
    const synthetic = { kind: "approval_result", wake_event_id: "apr_1" };
    expect(sessionMessageWake({ custom: { synthetic } }, "en")).toEqual({
      kind: "approval",
      approvalId: "apr_1",
    });
    expect(sessionMessageWake({ message_id: "approval:apr_1" }, "en")).toBeNull();
  });
});
