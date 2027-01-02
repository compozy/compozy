import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";

import { Disclosure, Field, FieldDescription, FieldLabel, Input } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import { EventCards } from "./event-cards";
import { ReadyTriggerStart } from "./ready-trigger-start";

interface EventStartProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  /** False for an older CompozyOS, which has only the plain events. */
  readyTriggers: boolean;
  /** True when the extension that reads the issues is not on. */
  githubMissing: boolean;
}

/** Event settings: the ready triggers first, then the events that CompozyOS emits. */
export function EventStart({ draft, form, readyTriggers, githubMissing }: EventStartProps) {
  const locale = useLocale();
  const usesTemplate = Boolean(draft.template_id);
  if (!readyTriggers && !usesTemplate) return <EventCards form={form} />;
  return (
    <div className="flex flex-col gap-4">
      <ReadyTriggerStart draft={draft} form={form} githubMissing={githubMissing} />
      {usesTemplate && form.readyTrigger === null ? (
        <Field>
          <FieldLabel htmlFor="automation-trigger-template">
            {m.automation_trigger_of_extension({}, { locale })}
          </FieldLabel>
          <Input
            aria-describedby="automation-trigger-template-hint"
            className="font-mono text-form-label"
            id="automation-trigger-template"
            readOnly
            value={draft.template_id ?? ""}
          />
          <FieldDescription id="automation-trigger-template-hint">
            {m.automation_trigger_of_extension_hint({}, { locale })}
          </FieldDescription>
        </Field>
      ) : null}
      <Disclosure
        defaultOpen={!usesTemplate}
        label={m.automation_other_events({}, { locale })}
        triggerProps={{ "data-testid": "automation-other-events" }}
      >
        <EventCards className="pt-2" form={form} />
      </Disclosure>
    </div>
  );
}
