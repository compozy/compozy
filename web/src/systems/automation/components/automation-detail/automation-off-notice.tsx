import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Puzzle } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import { triggerOffReason } from "../../lib/automation-check-results";
import { isAutomationTrigger, type AutomationEntity } from "../../lib/automation-entity";

/** Why a trigger turned itself off, and where to add the extension again. */
export function AutomationOffNotice({ entity }: { entity: AutomationEntity }) {
  const locale = useLocale();
  const reason = isAutomationTrigger(entity) ? triggerOffReason(entity, locale) : null;
  if (!reason) return null;
  return (
    <Alert className="mb-6" data-testid="automation-off-notice" role="status" variant="warning">
      <Puzzle aria-hidden="true" className="size-4" />
      <AlertTitle>{m.automation_off_title({}, { locale })}</AlertTitle>
      <AlertDescription>{reason.text}</AlertDescription>
      {reason.needsExtension ? (
        <AlertActions>
          <Button
            nativeButton={false}
            render={<Link search={{}} to="/marketplace" />}
            size="xs"
            variant="secondary"
          >
            {m.automation_open_marketplace({}, { locale })}
          </Button>
        </AlertActions>
      ) : null}
    </Alert>
  );
}
