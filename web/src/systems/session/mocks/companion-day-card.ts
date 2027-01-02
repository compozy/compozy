import type { AgentDayCard } from "@/systems/agent/companion-view";

import type { CompanionToday } from "../lib/day-card";

/** Monday of two schedules: one item is new, and the finished ones stay until the day ends. */
export const dayCardFixture: AgentDayCard = {
  instance_id: "ainst-1",
  day: "2026-12-28",
  time_zone: "America/Sao_Paulo",
  anchor_report_id: "arpt-day-1",
  revision: 2,
  checked_at: "2026-12-28T18:30:00Z",
  updated_at: "2026-12-28T18:30:00Z",
  sections: [
    {
      job_id: "job-brief",
      title: "Morning brief",
      body: "One purchase order and one text need you.",
      incomplete: false,
      quiet: false,
      items: [
        {
          key: "order-1182",
          title: "Ana has not approved purchase order 1182 for the design tools",
          state: "pending",
          resource_ref: "https://example.com/orders/1182",
        },
        {
          key: "checkout-copy",
          title: "Review the checkout copy that Bruno sent on Thursday",
          state: "pending",
        },
        { key: "invoice", title: "Send the December invoice to Northwind", state: "done" },
        { key: "room", title: "Confirm the room for Wednesday", state: "done" },
      ],
    },
    {
      job_id: "job-inbox",
      title: "Inbox and calendar",
      body: "Lucas moved one call.",
      incomplete: false,
      quiet: false,
      items: [
        {
          key: "roadmap-call",
          title: "Lucas moved the roadmap call to 16:30 and asks you to confirm",
          state: "pending",
          new_at: "2026-12-28T18:30:00Z",
        },
        {
          key: "support",
          title: "Two support threads from Northwind have no answer since Friday",
          state: "info",
        },
      ],
    },
  ],
};

/** The inbox did not answer at the last check, so its items stay from the check before. */
export const incompleteDayCardFixture: AgentDayCard = {
  ...dayCardFixture,
  sections: dayCardFixture.sections.map(section =>
    section.job_id === "job-inbox" ? { ...section, incomplete: true } : section
  ),
};

/** The first check of the day did not finish, so nothing is known yet. */
export const unreadDayCardFixture: AgentDayCard = {
  ...dayCardFixture,
  revision: 0,
  sections: [
    { job_id: "job-inbox", title: "", body: "", incomplete: true, quiet: false, items: [] },
  ],
};

/** Each schedule ran and found nothing. */
export const quietDayCardFixture: AgentDayCard = {
  ...dayCardFixture,
  revision: 0,
  sections: [
    {
      job_id: "job-brief",
      title: "Scheduled briefing",
      body: "No items matched for this briefing.",
      incomplete: false,
      quiet: true,
      items: [],
    },
  ],
};

/** Two notices above the daily limit, on a day without a report: no schedule and no anchor. */
export const noticesDayCardFixture: AgentDayCard = {
  ...dayCardFixture,
  anchor_report_id: "",
  revision: 0,
  sections: [
    {
      job_id: "_notices",
      title: "The staging build is ready",
      body: "You can open it now.",
      incomplete: false,
      quiet: false,
      items: [
        { key: "notice-2", title: "The staging build is ready", state: "info" },
        { key: "notice-1", title: "Bruno answered the checkout thread", state: "info" },
      ],
    },
  ],
};

export const companionTodayFixture: CompanionToday = {
  card: dayCardFixture,
  loading: false,
  failed: false,
  onRetry: () => undefined,
  notices: { used: 4, limit: 6, onChangeLimit: () => undefined },
};
