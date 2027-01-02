import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { localeFormatter } from "@compozy/ui";

const clock = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const day = localeFormatter(Intl.DateTimeFormat, { month: "short", day: "numeric" });

/** Formats one instant for a reader whose clock shows `now`. */
export type TerminalMomentFormat = (iso: string, now: Date, locale: Locale) => string;

function read(iso: string, now: Date, locale: Locale) {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return null;
  return {
    today: at.toDateString() === now.toDateString(),
    time: clock(locale).format(at),
    date: day(locale).format(at),
  };
}

/** "Today at 15:02", or "Jan 2 at 15:02" on a later day. */
export const terminalEndedAt: TerminalMomentFormat = (iso, now, locale) => {
  const moment = read(iso, now, locale);
  if (!moment) return "";
  const { date, time } = moment;
  return moment.today
    ? m.terminal_today_at({ time }, { locale })
    : m.terminal_date_at({ date, time }, { locale });
};

/** "Started again at 15:03", with the date on a later day. */
export const terminalStartedAgainAt: TerminalMomentFormat = (iso, now, locale) => {
  const moment = read(iso, now, locale);
  if (!moment) return m.terminal_started_again({}, { locale });
  const { date, time } = moment;
  return moment.today
    ? m.terminal_started_again_at({ time }, { locale })
    : m.terminal_started_again_on({ date, time }, { locale });
};

/** The same for a command that CompozyOS started, without a click. */
export const terminalCameBackAt: TerminalMomentFormat = (iso, now, locale) => {
  const moment = read(iso, now, locale);
  if (!moment) return m.terminal_started_again_after_restart({}, { locale });
  const { date, time } = moment;
  return moment.today
    ? m.terminal_started_again_after_restart_at({ time }, { locale })
    : m.terminal_started_again_after_restart_on({ date, time }, { locale });
};

/** "15:02" in a list, or "Jan 2" on a later day. */
export const terminalListMoment: TerminalMomentFormat = (iso, now, locale) => {
  const moment = read(iso, now, locale);
  if (!moment) return "";
  return moment.today ? moment.time : moment.date;
};
