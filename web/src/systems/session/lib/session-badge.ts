import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
/**
 * The one session badge → state glyph / tone / word dictionary.
 *
 * Every attention surface reads from here: sidebar rows, the attention bell,
 * the palette Sessions view, and the session window status line. Two local maps
 * used to disagree about `running`, `idle`, `hung`, and `unhealthy` and knew
 * neither new badge; this module replaces both.
 *
 * The generated contract types `SessionPayload.badge` as an open `string`
 * (the daemon owns the vocabulary in `internal/session/badge.go`), so the web
 * declares the literal union itself and funnels every raw value through
 * `toSessionBadge`. `as const satisfies Record<SessionBadgeToken, …>` makes the
 * dictionary exhaustive: a new token fails `bun-typecheck` until it has an
 * entry, exactly like `TASK_STATUS_TONE` in `@/lib/status-tone`.
 *
 * Signal grammar follows the shell-rail brand (`StateGlyph` canonical
 * mapping): needs-you reads as the amber attention dot, a failure as
 * the danger ring, work in flight as the mint running ring, and resting states
 * as neutral marks. The word tone agrees with the glyph. Where two badges share
 * a glyph (the needs-you trio, the failure trio, idle/unknown) the entry
 * `speaks`: every surface that shows the mark also shows the plain state word,
 * so no state rests on colour or a shared shape alone. The exact CLI vocabulary
 * stays one step deeper, in the accessible label and `data-*` attributes.
 */
import type { PillTone, StateGlyphState } from "@compozy/ui";

import type { SessionPayload, SessionState } from "../types";
import type { SessionWaitingOn } from "./session-pull-request";

/** The daemon's twelve-token badge vocabulary, in precedence order. */
export const SESSION_BADGES = [
  "needs-attention",
  "failed",
  "stopped",
  "waiting-for-auth",
  "waiting-for-input",
  "hung",
  "unhealthy",
  "running",
  "waiting",
  "done",
  "idle",
  "unknown",
] as const;

export type SessionBadgeToken = (typeof SESSION_BADGES)[number];

/** Mirrors `session.AttentionClass` — the daemon derives it, the web renders it. */
export type SessionAttentionClass = "needs-you" | "finished" | "none";

export interface SessionBadgeSignal {
  /** The shared work-state glyph (`StateGlyph`) at every scale. */
  state: StateGlyphState;
  /** Tone for the state word; it agrees with the glyph. */
  tone: PillTone;
  /**
   * The glyph is shared with another badge, so every surface that shows the
   * mark also shows the state word.
   */
  speaks: boolean;
  /** Exact CLI vocabulary — the accessible label and `data-*` lane. */
  label: SessionBadgeToken;
  /** Plain-language state word shown on screen. */
  displayLabel: string;
  attention: SessionAttentionClass;
}

const createBadgeSignals = (locale: Locale) =>
  ({
    // A stop whose ladder ran out without a verified death: the daemon still
    // reads `stopping` and asks the operator to retry. Needs-you by the daemon's
    // own class; nothing in the operator's work failed, the runtime is being
    // honest about what it cannot prove, so its word names that.
    "needs-attention": {
      state: "attention",
      tone: "attn",
      speaks: true,
      label: "needs-attention",
      get displayLabel() {
        return m.session_status_needs_attention({}, { locale });
      },
      attention: "needs-you",
    },
    "waiting-for-input": {
      state: "attention",
      tone: "attn",
      speaks: true,
      label: "waiting-for-input",
      get displayLabel() {
        return m.session_status_needs_your_answer({}, { locale });
      },
      attention: "needs-you",
    },
    "waiting-for-auth": {
      state: "attention",
      tone: "attn",
      speaks: true,
      label: "waiting-for-auth",
      get displayLabel() {
        return m.session_status_needs_your_approval({}, { locale });
      },
      attention: "needs-you",
    },
    failed: {
      state: "failed",
      tone: "destructive",
      speaks: true,
      label: "failed",
      get displayLabel() {
        return m.session_status_failed({}, { locale });
      },
      attention: "needs-you",
    },
    done: {
      state: "done",
      tone: "neutral",
      speaks: false,
      label: "done",
      get displayLabel() {
        return m.session_status_done({}, { locale });
      },
      attention: "finished",
    },
    running: {
      state: "running",
      tone: "neutral",
      speaks: false,
      label: "running",
      get displayLabel() {
        return m.session_status_working({}, { locale });
      },
      attention: "none",
    },
    // Idle with open work signals: never done (ADR-003). Like running, the word
    // stays neutral; the glyph alone carries the parked state. `waiting_on` picks the
    // parked glyph the sidebar already draws; this entry is the `sessions` reason,
    // and `sessionBadgeSignal(badge, "monitor")` swaps in the amber radar.
    waiting: {
      state: "delegated",
      tone: "neutral",
      speaks: true,
      label: "waiting",
      get displayLabel() {
        return m.session_status_waiting_on_sessions({}, { locale });
      },
      attention: "none",
    },
    idle: {
      state: "idle",
      tone: "neutral",
      speaks: false,
      label: "idle",
      get displayLabel() {
        return m.session_status_idle({}, { locale });
      },
      attention: "none",
    },
    hung: {
      state: "failed",
      tone: "destructive",
      speaks: true,
      label: "hung",
      get displayLabel() {
        return m.session_status_stuck({}, { locale });
      },
      attention: "none",
    },
    unhealthy: {
      state: "failed",
      tone: "destructive",
      speaks: true,
      label: "unhealthy",
      get displayLabel() {
        return m.session_status_having_trouble({}, { locale });
      },
      attention: "none",
    },
    stopped: {
      state: "stopped",
      tone: "neutral",
      speaks: false,
      label: "stopped",
      get displayLabel() {
        return m.session_status_stopped({}, { locale });
      },
      attention: "none",
    },
    unknown: {
      state: "idle",
      tone: "neutral",
      speaks: true,
      label: "unknown",
      get displayLabel() {
        return m.session_status_unknown({}, { locale });
      },
      attention: "none",
    },
  }) as const satisfies Record<SessionBadgeToken, SessionBadgeSignal>;

