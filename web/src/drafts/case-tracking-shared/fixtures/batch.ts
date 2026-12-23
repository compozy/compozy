/**
 * Flow 7: one batch, six signals, six parallel investigations, mixed outcomes. The daemon records
 * which turn started each investigation, but not which signal each one handles, so every
 * `signal_evidence` is derived. Synthetic data only.
 */
import type { Attempt, Case, CaseEvent, Link, Signal, Step } from "../model";
import { agentStep, pointStep, session } from "./build";

const at = (clock: string) => `2026-12-22T${clock}Z`;

function alarm(key: string, title: string, summary: string): Signal {
  return {
    key,
    title,
    summary,
    url: `https://alarms.example.com/${key}`,
    first_seen_at: at("02:06:00"),
    last_seen_at: at("02:58:00"),
  };
}

const SIGNALS: Signal[] = [
  alarm(
    "import-timeout",
    "Nightly import: job timeout",
    "The import job passed its 20 minute limit."
  ),
  alarm(
    "queue-depth",
    "Import queue: 18,400 messages waiting",
    "Usual depth at this hour is under 500."
  ),
  alarm("volume-usage", "Import volume: 91% full", "Growth of 6% per day for the last 3 days."),
  alarm(
    "certificate-expiry",
    "Partner certificate expires in 9 days",
    "Renewal did not run on schedule."
  ),
  alarm("sign-in-latency", "Sign-in latency: p95 at 2.4 s", "Back to normal after 11 minutes."),
  alarm(
    "webhook-errors",
    "Partner webhook: 5% of calls fail",
    "HTTP 502 from the partner address."
  ),
];

interface Investigation {
  id: string;
  signal: string;
  title: string;
  attempt: Partial<Attempt> & Pick<Attempt, "status">;
  end?: string;
}

const INVESTIGATIONS: Investigation[] = [
  {
    id: "timeout",
    signal: "import-timeout",
    title: "Import job timeout",
    attempt: {
      status: "completed",
      returned: "One query reads the full order table. An index fixes it.",
    },
    end: "02:31:40",
  },
  {
    id: "queue",
    signal: "queue-depth",
    title: "Import queue depth",
    attempt: {
      status: "completed",
      returned: "No change needed. The queue grew because the import job was slow.",
    },
    end: "02:24:15",
  },
  {
    id: "volume",
    signal: "volume-usage",
    title: "Import volume usage",
    attempt: {
      status: "waiting",
      waiting_on: "operator",
      returned: "The volume will be full in about 2 days. Can I increase it from 200 GB to 400 GB?",
    },
  },
  {
    id: "certificate",
    signal: "certificate-expiry",
    title: "Partner certificate renewal",
    attempt: {
      status: "failed",
      error: {
        code: "provider_capacity",
        detail: "The model provider had no capacity. Nothing retried this work.",
      },
    },
    end: "02:16:02",
  },
  {
    id: "latency",
    signal: "sign-in-latency",
    title: "Sign-in latency",
    attempt: {
      status: "completed",
      returned: "No change needed. A deploy restarted the service and latency recovered.",
    },
    end: "02:27:33",
  },
  {
    id: "webhook",
    signal: "webhook-errors",
    title: "Partner webhook errors",
    attempt: { status: "unknown", session: null },
  },
];

const signalTitle = (key: string) => SIGNALS.find(signal => signal.key === key)?.title ?? key;

/** Same case, same caller and same agent: one step with six attempts (BR-03). */
const investigatorStep: Step = agentStep(
  {
    id: "investigator",
    label: "Investigator",
    agent_name: "investigator",
    on_main_path: true,
    chosen_attempt_id: "a_inv_timeout",
    worst_status: "failed",
  },
  INVESTIGATIONS.map((item, index) => ({
    id: `a_inv_${item.id}`,
    session: session(`ses_demo_inv_${item.id}`, item.title, "investigator"),
    idempotency_key: `nightly-${item.signal}`,
    title: item.title,
    started_at: at(`02:13:${String(10 + index * 4)}`),
    ended_at: item.end ? at(item.end) : undefined,
    asked: `Look into this alarm: ${signalTitle(item.signal)}.`,
    signal_keys: [item.signal],
    signal_evidence: "derived",
    ...item.attempt,
  }))
);

