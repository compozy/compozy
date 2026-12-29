import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { SessionHeldActions } from "../../components/session-held-actions";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { sessionKeys } from "../../lib/query-keys";
import { uncertainOperationsOptions } from "../../lib/uncertain-operations";
import { uncertainMail } from "../../mocks/companion-uncertain";
import { useCompanionUncertain } from "../use-companion-uncertain";

const owner = {
  computerId: "cmp_office",
  instanceId: uncertainMail.instance_id,
  profile: "office",
};
const scope = {
  instance: agentInstanceFixture({ id: owner.instanceId, profile_name: owner.profile }),
  computerId: owner.computerId,
  archived: false,
  readOnly: false,
};
const path = "/c/cmp_office/api/agent-instances/ainst-1/operations";

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { client, wrapper };
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Unknown delivery results", () => {
  it("Should scope the shared queue to the computer, profile and instance and refresh the approval after a decision", async () => {
    const { client, wrapper } = setup();
    const linked = sessionKeys
      .forComputer(owner.computerId)
      .componentApproval("project", "rotated", owner.profile, uncertainMail.approval_id);
    client.setQueryData(linked, { approval_status: "approved", execution_status: "uncertain" });
    mockJsonResponse({
      operations: [
        uncertainMail,
        uncertainMail,
        { ...uncertainMail, id: "foreign", instance_id: "other" },
      ],
    });
    const { result } = renderHook(() => useCompanionUncertain(scope), { wrapper });
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    expect(result.current.items).toEqual([uncertainMail]);
    await expectFetchRequest({ path: path + "?profile=office&state=uncertain" });
    for (const change of [{ computerId: "local" }, { profile: "other" }, { instanceId: "other" }]) {
      expect(
        client.getQueryData(uncertainOperationsOptions({ ...owner, ...change }).queryKey)
      ).toBeUndefined();
    }
    vi.mocked(fetch).mockResolvedValueOnce(
      Response.json({ ...uncertainMail, state: "resolved", sent: false })
    );
    mockJsonResponse({ operations: [] });
    act(() => {
      result.current.onResolve?.(uncertainMail, false);
      result.current.onResolve?.(uncertainMail, true);
    });
    await waitFor(() => expect(result.current.pendingCount).toBe(0));
    await expectFetchRequest({
      method: "POST",
      path: path + "/op-mail/resolve?profile=office",
      body: { sent: false },
      callIndex: 1,
    });
    expect(
      vi
        .mocked(fetch)
        .mock.calls.filter(([request]) => request instanceof Request && request.method === "POST")
    ).toHaveLength(1);
    expect(client.getQueryState(linked)?.isInvalidated).toBe(true);
  });

  it("Should close an action another device already resolved", async () => {
    const { wrapper } = setup();
    mockJsonResponse({ operations: [uncertainMail] });
    const { result } = renderHook(() => useCompanionUncertain(scope), { wrapper });
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    vi.mocked(fetch).mockResolvedValueOnce(
      Response.json({ code: "operation_not_uncertain", error: "resolved" }, { status: 409 })
    );
    mockJsonResponse({ operations: [] });
    act(() => result.current.onResolve?.(uncertainMail, true));
    await waitFor(() => expect(result.current.pendingCount).toBe(0));
  });

  it("Should offer the matching action in the requesting session even without an approval", async () => {
    const { wrapper } = setup();
    const sent = vi.fn();
    const operation = { ...uncertainMail, approval_id: undefined };
    vi.mocked(fetch).mockImplementation(async request => {
      if (!(request instanceof Request)) throw new Error("Expected a Request");
      const url = new URL(request.url);
      if (url.pathname === "/api/tools/approvals") return Response.json({ approvals: [] });
      if (request.method === "POST") {
        sent(url.pathname, await request.json());
        return Response.json({ ...operation, state: "resolved", sent: true });
      }
      return Response.json({
        operations: sent.mock.calls.length
          ? []
          : [{ ...operation, id: "other", session_id: "other", target: "not here" }, operation],
      });
    });
    render(
      <SessionRuntimeRenderProvider
        sessionId={operation.session_id}
        sessionInstanceId={operation.instance_id}
        sessionProfileName="office"
        workspaceId="project"
      >
        <SessionHeldActions sessionId={operation.session_id} workspaceId="project" enabled>
          {null}
        </SessionHeldActions>
      </SessionRuntimeRenderProvider>,
      { wrapper }
    );
    expect(await screen.findByText(operation.target)).toBeVisible();
    expect(screen.queryByText("not here")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "It was sent" }));
    await waitFor(() =>
      expect(sent).toHaveBeenCalledWith("/api/agent-instances/ainst-1/operations/op-mail/resolve", {
        sent: true,
      })
    );
    await waitFor(() =>
      expect(screen.queryByTestId("uncertain-action-dock")).not.toBeInTheDocument()
    );
  });
});
