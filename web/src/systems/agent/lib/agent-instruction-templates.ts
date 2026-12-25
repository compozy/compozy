import { locales } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
export type AgentInstructionTemplateGroup = "Everyday" | "Developer";

type StarterMessage = typeof m.agent_follows_up_on_quiet_threads_and_drafts_polite;

export interface AgentInstructionTemplate {
  id: string;
  group: AgentInstructionTemplateGroup;
  label: StarterMessage;
  suggestedName: StarterMessage;
  /** Returns the description in the active language, or in the given locale. */
  describe: StarterMessage;
  scheduleHint: StarterMessage;
  body: StarterMessage;
}

export const AGENT_INSTRUCTION_TEMPLATES: readonly AgentInstructionTemplate[] = [
  {
    id: "inbox-followup",
    group: "Everyday",
    label: m.agent_inbox_follow_up,
    suggestedName: m.agent_starter_inbox_name,
    describe: m.agent_follows_up_on_quiet_threads_and_drafts_polite,
    scheduleHint: m.agent_checks_every_2_hours_weekday_active_hours,
    body: m.agent_starter_inbox_body,
  },
  {
    id: "calendar-brief",
    group: "Everyday",
    label: m.agent_daily_calendar_brief,
    suggestedName: m.agent_starter_calendar_name,
    describe: m.agent_sends_a_concise_morning_agenda_and_flags_conflicts,
    scheduleHint: m.agent_mon_fri_at_08_00_always_sends_briefing,
    body: m.agent_starter_calendar_body,
  },
  {
    id: "personal-reminders",
    group: "Everyday",
    label: m.agent_personal_reminders,
    suggestedName: m.agent_starter_reminders_name,
    describe: m.agent_tracks_deadlines_and_nudges_you_before_things_slip,
    scheduleHint: m.agent_runs_on_your_scheduled_dates,
    body: m.agent_starter_reminders_body,
  },
  {
    id: "research-monitor",
    group: "Everyday",
    label: m.agent_research_monitor,
    suggestedName: m.agent_starter_research_name,
    describe: m.agent_tracks_topics_launches_and_release_notes_on_schedule,
    scheduleHint: m.agent_daily_at_09_00_quiet_when_nothing_new,
    body: m.agent_starter_research_body,
  },
  {
    id: "issues",
    group: "Developer",
    label: m.agent_watch_issues,
    suggestedName: m.agent_starter_issues_name,
    describe: m.agent_watches_issues_and_proposes_the_next_step,
    scheduleHint: m.agent_every_30_min_active_hours,
    body: m.agent_starter_issues_body,
  },
  {
    id: "review",
    group: "Developer",
    label: m.agent_review_code,
    suggestedName: m.agent_starter_review_name,
    describe: m.agent_reads_pull_requests_and_highlights_real_risks,
    scheduleHint: m.agent_on_demand_or_every_1_hour,
    body: m.agent_starter_review_body,
  },
];

/**
 * Reports whether a text is this starter text in any language.
 * A draft keeps the text from the language that was active when the user chose the starter.
 */
export function isStarterText(message: StarterMessage, text: string): boolean {
  return locales.some(locale => message({}, { locale }) === text);
}
