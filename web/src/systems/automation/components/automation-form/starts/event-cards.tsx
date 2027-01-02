import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Anchor, CirclePlay, CircleStop, Puzzle, type LucideIcon } from "@compozy/ui/icons";

import { cn, Field, FieldDescription, FieldLabel, Input, RadioCardGroup } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { EDITOR_EVENT_CARDS, type EditorEventCardId } from "../../../lib/automation-form-events";

const EVENT_ICONS: Record<EditorEventCardId, LucideIcon> = {
  "session.created": CirclePlay,
  "session.stopped": CircleStop,
  "hook.completed": Anchor,
  ext: Puzzle,
};

const MONO = "font-mono text-form-label";

/** The four events that CompozyOS emits, plus the hook or extension name. */
export function EventCards({ form, className }: { form: AutomationFormModel; className?: string }) {
  const locale = useLocale();

  const { selection } = form;
  const cards = EDITOR_EVENT_CARDS(locale);
  return (
    <div className={cn("flex flex-col gap-3", className)}>
      <RadioCardGroup
        aria-label={m.automation_what_happens({}, { locale })}
        className="grid-cols-1 @lg/automation:grid-cols-2"
        iconWellSize="lg"
        onValueChange={form.onEventCard}
        options={cards.map(card => ({
          value: card.id,
          title: card.label,
          description: card.description,
          icon: EVENT_ICONS[card.id],
          "data-testid": `automation-event-${card.id}`,
        }))}
        value={cards.find(card => card.id === selection.catalogId)?.id ?? null}
      />
      {selection.family === "hook" ? (
        <Field>
          <FieldLabel htmlFor="automation-hook-name">
            {m.automation_hook_name({}, { locale })}
          </FieldLabel>
          <Input
            className={MONO}
            data-testid="automation-hook-name"
            id="automation-hook-name"
            onChange={event => form.onHookName(event.target.value)}
            placeholder={m.automation_hook_name_example({}, { locale })}
            value={selection.hookName}
          />
          <FieldDescription>
            {m.automation_runs_when({}, { locale })}{" "}
            <code className="font-mono text-mono-id">hook.&lt;name&gt;.completed</code>{" "}
            {m.automation_fires_2({}, { locale })}
          </FieldDescription>
        </Field>
      ) : null}
      {selection.family === "ext" ? (
        <div className="grid grid-cols-1 gap-3 @md/automation:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="automation-ext-name">
              {m.automation_extension({}, { locale })}
            </FieldLabel>
            <Input
              className={MONO}
              data-testid="automation-ext-name"
              id="automation-ext-name"
              onChange={event => form.onExtension(event.target.value, selection.extEvent)}
              placeholder={m.automation_extension_example({}, { locale })}
              value={selection.extExt}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="automation-ext-event">
              {m.automation_event_2({}, { locale })}
            </FieldLabel>
            <Input
              className={MONO}
              data-testid="automation-ext-event"
              id="automation-ext-event"
              onChange={event => form.onExtension(selection.extExt, event.target.value)}
              placeholder={m.automation_extension_event_example({}, { locale })}
              value={selection.extEvent}
            />
          </Field>
        </div>
      ) : null}
    </div>
  );
}
