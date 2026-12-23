/** Flow 10: another domain, two agents, no code. The origin gives the words of the result. */
import type { Case } from "../model";
import { askedBy, buildCase, collected, signal, source } from "./build";

export const LETTER_CASE: Case = buildCase({
  id: "case_demo_letter",
  title: "Invoice 2041 is 12 days late",
  state: "delivered",
  day: "2026-12-17",
  opened: "07:00:10",
  updated: "07:19:40",
  closed: "07:19:40",
  origin: source(
    "Accounts receivable",
    [
      signal("invoice-2041", "Invoice 2041, 12 days late", "2026-12-17T07:00:00Z", {
        summary: "Two earlier reminders. The customer answered the last one.",
      }),
    ],
    { kind: "extension_source", source_ref: "billing/late-invoices" }
  ),
  main_path: ["origin", "billing", "writer", "outcome"],
  outcome: {
    kind: "billing.reminder_sent",
    label: "Reminder sent to the customer",
    url: "https://billing.example.com/invoices/2041",
    at: "2026-12-17T07:19:40Z",
    attempt_id: "a_writer",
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
});
