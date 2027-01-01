/** The three automations of the draft: one schedule and two ready triggers. */
import { makeDetailJob, makeDetailTrigger } from "@/systems/automation/mocks/detail-fixtures";
import type { SentenceContext } from "@/systems/automation/lib/automation-sentence";

import { PROJECT } from "../always-on-parity-shared/world";
import type { AutomationCopy } from "./copy";
import type { TemplateId } from "./filter-rules";
import { isoAgo, TIME_ZONE } from "./use-draft-form";

const WORKSPACE = "ws-storefront";
const AGENTS: Record<string, string> = {
  assistant: "Assistant",
  "issue-triage": "Issue Triage",
  "price-checker": "Price Checker",
};

export const CONTEXT: SentenceContext = {
  timeZone: TIME_ZONE,
  workspaceName: () => PROJECT,
  agentLabel: name => AGENTS[name] ?? name,
};

export const lateOrdersJob = (t: AutomationCopy) =>
  makeDetailJob({
    id: "late-orders",
    name: "late-orders",
    agent_name: "assistant",
    prompt: t.jobPrompt,
    target_kind: "agent_instance",
    delivery_mode: "check",
    respect_quiet_window: true,
    schedule: { mode: "every", interval: "30m", timezone: TIME_ZONE },
    scheduler: { job_id: "late-orders", registered: true, next_run_at: isoAgo(-18) },
    next_run: isoAgo(-18),
    workspace_id: WORKSPACE,
    created_at: isoAgo(60 * 24 * 21),
    updated_at: isoAgo(60 * 26),
  });

export const templateTrigger = (t: AutomationCopy, template: TemplateId, enabled: boolean) =>
  makeDetailTrigger({
    id: template === "file" ? "price-files" : "new-issues",
    name: template === "file" ? "price-files" : "new-issues",
    agent_name: template === "file" ? "price-checker" : "issue-triage",
    prompt: template === "file" ? t.filePrompt : t.issuePrompt,
    event: "source.changed",
    filter: {},
    target_kind: "agent",
    loop_target: null,
    enabled,
    workspace_id: WORKSPACE,
    created_at: isoAgo(60 * 24 * 12),
    updated_at: isoAgo(60 * 30),
  });
