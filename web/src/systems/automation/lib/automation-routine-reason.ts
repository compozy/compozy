import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";

import { zoneLabel } from "./automation-schedule-time";
import type { AutomationSuggestion } from "../types";

const weekdayMessages = {
  Mon: m.automation_routine_mon,
  Tue: m.automation_routine_tue,
  Wed: m.automation_routine_wed,
  Thu: m.automation_routine_thu,
  Fri: m.automation_routine_fri,
  Sat: m.automation_routine_sat,
  Sun: m.automation_routine_sun,
};

// Each message counts. Derive the weekday from the requests, independently of the proposed schedule.
export function routineReason(
  suggestion: AutomationSuggestion,
  timeZone: string | undefined,
  locale = getLocale()
) {
  const evidence = suggestion.evidence ?? [];
  if (evidence.length < 2) return null;
  const count = new Intl.NumberFormat(locale).format(evidence.length);
  const fallback = m.automation_routine_count({ count }, { locale });
  try {
    const formatter = new Intl.DateTimeFormat("en-US", {
      weekday: "short",
      timeZone: zoneLabel({ timeZone: suggestion.payload.schedule?.timezone || timeZone }),
    });
    const days = new Map<string, number>();
    for (const entry of evidence) {
      const day = formatter.format(new Date(entry.occurred_at));
      days.set(day, (days.get(day) ?? 0) + 1);
    }
    for (const [day, message] of Object.entries(weekdayMessages)) {
      if ((days.get(day) ?? 0) > evidence.length / 2) return message({ count }, { locale });
    }
  } catch {
    return fallback;
  }
  return fallback;
}
