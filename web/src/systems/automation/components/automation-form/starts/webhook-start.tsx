import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Info } from "@compozy/ui/icons";

import { Alert, AlertDescription, Field, FieldDescription, FieldLabel, Input } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import {
  automationLinkKeepsScope,
  type AutomationFormDraft,
} from "../../../lib/automation-form-draft";

const MONO = "font-mono text-form-label";

interface WebhookStartProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}

/**
 * Link settings: in User, unless the link tells an always-on agent and so lives where that agent
 * runs. The signing secret is write-only and never shown again.
 */
export function WebhookStart({ draft, form }: WebhookStartProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-3">
      <Alert data-testid="automation-webhook-global-note" role="note" variant="info">
        <Info aria-hidden="true" />
        <AlertDescription>
          {automationLinkKeepsScope(draft) ? (
            <>{m.automation_this_link_tells_an_always_on_agent_so({}, { locale })}</>
          ) : (
            <>
              {m.automation_link_automations_always_live_in({}, { locale })}{" "}
              <b className="font-medium text-fg">{m.automation_user({}, { locale })}</b>
              {m.automation_they_arent_tied_to_one_project({}, { locale })}
            </>
          )}
        </AlertDescription>
      </Alert>
      <div className="grid grid-cols-1 gap-3 @md/automation:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="automation-webhook-slug">
            {m.automation_link_name({}, { locale })}
          </FieldLabel>
          <Input
            className={MONO}
            data-testid="automation-webhook-slug"
            id="automation-webhook-slug"
            onChange={event => form.onEndpointSlug(event.target.value)}
            placeholder="ci-deploys"
            value={draft.endpoint_slug ?? ""}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="automation-webhook-id">
            {m.automation_webhook_id({}, { locale })}
          </FieldLabel>
          <Input
            className={MONO}
            data-testid="automation-webhook-id"
            id="automation-webhook-id"
            onChange={event => form.onWebhookId(event.target.value)}
            placeholder="wbh_…"
            value={draft.webhook_id ?? ""}
          />
        </Field>
      </div>
      <Field>
        <FieldLabel htmlFor="automation-webhook-secret">
          {m.automation_signing_secret({}, { locale })}{" "}
          <span className="font-normal text-faint">{m.automation_write_only({}, { locale })}</span>
        </FieldLabel>
        <Input
          autoComplete="new-password"
          className={MONO}
          data-testid="automation-webhook-secret"
          id="automation-webhook-secret"
          onChange={event => form.onWebhookSecret(event.target.value)}
          placeholder="whsec_…"
          type="password"
          value={draft.webhook_secret_value ?? ""}
        />
        <FieldDescription>
          {m.automation_the_other_app_signs_each_request_with_this({}, { locale })}
        </FieldDescription>
      </Field>
    </div>
  );
}
