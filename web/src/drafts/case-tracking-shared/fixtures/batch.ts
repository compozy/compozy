/**
 * Flow 7: one heartbeat finds six alarms and Triage starts six investigations. Synthetic data only.
 *
 * `BATCH_SIGNAL_CASE` is what every source gives today: no shared key, so each alarm is its own case
 * and names the other five. `BATCH_CASE` is the same work when the source gives all six alarms one
 * explicit case key.
 */
import type { Case, CaseState, Signal } from "../model";
import {
  after,
  askedBy,
  buildCase,
  collected,
  picked,
  pullRequest,
  signal,
  source,
  type AttemptSeed,
  type StepSeed,
} from "./build";

const DAY = "2026-12-22";
const PULL_REQUEST = pullRequest(207, "merged", `${DAY}T03:41:12Z`, "a_implementer");

interface Alarm {
  id: string;
  key: string;
  title: string;
  state?: CaseState;
  attempt: Pick<AttemptSeed, "status"> & Partial<AttemptSeed>;
}

const ALARMS: Alarm[] = [
  {
    id: "timeout",
    key: "import-timeout",
    title: "Nightly import: job timeout",
    state: "delivered",
    attempt: {
      status: "completed",
      ended_at: "02:31:40",
      returned: "One query reads the full order table. An index fixes it.",
    },
  },
  {
    id: "queue",
    key: "queue-depth",
    title: "Import queue: 18,400 messages waiting",
    state: "settled",
    attempt: {
      status: "completed",
      ended_at: "02:24:15",
      returned: "No change needed. The queue grew because the import job was slow.",
    },
  },
  {
    id: "volume",
    key: "volume-usage",
    title: "Import volume: 91% full",
    state: "needs_operator",
    attempt: {
      status: "waiting",
      waiting_on: "operator",
      waiting_for: {
        kind: "clarify",
        title: "The volume will be full in about 2 days. Can I increase it from 200 GB to 400 GB?",
        since: "02:29:18",
      },
    },
  },
  {
    id: "certificate",
    key: "certificate-expiry",
    title: "Partner certificate expires in 9 days",
    state: "failed",
    attempt: {
      status: "failed",
      ended_at: "02:16:02",
      error: { detail: "The model provider had no capacity." },
    },
  },
  {
    id: "latency",
    key: "sign-in-latency",
    title: "Sign-in latency: p95 at 2.4 s",
    state: "settled",
    attempt: {
      status: "completed",
      ended_at: "02:27:33",
      returned: "No change needed. A deploy restarted the service and latency recovered.",
    },
  },
  {
    id: "webhook",
    key: "webhook-errors",
    title: "Partner webhook: 5% of calls fail",
    attempt: { status: "unknown", session: null },
  },
];

const alarmSignal = ({ key, title, state }: Alarm, own: boolean): Signal =>
  signal(key, title, `${DAY}T02:06:00Z`, {
    last_seen_at: `${DAY}T02:58:00Z`,
    ...(own ? { state, state_evidence: state ? ("derived" as const) : undefined } : {}),
    outcome: own && state === "delivered" ? PULL_REQUEST : undefined,
  });

function investigation(alarm: Alarm, index: number): AttemptSeed {
  return {
    id: `a_inv_${alarm.id}`,
    idempotency_key: `nightly-${alarm.key}`,
    title: alarm.title,
    started_at: `02:13:${String(10 + index * 4)}`,
    asked: `Look into this alarm: ${alarm.title}.`,
    signal_keys: [alarm.key],
    signal_evidence: "derived",
    cause: askedBy("a_triage"),
    relation: index > 0 ? after("a_inv_timeout", "separate") : undefined,
    ...alarm.attempt,
  };
}

const triage = (shared_with_case_ids?: string[]): StepSeed => ({
  id: "triage",
  label: "Triage",
  agent: "triage",
  attempts: [
    {
      id: "a_checkin",
      title: "Heartbeat, 02:10",
      status: "completed",
      started_at: "02:10:03",
      ended_at: "02:11:40",
      returned: "6 new signals. Proposed: look into all of them.",
      proposes: true,
      shared_with_case_ids,
      cause: collected(),
    },
    {
      id: "a_triage",
      title: "Look into the 6 alarms of the nightly import",
      status: "completed",
      started_at: "02:12:20",
      ended_at: "02:34:05",
      asked: "Look into the 6 alarms from the nightly import.",
      returned: "Started 6 investigations. The import timeout needs a fix.",
      shared_with_case_ids,
      cause: picked("a_checkin"),
    },
  ],
});

