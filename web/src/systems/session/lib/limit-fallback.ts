import type { LimitRoute } from "@compozy/client-core/transcript";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";

import type { RuntimeSpeed } from "@/lib/api-contract";
import { normalizeRuntimeACPSelections, type RuntimeSelectorValue } from "@/systems/runtime";

import type { SessionPayload, SessionRuntimeEffective, SessionRuntimeSelection } from "../types";
import { reportClock } from "./session-away";
import { formatLaterReturn } from "./session-later";

/** The reserve model that answers in place of the selected one, and the time of the return. */
export type SessionLimitFallback = NonNullable<SessionPayload["limit_fallback"]>;

/** When the limited model returns, in the local zone. */
export type LimitReturn =
  | { kind: "clock"; time: string }
  | { kind: "date"; time: string }
  | { kind: "past" }
  | { kind: "unknown" };

/** A clock time for a return on the local day of `now`, and a date for a return on another day. */
export function limitReturn(
  until: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
): LimitReturn {
  const at = new Date(until ?? Number.NaN);
  if (!until || Number.isNaN(at.getTime())) return { kind: "unknown" };
  if (at.getTime() <= now) return { kind: "past" };
  return at.toDateString() === new Date(now).toDateString()
    ? { kind: "clock", time: reportClock(until) }
    : { kind: "date", time: formatLaterReturn(until, locale) };
}

/** What a screen calls each side of the change. */
export interface LimitChangeNames {
  from: string;
  to: string;
}

/** "Claude reached its limit until 18:00. This conversation continues on GPT." */
export function limitChangeText(
  { from, to }: LimitChangeNames,
  until: string | null,
  at: string | null,
  locale: Locale
): string {
  // The line stays in the conversation, so its time reads against the day of the change.
  const changed = Date.parse(at ?? "");
  const back = limitReturn(until, Number.isNaN(changed) ? Date.now() : changed, locale);
  switch (back.kind) {
    case "clock":
      return m.transcript_limit_changed_clock({ from, to, time: back.time }, { locale });
    case "date":
      return m.transcript_limit_changed_date({ from, to, time: back.time }, { locale });
    case "past":
    case "unknown":
      return m.transcript_limit_changed_unknown({ from, to }, { locale });
  }
}

/** "GPT until 18:00", for the chip that stays in the composer during the episode. */
export function limitReserveLabel(
  model: string,
  until: string | null | undefined,
  now: number,
  locale: Locale
): string {
  const back = limitReturn(until, now, locale);
  switch (back.kind) {
    case "clock":
    case "date":
      return m.transcript_limit_reserve_until({ model, time: back.time }, { locale });
    case "past":
      // The daemon changes the model when the next turn starts, not at the clock time.
      return m.transcript_limit_reserve_next_message({ model }, { locale });
    case "unknown":
      return m.transcript_limit_reserve_for_now({ model }, { locale });
  }
}

/** The full choice for a side of the change. A selection of another model gives no settings. */
export function limitRouteChoice(
  route: LimitRoute,
  selection: SessionRuntimeSelection | SessionRuntimeEffective | null | undefined
): { value: RuntimeSelectorValue; speed: RuntimeSpeed } {
  const sameModel =
    selection?.provider === route.provider && (selection?.model ?? "") === route.model;
  const settings = sameModel ? selection : undefined;
  const acpOptions = normalizeRuntimeACPSelections(settings?.acp_options);
  return {
    value: {
      provider: route.provider,
      model: route.model,
      reasoning_effort: settings?.reasoning_effort ?? "",
      ...(acpOptions ? { acp_options: acpOptions } : {}),
    },
    speed: settings?.speed ?? "normal",
  };
}