// Sorting and filtering reuse the same signals for every row. Only displayLabel reads a message.
const badgeSignals = {
  en: createBadgeSignals("en"),
  "pt-BR": createBadgeSignals("pt-BR"),
};

export const SESSION_BADGE_SIGNAL = (locale: Locale) => badgeSignals[locale];

const BADGE_TOKENS: ReadonlySet<string> = new Set(SESSION_BADGES);

/**
 * Narrows a raw contract badge to the rendered vocabulary. An unrecognized
 * token renders `unknown` — the honesty state — never a guessed liveness.
 */
export function toSessionBadge(badge: string | null | undefined): SessionBadgeToken {
  return badge !== null && badge !== undefined && BADGE_TOKENS.has(badge)
    ? (badge as SessionBadgeToken)
    : "unknown";
}

const WAITING_ON_MONITOR_SIGNAL = (locale: Locale): SessionBadgeSignal => ({
  state: "monitoring",
  tone: "neutral",
  speaks: true,
  label: "waiting",
  get displayLabel() {
    return m.session_status_monitoring({}, { locale });
  },
  attention: "none",
});

/** The delegated ring with its own words. A surface with room adds the time (`quotaWaitWord`). */
const WAITING_ON_QUOTA_SIGNAL = (locale: Locale): SessionBadgeSignal => ({
  state: "delegated",
  tone: "neutral",
  speaks: true,
  label: "waiting",
  get displayLabel() {
    return m.session_status_waiting_for_quota({}, { locale });
  },
  attention: "none",
});

/**
 * The badge's rendered signal. A `waiting` badge reads its reason from the
 * daemon's `waiting_on`: `monitor` draws the radar, anything else the
 * delegated ring, and `provider_quota` has its own words.
 */
export function sessionBadgeSignal(
  badge: string | null | undefined,
  waitingOn?: SessionWaitingOn | null,
  locale: Locale = getLocale()
): SessionBadgeSignal {
  const token = toSessionBadge(badge);
  if (token === "waiting" && waitingOn === "monitor") return WAITING_ON_MONITOR_SIGNAL(locale);
  if (token === "waiting" && waitingOn === "provider_quota") return WAITING_ON_QUOTA_SIGNAL(locale);
  return SESSION_BADGE_SIGNAL(locale)[token];
}

export function sessionAttentionClass(
  badge: string | null | undefined,
  locale: Locale = getLocale()
): SessionAttentionClass {
  return sessionBadgeSignal(badge, undefined, locale).attention;
}

/** The needs-you class: waiting-for-input, waiting-for-auth, failed, needs-attention. */
export function isNeedsYouBadge(
  badge: string | null | undefined,
  locale: Locale = getLocale()
): boolean {
  return sessionAttentionClass(badge, locale) === "needs-you";
}

/** The finished-unseen class is exactly `done`. It never counts toward needs-you. */
export function isFinishedBadge(
  badge: string | null | undefined,
  locale: Locale = getLocale()
): boolean {
  return sessionAttentionClass(badge, locale) === "finished";
}

const STATE_BADGE_FALLBACK: Record<SessionState, SessionBadgeToken> = {
  active: "idle",
  starting: "running",
  stopping: "running",
  stopped: "stopped",
};

/** The session's badge, falling back to its lifecycle state when the daemon sent none. */
export function sessionBadgeOf(session: Pick<SessionPayload, "badge" | "state">): string {
  return session.badge || STATE_BADGE_FALLBACK[session.state];
}

type SignalSource = Pick<SessionPayload, "badge" | "state"> &
  Partial<Pick<SessionPayload, "waiting_on" | "restart">>;

/** True when a restart stopped the turn of this session and nothing continued it yet. */
export function isInterruptedByRestart(
  session: Partial<Pick<SessionPayload, "badge" | "restart">>
): boolean {
  return session.badge === "needs-attention" && session.restart?.state === "interrupted";
}

/** The signal of a session. After a restart, its word says what the restart did to the turn. */
export function sessionSignal(
  session: SignalSource,
  locale: Locale = getLocale()
): SessionBadgeSignal {
  const signal = sessionBadgeSignal(sessionBadgeOf(session), session.waiting_on, locale);
  if (isInterruptedByRestart(session))
    return { ...signal, displayLabel: m.session_status_interrupted({}, { locale }) };
  if (signal.label === "waiting" && session.restart?.state === "continuing")
    return { ...signal, displayLabel: m.session_status_restart_continuing({}, { locale }) };
  return signal;
}
