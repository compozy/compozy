import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { UIProvider } from "@compozy/ui";
import { createDeferred } from "@/test/event-recorder";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import { heldMail } from "../../mocks/held-actions";
import { useCompanionNeeds } from "../use-companion-needs";
import { CompanionHeldDecision } from "../../components/always-on/companion/companion-held-decision";
import { companionNeedsOptions } from "../../lib/companion-needs-query-options";
import { SessionHeldActions } from "../../components/session-held-actions";
import { heldReceiptOptions } from "../../lib/session-component-query-options";
import { sessionHeldActionsOptions } from "../../lib/query-options";
import {
  sessionComposerFocusStore,
  withoutSessionComposerFocus,
} from "../../lib/session-composer-focus";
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
  withoutSessionComposerFocus(() => undefined);
  relay.mockReset();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const ref = { id: "ainst-test", profile_name: scope.profile, computerId: scope.computerId };
const agent = agentInstanceFixture({ id: ref.id, profile_name: ref.profile_name });

function CompanionRequests({ workspaceId = scope.workspaceId }: { workspaceId?: string }) {
  const needs = useCompanionNeeds(
    {
      session: { id: scope.sessionId, workspace_id: workspaceId, effective_permissions: "auto" },
      instance: agent,
      computerId: scope.computerId,
      readOnly: false,
      archived: false,
    },
    []
  );
  return (
    <>
      {needs.held.map(row => (
        <CompanionHeldDecision key={row.approval_id} approval={row} needs={needs} />
      ))}
    </>
  );
}