const investigationLinks: Link[] = INVESTIGATIONS.flatMap((item, index): Link[] => [
  {
    id: `l_inv_${item.id}`,
    from: "a_triage",
    to: `a_inv_${item.id}`,
    kind: "delegated",
    // The deleted session leaves one end of this link empty.
    evidence: item.attempt.session === null ? "unknown" : "recorded",
    source_field: item.attempt.session === null ? undefined : "session_subagents.parent_turn_id",
    at: at(`02:13:${String(10 + index * 4)}`),
  },
]);

const investigationEvents: CaseEvent[] = INVESTIGATIONS.flatMap((item, index): CaseEvent[] => {
  const base = { step_id: "investigator", attempt_id: `a_inv_${item.id}` };
  const events: CaseEvent[] = [
    {
      ...base,
      id: `e_start_${item.id}`,
      at: at(`02:13:${String(10 + index * 4)}`),
      kind: "delegated",
      summary: `Triage asked about: ${item.title}.`,
      evidence: "recorded",
    },
  ];
  if (item.end) {
    events.push({
      ...base,
      id: `e_end_${item.id}`,
      at: at(item.end),
      kind: item.attempt.status === "failed" ? "failed" : "returned",
      summary: item.attempt.error?.detail ?? item.attempt.returned ?? "",
      evidence: "recorded",
    });
  }
  return events;
});

