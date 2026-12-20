import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
/**
 * Time formatters consumed by Tasks/Settings runtime surfaces.
 *
 * The canonical implementation lives in `@compozy/ui` (`packages/ui/src/lib/format-time.ts`)
 * because the `<Time>` primitive must consume them without crossing the
 * `@compozy/ui` → `web/` package boundary. This module is a thin re-export so
 * runtime callsites can keep their `@/lib/format-time` import path.
 *
 * `formatUptimeSeconds` is web-owned (daemon health + extension runtime rails).
 */
export {
  FORMAT_TIME_FALLBACK,
  formatAbsoluteTime,
  formatDuration,
  formatRelativeTime,
} from "@compozy/ui";

const SECOND = 1;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** Humanize daemon/extension uptime seconds for operator rails (e.g. `5h 7m`). */
export function formatUptimeSeconds(
  seconds: number | null | undefined,
  locale: Locale = getLocale()
): string {
  if (typeof seconds !== "number" || !Number.isFinite(seconds) || seconds < 0) {
    return "—";
  }

  if (seconds < MINUTE) {
    return m.web_core_value_s({ value: String(Math.round(seconds)) }, { locale });
  }

  if (seconds < HOUR) {
    const minutes = Math.floor(seconds / MINUTE);
    const remainder = Math.floor(seconds % MINUTE);
    return remainder === 0
      ? m.web_core_minutes_m({ minutes }, { locale })
      : m.web_core_minutes_m_remainder_s({ minutes, remainder }, { locale });
  }

  if (seconds < DAY) {
    const hours = Math.floor(seconds / HOUR);
    const remainder = Math.floor((seconds % HOUR) / MINUTE);
    return remainder === 0
      ? m.web_core_hours_h({ hours }, { locale })
      : m.web_core_hours_h_remainder_m({ hours, remainder }, { locale });
  }

  const days = Math.floor(seconds / DAY);
  const remainder = Math.floor((seconds % DAY) / HOUR);
  return remainder === 0
    ? m.web_core_days_d({ days }, { locale })
    : m.web_core_days_d_remainder_h({ days, remainder }, { locale });
}
