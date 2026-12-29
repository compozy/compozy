import { createComputerCalls } from "@/data/computer-calls";
import { computerHeldActions } from "../needs-you/held-actions";

const json = (body: unknown, init?: { status: number }) => new Response(JSON.stringify(body), init);
const target = {
  computerId: "studio",
  sessionId: "session",
  workspaceId: "workspace",
  requestId: "apr_mail",
};
const approval = {
  approval_id: "apr_mail",
  approval_status: "pending",
  session_id: "session",
  origin: "hosted_tool",
};
const operation = {
  id: "op-mail",
  instance_id: "agent",
  session_id: "session",
  created_at: "2026-12-28T13:00:00Z",
  state: "uncertain",
  tool_id: "mcp__mail__send",
};

describe("Phone decisions", () => {
  it("Should read the pending records and resolve an operation on its computer and instance", async () => {
    const paths: string[] = [];
    const fetchFor = jest.fn((id: string): typeof fetch => async (path, init) => {
      expect(id).toBe("studio");
      paths.push(String(path));
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({ sent: false });
        return json({ ...operation, state: "resolved", sent: false });
      }
      return json(
        String(path).endsWith("approvals") ? { approvals: [approval] } : { operations: [operation] }
      );
    });
    const api = computerHeldActions(createComputerCalls(fetchFor));
    expect(await api.list(target.computerId)).toEqual([{ approval }, { operation }]);
    const answer = await api.resolve(
      { ...target, requestId: operation.id },
      { operation },
      { sent: false }
    );
    expect(answer.operation?.sent).toBe(false);
    expect(paths).toEqual([
      "/api/tools/approvals",
      "/api/agent-instances/@all/operations?state=uncertain",
      "/api/agent-instances/agent/operations/op-mail/resolve",
    ]);
  });
  it("Should send one changed field only and return its validation error", async () => {
    const api = computerHeldActions(
      createComputerCalls(() => async (path, init) => {
        expect(path).toBe("/api/tools/approvals/apr_mail/resolve");
        expect(JSON.parse(String(init?.body))).toEqual({
          decision: "approved",
          edits: { "/to": "bad" },
        });
        return json(
          { error: "approval_edit_not_allowed", fields: { "/to": "approval_edit_not_allowed" } },
          { status: 400 }
        );
      })
    );
    await expect(
      api.resolve(target, { approval }, { decision: "approved", edits: { "/to": "bad" } })
    ).rejects.toMatchObject({ status: 400, field: "/to", code: "approval_edit_not_allowed" });
  });
  it("Should preserve the terminal decision when a conflict has no follow-up read", async () => {
    const terminalApproval = { approval_status: "approved", edited: true, decided_by: "human" };
    const api = computerHeldActions(
      createComputerCalls(
        () => async () => json({ error: "approval_terminal", ...terminalApproval }, { status: 409 })
      )
    );
    await expect(api.resolve(target, { approval }, { decision: "approved" })).rejects.toMatchObject(
      { status: 409, code: "approval_terminal", terminalApproval }
    );
  });

  it("Should reject a notification that names another session", async () => {
    const api = computerHeldActions(createComputerCalls(() => async () => json(approval)));
    await expect(api.read({ ...target, sessionId: "other" })).rejects.toMatchObject({
      status: 404,
    });
  });
});
