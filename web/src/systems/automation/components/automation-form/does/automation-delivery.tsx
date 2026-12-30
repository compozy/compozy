import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, Field, FieldLabel, RadioCardGroup } from "@compozy/ui";

import type { AutomationDeliveryMode } from "../../../lib/automation-drafts";
import type { AutomationStart } from "../../../lib/automation-sentence";

interface AutomationDeliveryProps {
  start: AutomationStart;
  value: AutomationDeliveryMode;
  onChange: (mode: AutomationDeliveryMode) => void;
}

export function AutomationDelivery({ start, value, onChange }: AutomationDeliveryProps) {
  const locale = useLocale();
  if (start !== "schedule") {
    return (
      <Alert variant="info">
        <AlertDescription>{m.automation_jobs_event_limit({}, { locale })}</AlertDescription>
      </Alert>
    );
  }
  return (
    <Field>
      <FieldLabel id="automation-delivery-label">
        {m.automation_delivery_mode({}, { locale })}
      </FieldLabel>
      <RadioCardGroup<AutomationDeliveryMode>
        aria-labelledby="automation-delivery-label"
        className="grid-cols-1 @xl/automation:grid-cols-3"
        onValueChange={onChange}
        options={[
          {
            value: "act",
            title: m.automation_jobs_act({}, { locale }),
            description: m.automation_jobs_act_description({}, { locale }),
            titleClassName: "whitespace-normal",
            "data-testid": "automation-delivery-act",
          },
          {
            value: "check",
            title: m.automation_quiet_check({}, { locale }),
            description: m.automation_jobs_check_description({}, { locale }),
            titleClassName: "whitespace-normal",
            "data-testid": "automation-delivery-check",
          },
          {
            value: "report_always",
            title: m.automation_always_brief({}, { locale }),
            description: m.automation_jobs_report_description({}, { locale }),
            titleClassName: "whitespace-normal",
            "data-testid": "automation-delivery-report-always",
          },
        ]}
        value={value}
      />
    </Field>
  );
}
