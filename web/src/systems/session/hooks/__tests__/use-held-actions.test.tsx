import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { sessionHeldActionsOptions } from "../../lib/query-options";
import { sessionMessageWake } from "../../lib/session-message-wakes";
import { useHeldActionDecision, useHeldActionQueue } from "../use-held-actions";

const scope = {
  computerId: "cmp_studio",
  profile: "work",
  workspaceId: "project",
  sessionId: "session",
};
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
