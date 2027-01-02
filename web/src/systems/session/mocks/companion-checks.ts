import type { AgentInstanceCheckIn } from "@/systems/agent/companion-view";

const call: AgentInstanceCheckIn["tool_calls"][number] = {
  seq: 1,
  tool_id: "mcp__gmail__search_threads",
  backend: "mcp",
  mcp_server: "gmail",
  access: "read",
  decision: "allowed",
  outcome: "ok",
  effect: "none",
  duration_ms: 640,
  matched_read_ids: [],
};

const sentry = { ...call, tool_id: "mcp__sentry__search_issues", mcp_server: "sentry" };

/** A check without declared reads. Gmail answered, and Sentry failed twice. */
export const companionIncompleteCheckFixture: AgentInstanceCheckIn = {
  id: "check-incomplete",
  occurrence_id: "occurrence-incomplete",
  created_at: "2026-12-29T14:30:00Z",
  called_model: true,
  evidence: "",
  quiet_reason: "",
  result: "failed",
  reason: "incomplete_read",
  detail: "The check could not read from mcp__sentry__search_issues.",
  read_status: "incomplete_read",
  read_evidence: [],
  unsatisfied_reads: [
    {
      read_id: "mcp__sentry__search_issues",
      reason: "call_incomplete",
      call_seq: 2,
      observed: true,
    },
    {
      read_id: "mcp__sentry__search_issues",
      reason: "call_incomplete",
      call_seq: 3,
      observed: true,
    },
  ],
  proposals: { auto_accepted: 0, waiting: 0 },
  sources: [],
  tools_status: "enabled",
  tool_calls: [
    call,
    { ...sentry, seq: 2, outcome: "cancelled", duration_ms: 30_000 },
    { ...sentry, seq: 3, outcome: "error", error_code: "timeout", duration_ms: 30_000 },
  ],
};
