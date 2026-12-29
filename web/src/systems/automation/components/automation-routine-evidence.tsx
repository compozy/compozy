import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { useMemo } from "react";

export function RoutineEvidenceLinks({
  sessionIds,
  unavailable = [],
}: {
  sessionIds: readonly string[];
  unavailable?: readonly string[];
}) {
  const locale = useLocale();
  const formatter = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const unavailableIds = new Set(unavailable);
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 text-small-body">
      {sessionIds.map((id, index) => {
        const number = formatter.format(index + 1);
        return unavailableIds.has(id) ? (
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