describe("held actions in the decision dock", () => {
  it("Should keep a companion edit until the final read and retain the failure until dismissal", async () => {
    const { client, wrapper } = setup();
    const row = { ...heldMail, instance_id: ref.id, workspace_id: scope.workspaceId };
    const receipt = createDeferred<Response>();
    vi.mocked(fetch).mockImplementation(async input => {
      const url = new URL(new Request(input).url);
      if (url.pathname.endsWith("/approvals")) return Response.json({ approvals: [row] });
      if (url.pathname.endsWith("/" + row.approval_id)) return receipt.promise;
      return Response.json({ items: [], kinds: [] });
    });
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <CompanionRequests />
      </UIProvider>,
      { wrapper }
    );
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const to = screen.getByRole("textbox", { name: "To" });
    fireEvent.change(to, { target: { value: "new@example.org" } });
    const key = companionNeedsOptions(ref).held.queryKey;
    act(() => {
      client.setQueryData(key, []);
    });
    await waitFor(() => expect(to).toBeDisabled());
    expect(to).toHaveValue("new@example.org");
    receipt.resolve(
      Response.json(
        { error: "approval_no_longer_valid", approval_status: "approved" },
        { status: 409 }
      )
    );
    expect(await screen.findByText("A rule changed. This action did not run.")).toBeVisible();
    act(() => {
      client.setQueryData(key, []);
    });
    expect(screen.getByText(row.title)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByText(row.title)).toBeNull();
  });

  it.each([
    { workspaceId: "", expected: "@user", target: undefined },
    { workspaceId: scope.workspaceId, expected: scope.workspaceId, target: "another-project" },
  ])(
    "Should use the session workspace $expected for the companion receipt",
    async ({ workspaceId, expected, target }) => {
      const { client, wrapper } = setup();
      const row = {
        ...heldMail,
        instance_id: ref.id,
        workspace_id: target,
        session_id: scope.sessionId,
      };
      vi.mocked(fetch).mockImplementation(async input => {
        const url = new URL(new Request(input).url);
        if (url.pathname.endsWith("/approvals")) return Response.json({ approvals: [row] });
        return Response.json({ items: [], kinds: [] });
      });
      render(
        <UIProvider reducedMotion="never" skipAnimations>
          <CompanionRequests workspaceId={workspaceId} />
        </UIProvider>,
        { wrapper }
      );
      expect(await screen.findByRole("button", { name: "Approve" })).toBeEnabled();
      const key = heldReceiptOptions({ ...scope, workspaceId: expected }, row.approval_id).queryKey;
      act(() => {
        client.setQueryData(key, {
          ...row,
          approval_status: "approved",
          execution_status: "failed",
        });
      });
      expect(await screen.findByRole("button", { name: "Close" })).toBeVisible();
      expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    }
  );

  it.each([scope.workspaceId, "@user"])(
    "Should share a local decision across both observers and invalidate the companion list for %s",
    async workspaceId => {
      const { client, wrapper } = setup();
      const key = companionNeedsOptions(ref).held.queryKey;
      const row = { ...pending, instance_id: ref.id };
      client.setQueryData(key, [row]);
      vi.mocked(fetch).mockImplementation(async () => Response.json(decided));
      const queue = sessionHeldActionsOptions(scope).queryKey;
      const other = { ...scope, profile: "other" };
      const unrelated = heldReceiptOptions(other, "apr_1").queryKey;
      const otherQueue = sessionHeldActionsOptions(other).queryKey;
      client.setQueryData(queue, { approvals: [row] });
      client.setQueryData(otherQueue, { approvals: [row] });
      client.setQueryData(unrelated, row);
      const next = vi.fn();
      const { result } = renderHook(
        () => ({
          dock: useHeldActionDecision(scope, "apr_1", row, next, true),
          companion: useHeldActionDecision({ ...scope, workspaceId }, "apr_1", row, vi.fn()),
        }),
        { wrapper }
      );
      act(() => {
        result.current.companion.decide(edit);
        result.current.dock.decide({ decision: "denied" });
      });
      await waitFor(() => expect(next).toHaveBeenCalledTimes(1));
      expect(result.current.dock.decidedElsewhere).toBe(false);
      expect(
        vi
          .mocked(fetch)
          .mock.calls.filter(
            ([input, init]) => (input instanceof Request ? input.method : init?.method) === "POST"
          )
      ).toHaveLength(1);
      expect(client.getQueryState(key)?.isInvalidated).toBe(true);
      expect(client.getQueryState(queue)?.isInvalidated).toBe(true);
      expect(client.getQueryState(otherQueue)?.isInvalidated).toBe(false);
      expect(client.getQueryData(unrelated)).toEqual(row);
    }
  );

  it("Should recognize a local decision after a lost POST response", async () => {
    const { client, wrapper } = setup();
    vi.mocked(fetch).mockRejectedValueOnce(new Error("lost reply"));
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", pending, vi.fn()), {
      wrapper,
    });
    act(() => result.current.decide(edit));
    await waitFor(() => expect(result.current.error).toBeDefined());
    act(() => {
      client.setQueryData(heldReceiptOptions(scope, "apr_1").queryKey, decided);
    });
    await waitFor(() => expect(result.current.approval).toEqual(decided));
    expect(result.current.decidedElsewhere).toBe(false);
  });

  it("Should include a child permission and return to an open edit", async () => {
    const { wrapper } = setup();
    relay.mockReturnValue({ asks: [{ session_id: "child", interaction_id: "relay" }] });
    mockJsonResponse({ approvals: [{ ...heldMail, session_id: scope.sessionId }] });
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionHeldActions enabled sessionId={scope.sessionId} workspaceId={scope.workspaceId}>
          <span>Child approval</span>
        </SessionHeldActions>
      </UIProvider>,
      { wrapper }
    );
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect(screen.getByText("1/2")).toBeVisible();
    fireEvent.change(screen.getByRole("textbox", { name: "To" }), {
      target: { value: "new@example.org" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Child session requests (1)" }));
    expect(screen.getByText("Child approval")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Back to this action" }));
    expect(screen.getByRole("textbox", { name: "To" })).toHaveValue("new@example.org");
  });

  it.each([true, false])(
    "Should return focus to the composer only when the final dock owned it (%s)",
    async inside => {
      const { wrapper } = setup();
      vi.mocked(fetch).mockImplementation(async input => {
        const url = new URL(new Request(input).url);
        if (url.pathname.endsWith("/approvals")) return Response.json({ approvals: [pending] });
        return Response.json({ ...decided, execution_status: "failed" });
      });
      render(
        <UIProvider reducedMotion="never" skipAnimations>
          <button type="button">Outside</button>
          <SessionHeldActions enabled sessionId={scope.sessionId} workspaceId={scope.workspaceId}>
            {null}
          </SessionHeldActions>
        </UIProvider>,
        { wrapper }
      );
      const approve = await screen.findByRole("button", { name: "Approve" });
      approve.focus();
      fireEvent.click(approve);
      const close = await screen.findByRole("button", { name: "Close" });
      const outside = screen.getByRole("button", { name: "Outside" });
      if (inside) close.focus();
      else outside.focus();
      fireEvent.click(close);
      expect(sessionComposerFocusStore.getSnapshot().context.request?.sessionId).toBe(
        inside ? scope.sessionId : undefined
      );
      if (!inside) expect(outside).toHaveFocus();
    }
  );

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
      const approve = screen.getByRole("button", { name: "Approve" });
      if (request.approval_id === "apr_1") approve.focus();
      if (request.approval_id === "apr_2") {
        expect(document.activeElement).not.toBe(document.body);
        expect(document.activeElement).toContainElement(approve);
      }
      fireEvent.click(approve);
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
    const row = { ...pending, title: heldMail.title, tool_id: heldMail.tool_id };
    const { result } = renderHook(() => useHeldActionDecision(scope, "apr_1", row, vi.fn()), {
      wrapper,
    });
    act(() => result.current.decide(edit));
    await waitFor(() => expect(result.current.receipt.isSuccess).toBe(true));
    expect(result.current.approval).toMatchObject({
      execution_status: "failed",
      error: { code: failure.error },
      title: row.title,
      tool_id: row.tool_id,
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
