import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";

import type { TerminalInputRequest } from "../types";
/**
 * How long an unanswered question has left.
 *
 * The daemon says when a request ends (`expires_at`). A prompt that the daemon
 * found stays open while it stays on screen, so it has no end to show. An older
 * daemon says neither, and its requests live 15 minutes. Saying how long is left
 * is more useful than saying how long ago it was asked — the reader's decision
 * is whether there is still time to answer.
 */

const UNSTATED_LIFETIME_MS = 15 * 60_000;
const MINUTE_MS = 60_000;

export type TerminalInputLifetime = Pick<
  TerminalInputRequest,
  "requested_at" | "expires_at" | "source"
>;

export interface TerminalInputExpiry {
  /** Already phrased for the surface. Empty when the request has no end to show. */
  label: string;
  expired: boolean;
}

/** Epoch ms at which the request ends, or null when nothing says so. */
function requestDeadline(request: TerminalInputLifetime): number | null {
  const stated = request.expires_at ? Date.parse(request.expires_at) : Number.NaN;
  if (!Number.isNaN(stated)) return stated;
  if (request.source === "detected") return null;
  const asked = Date.parse(request.requested_at);
  return Number.isNaN(asked) ? null : asked + UNSTATED_LIFETIME_MS;
}

export function terminalInputExpiry(
  request: TerminalInputLifetime,
  now: number = Date.now(),
  locale = getLocale()
): TerminalInputExpiry {
  const deadline = requestDeadline(request);
  if (deadline === null) return { label: "", expired: false };
  const remaining = deadline - now;
  if (remaining <= 0) return { label: m.terminal_expired({}, { locale }), expired: true };
  const minutes = Math.max(1, Math.ceil(remaining / MINUTE_MS));
  return { label: m.terminal_expires_in_minutes_m({ minutes }, { locale }), expired: false };
}
