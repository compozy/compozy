import type { CompozyPermissionData } from "@compozy/client-core";
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { SessionToolGroupRow } from "@/components/assistant-ui/session-tool-group-row";
import {
  deriveSessionRows,
  type SessionTimelinePart,
} from "@/components/assistant-ui/session-timeline.logic";
import { workspacesListOptions } from "@/systems/workspace";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks";

import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import type { SessionInteractionRecord } from "../../types";
import { approvedMail, heldCommand, heldMail, heldTool } from "../../mocks/held-actions";
import { HeldActionDock } from "../held-action-dock";
import { PermissionDataPart } from "../permission-data-part";

const basePermissionData: CompozyPermissionData = {
  type: "permission",
  session_id: "sess-001",
  turn_id: "turn-001",
  request_id: "req-123",
  title: "Bash",
  action: "execute",
  resource: "rm -rf /tmp/test",
  raw: { tool_input: { command: "rm -rf /tmp/test" } },
};

const terminalExecData: CompozyPermissionData = {
  ...basePermissionData,
  title: "compozy__terminal_exec",
  raw: {
    tool_id: "compozy__terminal_exec",
    tool_input: {
      command: "rm",
      args: ["-rf", "/var/lib/atlas/journal-backups"],
      cwd: "~/dev/atlas-api",
      risk: "ordinary",
    },
  },
};

/** The daemon's resolved interaction row — the only evidence of who decided. */
function resolvedRow(
  resolvedBy: string,
  overrides: Partial<SessionInteractionRecord> = {}
): SessionInteractionRecord {
  return {
    session_id: "sess-1",
    interaction_id: "int-123",
    kind: "permission",
    provider_request_id: "req-123",
    turn_id: "turn-001",
    status: "resolved",
    created_at: "2026-09-05T10:00:00Z",
    resolved_at: "2026-09-05T10:02:00Z",
    resolution: "reject-once",
    resolved_by: resolvedBy,
    ...overrides,
  };
}

function renderWithResolvedRow(data: CompozyPermissionData, row: SessionInteractionRecord) {
  return render(
    <SessionRuntimeRenderProvider
      resolvedInteractions={new Map([[row.provider_request_id, row]])}
      sessionId="sess-001"
      workspaceId="ws_alpha"
    >
      <PermissionDataPart data={data} />
    </SessionRuntimeRenderProvider>
  );
}

