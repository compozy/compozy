import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";

import type { TopbarSlotValue } from "@compozy/ui";

import { AutomationDetailActions } from "@/systems/automation/components/automation-detail/automation-detail-actions";

import { useDetailSubject, type DetailSubject } from "./use-detail-subject";

export function useDetailTopbar(subject: DetailSubject, onEdit: () => void): TopbarSlotValue {
  const locale = useLocale();
  const { view } = useDetailSubject(subject, true);
  return {
    onBack: () => undefined,
    crumbs: [
      {
        id: "catalog",
        label: m.automation_automations({}, { locale }),
        onSelect: () => undefined,
      },
    ],
    crumb: view.name,
    actions: (
      <AutomationDetailActions
        onEdit={onEdit}
        onRunNow={() => undefined}
        runNow={{ disabled: false, pending: false }}
        view={view}
      />
    ),
  };
}
