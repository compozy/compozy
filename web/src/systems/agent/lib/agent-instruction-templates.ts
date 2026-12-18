export type AgentInstructionTemplateGroup = "Everyday" | "Developer";

export interface AgentInstructionTemplate {
  id: string;
  group: AgentInstructionTemplateGroup;
  label: string;
  suggestedName: string;
  description: string;
  scheduleHint: string;
  body: string;
}

export const AGENT_INSTRUCTION_TEMPLATES: readonly AgentInstructionTemplate[] = [
  {
    id: "inbox-followup",
    group: "Everyday",
    label: "Inbox follow-up",
    suggestedName: "Inbox Helper",
    description: "Follows up on quiet threads and drafts polite reminders",
    scheduleHint: "Checks every 2 hours · weekday active hours",
    body: "Watch key email threads waiting on a reply.\n\n- Always read the full thread before assuming someone hasn't replied\n- Propose a short, polite follow-up draft when a deadline passes\n- Stay quiet when a reply already arrived",
  },
  {
    id: "calendar-brief",
    group: "Everyday",
    label: "Daily calendar brief",
    suggestedName: "Calendar Brief",
    description: "Sends a concise morning agenda and flags conflicts",
    scheduleHint: "Mon–Fri at 08:00 · always sends briefing",
    body: "Send a short briefing every weekday morning at 08:00.\n\n- List today's meetings with times and attendees\n- Flag double-bookings or missing agendas\n- Skip empty days",
  },
  {
    id: "personal-reminders",
    group: "Everyday",
    label: "Personal reminders",
    suggestedName: "Reminder Pal",
    description: "Tracks deadlines and nudges you before things slip",
    scheduleHint: "Runs on your scheduled dates",
    body: "Keep track of deadlines and personal follow-ups I mention in chat.\n\n- Confirm the exact date and time zone before scheduling\n- Surface a reminder only when action is due\n- Keep notes brief and calm",
  },
  {
    id: "research-monitor",
    group: "Everyday",
    label: "Research monitor",
    suggestedName: "Research Scout",
    description: "Tracks topics, launches, and release notes on schedule",
    scheduleHint: "Daily at 09:00 · quiet when nothing new",
    body: "Check my tracked sites and feeds once a day.\n\n- Summarize meaningful updates in 3 bullets with direct links\n- Ignore duplicate announcements\n- Stay quiet when nothing notable changed",
  },
  {
    id: "issues",
    group: "Developer",
    label: "Watch issues",
    suggestedName: "Triage Lead",
    description: "Watches issues and proposes the next step",
    scheduleHint: "Every 30 min · active hours",
    body: "Keep an eye on new issues.\n\n- Say what's blocked and who can unblock it\n- Suggest the next step\n- Stay quiet when nothing changed",
  },
  {
    id: "review",
    group: "Developer",
    label: "Review code",
    suggestedName: "Code Reviewer",
    description: "Reads pull requests and highlights real risks",
    scheduleHint: "On demand or every 1 hour",
    body: "Read each change before it goes in.\n\n- Say what could break, and why\n- Point to the exact place\n- Skip style opinions",
  },
];