describe("PermissionDataPart", () => {
  it("Should render nothing for a pending generic permission — the composer dock owns the ask", () => {
    const { container } = render(<PermissionDataPart data={basePermissionData} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("Should leave a waiting line for a pending terminal ask", () => {
    render(
      <PermissionDataPart
        data={{
          ...basePermissionData,
          title: "compozy__terminal_exec",
          timestamp: "2026-08-25T12:00:00Z",
          raw: {
            tool_id: "compozy__terminal_exec",
            tool_input: {
              command: "bun",
              args: ["add", "@xterm/xterm"],
              cwd: "~/dev/atlas-api",
              risk: "ordinary",
            },
          },
        }}
      />
    );

    const waiting = screen.getByTestId("permission-waiting-line");
    expect(waiting).toHaveAttribute("role", "status");
    // Waiting on the operator is needs-you (attention), never the warning amber.
    expect(waiting.querySelector('[data-slot="state-glyph"]')).toHaveAttribute(
      "data-state",
      "attention"
    );
    expect(waiting).toHaveTextContent("Waiting for your approval to run");
    expect(waiting).toHaveTextContent("bun add @xterm/xterm");
    expect(waiting.querySelector("time")).toHaveAttribute("dateTime", "2026-08-25T12:00:00Z");
  });

  it("Should leave an allowed receipt with scope and mono subject", () => {
    render(<PermissionDataPart data={{ ...basePermissionData, decision: "allow-once" }} />);

    const receipt = screen.getByTestId("permission-allowed-receipt");
    expect(receipt).toHaveAttribute("data-tone", "allowed");
    expect(receipt).toHaveAttribute("data-decision", "allow-once");
    expect(receipt).toHaveTextContent("Allowed Bash once — rm -rf /tmp/test");
  });

  it.each([
    ["allow-once", "Allowed work in {place} once — git status"],
    ["allow-session", "Allowed work in {place} for this session — git status"],
    ["reject-always", "Not allowed · work in {place} for this session — git status"],
    ["canceled", "work in {place} — git status"],
  ])("Should name the place and the action of a reach question settled by %s", (decision, text) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(workspacesListOptions().queryKey, [primaryWorkspaceFixture]);
    render(
      <QueryClientProvider client={client}>
        <PermissionDataPart
          data={{
            ...basePermissionData,
            title: `coder wants to work in ${primaryWorkspaceFixture.id}`,
            raw: {
              tool_id: "compozy__terminal_exec",
              options: [
                { decision: "allow-once" },
                { decision: "allow-session" },
                { decision: "reject-always" },
              ],
              tool_input: {
                agent: "coder",
                place: primaryWorkspaceFixture.id,
                target_workspace_id: primaryWorkspaceFixture.id,
                action: { command: "git", args: ["status"] },
              },
            },
            decision,
          }}
        />
      </QueryClientProvider>
    );

    expect(
      screen.getByTestId(/^permission-(allowed-receipt|rejected-notice|expired-receipt)$/)
    ).toHaveTextContent(text.replace("{place}", primaryWorkspaceFixture.name));
  });

  it("Should phrase an allow-always receipt as a project-and-agent grant", () => {
    render(<PermissionDataPart data={{ ...basePermissionData, decision: "allow-always" }} />);

    expect(screen.getByTestId("permission-allowed-receipt")).toHaveTextContent(
      "Allowed Bash for this project and this agent"
    );
  });

  it("Should leave a rejected receipt in the board's plain register once the daemon says you answered", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-once" },
      resolvedRow("operator")
    );

    const receipt = screen.getByTestId("permission-rejected-notice");
    expect(receipt).toHaveAttribute("data-tone", "rejected");
    expect(receipt).toHaveAttribute("data-actor", "you");
    expect(receipt).toHaveTextContent("Not allowed by you · Bash — rm -rf /tmp/test");
  });

  it("Should name a repeat refusal as a repeat, not as your answer, even when the earlier row was yours", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-once", resolved_by: "repeat_denied" },
      resolvedRow("operator")
    );

    const receipt = screen.getByTestId("permission-rejected-notice");
    expect(receipt).toHaveAttribute("data-actor", "repeat");
    expect(receipt).toHaveTextContent("Not allowed again: the same request was already refused");
    expect(receipt).not.toHaveTextContent("by you");
  });

  it("Should say a timed-out refusal timed out, from the decision's own actor", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-once", resolved_by: "timeout" },
      resolvedRow("operator")
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Timed out before anyone answered"
    );
  });

  it("Should phrase a reject-always receipt as a project-and-agent refusal", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-always" },
      resolvedRow("operator:control", { resolution: "reject-always" })
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Not allowed by you · Bash for this project and this agent — rm -rf /tmp/test"
    );
  });

  it("Should say a refused terminal command did not run", () => {
    renderWithResolvedRow(
      { ...terminalExecData, decision: "reject-once" },
      resolvedRow("operator")
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Not allowed by you · rm -rf /var/lib/atlas/journal-backups did not run"
    );
  });

  it("Should not blame you for a refusal the daemon never attributed", () => {
    render(<PermissionDataPart data={{ ...terminalExecData, decision: "reject-once" }} />);

    const receipt = screen.getByTestId("permission-rejected-notice");
    expect(receipt).toHaveAttribute("data-actor", "unknown");
    expect(receipt).toHaveTextContent(
      "Not allowed · rm -rf /var/lib/atlas/journal-backups did not run"
    );
    expect(receipt).not.toHaveTextContent("by you");
  });

  it("Should keep a refusal neutral when the row names an actor the Web does not know", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-always" },
      resolvedRow("bridge:acme", { resolution: "reject-always" })
    );

    const receipt = screen.getByTestId("permission-rejected-notice");
    expect(receipt).toHaveAttribute("data-actor", "unknown");
    expect(receipt).toHaveTextContent(
      "Not allowed · Bash for this project and this agent — rm -rf /tmp/test"
    );
  });

  it("Should attribute a timed-out ask to the timeout, never to you or the provider", () => {
    renderWithResolvedRow({ ...terminalExecData, decision: "reject-once" }, resolvedRow("timeout"));

    const receipt = screen.getByTestId("permission-rejected-notice");
    expect(receipt).toHaveAttribute("data-tone", "rejected");
    expect(receipt).toHaveAttribute("data-decision", "reject-once");
    expect(receipt).toHaveAttribute("data-actor", "timeout");
    expect(receipt).toHaveTextContent(
      "Timed out before anyone answered · rm -rf /var/lib/atlas/journal-backups did not run"
    );
    expect(receipt).not.toHaveTextContent(/by you|provider/);
  });

  it("Should name the timeout on a generic tool with its subject", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-once" },
      resolvedRow("timeout")
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Timed out before anyone answered · Bash — rm -rf /tmp/test"
    );
  });

  it("Should name the runtime, not you, when the row says the provider decided", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "allow-once" },
      resolvedRow("provider", { resolution: "allow-once" })
    );

    const allowed = screen.getByTestId("permission-allowed-receipt");
    expect(allowed).toHaveAttribute("data-actor", "runtime");
    expect(allowed).toHaveTextContent("Allowed by the runtime · Bash once — rm -rf /tmp/test");
    expect(allowed).not.toHaveTextContent(/asking|by you/);
  });

  it("Should attribute a provider-gated refusal to the runtime without claiming a question was shown", () => {
    renderWithResolvedRow(
      { ...terminalExecData, decision: "reject-once" },
      resolvedRow("provider")
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Not allowed by the runtime · rm -rf /var/lib/atlas/journal-backups did not run"
    );
  });

  it("Should credit another agent's native approval without claiming it was you", () => {
    renderWithResolvedRow(
      { ...terminalExecData, decision: "allow-always" },
      resolvedRow("agent_session:sess-reviewer", { resolution: "allow-always" })
    );

    const allowed = screen.getByTestId("permission-allowed-receipt");
    expect(allowed).toHaveAttribute("data-actor", "agent");
    expect(allowed).toHaveTextContent(
      "Allowed by another agent · rm -rf /var/lib/atlas/journal-backups for this project and this agent"
    );
  });

  const remoteReviewer = {
    kind: "computer",
    agent_name: "reviewer",
    computer_id: "cmp_studio",
    computer_name: "Studio",
    session_id: "sess-reviewer",
  };

  it("Should name the agent and the computer that allowed", () => {
    renderWithResolvedRow(
      { ...terminalExecData, decision: "allow-always" },
      resolvedRow("agent_session:cmp:cmp_studio/sess-reviewer", {
        resolution: "allow-always",
        resolver: remoteReviewer,
      })
    );

    expect(screen.getByTestId("permission-allowed-receipt")).toHaveTextContent(
      "Allowed by reviewer on Studio · rm -rf /var/lib/atlas/journal-backups for this project and this agent"
    );
  });

  it("Should name the agent of the event when the interaction row is absent", () => {
    render(
      <PermissionDataPart
        data={{
          ...terminalExecData,
          decision: "reject-once",
          resolved_by: "agent_session:cmp:cmp_studio/sess-reviewer",
          resolver: remoteReviewer,
        }}
      />
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveTextContent(
      "Not allowed by reviewer on Studio · rm -rf /var/lib/atlas/journal-backups did not run"
    );
  });

  it("Should not name an agent that this reader cannot access", () => {
    renderWithResolvedRow(
      { ...terminalExecData, decision: "allow-once" },
      resolvedRow("agent_session:sess-reviewer", {
        resolution: "allow-once",
        resolver: { hidden: true },
      })
    );

    expect(screen.getByTestId("permission-allowed-receipt")).toHaveTextContent(
      "Allowed by another agent"
    );
  });

  it("Should keep an allow by you in the board's bare shape", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "allow-once" },
      resolvedRow("operator", { resolution: "allow-once" })
    );

    const allowed = screen.getByTestId("permission-allowed-receipt");
    expect(allowed).toHaveAttribute("data-actor", "you");
    expect(allowed).toHaveTextContent("Allowed Bash once — rm -rf /tmp/test");
  });

  it("Should ignore a row that is not a resolved decision when attributing", () => {
    renderWithResolvedRow(
      { ...basePermissionData, decision: "reject-once" },
      resolvedRow("operator", { status: "canceled", resolution: "operator-cleared" })
    );

    expect(screen.getByTestId("permission-rejected-notice")).toHaveAttribute(
      "data-actor",
      "unknown"
    );
  });

  it("Should phrase a remembered terminal allow as a project-and-agent grant", () => {
    render(
      <PermissionDataPart
        data={{
          ...basePermissionData,
          decision: "allow-always",
          title: "compozy__terminal_exec",
          raw: {
            tool_id: "compozy__terminal_exec",
            tool_input: {
              command: "bun",
              args: ["add", "@xterm/xterm"],
              cwd: "~/dev/atlas-api",
              risk: "ordinary",
            },
          },
        }}
      />
    );

    expect(screen.getByTestId("permission-allowed-receipt")).toHaveTextContent(
      "Allowed bun add @xterm/xterm for this project and this agent"
    );
  });

  it("Should fall back to the resource when the input carries no command", () => {
    render(
      <PermissionDataPart
        data={{
          ...basePermissionData,
          decision: "allow-once",
          resource: "/workspace/notes.md",
          raw: { tool_input: {} },
        }}
      />
    );

    expect(screen.getByTestId("permission-allowed-receipt")).toHaveTextContent(
      "Allowed Bash once — /workspace/notes.md"
    );
  });
});

