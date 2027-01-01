import type { RestartImpact, RestartWait, ScheduledRestart } from "@/systems/settings";

/** One afternoon of work: two agents, a build, a dev server, a question and a monitor. */
export const restartImpactFixture: RestartImpact = {
  counts: { ends: 1, continues: 2, comes_back: 1, reopens: 2 },
  hidden: { items: 0 },
  truncated: false,
  items: [
    {
      id: "term_go_test",
      kind: "terminal",
      effect: "ends",
      label: "go test ./...",
      session_id: "sess_coupon",
      session_name: "Fix the coupon rounding",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
    },
    {
      id: "turn_coupon",
      kind: "turn",
      effect: "continues",
      label: "Fix the coupon rounding",
      session_id: "sess_coupon",
      session_name: "Fix the coupon rounding",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
    },
    {
      id: "turn_translate",
      kind: "turn",
      effect: "continues",
      label: "Translate the update page",
      session_id: "sess_translate",
      session_name: "Translate the update page",
      workspace_id: "ws_docs",
      workspace_name: "docs-site",
    },
    {
      id: "term_bun_dev",
      kind: "terminal",
      effect: "comes_back",
      label: "bun dev",
      session_id: "sess_coupon",
      session_name: "Fix the coupon rounding",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
    },
    {
      id: "question_currency",
      kind: "question",
      effect: "reopens",
      label: "Which currency does the refund use?",
      session_id: "sess_refund",
      session_name: "Partial refunds",
      workspace_id: "ws_payments",
      workspace_name: "payments-api",
    },
    {
      id: "monitor_pr",
      kind: "monitor",
      effect: "reopens",
      label: "Pull request #412",
      session_id: "sess_release",
      session_name: "Release notes 2.8",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
    },
  ],
  waits_for: [
    {
      reason: "running_turn",
      label: "Fix the coupon rounding",
      session_id: "sess_coupon",
      session_name: "Fix the coupon rounding",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
    },
    {
      reason: "running_turn",
      label: "Translate the update page",
      session_id: "sess_translate",
      session_name: "Translate the update page",
      workspace_id: "ws_docs",
      workspace_name: "docs-site",
    },
  ],
};

export const restartImpactQuietFixture: RestartImpact = {
  counts: { ends: 0, continues: 0, comes_back: 0, reopens: 0 },
  hidden: { items: 0 },
  truncated: false,
  items: [],
  waits_for: [],
};

/** A heavy day: more items than one answer lists. */
export const restartImpactManyFixture: RestartImpact = {
  counts: { ends: 7, continues: 24, comes_back: 1, reopens: 2 },
  hidden: { items: 3 },
  truncated: true,
  items: [
    ...restartImpactFixture.items.filter(item => item.kind !== "turn"),
    ...Array.from({ length: 6 }, (_, index) => ({
      ...restartImpactFixture.items[0]!,
      id: `term_build_${index}`,
      label: `make build-${index + 1}`,
    })),
    ...Array.from({ length: 20 }, (_, index) => ({
      ...restartImpactFixture.items[1]!,
      id: `turn_${index}`,
      session_id: `sess_${index}`,
      session_name: `Review the module ${index + 1}`,
      label: `Review the module ${index + 1}`,
    })),
  ],
  waits_for: Array.from({ length: 13 }, (_, index) => restartWait(index)),
};

function restartWait(index: number): RestartWait {
  const reasons: readonly RestartWait["reason"][] = [
    "running_turn",
    "running_subagent",
    "automation_run",
  ];
  return {
    reason: reasons[index % reasons.length]!,
    label: `Review the module ${index + 1}`,
    session_id: `sess_${index}`,
    session_name: `Review the module ${index + 1}`,
    workspace_id: "ws_storefront",
    workspace_name: "storefront",
  };
}

export const scheduledRestartFixture: ScheduledRestart = {
  id: "schedule_1",
  revision: 1,
  action: "restart",
  state: "waiting",
  immediate: false,
  requested_at: "2027-01-01T14:02:00Z",
  ask_at: "2027-01-01T15:02:00Z",
  hidden: { items: 0 },
  waits_for: restartImpactFixture.waits_for,
};

export const scheduledUpdateFixture: ScheduledRestart = {
  ...scheduledRestartFixture,
  action: "update",
  targets: ["runtime", "app"],
};