export const BATCH_CASE: Case = {
  id: "case_demo_batch",
  case_key: "nightly-import",
  key_evidence: "explicit",
  title: "Nightly import: 6 alarms in one heartbeat",
  state: "needs_operator",
  needs_operator: true,
  origin: {
    kind: "heartbeat_source",
    source_id: "platform-alarms",
    label: "CloudWatch, platform-alarms",
    accessible: true,
    source_ref: "script:platform-alarms",
    agent_instance_id: "agi_demo_triage",
    signals: SIGNALS,
  },
  workspace_ids: ["ws_demo_platform"],
  opened_at: at("02:10:03"),
  updated_at: at("03:41:12"),
  current_step_id: "investigator",
  path_kind: "main",
  periods: [{ index: 1, started_at: at("02:10:03"), outcome_kind: "pull_request" }],
  main_path: ["origin", "triage", "investigator", "orchestrator", "implementer", "outcome"],
  outcome: {
    kind: "pull_request",
    label: "Pull request #207 merged",
    url: "https://code.example.com/platform/pull/207",
    at: at("03:41:12"),
    stated_by: "forge",
    evidence: "derived",
  },
  counts: {
    sessions: 10,
    attempts: 10,
    failures: 1,
    retries: 0,
    stalls: 0,
    waiting_operator: 1,
    gaps: 1,
  },
  steps: [
    pointStep("origin", "origin", "CloudWatch", true),
    agentStep(
      {
        id: "triage",
        label: "Triage",
        agent_name: "triage",
        on_main_path: true,
        worst_status: "completed",
      },
      [
        {
          id: "a_checkin",
          session: session("ses_demo_checkin_2", "Heartbeat, 02:10", "triage"),
          title: "Heartbeat that found the signals",
          status: "completed",
          started_at: at("02:10:03"),
          ended_at: at("02:11:40"),
          returned: "6 new signals. Proposed: look into all of them.",
        },
        {
          id: "a_triage",
          session: session("ses_demo_triage_2", "Triage", "triage"),
          title: "Look into 6 alarms",
          status: "completed",
          started_at: at("02:12:20"),
          ended_at: at("02:34:05"),
          asked: "Look into the 6 alarms from the nightly import.",
          returned: "Started 6 investigations. The import timeout needs a fix.",
        },
      ]
    ),
    investigatorStep,
    agentStep(
      {
        id: "orchestrator",
        label: "Orchestrator",
        agent_name: "orchestrator",
        on_main_path: true,
        worst_status: "completed",
      },
      [
        {
          id: "a_orchestrator",
          session: session(
            "ses_demo_orchestrator_2",
            "Add the missing order index",
            "orchestrator"
          ),
          title: "Fix the import timeout",
          status: "completed",
          started_at: at("02:33:12"),
          ended_at: at("03:22:47"),
          asked: "Add the missing index to the order table.",
          returned: "The fix is ready in pull request #207.",
        },
      ]
    ),
    agentStep(
      {
        id: "implementer",
        label: "Implementer",
        agent_name: "implementer",
        on_main_path: true,
        worst_status: "completed",
      },
      [
        {
          id: "a_implementer",
          session: session("ses_demo_implementer_3", "Order table index", "implementer"),
          title: "Add the index",
          status: "completed",
          started_at: at("02:35:01"),
          ended_at: at("03:20:30"),
          asked: "Add an index for the import query. Measure the time before and after.",
          returned: "The import query went from 21 minutes to 40 seconds.",
        },
      ]
    ),
    pointStep("outcome", "outcome", "Pull request", true),
  ],
  links: [
    {
      id: "l_collect",
      from: "origin",
      to: "a_checkin",
      kind: "collected",
      evidence: "recorded",
      source_field: "agent_instance_reports.payload",
      at: at("02:10:30"),
    },
    {
      id: "l_pick",
      from: "a_checkin",
      to: "a_triage",
      kind: "picked",
      evidence: "recorded",
      source_field: "agent_instance_proposal_picks.queue_entry_id",
      at: at("02:12:20"),
    },
    ...investigationLinks,
    {
      id: "l_orchestrate",
      from: "a_triage",
      to: "a_orchestrator",
      kind: "delegated",
      evidence: "recorded",
      source_field: "session_subagents.parent_turn_id",
      at: at("02:33:12"),
    },
    {
      id: "l_implement",
      from: "a_orchestrator",
      to: "a_implementer",
      kind: "delegated",
      evidence: "recorded",
      source_field: "session_subagents.parent_turn_id",
      at: at("02:35:01"),
    },
    {
      id: "l_implement_r",
      from: "a_implementer",
      to: "a_orchestrator",
      kind: "returned",
      evidence: "recorded",
      source_field: "session_subagents.result",
      at: at("03:20:30"),
    },
    {
      id: "l_pr",
      from: "a_implementer",
      to: "outcome",
      kind: "returned",
      evidence: "derived",
      rule: "session_branch_pull_request",
      at: at("03:41:12"),
    },
  ],
  events: [
    {
      id: "e1",
      at: at("02:10:30"),
      kind: "signal_collected",
      step_id: "triage",
      attempt_id: "a_checkin",
      summary: "Found 6 new signals in CloudWatch.",
      evidence: "recorded",
    },
    {
      id: "e2",
      at: at("02:11:40"),
      kind: "proposed",
      step_id: "triage",
      attempt_id: "a_checkin",
      summary: "Proposed: look into all 6 alarms.",
      evidence: "recorded",
    },
    {
      id: "e3",
      at: at("02:12:20"),
      kind: "picked",
      step_id: "triage",
      attempt_id: "a_triage",
      summary: "The proposal was accepted and queued.",
      evidence: "recorded",
    },
    ...investigationEvents,
    {
      id: "e_wait",
      at: at("02:29:50"),
      kind: "waiting_operator",
      step_id: "investigator",
      attempt_id: "a_inv_volume",
      summary: "Asked to increase the volume from 200 GB to 400 GB.",
      evidence: "recorded",
    },
    {
      id: "e_orc",
      at: at("02:33:12"),
      kind: "delegated",
      step_id: "orchestrator",
      attempt_id: "a_orchestrator",
      summary: "Triage asked for the missing index.",
      evidence: "recorded",
    },
    {
      id: "e_impl",
      at: at("02:35:01"),
      kind: "delegated",
      step_id: "implementer",
      attempt_id: "a_implementer",
      summary: "Orchestrator asked for the index and a measurement.",
      evidence: "recorded",
    },
    {
      id: "e_impl_r",
      at: at("03:20:30"),
      kind: "returned",
      step_id: "implementer",
      attempt_id: "a_implementer",
      summary: "The import query went from 21 minutes to 40 seconds.",
      evidence: "recorded",
    },
    {
      id: "e_orc_r",
      at: at("03:22:47"),
      kind: "returned",
      step_id: "orchestrator",
      attempt_id: "a_orchestrator",
      summary: "The fix is ready in pull request #207.",
      evidence: "recorded",
    },
    {
      id: "e_pr",
      at: at("03:41:12"),
      kind: "outcome",
      step_id: "outcome",
      summary: "Pull request #207 merged.",
      evidence: "derived",
    },
  ].sort((a, b) => a.at.localeCompare(b.at)) as CaseEvent[],
  gaps: [
    {
      id: "g_webhook",
      kind: "session_deleted",
      between: ["a_triage", "a_inv_webhook"],
      at: at("02:13:30"),
      detail: "This session was deleted. Its result is not known.",
    },
  ],
};