const FIX: StepSeed[] = [
  {
    id: "orchestrator",
    label: "Orchestrator",
    agent: "orchestrator",
    attempts: [
      {
        id: "a_orchestrator",
        title: "Add the missing order index",
        status: "completed",
        started_at: "02:33:12",
        ended_at: "03:22:47",
        asked: "Add the missing index to the order table.",
        returned: "The fix is ready in pull request #207.",
        cause: askedBy("a_triage"),
      },
    ],
  },
  {
    id: "implementer",
    label: "Implementer",
    agent: "implementer",
    attempts: [
      {
        id: "a_implementer",
        title: "Order table index",
        status: "completed",
        started_at: "02:35:01",
        ended_at: "03:20:30",
        asked: "Add an index for the import query. Measure the time before and after.",
        returned: "The import query went from 21 minutes to 40 seconds.",
        cause: askedBy("a_orchestrator"),
      },
    ],
  },
];

const PATH = ["origin", "triage", "investigator", "orchestrator", "implementer", "outcome"];
const caseId = (alarm: Alarm) => `case_demo_batch_${alarm.id}`;
const [TIMEOUT, ...OTHERS] = ALARMS as [Alarm, ...Alarm[]];

/** One explicit key from the source: a single case with six signals. */
export const BATCH_CASE: Case = buildCase({
  id: "case_demo_batch",
  title: "Nightly import: 6 alarms in one heartbeat",
  state: "needs_operator",
  day: DAY,
  opened: "02:10:03",
  updated: "03:41:12",
  origin: source(
    "Platform alarms",
    ALARMS.map(alarm => alarmSignal(alarm, true))
  ),
  main_path: PATH,
  outcome: PULL_REQUEST,
  steps: [
    triage(),
    {
      id: "investigator",
      label: "Investigator",
      agent: "investigator",
      role: "research",
      chosen_attempt_id: "a_inv_timeout",
      attempts: ALARMS.map(investigation),
    },
    ...FIX,
  ],
  extra: {
    case_key: "nightly-import",
    key_evidence: "explicit",
    gaps: [
      {
        id: "g_webhook",
        kind: "session_deleted",
        between: ["a_triage", "a_inv_webhook"],
        at: `${DAY}T02:13:30Z`,
      },
    ],
  },
});

/** No shared key: the case of one alarm. The other five are cases of their own. */
export const BATCH_SIGNAL_CASE: Case = buildCase({
  id: caseId(TIMEOUT),
  title: TIMEOUT.title,
  state: "delivered",
  day: DAY,
  opened: "02:10:03",
  updated: "03:41:12",
  closed: "03:41:12",
  origin: source("Platform alarms", [alarmSignal(TIMEOUT, false)]),
  main_path: PATH,
  outcome: PULL_REQUEST,
  steps: [
    triage(OTHERS.map(caseId)),
    {
      id: "investigator",
      label: "Investigator",
      agent: "investigator",
      role: "research",
      chosen_attempt_id: "a_inv_timeout",
      attempts: [
        investigation(TIMEOUT, 0),
        {
          id: "a_inv_overview",
          title: "What changed on the platform last night?",
          status: "completed",
          started_at: "02:13:40",
          ended_at: "02:19:02",
          asked: "List every deploy and configuration change since yesterday.",
          returned: "One deploy at 01:52 and no configuration change.",
          signal_evidence: "unknown",
          shared_with_case_ids: OTHERS.map(caseId),
          cause: askedBy("a_triage"),
          relation: after("a_inv_timeout", "separate"),
        },
      ],
    },
    ...FIX,
  ],
  extra: {
    batch: {
      signal_count: ALARMS.length,
      cases: OTHERS.map(alarm => ({
        case_id: caseId(alarm),
        title: alarm.title,
        state: alarm.state ?? "unknown",
      })),
    },
  },
});
