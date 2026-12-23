/** Flow 8: a large change goes to Spec Cycle, with six slices, reviews and three pull requests. */
import type { Case } from "../model";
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
  type CaseSeed,
} from "./build";

const DAY = "2026-12-15";

const SLICES = [
  ["Store the tax rule with its start date", "14:10:00", "15:32:00"],
  ["Read the rule by region", "14:11:00", "15:58:00"],
  ["Apply the rule to the cart", "15:40:00", "17:04:00"],
  ["Apply the rule to the invoice", "15:42:00", "17:21:00"],
  ["Move the old rates", "16:05:00", "16:19:00"],
  ["Move the old rates, in batches", "16:24:00", "18:02:00"],
] as const;

const slice = ([title, start, end]: (typeof SLICES)[number], index: number): AttemptSeed => {
  const failed = index === 4;
  return {
    id: `a_slice_${index + 1}`,
    title,
    status: failed ? "failed" : "completed",
    started_at: start,
    ended_at: end,
    asked: `Slice ${index < 5 ? index + 1 : 5} of 5: ${title}.`,
    returned: failed ? undefined : "The slice is done and its checks pass.",
    error: failed ? { detail: "The migration ran out of memory at 2.1 million rows." } : undefined,
    cause: askedBy("a_lead"),
    relation:
      index === 0
        ? undefined
        : after(`a_slice_${index === 5 ? 5 : 1}`, index === 5 ? "retry" : "separate"),
  };
};

const REVIEWS = [
  ["Review the tax rule slices", "17:25:00", "17:48:00", "2 findings. Both are in the invoice."],
  ["Review the last slice", "18:05:00", "18:20:00", "No findings. Ready to merge."],
] as const;

const BASE: CaseSeed = {
  id: "case_demo_slices",
  title: "Tax rate changes need a release for each region",
  state: "delivered",
  day: DAY,
  opened: "13:02:00",
  updated: "18:41:00",
  closed: "18:41:00",
  origin: source("Support inbox", [
    signal("SUPPORT-DEMO-61", "New tax rate for one region from January", `${DAY}T12:48:00Z`),
  ]),
  main_path: ["origin", "triage", "orchestrator", "spec", "slices", "outcome"],
  outcome: pullRequest(296, "merged", `${DAY}T18:41:00Z`, "a_slice_6"),
  steps: [
    {
      id: "triage",
      label: "Triage",
      agent: "triage",
      attempts: [
        {
          id: "a_checkin",
          title: "Heartbeat, 13:02",
          status: "completed",
          started_at: "13:02:00",
          ended_at: "13:03:10",
          returned: "1 new signal. Proposed: make tax rates a setting.",
          proposes: true,
          cause: collected(),
        },
        {
          id: "a_triage",
          title: "Make tax rates a setting",
          status: "completed",
          started_at: "13:05:00",
          ended_at: "13:12:00",
          asked: "Make tax rates a setting.",
          returned: "This touches the cart, the invoice and stored rates. Asked the Orchestrator.",
          cause: picked("a_checkin"),
        },
      ],
    },
    {
      id: "orchestrator",
      label: "Orchestrator",
      agent: "orchestrator",
      attempts: [
        {
          id: "a_orchestrator",
          title: "Tax rates by region and date",
          status: "completed",
          started_at: "13:11:00",
          ended_at: "13:29:00",
          asked: "Decide how to make tax rates a setting.",
          returned: "Too large for one change. Recommended Spec Cycle, with 5 slices.",
          cause: askedBy("a_triage"),
        },
      ],
    },
    {
      id: "spec",
      label: "Spec Cycle Lead",
      agent: "spec-cycle-lead",
      attempts: [
        {
          id: "a_lead",
          title: "Tax rates by region and date",
          status: "completed",
          started_at: "13:34:00",
          ended_at: "18:38:00",
          asked: "Deliver the approved spec in slices.",
          returned: "5 of 5 slices are done, in 3 pull requests.",
          cause: askedBy("a_orchestrator"),
        },
      ],
    },
    {
      id: "slices",
      label: "Slice Worker",
      agent: "slice-worker",
      role: "implementation",
      attempts: SLICES.map(slice),
    },
    {
      id: "review",
      label: "Slice Worker",
      agent: "slice-worker",
      role: "review",
      attached_to: "slices",
      attempts: REVIEWS.map(([title, start, end, returned], index): AttemptSeed => ({
        id: `a_review_${index + 1}`,
        title,
        status: "completed",
        started_at: start,
        ended_at: end,
        asked: `${title}. Look for lost rates and rounding errors.`,
        returned,
        cause: askedBy("a_lead"),
        relation: index > 0 ? after("a_review_1", "again") : undefined,
      })),
    },
  ],
  extra: {
    other_outcomes: [
      pullRequest(291, "merged", `${DAY}T16:10:00Z`, "a_slice_2"),
      pullRequest(294, "merged", `${DAY}T17:40:00Z`, "a_slice_4"),
    ],
  },
};

export const SLICES_CASE: Case = buildCase(BASE);

/** The Orchestrator states the move, and nothing links the Spec Cycle work yet. */
export const HANDED_CASE: Case = buildCase({
  ...BASE,
  id: "case_demo_handed",
  updated: "13:29:00",
  closed: "13:29:00",
  main_path: ["origin", "triage", "orchestrator", "outcome"],
  steps: BASE.steps.slice(0, 2),
  outcome: {
    kind: "spec_recommended",
    at: `${DAY}T13:29:00Z`,
    attempt_id: "a_orchestrator",
    stated_by: "agent",
    evidence: "recorded",
  },
  extra: {},
});
