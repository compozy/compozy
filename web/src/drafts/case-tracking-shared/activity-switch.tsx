/** The three views of Activity (S7). "Actions" is the page of today, unchanged. */
import { protoHref } from "@protohq/cli";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { PillGroup } from "@compozy/ui";

type ActivityView = "actions" | "cases" | "quiet";

const TARGET: Record<ActivityView, string> = {
  actions: "activity-page",
  cases: "case-tracking-01-list",
  quiet: "case-tracking-03-quiet",
};

export function ActivitySwitch({ view }: { view: ActivityView }) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.cases_activity_view({}, { locale })}
      className="max-w-full flex-wrap"
      items={[
        { value: "actions", label: m.cases_activity_actions({}, { locale }) },
        { value: "cases", label: m.cases_activity_cases({}, { locale }) },
        { value: "quiet", label: m.cases_activity_quiet({}, { locale }) },
      ]}
      onChange={next => {
        if (next !== view) window.location.assign(protoHref(TARGET[next]));
      }}
      size="sm"
      value={view}
    />
  );
}

export function ActivityTitle() {
  const locale = useLocale();
  return m.cases_title_activity({}, { locale });
}
