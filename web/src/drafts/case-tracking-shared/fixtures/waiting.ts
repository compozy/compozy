/** Flow 6: a stuck session continues after a message, and another one waits for the operator. */
import type { Attempt, Case } from "../model";
import {
  after,
  askedBy,
  buildCase,
  collected,
  outsideMessage,
  picked,
  signal,
  source,
  type AttemptSeed,
} from "./build";

type Request = NonNullable<Attempt["waiting_for"]>;

/** More sessions of the Implementer that ask at the same time. */
type OtherAsk = Pick<AttemptSeed, "title" | "asked"> & { waiting_for: Request };

const waitingCase = (id: string, waiting_for: Request, others: readonly OtherAsk[] = []): Case =>
  buildCase({
    id,
    title: "Loyalty points are counted twice on split orders",
    state: "needs_operator",
    day: "2026-12-22",
    opened: "08:30:00",
    updated: "12:06:00",
    origin: source("Storefront errors", [
      signal(
        "STOREFRONT-DEMO-52",
        "Loyalty balance differs from the order history",
        "2026-12-22T08:21:00Z"
      ),
    ]),
    main_path: ["origin", "triage", "orchestrator", "implementer"],
    steps: [
      {
        id: "triage",
        label: "Triage",
        agent: "triage",
        attempts: [
          {
            id: "a_checkin",
            title: "Heartbeat, 08:30",
            status: "completed",
            started_at: "08:30:00",
            ended_at: "08:31:20",
            returned: "1 new signal. Proposed: fix the double loyalty points.",
            proposes: true,
            cause: collected(),
          },
          {
            id: "a_triage",
            title: "Fix the double loyalty points",
            status: "completed",
            started_at: "08:40:00",
            ended_at: "08:52:10",
            asked: "Fix the double loyalty points.",
            returned: "A split order adds its points once for each part. Asked for a fix.",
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
            id: "a_orchestrator_1",
            session: "orchestrator_6",
            title: "Count loyalty points once for each order",
            status: "stalled",
            started_at: "08:51:00",
            ended_at: "09:06:30",
            asked: "Count loyalty points once for each order. Correct the balances that are wrong.",
            returned: "Waiting for the list of the orders that were split.",
            cause: askedBy("a_triage"),
          },
          {
            id: "a_orchestrator_2",
            session: "orchestrator_6",
            title: "Count loyalty points once for each order",
            status: "waiting",
            waiting_on: "child",
            started_at: "10:42:00",
            asked: "The list is in the report of last week. Continue with the fix.",
            cause: outsideMessage({ session: null, title: "Weekly order report" }),
            relation: after("a_orchestrator_1", "resumed"),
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
            title: "Correct the loyalty balances",
            status: "waiting",
            waiting_on: "operator",
            started_at: "10:44:30",
            asked: "Fix the calculation, then correct the balances of 1,204 customers.",
            waiting_for,
            cause: askedBy("a_orchestrator_2"),
          },
          ...others.map((ask, index): AttemptSeed => ({
            ...ask,
            id: `a_implementer_${index + 2}`,
            status: "waiting",
            waiting_on: "operator",
            started_at: `10:4${index + 5}:00`,
            cause: askedBy("a_orchestrator_2"),
            relation: after("a_implementer", "separate"),
          })),
        ],
      },
    ],
  });

const BALANCES: Request = {
  kind: "clarify",
  title: "The fix is ready. Can I change the balances of 1,204 customers in production?",
  since: "11:00:30",
};

export const WAITING_CASE = waitingCase("case_demo_waiting", BALANCES);

const OTHERS: readonly OtherAsk[] = [
  {
    title: "Tell the customers about the correction",
    asked: "Write the email for the customers with a wrong balance.",
    waiting_for: { kind: "clarify", title: "Which address sends the email?", since: "10:58:20" },
  },
  {
    title: "Save the old balances",
    asked: "Save the balances before the correction.",
    waiting_for: { kind: "permission", since: "11:04:00" },
  },
  {
    title: "Check the orders of the last year",
    asked: "Find the split orders of the last year.",
    waiting_for: {
      kind: "clarify",
      title: "Do canceled orders count?",
      since: "11:09:00",
    },
  },
  {
    title: "Update the loyalty report",
    asked: "Use the correct points in the weekly report.",
    waiting_for: {
      kind: "clarify",
      title: "Do I correct the reports that were already sent?",
      since: "11:15:00",
    },
  },
];

/** Two sessions need the operator. The second one asked first. */
export const TWO_WAITING_CASE = waitingCase("case_demo_waiting_two", BALANCES, OTHERS.slice(0, 1));
export const FIVE_WAITING_CASE = waitingCase("case_demo_waiting_five", BALANCES, OTHERS);

/** The same stop with a permission request that has no title. */
export const PERMISSION_CASE = waitingCase("case_demo_permission", {
  kind: "permission",
  since: "11:00:30",
});
