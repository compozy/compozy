import { automationSuggestionFixtures } from "./fixtures";
import type { AutomationSuggestion } from "../types";

const base = automationSuggestionFixtures[0];

export const routineSuggestion: AutomationSuggestion = {
  ...base,
  id: "suggestion_weekly_launch_digest",
  source: "usage",
  dedup_key: "usage:v1:weekly-launch",
  payload: {
    ...base.payload,
    id: "job_weekly_launch_digest",
    name: "Weekly launch digest",
    target_kind: "agent_instance",
    target_instance_scope: base.workspace_id,
    delivery_mode: "act",
    schedule: { mode: "cron", expr: "0 9 * * 1" },
  },
  evidence: [
    { session_id: "launch-status", message_id: "status-2", occurred_at: "2026-04-13T09:00:00Z" },
    { session_id: "launch-status", message_id: "status-1", occurred_at: "2026-04-07T09:00:00Z" },
    { session_id: "product", message_id: "summary", occurred_at: "2026-04-06T09:00:00Z" },
    { session_id: "operations", message_id: "digest", occurred_at: "2026-03-30T09:00:00Z" },
  ],
};

export const fullSuggestionList = [
  routineSuggestion,
  ...["Launch briefing", "Weekly project review", "Maintenance scan", "Standup draft"].map(
    (name, i) => ({
      ...base,
      id: "starter-" + i,
      payload: { ...base.payload, name },
    })
  ),
];
