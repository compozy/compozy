/**
 * Checks, ready triggers and discarded events for the editor and the detail page. Shared by the
 * Vitest suites, the stories and the API mocks.
 */

import type {
  AutomationDiscardedEvent,
  AutomationPrecheckTest,
  AutomationTriggerTemplate,
} from "../types";
import { makeDetailJob, makeDetailRun, makeDetailTrigger } from "./detail-fixtures";

const OPERATORS = [
  "equals",
  "not_equals",
  "contains",
  "not_contains",
  "starts_with",
  "in",
  "exists",
  "gt",
  "lt",
];

export const automationTriggerTemplateFixtures: AutomationTriggerTemplate[] = [
  {
    id: "file.changed",
    source: "Files",
    needs: "a project",
    fields: ["path", "change"],
    operators: OPERATORS,
    sample: { path: "notes/a.md", change: "modified" },
  },
  {
    id: "github.issue_opened",
    source: "GitHub",
    needs: "the GitHub extension",
    fields: ["number", "title", "author", "labels", "url"],
    operators: OPERATORS,
    sample: {
      number: 1,
      title: "Crash",
      author: "sam",
      labels: ["bug"],
      url: "https://github.com/example/repo/issues/1",
    },
  },
];

export const checkTestFixture: AutomationPrecheckTest = {
  result: "changed",
  checked: "https://status.example.com/orders 200",
  change_count: 2,
};

/** A schedule that reads a web address first. */
export const lateOrdersJob = makeDetailJob({
  id: "late-orders",
  name: "late-orders",
  prompt: "Name each order that is late.",
  precheck: { kind: "http", with: { url: "https://status.example.com/orders" } },
});

/** A trigger that starts for each changed file and keeps only the removed ones. */
export const removedPricesTrigger = makeDetailTrigger({
  id: "removed-prices",
  name: "removed-prices",
  agent_name: "summarizer",
  prompt: "Say which price list was removed: {{ .Data.path }}.",
  event: "source.changed",
  filter: undefined,
  filter_rules: [{ field: "change", op: "equals", value: ["deleted"] }],
  template_id: "file.changed",
  template_config: { path: "prices/*.csv", every: "5m" },
  target_kind: "agent",
  loop_target: null,
});

/** The same kind of trigger for issues, after its extension was removed. */
export const newIssueOffTrigger = makeDetailTrigger({
  id: "new-issue",
  name: "new-issue",
  agent_name: "summarizer",
  prompt: "Write the first answer to {{ .Data.title }} as a draft.",
  event: "source.changed",
  filter: undefined,
  filter_rules: [{ field: "labels", op: "contains", value: ["bug"] }],
  template_id: "github.issue_opened",
  template_config: { repo: "acme/storefront", every: "5m" },
  target_kind: "agent",
  loop_target: null,
  enabled: false,
  disabled_reason: "source_kind_unavailable",
});

export const discardedEventFixtures: AutomationDiscardedEvent[] = [
  {
    id: "dsc_2",
    trigger_id: "removed-prices",
    title: "prices/january.csv",
    summary: "",
    rule_index: 0,
    failed_rule: "change equals deleted",
    at: "2026-10-07T18:40:00Z",
  },
  {
    id: "dsc_1",
    trigger_id: "removed-prices",
    title: "prices/december.csv",
    summary: "",
    rule_index: 0,
    failed_rule: "change equals deleted",
    replay_run_id: "run_replayed",
    at: "2026-10-07T17:10:00Z",
  },
];

export const replayedRun = makeDetailRun({
  id: "run_replayed",
  job_id: undefined,
  trigger_id: "removed-prices",
  session_id: "sess_replayed",
});

/** One line for 47 checks in a row that found nothing. */
export const quietRun = makeDetailRun({
  id: "run_quiet",
  job_id: "late-orders",
  status: "canceled",
  session_id: undefined,
  metadata: { reason: "no_change" },
  precheck_result: "no_change",
  quiet_count: 47,
  quiet_since: "2026-10-05T15:30:00Z",
  started_at: "2026-10-07T18:30:00Z",
  ended_at: undefined,
});
