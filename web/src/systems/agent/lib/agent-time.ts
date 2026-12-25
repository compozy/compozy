import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

function span(ms: number) {
  const locale = getLocale();
  if (ms < HOUR)
    return m.agent_elapsed_minutes(
      {
        value: Math.max(1, Math.round(ms / MINUTE)).toLocaleString(locale),
      },
      { locale }
    );
  if (ms < DAY)
    return m.agent_elapsed_hours(
      { value: Math.round(ms / HOUR).toLocaleString(locale) },
      { locale }
    );
  const days = Math.round(ms / DAY);
  return m.agent_elapsed_days(
    {
      value: locale === "en" ? String(days) : days.toLocaleString(locale),
    },
    { locale }
  );
}

/**
 * "12m ago" or "in 18m"; nothing for a time the daemon hasn't scheduled. `now` has no default: a
 * clock that the React Compiler cannot see freezes the text. A component passes `useRelativeTick`.
 */
export function formatRelativeClock(
  iso: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
) {
  if (!iso) return null;
  const at = Date.parse(iso);
  if (Number.isNaN(at)) return null;
  const delta = at - now;
  return delta >= 0
    ? m.agent_in_span({ span: String(span(delta)) }, { locale })
    : m.agent_span_ago({ span: String(span(-delta)) }, { locale });
}
