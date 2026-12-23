/** The views of Activity. "Actions" is the page of today, unchanged; each view is its own address. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { PillGroup } from "@compozy/ui";

export type ActivityView = "actions" | "cases" | "quiet";

const ROUTE: Record<ActivityView, "/activity" | "/cases" | "/quiet-heartbeats"> = {
  actions: "/activity",
  cases: "/cases",
  quiet: "/quiet-heartbeats",
};

export function ActivitySwitch({ view }: { view: ActivityView }) {
  const locale = useLocale();
  const navigate = useNavigate();
  return (
    <PillGroup
      aria-label={m.cases_activity_view({}, { locale })}
      items={[
        { value: "actions", label: m.cases_activity_actions({}, { locale }) },
        { value: "cases", label: m.cases_activity_cases({}, { locale }) },
        { value: "quiet", label: m.cases_activity_quiet({}, { locale }) },
      ]}
      onChange={next => {
        if (next !== view) void navigate({ to: ROUTE[next] });
      }}
      size="sm"
      value={view}
    />
  );
}
