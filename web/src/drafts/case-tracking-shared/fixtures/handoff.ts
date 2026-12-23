/**
 * Flow 5: the Implementer refuses the task in its reply, another agent supplies the missing
 * context, and the same Orchestrator session continues. Synthetic data only.
 *
 * The Implementer states the refusal, so it counts as a failure. An agent that only writes it in its
 * reply leaves a `completed` attempt, and the reply is the only sign.
 */
import type { Case } from "../model";
import {
  after,
  askedBy,
  buildCase,
  collected,
  messageFrom,
  noCaller,
  picked,
  pullRequest,
  signal,
  source,
  type CaseSeed,
} from "./build";

const DAY = "2026-12-21";

function seed(stated: boolean): CaseSeed {
  return {
    id: stated ? "case_demo_handoff" : "case_demo_handoff_unstated",
    title: "Checkout summary crashes when a guest cart has no currency",
    state: "delivered",
    day: DAY,
    opened: "09:12:04",
    updated: "11:52:40",
    closed: "11:52:40",
    origin: source("Storefront errors", [
      signal(
        "STOREFRONT-DEMO-41",
        "TypeError: Cannot read properties of undefined (reading 'currency')",
        `${DAY}T09:04:10Z`,
        { summary: "128 events from 94 users in the last hour, first seen in release 4.18.0." }
      ),
    ]),
    main_path: ["origin", "triage", "investigator", "orchestrator", "implementer", "outcome"],
    outcome: pullRequest(318, "merged", `${DAY}T11:52:40Z`, "a_implementer_2"),
    steps: [
      {
        id: "triage",
        label: "Triage",
        agent: "triage",
        attempts: [
          {
            id: "a_checkin",
            title: "Heartbeat, 09:12",
            status: "completed",
            started_at: "09:12:04",
            ended_at: "09:13:20",
            returned: "1 new signal. Proposed: look into the checkout summary crash.",
            proposes: true,
            cause: collected(),
          },
          {
            id: "a_triage",
            title: "Look into the checkout summary crash",
            status: "completed",
            started_at: "09:14:02",
            ended_at: "09:34:10",
            asked: "Look into the checkout summary crash.",
            returned: "The cause is known and the fix is small. Handed to the Orchestrator.",
            cause: picked("a_checkin"),
          },
        ],
      },
      {
        id: "investigator",
        label: "Investigator",
        agent: "investigator",
        attempts: [
          {
            id: "a_investigator",
            title: "Why does the checkout summary crash?",
            status: "completed",
            started_at: "09:15:11",
            ended_at: "09:31:48",
            asked: "Find out why the checkout summary crashes and whether a code change is needed.",
            returned:
              "The cart loader drops the currency for guest carts. A fix in one file is enough.",
            native_subagents: 2,
            cause: askedBy("a_triage"),
          },
        ],
      },
      {
        id: "orchestrator",
        label: "Orchestrator",
        agent: "orchestrator",
        attempts: [
          {
            id: "a_orchestrator_1",
            session: "orchestrator",
            turn_id: "turn_demo_1",
            title: "Fix the guest cart currency",
            status: "stalled",
            started_at: "09:33:32",
            ended_at: "09:44:05",
            asked: "Fix the guest cart currency. Keep the change small.",
            returned: "Blocked. The task does not say which currency a guest cart uses.",
            cause: askedBy("a_triage"),
          },
          {
            id: "a_orchestrator_2",
            session: "orchestrator",
            turn_id: "turn_demo_2",
            title: "Fix the guest cart currency",
            status: "completed",
            started_at: "11:05:40",
            ended_at: "11:42:18",
            asked:
              "Guest carts use the default currency of the store. It is in the store settings.",
            returned: "The fix is ready in pull request #318, with a test for guest carts.",
            cause: messageFrom("a_guide"),
            relation: after("a_orchestrator_1", "resumed"),
          },
        ],
      },
      {
        id: "guide",
        label: "Storefront Guide",
        agent: "storefront-guide",
        attached_to: "orchestrator",
        attempts: [
          {
            id: "a_guide",
            title: "Storefront Guide",
            status: "completed",
            started_at: "11:03:55",
            ended_at: "11:05:36",
            returned:
              "Guest carts use the default currency of the store. It is in the store settings.",
            cause: noCaller(),
          },
        ],
      },
      {
        id: "implementer",
        label: "Implementer",
        agent: "implementer",
        attempts: [
          {
            id: "a_implementer_1",
            idempotency_key: "storefront-demo-41-fix",
            title: "Add a fallback currency for guest carts",
            status: "completed",
            started_at: "09:35:20",
            ended_at: "09:43:12",
            asked: "Add a fallback currency for guest carts.",
            returned:
              "I did not start. The task asks for a fallback currency but does not say which one.",
            stated: stated
              ? {
                  kind: "rejected",
                  by: "agent",
                  at: `${DAY}T09:43:12Z`,
                  note: "The task names no fallback currency.",
                }
              : undefined,
            cause: askedBy("a_orchestrator_1"),
          },
          {
            id: "a_implementer_2",
            idempotency_key: "storefront-demo-41-fix-context",
            title: "Use the store currency for guest carts",
            status: "completed",
            started_at: "11:07:14",
            ended_at: "11:39:50",
            asked: "Use the default currency of the store for guest carts. Add a test.",
            returned: "Changed 2 files and added 3 tests. All checks pass.",
            cause: askedBy("a_orchestrator_2"),
            relation: after("a_implementer_1", stated ? "retry" : "again"),
          },
        ],
      },
    ],
    extra: {
      gaps: [
        { id: "g_guide", kind: "link_missing", between: ["", "a_guide"], at: `${DAY}T11:03:55Z` },
      ],
    },
  };
}

export const HANDOFF_CASE: Case = buildCase(seed(true));
export const HANDOFF_UNSTATED_CASE: Case = buildCase(seed(false));
