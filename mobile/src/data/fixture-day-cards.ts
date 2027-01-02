import type { DayCard } from "@compozy/client-core/always-on";

import { agentMessage, fixtureTranscript } from "./fixture-transcripts";
import type { TranscriptMessage } from "./sessions";

const INSTANCE = "inst_ledger";
const SUNDAY = { day: "2026-12-20", anchor_report_id: "rep_day_sunday" };
const MONDAY = { day: "2026-12-21", anchor_report_id: "rep_day_monday" };

/** Monday of two schedules: one item is new, one has a page, and two are finished. */
export const fixtureDayCard: DayCard = {
  ...MONDAY,
  instance_id: INSTANCE,
  time_zone: "America/Sao_Paulo",
  revision: 3,
  checked_at: "2026-12-21T14:30:00Z",
  updated_at: "2026-12-21T14:30:00Z",
  sections: [
    {
      job_id: "job_brief",
      title: "Morning brief",
      body: "One purchase order and one text need you.",
      incomplete: false,
      quiet: false,
      items: [
        {
          key: "order",
          title: "Purchase order 1182 for the design tools has no approval",
          state: "pending",
          resource_ref: "https://example.com/orders/1182",
        },
        { key: "copy", title: "Review the checkout copy from Thursday", state: "pending" },
        { key: "invoice", title: "Send the December invoice to Northwind", state: "done" },
        { key: "room", title: "Confirm the room for Wednesday", state: "done" },
      ],
    },
    {
      job_id: "job_inbox",
      title: "Inbox and calendar",
      body: "One call moved.",
      incomplete: false,
      quiet: false,
      items: [
        {
          key: "call",
          title: "The roadmap call moved to 16:30 and waits for your answer",
          state: "pending",
          new_at: "2026-12-21T14:30:00Z",
        },
        { key: "support", title: "Two support threads have no answer since Friday", state: "info" },
      ],
    },
  ],
};

/**
 * One schedule has nothing open now, the last check of the other one did not finish, and two notices
 * came above the daily limit.
 */
export const fixtureQuietDayCard: DayCard = {
  ...fixtureDayCard,
  sections: [
    {
      job_id: "job_brief",
      title: "Scheduled briefing",
      body: "No items matched for this briefing.",
      incomplete: false,
      quiet: true,
      items: [],
    },
    { ...fixtureDayCard.sections[1]!, incomplete: true },
    {
      job_id: "_notices",
      title: "The nightly import finished",
      body: "All 412 rows are in the ledger.",
      incomplete: false,
      quiet: false,
      items: [
        { key: "notice_2", title: "The nightly import finished", state: "info" },
        { key: "notice_1", title: "The nightly import started", state: "info" },
      ],
    },
  ],
};

/** The cards of the computer, the newest day first. */
export const fixtureDayCards: DayCard[] = [
  fixtureDayCard,
  {
    ...fixtureDayCard,
    ...SUNDAY,
    revision: 1,
    checked_at: "2026-12-20T12:00:00Z",
    updated_at: "2026-12-20T12:00:00Z",
    sections: [
      {
        job_id: "job_brief",
        title: "Morning brief",
        body: "- The weekend import finished.\n- No partner waits for an answer.",
        incomplete: false,
        quiet: false,
        items: [],
      },
    ],
  },
];

/** A report of a schedule. The first one of a day keeps the card, and a later one points to it. */
export function dayReportMessage(
  id: string,
  card: Pick<DayCard, "day" | "anchor_report_id" | "revision">,
  {
    kind = "scheduled_briefing",
    title = "Morning brief",
    body = "",
    at = `${card.day}T12:00:00Z`,
  } = {}
): TranscriptMessage {
  const { day, anchor_report_id, revision } = card;
  const ref = { day, anchor_report_id, revision };
  const opens = id === anchor_report_id;
  return agentMessage(id, [
    {
      type: "data-compozy-report",
      data: {
        report_id: id,
        instance_id: INSTANCE,
        kind,
        created_at: at,
        payload: {
          summary: { title, body },
          ...(opens ? { day_card: { ...fixtureDayCard, ...ref } } : { day_card_ref: ref }),
        },
      },
    },
  ]);
}

/** Two days of an always-on agent, with three runs on the second day. */
export const fixtureDayReportsTranscript = fixtureTranscript([
  dayReportMessage(
    SUNDAY.anchor_report_id,
    { ...SUNDAY, revision: 1 },
    {
      body: "The weekend import finished.",
    }
  ),
  dayReportMessage(
    MONDAY.anchor_report_id,
    { ...MONDAY, revision: 1 },
    {
      body: "One purchase order needs you.",
    }
  ),
  dayReportMessage(
    "rep_monday_2",
    { ...MONDAY, revision: 2 },
    {
      title: "Inbox and calendar",
      body: "Two support threads have no answer.",
      at: "2026-12-21T13:30:00Z",
    }
  ),
  dayReportMessage(
    "rep_monday_3",
    { ...MONDAY, revision: 3 },
    {
      title: "Inbox and calendar",
      body: "One call moved.",
      at: "2026-12-21T14:30:00Z",
    }
  ),
]);