// Invariant: a grouped allowed receipt renders with its tool once the group opens (#1155).
describe("allowed receipt inside a work group", () => {
  const tool = (index: number): SessionTimelinePart => ({
    kind: "tool",
    id: `tool-${index}`,
    toolCallId: `call-${index}`,
    toolName: "Read",
    args: { file_path: `/tmp/${index}.ts` },
    result: { content: "ok" },
    status: "settled",
    turnId: "turn-001",
  });
  const allowed: SessionTimelinePart = {
    kind: "data",
    id: "permission",
    partIndex: 7,
    name: "data-compozy-permission",
    data: { ...basePermissionData, tool_call_id: "call-1", decision: "allow-once" },
    turnId: "turn-001",
  };

  function renderGroup(expanded: boolean) {
    const [row] = deriveSessionRows([allowed, tool(1), tool(2)], {
      expandedWorkGroupIds: expanded ? new Set(["work:turn-001:call-1"]) : undefined,
    });
    if (row?.kind !== "work") throw new Error("expected a work row");
    render(<SessionToolGroupRow row={row} turnFailed={false} onToggle={() => undefined} />);
  }

  it("Should stay out of the collapsed summary", () => {
    renderGroup(false);

    expect(screen.queryByTestId("permission-allowed-receipt")).toBeNull();
  });

  it("Should disclose an independent policy receipt in the turn audit", () => {
    const receipt = {
      ...allowed,
      data: {
        ...terminalExecData,
        request_id: "35",
        tool_call_id: "35",
        resolved_by: "policy",
        decision: "allow-once",
      },
    };
    const [row] = deriveSessionRows([tool(1), receipt, tool(2)]);
    if (row?.kind !== "work") throw new Error("expected a work row");
    const { rerender } = render(
      <SessionToolGroupRow row={row} turnFailed={false} onToggle={() => undefined} />
    );
    expect(screen.queryByTestId("permission-allowed-receipt")).toBeNull();
    rerender(
      <SessionToolGroupRow
        row={{ ...row, expanded: true }}
        turnFailed={false}
        onToggle={() => undefined}
      />
    );
    expect(screen.queryByTestId("permission-allowed-receipt")).toBeNull();
    fireEvent.click(within(screen.getByTestId("turn-permissions-audit")).getByRole("button"));
    const line = screen.getByTestId("permission-allowed-receipt");
    expect(line).toHaveTextContent("Allowed by the permission level");
    expect(line.closest("[data-part-index]")).toHaveAttribute("data-part-index", "7");
    const steps = document.querySelectorAll(".session-rail-step");
    expect(steps).toHaveLength(4);
    expect(steps[3]).toContainElement(line);
  });

  it("shows a matched automatic grant only inside its tool inspector", () => {
    const grant = {
      ...allowed,
      data: {
        ...basePermissionData,
        decision: "allow-once",
        provider_tool_call_id: "call-1",
        resolved_by: "rule",
      },
    };
    const [row] = deriveSessionRows([grant, tool(1), tool(2)]);
    if (row?.kind !== "work") throw new Error("expected work");
    render(
      <SessionToolGroupRow
        row={{ ...row, expanded: true }}
        turnFailed={false}
        onToggle={() => undefined}
      />
    );
    expect(screen.queryByTestId("permission-allowed-receipt")).toBeNull();
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]')!);
    expect(screen.getByTestId("tool-call-permission")).toContainElement(
      screen.getByTestId("permission-allowed-receipt")
    );
    expect(screen.getByTestId("permission-allowed-receipt")).not.toHaveTextContent(
      basePermissionData.resource!
    );
  });

  it("keeps failed internal reads on the group rail and discloses successful setup reads", () => {
    const read = tool(1);
    if (read.kind !== "tool") throw new Error("expected tool");
    const [row] = deriveSessionRows([
      { ...read, toolCategory: "read", toolVisibility: "internal", toolOutcome: "completed" },
      {
        ...read,
        id: "failed-read",
        toolCallId: "failed",
        toolCategory: "read",
        toolVisibility: "internal",
        toolOutcome: "failed",
      },
      tool(2),
    ]);
    if (row?.kind !== "work") throw new Error("expected group");
    render(
      <SessionToolGroupRow
        row={{ ...row, expanded: true }}
        turnFailed={false}
        onToggle={() => undefined}
      />
    );
    expect(screen.getAllByTestId("tool-call-row")).toHaveLength(2);
    expect(
      document.querySelector('[data-slot="tool-call-row"][data-status="absorbed"]')
    ).toBeInTheDocument();
    fireEvent.click(within(screen.getByTestId("internal-reads-disclosure")).getByRole("button"));
    expect(screen.getAllByTestId("tool-call-row")).toHaveLength(3);
  });

  it("Should render under its tool once the group opens", () => {
    renderGroup(true);

    const receipt = screen.getByTestId("permission-allowed-receipt");
    expect(receipt.closest("[data-part-index]")).toHaveAttribute("data-part-index", "7");
    expect(screen.getAllByTestId("permission-allowed-receipt")).toHaveLength(1);
    const [ownStep, nextStep] = document.querySelectorAll(".session-rail-step");
    expect(ownStep).toContainElement(receipt);
    expect(nextStep).not.toContainElement(receipt);
  });
});

