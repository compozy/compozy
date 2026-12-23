/** The window head of the cases list: Activity, with the switch between its views. */
import * as m from "@compozy/i18n/messages/cases";
import * as dashboard from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";

import { useTopbarSlot } from "@compozy/ui";

import { ActivitySwitch } from "../components/activity-switch";

export function useCasesTopbar(onBack: () => void) {
  const locale = useLocale();
  useTopbarSlot({
    crumb: m.cases_title_activity({}, { locale }),
    crumbs: [
      { id: "dashboard", label: dashboard.dashboard_dashboard({}, { locale }), onSelect: onBack },
    ],
    onBack,
    toolbar: <ActivitySwitch view="cases" />,
  });
}
