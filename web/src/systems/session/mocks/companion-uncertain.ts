import type { CompanionUncertain } from "../hooks/use-companion-uncertain";

export const uncertainMail = {
  id: "op-mail",
  instance_id: "ainst-1",
  session_id: "session-1",
  approval_id: "approval-mail",
  tool_id: "mcp__mail__send",
  state: "uncertain",
  target: "ana@example.org",
  content: "Launch date",
  created_at: "2026-12-29T09:00:00Z",
  sent_at: "2026-12-29T09:01:00Z",
};

export const companionUncertainFixture: CompanionUncertain = {
  items: [uncertainMail],
  pendingCount: 1,
  loading: false,
  onRetry: () => undefined,
  onResolve: () => undefined,
};
