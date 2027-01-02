import * as status from "@compozy/i18n/messages/session_status";
import { resolveSessionTitle } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_status";

import type { BadgeTone } from "@/components/ui";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionSummary } from "@/data/sessions";

/** The states of the shared `StateGlyph`. */
export type SessionGlyph =
  | "running"
  | "queued"
  | "delegated"
  | "monitoring"
  | "done"
  | "attention"
  | "failed"
  | "stopped"
  | "idle";

/** What a badge means, without words. A store can keep it. */
export interface SessionState {
  glyph: SessionGlyph;
  tone: BadgeTone;
  /** The session waits on the user: a request, a stop to confirm, or a failure. */
  needsYou: boolean;
}

/** One session badge as the glyph, the word, and the tone that every screen draws. */
export interface SessionSignal extends SessionState {
  label: string;
}

/** The one name of the sessions that wait on the user (glossary: Needs you). */
export const needsYouLabel = (locale: Locale) => m.mobile_status_needs_you({}, { locale });

type Badge = SessionSummary["badge"];

const ATTENTION: SessionState = { glyph: "attention", tone: "warning", needsYou: true };
const FAILED: SessionState = { glyph: "failed", tone: "destructive", needsYou: true };
const TROUBLE: SessionState = { ...FAILED, needsYou: false };
const quiet = (glyph: SessionGlyph): SessionState => ({ glyph, tone: "muted", needsYou: false });

interface BadgeEntry {
  state: SessionState;
  word: (inputs: Record<string, never>, options: { locale: Locale }) => string;
}

/** The badge dictionary of the desktop (`web/src/systems/session/lib/session-badge.ts`). */
const BADGES: Record<Badge, BadgeEntry> = {
  "needs-attention": { state: ATTENTION, word: m.mobile_status_needs_attention },
  "waiting-for-input": { state: ATTENTION, word: m.mobile_status_needs_your_answer },
  "waiting-for-auth": { state: ATTENTION, word: m.mobile_status_needs_your_approval },
  failed: { state: FAILED, word: m.mobile_status_failed },
  hung: { state: TROUBLE, word: m.mobile_status_stuck },
  unhealthy: { state: TROUBLE, word: m.mobile_status_having_trouble },
  running: {
    state: { glyph: "running", tone: "success", needsYou: false },
    word: m.mobile_status_working,
  },
  waiting: { state: quiet("delegated"), word: m.mobile_status_waiting_on_sessions },
  done: { state: quiet("done"), word: m.mobile_status_done },
  idle: { state: quiet("idle"), word: m.mobile_status_idle },
  stopped: { state: quiet("stopped"), word: m.mobile_status_stopped },
  unknown: { state: quiet("idle"), word: m.mobile_status_unknown },
};

const MONITORING: BadgeEntry = {
  state: quiet("monitoring"),
  word: m.mobile_status_monitoring,
};

const WAITING_FOR_QUOTA: BadgeEntry = {
  state: quiet("delegated"),
  word: status.session_status_waiting_for_quota,
};

/** A restart stopped the turn of the session, and nothing continued it yet. */
const INTERRUPTED: BadgeEntry = { state: ATTENTION, word: status.session_status_interrupted };

const CONTINUING: BadgeEntry = {
  state: quiet("delegated"),
  word: status.session_status_restart_continuing,
};

type BadgeSource = Pick<SessionSummary, "badge"> &
  Partial<Pick<SessionSummary, "waiting_on" | "attention_acknowledged" | "restart">>;

/** A badge that this build does not know reads "Unknown". */
function entryOf({ badge, waiting_on, attention_acknowledged, restart }: BadgeSource): BadgeEntry {
  if (attention_acknowledged)
    return { state: quiet("delegated"), word: status.session_status_answer_pending };
  if (badge === "needs-attention" && restart?.state === "interrupted") return INTERRUPTED;
  if (badge === "waiting" && restart?.state === "continuing") return CONTINUING;
  if (badge === "waiting" && waiting_on === "monitor") return MONITORING;
  if (badge === "waiting" && waiting_on === "provider_quota") return WAITING_FOR_QUOTA;
  return BADGES[badge] ?? BADGES.unknown;
}

/** The state of a session, for code that shows no word. */
export const sessionState = (session: BadgeSource): SessionState => entryOf(session).state;

/** The signal of a session, in words. */
export function sessionStatus(session: BadgeSource, locale: Locale): SessionSignal {
  const { state, word } = entryOf(session);
  return { ...state, label: word({}, { locale }) };
}

/**
 * The signal of a session whose computer does not answer. `label` is the translated status line of
 * the computer.
 */
export const staleStatus = (label: string): SessionSignal => ({ ...BADGES.idle.state, label });

/** The title of a session that has none yet. */
export const untitledSession = (locale: Locale) => m.mobile_status_new_session({}, { locale });

export function sessionTitle(session: SessionSummary, locale: Locale): string {
  return resolveSessionTitle(session) ?? untitledSession(locale);
}

/** Identify a request even when projects share a name across profiles. */
export function sessionPlace(
  session: {
    readonly workspace_id?: string | null;
    readonly workspace_name?: string | null;
    readonly profile_name?: string | null;
  },
  locale: Locale
): string | null {
  const profile = session.profile_name;
  return (
    [projectName(session, locale), profile !== "default" && profile].filter(Boolean).join(" · ") ||
    null
  );
}

/** The project of a session, or null while the phone does not know its name. */
export function projectName(
  session: { readonly workspace_id?: string | null; readonly workspace_name?: string | null },
  locale: Locale
): string | null {
  if (session.workspace_id === ALL_PROJECTS_ID) return m.mobile_status_all_projects({}, { locale });
  return session.workspace_name ?? null;
}
