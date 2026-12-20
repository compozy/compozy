import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Anchor, CirclePlay, CircleStop, Puzzle, type LucideIcon } from "@compozy/ui/icons";

import { Field, FieldDescription, FieldLabel, Input, RadioCard } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { EDITOR_EVENT_CARDS, type EditorEventCardId } from "../../../lib/automation-form-events";

const EVENT_ICONS: Record<EditorEventCardId, LucideIcon> = {
  "session.created": CirclePlay,
  "session.stopped": CircleStop,
  "hook.completed": Anchor,
  ext: Puzzle,
};

const MONO = "font-mono text-form-label";

/** Event settings: the four events CompozyOS emits, plus the hook or extension name. */
export function EventStart({ form }: { form: AutomationFormModel }) {
  const locale = useLocale();

  const { selection } = form;
  return (
    <div className="flex flex-col gap-3">
      <div
        aria-label={m.automation_what_happens({}, { locale })}
        className="grid grid-cols-1 gap-2 @lg/automation:grid-cols-2"
        role="radiogroup"
      >
        {EDITOR_EVENT_CARDS(locale).map(card => (
          <RadioCard
            data-testid={`automation-event-${card.id}`}
            description={card.description}
            icon={EVENT_ICONS[card.id]}
            iconWellSize="lg"
            key={card.id}
            onSelect={() => form.onEventCard(card.id)}
            selected={selection.catalogId === card.id}
            title={card.label}
          />
        ))}
      </div>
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
            placeholder="transform"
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
              placeholder="release"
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
              placeholder="deploy-started"
              value={selection.extEvent}
            />
          </Field>
        </div>
      ) : null}
    </div>
  );
}
