/** The views of one case. The selected attempt stays when the view changes (US-008.AC-3). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChartBar, List, Network, Route } from "@compozy/ui/icons";

import { PillGroup } from "@compozy/ui";

import { CASE_VIEWS, type CaseViewId } from "../lib/case-search";

const VIEWS = {
  path: { icon: Route, label: m.cases_view_path },
  lanes: { icon: ChartBar, label: m.cases_view_lanes },
  graph: { icon: Network, label: m.cases_view_graph },
  events: { icon: List, label: m.cases_view_events },
} as const;

export function CaseViewSwitch({
  view,
  onChange,
}: {
  view: CaseViewId;
  onChange: (view: CaseViewId) => void;
}) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.cases_view({}, { locale })}
      className="max-w-full overflow-x-auto p-0.5"
      items={CASE_VIEWS.map(value => {
        const { icon: Icon, label } = VIEWS[value];
        return {
          value,
          label: (
            <>
              <Icon aria-hidden="true" className="hidden @min-[25rem]/case:block" />
              {label({}, { locale })}
            </>
          ),
        };
      })}
      onChange={onChange}
      size="sm"
      value={view}
    />
  );
}
