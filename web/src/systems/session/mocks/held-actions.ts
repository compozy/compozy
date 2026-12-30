import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";

const now = Date.now();
export const heldMail = {
  approval_id: "approval-mail",
  session_id: "session-1",
  agent_name: "Atlas",
  origin: "hosted_tool",
  tool_id: "mcp__mail__send",
  title: "Send Ana the launch date",
  reason: "You did not name this recipient.",
  requested_at: new Date(now - 12 * 60_000).toISOString(),
  expires_at: new Date(now + 2 * 86_400_000).toISOString(),
  input: {
    to: ["ana@example.org"],
    subject: "Launch date",
    draft: { body: "We plan to launch on January 15." },
  },
  editable: [
    { path: "/to", label: "To", kind: "email_list" },
    { path: "/draft/body", label: "Message", kind: "multiline" },
  ],
  approval_status: "pending",
} satisfies ComponentToolApprovalStatus;

export const heldCommand: ComponentToolApprovalStatus = {
  ...heldMail,
  approval_id: "approval-terminal",
  tool_id: "compozy__terminal_exec",
  title: "Push the release branch",
  reason: "This command affects a shared branch.",
  input: { command: "git", args: ["push", "origin", "release"] },
  editable: [],
};

export const heldTool: ComponentToolApprovalStatus = {
  ...heldMail,
  approval_id: "approval-event",
  tool_id: "mcp__calendar__invite",
  title: "Invite Ana to the launch meeting",
  reason: "You asked to approve calendar invitations.",
  input: { event: "Launch", guest: "ana@example.org" },
  editable: [],
};

export const approvedMail: ComponentToolApprovalStatus = {
  ...heldMail,
  approval_status: "approved",
  execution_status: "completed",
  edited: true,
  input: { ...heldMail.input, to: ["ana.lima@example.org"] },
  result: { receipt: "mail-442" },
};
