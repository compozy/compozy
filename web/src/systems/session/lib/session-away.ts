import { heldPhrase } from "./session-pause";
import { isLostWake, pickedProposal } from "./session-report";

import type { AgentInstanceAway, AgentInstanceReport } from "@/systems/agent";

/** Client-written away lines: counts from the daemon, no model call. */
export type AwayBeat = "quiet" | "reported" | "failed" | "needs-you";

export interface AwayEvent {
  id: string;
  tone: "failed" | "unanswered" | "reported";
  title: string;
  description: string;
  time: string;
}

export interface AwayDigestView {
  firstReportId: string;
  /** Told in the digest, so they don't repeat as cards. What needs you stays out of this set. */
  foldedIds: ReadonlySet<string>;
  headline: string;
  summary: string;
  /** Set when the brake paused it while you were away: the digest says so and offers Resume. */
  paused: boolean;
  stripLabel: string;
  beats: readonly AwayBeat[];
  hours: readonly string[];
  key: readonly { beat: AwayBeat; label: string; count: number }[];
  events: readonly AwayEvent[];
}

/** Below this, the reports read fine as cards; the digest is for a lot having happened. */
const DIGEST_MIN_CHECK_INS = 6;
const SLOT_MS = 15 * 60 * 1000;
const MAX_SLOTS = 48;

const WORDS = [
  "No",
  "One",
  "Two",
  "Three",
  "Four",
  "Five",
  "Six",
  "Seven",
  "Eight",
  "Nine",
  "Ten",
  "Eleven",
  "Twelve",
];

export function countWord(count: number) {
  return WORDS[count] ?? String(count);
}

export function reportClock(iso: string) {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  return `${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")}`;
}

function beatOf(report: AgentInstanceReport): AwayBeat {
  if (report.kind === "proposal") return "needs-you";
  if (
    report.kind === "rotation_deferred" ||
    report.kind === "activity" ||
    report.kind === "scheduled_briefing"
  ) {
    return "reported";
  }
  return "failed";
}

/** A check-in that changed things with its tools (or sent a scheduled briefing). */
function activityEvent(report: AgentInstanceReport, time: string): AwayEvent {
  if (
    report.kind === "scheduled_briefing" ||
    report.reason === "scheduled_briefing" ||
    report.summary
  ) {
    return {
      id: report.id,
      tone: "reported",
      title: report.summary?.title || "Scheduled briefing",
      description: report.summary?.body || report.detail || "A scheduled briefing was delivered.",
      time,
    };
  }
  const done = report.tool_calls?.writes_done ?? 0;
  const maybe = report.tool_calls?.writes_maybe ?? 0;
  return {
    id: report.id,
    tone: "reported",
    title:
      done === 0
        ? "A check-in may have changed something"
        : `A check-in made ${done} ${done === 1 ? "change" : "changes"}`,
    description:
      maybe > 0
        ? `${maybe} ${maybe === 1 ? "call" : "calls"} may have changed something.`
        : "It used the tools you approved for check-ins.",
    time,
  };
}

function eventOf(report: AgentInstanceReport): AwayEvent {
  const time = reportClock(report.created_at);
  if (report.kind === "activity" || report.kind === "scheduled_briefing") {
    return activityEvent(report, time);
  }
  if (report.kind === "approval_expired") {
    return {
      id: report.id,
      tone: "unanswered",
      title: "A request went unanswered",
      description: expiredLine(report),
      time,
    };
  }
  if (isLostWake(report.kind, report.cause, report.reason)) {
    return {
      id: report.id,
      tone: "failed",
      title: "A wake-up didn't arrive",
      description: "An update it was waiting for never reached it.",
      time,
    };
  }
  if (report.kind === "interrupted") {
    return {
      id: report.id,
      tone: "failed",
      title: "Some work stopped",
      description: "CompozyOS restarted while it was waiting for an answer.",
      time,
    };
  }
  if (report.kind === "failure" && report.reason === "unattended") {
    return {
      id: report.id,
      tone: "failed",
      title: "It paused until you're back",
      description: "It reached its limit of steps without you.",
      time,
    };
  }
  if (report.kind === "failure" && report.reason === "context_exhausted") {
    return {
      id: report.id,
      tone: "failed",
      title: "It ran out of room",
      description:
        "The conversation is full. It continues in a new one once nothing is in the way.",
      time,
    };
  }
  if (report.kind === "failure") {
    return {
      id: report.id,
      tone: "failed",
      title: "A check didn't finish",
      description: report.detail || "It stopped before it was done.",
      time,
    };
  }
  return {
    id: report.id,
    tone: "reported",
    title: "Still in the same conversation",
    description: "You don't need to do anything.",
    time,
  };
}

