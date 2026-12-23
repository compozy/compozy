/**
 * Flow 10: another domain, two agents, no code. The first version records its end through the Heartbeat
 * source. A result kind of the origin itself is a future contract (ADR-005), shown in states of its own.
 */
import type { Case } from "../model";
import { askedBy, buildCase, collected, signal, source, type CaseSeed } from "./build";

const LETTER = {
  id: "case_demo_letter",
  title: "Invoice 2041 is 12 days late",
  state: "resolved",
  day: "2026-12-17",
  opened: "07:00:10",
  // The heartbeat of the next morning reports the invoice with `status: "resolved"`.
  updated: "2026-12-18T07:00:12Z",
  closed: "2026-12-18T07:00:12Z",
  origin: source("Accounts receivable", [
    signal("invoice-2041", "Invoice 2041, 12 days late", "2026-12-17T07:00:00Z", {
      summary: "Two earlier reminders. The customer answered the last one.",
    }),
  ]),
  main_path: ["origin", "billing", "writer", "outcome"],
  outcome: {
    kind: "resolved",
    strength: 3,
    at: "2026-12-18T07:00:12Z",
    stated_by: "origin",
    evidence: "recorded",
  },
  steps: [
    {
      id: "billing",
      label: "Billing Watch",
      agent: "billing-watch",
      attempts: [
        {
          id: "a_billing",
          title: "Late invoices, 07:00",
          status: "completed",
          started_at: "07:00:10",
          ended_at: "07:19:20",
          asked: "Check the late invoices of today.",
          returned: "Invoice 2041 needs a third reminder with a payment plan.",
          cause: collected(),
        },
      ],
    },
    {
      id: "writer",
      label: "Letter Writer",
      agent: "letter-writer",
      attempts: [
        {
          id: "a_writer",
          title: "Third reminder for invoice 2041",
          status: "completed",
          started_at: "07:04:00",
          ended_at: "07:17:30",
          asked: "Write a polite third reminder. Offer to pay in three parts.",
          returned: "The letter is ready and mentions the last answer of the customer.",
          cause: askedBy("a_billing"),
        },
      ],
    },
  ],
} satisfies CaseSeed;

export const LETTER_CASE: Case = buildCase(LETTER);

const FUTURE: CaseSeed = {
  ...LETTER,
  id: "case_demo_letter_future",
  state: "delivered",
  updated: "07:19:40",
  closed: "07:19:40",
  origin: { ...LETTER.origin, kind: "extension_source", source_ref: "billing/late-invoices" },
};
const REMINDER = {
  kind: "billing.reminder_sent",
  label: "Reminder sent to the customer",
  url: "https://billing.example.com/invoices/2041",
  at: "2026-12-17T07:19:40Z",
  attempt_id: "a_writer",
  stated_by: "origin",
  evidence: "recorded",
} as const;

/** Future contract: the origin has a result kind of its own and declares its strength. */
export const FUTURE_RESULT_CASE: Case = buildCase({
  ...FUTURE,
  outcome: { ...REMINDER, strength: 2 },
});

/** Future contract: the same kind without a declared strength is not a success. */
export const UNKNOWN_RESULT_CASE: Case = buildCase({
  ...FUTURE,
  id: "case_demo_letter_unknown",
  state: "settled",
  outcome: { ...REMINDER, strength: 0 },
});
