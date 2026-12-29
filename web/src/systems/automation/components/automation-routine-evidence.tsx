import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";

import { zoneLabel } from "../lib/automation-schedule-time";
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

export function RoutineEvidenceLinks({
  sessionIds,
  unavailable = [],
}: {
  sessionIds: readonly string[];
  unavailable?: readonly string[];
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 text-small-body">
      {sessionIds.map((id, index) => {
        const number = new Intl.NumberFormat(locale).format(index + 1);
        return unavailable.includes(id) ? (
          <span key={id} className="text-muted-foreground">
            {m.automation_routine_deleted({ number }, { locale })}
          </span>
        ) : (
          <Link
            key={id}
            params={{ id }}
            to="/session/$id"
            className="rounded-xs text-info underline-offset-2 hover:underline focus-visible:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
          >
            {m.automation_routine_conversation({ number }, { locale })}
          </Link>
        );
      })}
    </div>
  );
}
