import type { CompanionActivity, ActivityDecision } from "../lib/companion-activity";

export const commandDecisionFixture: ActivityDecision = {
  id: "decision-1",
  tool_id: "compozy__terminal_exec",
  instance_id: "agent-ana",
  session_id: "main-ana",
  subject: "command:git push",
  summary: "git push",
  reason: "You asked to publish the changes to this branch.",
  verdict: "run",
  decided_by: "reviewer",
  created_at: "2026-12-18T12:03:00Z",
};

export const companionActivityFixture: CompanionActivity = {
  reviewing: false,
  fullAccess: false,
  deliveries: [
    { id: "report-2", request: "request-2", state: "done", createdAt: "2026-12-18T12:04:00Z" },
    { id: "report-1", request: "request-1", state: "unchecked", createdAt: "2026-12-18T11:20:00Z" },
  ],
  decisions: [
    commandDecisionFixture,
    {
      ...commandDecisionFixture,
      id: "decision-2",
      tool_id: "mcp__mail__search",
      subject: "mcp__mail__search",
      summary: "Search mail · [REDACTED]",
      reason: "permitted",
      decided_by: "policy",
      created_at: "2026-12-18T11:18:00Z",
    },
  ],
  subjects: ["mcp__mail__search"],
  loading: false,
  failed: false,
  rulesUnavailable: false,
  saving: false,
  saveFailed: false,
  loadingMore: false,
  retry: () => {},
  setRule: () => {},
};
