/** The window head of a case screen: its title and the way back to Activity and to the cases. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { useTopbarSlot } from "@compozy/ui";

export function useCaseTopbar(title: string | null, onBack: () => void) {
  const locale = useLocale();
  const navigate = useNavigate();
  useTopbarSlot({
    crumb: title ?? m.cases_title_case({}, { locale }),
    crumbs: [
      {
        id: "activity",
        label: m.cases_title_activity({}, { locale }),
        onSelect: () => void navigate({ to: "/activity" }),
      },
      { id: "cases", label: m.cases_activity_cases({}, { locale }), onSelect: onBack },
    ],
    onBack,
  });
}