function expiredLine({ tool, action, resource }: AgentInstanceReport) {
  const named = [tool && tool !== "provider" ? tool : "", action].filter(Boolean).join(" ");
  if (named && resource) return `${named} for ${resource} wasn't allowed.`;
  if (named || resource) return `${named || resource} wasn't allowed.`;
  return "It wasn't allowed.";
}

function hourLabels(start: number, end: number) {
  return [0, 1, 2, 3].map(step =>
    reportClock(new Date(start + ((end - start) * step) / 3).toISOString())
  );
}

/** `null` when the absence was short or empty: the reports stand on their own. */
export function deriveAwayDigest(
  away: AgentInstanceAway,
  agentLabel: string,
  now: number,
  messages: Parameters<typeof pickedProposal>[0] = [],
  /** From the instance read: input held for resume, and whether the brake still holds it. */
  { held = 0, pausedNow = false }: { held?: number; pausedNow?: boolean } = {}
): AwayDigestView | null {
  const reports = [...away.reports].sort((a, b) => a.created_at.localeCompare(b.created_at));
  const picked = (report: AgentInstanceReport) =>
    report.kind === "proposal" &&
    Boolean(pickedProposal(messages, report.proposals ?? [], report.created_at));
  const beat = (report: AgentInstanceReport): AwayBeat =>
    picked(report) ? "reported" : beatOf(report);
  const first = reports[0];
  const total = reports.length + away.quiet_check_ins;
  if (!first || total < DIGEST_MIN_CHECK_INS) return null;

  const firstAt = Date.parse(first.created_at);
  const start = Math.min(Date.parse(away.last_seen_at ?? first.created_at), firstAt);
  const slots = Math.min(Math.max(Math.ceil((now - start) / SLOT_MS), 8), MAX_SLOTS);
  const beats: AwayBeat[] = Array.from({ length: slots }, () => "quiet");
  for (const report of reports) {
    const slot = Math.floor(((Date.parse(report.created_at) - start) / (now - start)) * slots);
    beats[Math.min(Math.max(slot, 0), slots - 1)] = beat(report);
  }

  const needing = reports.filter(report => beat(report) === "needs-you");
  const worth = reports.filter(report => beat(report) === "reported");
  const wrong = reports.filter(report => beatOf(report) === "failed");
  const told = [...wrong, ...worth.filter(report => !picked(report))].sort((a, b) =>
    a.created_at.localeCompare(b.created_at)
  );
  const hours = Math.floor((now - start) / (60 * 60 * 1000));
  const span = hours === 1 ? "hour" : "hours";
  const decisions =
    needing.length === 0
      ? "nothing for you to decide."
      : `${countWord(needing.length).toLowerCase()} ${needing.length === 1 ? "decision" : "decisions"} for you.`;
  const mostlyQuiet = away.quiet_check_ins >= reports.length;
  const lead = mostlyQuiet ? "quiet " : "";

  const lastPause = reports
    .filter(report => report.kind === "failure" && report.reason === "unattended")
    .at(-1);
  // Told as a pause only while the brake still holds it; once resumed, it's past.
  const pause = pausedNow ? lastPause : undefined;
  const waiting = heldPhrase(held);
  const headline = pause
    ? `${hours === 0 ? "Under an hour" : `${countWord(hours)} ${span}`} of work, then it paused.`
    : hours === 0
      ? `Under an hour, ${decisions}`
      : `${countWord(hours)} ${lead}${span}, ${decisions}`;
  const checkedIn = mostlyQuiet
    ? `${agentLabel} checked in ${total} times. Most had nothing to report.`
    : `${agentLabel} checked in ${total} times.`;
  const summary = pause
    ? `${agentLabel} reached its limit at ${reportClock(pause.created_at)}.${waiting ? ` ${waiting}.` : ""}`
    : lastPause
      ? `${checkedIn} It paused at ${reportClock(lastPause.created_at)}, then you resumed it.`
      : checkedIn;

  return {
    firstReportId: first.id,
    foldedIds: new Set(told.map(report => report.id)),
    headline,
    summary,
    paused: Boolean(pause),
    stripLabel: `Heartbeats while you were away: ${needing.length} needs you, ${worth.length} worth knowing, ${wrong.length} went wrong, ${away.quiet_check_ins} with nothing to report`,
    beats,
    hours: hourLabels(start, now),
    key: [
      { beat: "needs-you", label: "Needs you", count: needing.length },
      { beat: "reported", label: "Worth knowing", count: worth.length },
      { beat: "failed", label: "Went wrong", count: wrong.length },
      { beat: "quiet", label: "Nothing to report", count: away.quiet_check_ins },
    ],
    events: told.map(eventOf),
  };
}
