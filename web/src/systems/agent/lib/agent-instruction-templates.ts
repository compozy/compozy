import { locales } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
export type AgentInstructionTemplateGroup = "Everyday" | "Developer";

type StarterDescription = typeof m.agent_follows_up_on_quiet_threads_and_drafts_polite;

export interface AgentInstructionTemplate {
  id: string;
  group: AgentInstructionTemplateGroup;
  label: string;
  suggestedName: string;
  /** Returns the description in the active language, or in the given locale. */
  describe: StarterDescription;
  scheduleHint: string;
  body: string;
}

export const AGENT_INSTRUCTION_TEMPLATES: readonly AgentInstructionTemplate[] = [
  {
    id: "inbox-followup",
    group: "Everyday",
    get label() {
      return m.agent_inbox_follow_up();
    },
    suggestedName: "Inbox Helper",
    describe: m.agent_follows_up_on_quiet_threads_and_drafts_polite,
    get scheduleHint() {
      return m.agent_checks_every_2_hours_weekday_active_hours();
    },
    body: "Watch key email threads waiting on a reply.\n\n- Always read the full thread before assuming someone hasn't replied\n- Propose a short, polite follow-up draft when a deadline passes\n- Stay quiet when a reply already arrived",
  },
  {
    id: "calendar-brief",
    group: "Everyday",
    get label() {
      return m.agent_daily_calendar_brief();
    },
    suggestedName: "Calendar Brief",
    describe: m.agent_sends_a_concise_morning_agenda_and_flags_conflicts,
    get scheduleHint() {
      return m.agent_mon_fri_at_08_00_always_sends_briefing();
    },
    body: "Send a short briefing every weekday morning at 08:00.\n\n- List today's meetings with times and attendees\n- Flag double-bookings or missing agendas\n- Skip empty days",
  },
  {
    id: "personal-reminders",
    group: "Everyday",
    get label() {
      return m.agent_personal_reminders();
    },
    suggestedName: "Reminder Pal",
    describe: m.agent_tracks_deadlines_and_nudges_you_before_things_slip,
    get scheduleHint() {
      return m.agent_runs_on_your_scheduled_dates();
    },
    body: "Keep track of deadlines and personal follow-ups I mention in chat.\n\n- Confirm the exact date and time zone before scheduling\n- Surface a reminder only when action is due\n- Keep notes brief and calm",
  },
  {
    id: "research-monitor",
    group: "Everyday",
    get label() {
      return m.agent_research_monitor();
    },
    suggestedName: "Research Scout",
    describe: m.agent_tracks_topics_launches_and_release_notes_on_schedule,
    get scheduleHint() {
      return m.agent_daily_at_09_00_quiet_when_nothing_new();
    },
    body: "Check my tracked sites and feeds once a day.\n\n- Summarize meaningful updates in 3 bullets with direct links\n- Ignore duplicate announcements\n- Stay quiet when nothing notable changed",
  },
  {
    id: "issues",
    group: "Developer",
    get label() {
      return m.agent_watch_issues();
    },
    suggestedName: "Triage Lead",
    describe: m.agent_watches_issues_and_proposes_the_next_step,
    get scheduleHint() {
      return m.agent_every_30_min_active_hours();
    },
    body: "Keep an eye on new issues.\n\n- Say what's blocked and who can unblock it\n- Suggest the next step\n- Stay quiet when nothing changed",
  },
  {
    id: "review",
    group: "Developer",
    get label() {
      return m.agent_review_code();
    },
    suggestedName: "Code Reviewer",
    describe: m.agent_reads_pull_requests_and_highlights_real_risks,
    get scheduleHint() {
      return m.agent_on_demand_or_every_1_hour();
    },
    body: "Read each change before it goes in.\n\n- Say what could break, and why\n- Point to the exact place\n- Skip style opinions",
  },
];

/**
 * Reports whether a description is starter text in any language.
 * A draft keeps the description from the language that was active when the user chose the starter.
 */
export function isStarterDescription(description: string): boolean {
  return AGENT_INSTRUCTION_TEMPLATES.some(template =>
    locales.some(locale => template.describe({}, { locale }) === description)
  );
}