// UT-023. The dock owns the draft, and the server owns the final version.
describe("HeldActionDock", () => {
  it("Should announce a new action and keep the recipient draft when the language changes", () => {
    const props = { approval: heldMail, decide: vi.fn(), isSubmitting: false, announce: true };
    const { rerender } = render(
      <LocaleProvider locale="en">
        <HeldActionDock {...props} />
      </LocaleProvider>
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Send Ana the launch date");
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByLabelText("To"), { target: { value: "ana.lima@example.org" } });
    rerender(
      <LocaleProvider locale="pt-BR">
        <HeldActionDock {...props} announce={false} />
      </LocaleProvider>
    );
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByLabelText("To")).toHaveValue("ana.lima@example.org");
    fireEvent.click(screen.getByRole("button", { name: "Aprovar esta versão" }));
    expect(props.decide).toHaveBeenCalledWith({
      decision: "approved",
      edits: { "/to": ["ana.lima@example.org"] },
    });
  });

  it("Should format simple keys and preserve declared labels and nested paths", () => {
    const approval = {
      ...heldMail,
      input: {
        ...heldMail.input,
        replyTo: "support@example.org",
        sender_name: "Ana",
        draft: { ...heldMail.input.draft, "ref/id": "A12" },
      },
    };
    render(<HeldActionDock approval={approval} decide={vi.fn()} isSubmitting={false} />);
    expect(screen.getByText("Subject")).toBeVisible();
    expect(screen.getByText("Reply to")).toBeVisible();
    expect(screen.getByText("Sender name")).toBeVisible();
    expect(screen.getByText("Message")).toBeVisible();
    expect(screen.getByText("/draft/ref~1id")).toBeVisible();
  });

  it("Should submit only the declared changes and keep an invalid draft available", () => {
    const decide = vi.fn();
    const props = { approval: heldMail, decide, isSubmitting: false };
    const { rerender } = render(<HeldActionDock {...props} />);
    expect(screen.getByText("You did not name this recipient.")).toBeVisible();
    expect(screen.getByText(/Waiting .* · expires in/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    const to = screen.getByRole("textbox", { name: "To" });
    expect(to).toHaveFocus();
    expect(screen.queryByRole("button", { name: /allow always|always allow/i })).toBeNull();
    expect(screen.getByText("Launch date")).toBeVisible();
    expect(screen.getByRole("button", { name: "Approve this version" })).toBeDisabled();
    fireEvent.change(to, { target: { value: "ana@" } });
    fireEvent.click(screen.getByRole("button", { name: "Approve this version" }));
    expect(decide).toHaveBeenCalledWith({ decision: "approved", edits: { "/to": ["ana@"] } });
    rerender(<HeldActionDock {...props} fieldErrors={{ "/to": "approval_edit_not_allowed" }} />);
    expect(to).toHaveAccessibleDescription("Check the recipient addresses.");
    expect(to).toHaveValue("ana@");
    fireEvent.change(to, { target: { value: "ana.lima@example.org\njo@example.org" } });
    expect(to).not.toHaveAttribute("aria-invalid", "true");
    fireEvent.change(screen.getByRole("textbox", { name: "Message" }), {
      target: { value: "New date" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Approve this version" }));
    expect(decide).toHaveBeenLastCalledWith({
      decision: "approved",
      edits: {
        "/to": ["ana.lima@example.org", "jo@example.org"],
        "/draft/body": "New date",
      },
    });
    rerender(<HeldActionDock {...props} isSubmitting />);
    expect(screen.getByText("Submitting decision…")).toBeVisible();
    expect(to).toBeDisabled();
  });

  it("Should ignore blank recipient lines and clear a rejected submission after a correction or discard", () => {
    const decide = vi.fn();
    const props = { approval: heldMail, decide, isSubmitting: false };
    const { rerender } = render(<HeldActionDock {...props} />);
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    const to = screen.getByRole("textbox", { name: "To" });
    const approve = screen.getByRole("button", { name: "Approve this version" });
    fireEvent.change(to, { target: { value: " ana@example.org \n\n" } });
    expect(approve).toBeDisabled();
    fireEvent.change(to, { target: { value: "\n ana@example.org\n  \n jo@example.org\n" } });
    fireEvent.click(approve);
    expect(decide).toHaveBeenCalledWith({
      decision: "approved",
      edits: { "/to": ["ana@example.org", "jo@example.org"] },
    });
    rerender(<HeldActionDock {...props} error="Remove credentials." />);
    expect(screen.getByText("Remove credentials.")).toBeVisible();
    fireEvent.change(to, { target: { value: " \n " } });
    expect(screen.queryByText("Remove credentials.")).toBeNull();
    fireEvent.click(approve);
    expect(decide).toHaveBeenLastCalledWith({ decision: "approved", edits: { "/to": [] } });
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(screen.queryByText("Remove credentials.")).toBeNull();
  });

  it("Should match escaped pointer tokens without treating sibling paths as editable", () => {
    const decide = vi.fn();
    const approval = {
      ...heldMail,
      input: { "a/b": { "~title": "Old" }, a: { b: { "~title": "Keep" } } },
      editable: [{ path: "/a~1b/~0title", kind: "text", label: "Title" }],
    };
    render(<HeldActionDock approval={approval} decide={decide} isSubmitting={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.getAllByRole("textbox")).toHaveLength(1);
    expect(screen.getByLabelText("Title")).toHaveValue("Old");
    expect(screen.getByText(/Keep/)).toBeVisible();
    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "New" } });
    fireEvent.click(screen.getByRole("button", { name: "Approve this version" }));
    expect(decide).toHaveBeenCalledWith({
      decision: "approved",
      edits: { "/a~1b/~0title": "New" },
    });
  });

  it("Should discard local changes and replace a second draft with the other device's receipt", () => {
    const decide = vi.fn();
    const open = vi.fn();
    const props = { approval: heldMail, decide, isSubmitting: false };
    const { rerender } = render(<HeldActionDock {...props} />);
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByLabelText("To"), { target: { value: "draft@example.org" } });
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(screen.getByRole("button", { name: "Edit" })).toHaveFocus();
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.getByLabelText("To")).toHaveValue("ana@example.org");
    fireEvent.change(screen.getByLabelText("To"), { target: { value: "draft@example.org" } });
    rerender(
      <HeldActionDock {...props} approval={approvedMail} decidedElsewhere onOpenTurn={open} />
    );
    const receipt = screen.getByTestId("held-action-receipt");
    expect(receipt).toHaveTextContent("Approved with changes on another device.");
    expect(receipt).toHaveTextContent("ana.lima@example.org");
    expect(receipt).toHaveTextContent("mail-442");
    expect(receipt).not.toHaveTextContent("draft@example.org");
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /approve/i })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Open turn" }));
    expect(open).toHaveBeenCalledOnce();
    expect(decide).not.toHaveBeenCalled();
  });

  it("Should show the real expiry, rule change and sending state without decision controls", () => {
    const expires = "2027-01-05T10:43:00Z";
    const props = { decide: vi.fn(), isSubmitting: false };
    const { rerender } = render(
      <HeldActionDock
        {...props}
        approval={{ ...heldMail, approval_status: "timeout", expires_at: expires }}
      />
    );
    expect(screen.getByText("Nobody answered in time. The action did not run.")).toBeVisible();
    expect(screen.getByText(/^Expired /)).toHaveAttribute("datetime", expires);
    rerender(
      <HeldActionDock
        {...props}
        approval={{ ...heldMail, approval_status: "approved", execution_status: "dispatching" }}
      />
    );
    expect(screen.getByText("Approved. Sending")).toBeVisible();
    expect(screen.queryByRole("button")).toBeNull();
    rerender(
      <HeldActionDock
        {...props}
        approval={{
          ...heldMail,
          approval_status: "approved",
          execution_status: "failed",
          error: { code: "approval_no_longer_valid" },
        }}
      />
    );
    expect(screen.getByText("A rule changed. This action did not run.")).toBeVisible();
  });

  it("Should show the gate reason instead of a missing terminal classification", () => {
    const props = { decide: vi.fn(), isSubmitting: false };
    const { rerender } = render(<HeldActionDock {...props} approval={heldCommand} />);
    expect(screen.getByText("This command affects a shared branch.")).toBeVisible();
    expect(screen.queryByTestId("terminal-approval-unclassifiable")).toBeNull();

    rerender(<HeldActionDock {...props} approval={{ ...heldCommand, reason: "" }} />);
    expect(screen.getByTestId("terminal-approval-unclassifiable")).toHaveTextContent(
      "Couldn't be classified, so it always asks."
    );
  });

  it("Should keep the irreversible warning when the gate explains the request", () => {
    const approval = {
      ...heldCommand,
      input: { command: "git", args: ["push", "--force"], risk: "irreversible" },
    };
    render(<HeldActionDock approval={approval} decide={vi.fn()} isSubmitting={false} />);
    expect(screen.getByText("This command affects a shared branch.")).toBeVisible();
    expect(screen.getByTestId("terminal-approval-irreversible")).toBeVisible();
  });

  it("Should keep terminal arguments visible and send only a denial with the optional note", () => {
    const decide = vi.fn();
    const props = { decide, isSubmitting: false };
    const { rerender } = render(<HeldActionDock {...props} approval={heldCommand} />);
    expect(screen.getByTestId("terminal-approval-command")).toHaveTextContent(
      "git push origin release"
    );
    rerender(<HeldActionDock {...props} approval={heldTool} />);
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    expect(decide).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Tell the agent why"), {
      target: { value: "The meeting moved." },
    });
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    expect(decide).toHaveBeenCalledWith({ decision: "denied", note: "The meeting moved." });
    rerender(
      <HeldActionDock
        {...props}
        approval={{ ...heldTool, approval_status: "denied", note: "The meeting moved." }}
      />
    );
    expect(screen.getByTestId("held-action-receipt")).toHaveTextContent(
      "Denied. The meeting moved."
    );
  });
});
