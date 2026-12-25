import * as m from "@compozy/i18n/messages/web_routes";
import { parsePositiveDurationMilliseconds } from "@/systems/settings";

const unitMs = { min: 60_000, s: 1_000 } as const;
const suffix = { min: "m", s: "s" } as const;

export const browserTimes = [
  {
    key: "idle_tab_timeout",
    label: m.web_routes_unused_tabs_sleep_after,
    description: m.web_routes_a_sleeping_tab_stays_in_its_place_and,
    unit: "min",
    min: 1,
    max: 1440,
  },
  {
    key: "finished_tab_timeout",
    label: m.web_routes_finished_agents_tabs_sleep_after,
    description: m.web_routes_0_puts_them_to_sleep_at_once,
    unit: "min",
    min: 0,
    max: 1440,
  },
  {
    key: "human_control_timeout",
    label: m.web_routes_your_control_ends_after,
    description: m.web_routes_the_agent_can_continue_after_this_time_without,
    unit: "s",
    min: 5,
    max: 3600,
  },
] as const;

export type BrowserTime = (typeof browserTimes)[number];
/** A computer with an older daemon does not send these values. */
export type BrowserTimeValues = Partial<Record<BrowserTime["key"], string | null>>;

function milliseconds(duration: string) {
  return /^0+(ns|us|ms|s|m|h)(0+(ns|us|ms|s|m|h))*$/.test(duration)
    ? 0
    : parsePositiveDurationMilliseconds(duration);
}

/** The number that the field shows for a saved duration. */
export function timeAmount(duration: string, { unit }: BrowserTime) {
  const time = milliseconds(duration);
  return time === undefined ? "" : String(Number((time / unitMs[unit]).toFixed(3)));
}

/** The duration for a typed number. The saved text returns when the time is the same. */
export function timeDuration(amount: string, { unit }: BrowserTime, saved?: string | null) {
  if (!amount.trim() || !Number.isFinite(Number(amount))) return "";
  const duration = Number(amount) === 0 ? "0s" : amount.trim() + suffix[unit];
  return saved && milliseconds(saved) === milliseconds(duration) ? saved : duration;
}

/** A saved time can come from the config file, so only a changed time must be in the range. */
export function timeIsInvalid(value: string, time: BrowserTime, saved?: string | null) {
  if (value === saved) return false;
  const amount = timeAmount(value, time);
  return !/^\d+$/.test(amount) || Number(amount) < time.min || Number(amount) > time.max;
}

export function timesAreInvalid(values: BrowserTimeValues, saved: BrowserTimeValues = {}) {
  return browserTimes.some(time => {
    const value = values[time.key];
    return typeof value === "string" && timeIsInvalid(value, time, saved[time.key]);
  });
}
