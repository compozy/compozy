import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Clock3, Radio, Webhook } from "@compozy/ui/icons";

import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import { EDITOR_EVENT_CARDS } from "../../../lib/automation-form-events";
import { describeSchedule, type AutomationStart } from "../../../lib/automation-sentence";
import { readyTriggerLabel, readyTriggerOf } from "../../../lib/automation-trigger-templates";
import { parseEventSelection } from "../../../lib/trigger-event-id";
import { AutomationChoiceCards, type AutomationChoice } from "../automation-choice-cards";
import { AutomationFormSection } from "../automation-form-section";
import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { EventStart } from "./event-start";
import { ScheduleStart } from "./schedule-start";
import { WebhookStart } from "./webhook-start";

const startChoicesForLocale = (
  locale = getLocale()
): readonly AutomationChoice<AutomationStart>[] => [
  {
    value: "schedule",
    icon: Clock3,
    title: m.automation_on_a_schedule({}, { locale }),
    description: m.automation_every_morning_every_hour_or_once_at_a({}, { locale }),
  },
  {
    value: "event",
    icon: Radio,
    title: m.automation_when_something_happens({}, { locale }),
    description: m.automation_a_session_starts_or_stops_a_hook_finishes({}, { locale }),
  },
  {
    value: "webhook",
    icon: Webhook,
    title: m.automation_when_another_app_calls_a_link({}, { locale }),
    description: m.automation_github_ci_or_any_service_sends_a_signed({}, { locale }),
  },
];

/** The chosen start's settings in a few words, shown on its card while editing. */
function startSummary(
  draft: AutomationFormDraft,
  timeZone: string | undefined,
  locale = getLocale()
): string {
  if (draft.start === "schedule") return describeSchedule(draft.schedule, { timeZone }, locale);
  if (draft.start === "webhook") {
    const slug = draft.endpoint_slug?.trim();
    return slug
      ? m.automation_the_slug_link({ slug }, { locale })
      : m.automation_a_link_another_app_calls({}, { locale });
  }
  const ready = readyTriggerOf(draft);
  if (ready) return readyTriggerLabel(ready, locale);
  if (draft.template_id) return draft.template_id;
  const catalogId = parseEventSelection(draft.event, locale).catalogId;
  return EDITOR_EVENT_CARDS(locale).find(card => card.id === catalogId)?.label ?? draft.event;
}

interface StartsSectionProps {
  routine?: boolean;
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  mode: "create" | "edit";
  number: number;
  /** False for an older CompozyOS, which has only the plain events. */
  readyTriggers: boolean;
  /** True when the extension that reads the issues is not on. */
  githubMissing?: boolean;
}

/** Starts: three start cards decide the entity; the chosen one opens its settings. */
export function StartsSection({
  draft,
  form,
  mode,
  number,
  readyTriggers,
  githubMissing = false,
  routine,
}: StartsSectionProps) {
  const locale = useLocale();

  const locked = mode === "edit" || routine;
  const choices = startChoicesForLocale(locale).map(choice =>
    !locked
      ? choice
      : choice.value === draft.start
        ? { ...choice, description: startSummary(draft, form.effectiveTimeZone, locale) }
        : { ...choice, lockedReason: m.automation_locked({}, { locale }) }
  );

  return (
    <AutomationFormSection
      data-testid="automation-form-starts"
      description={
        routine
          ? m.automation_routine_schedule({}, { locale })
          : locked
            ? m.automation_cant_change_after_creating_make_a_new_automation({}, { locale })
            : m.automation_when_should_it_run({}, { locale })
      }
      number={number}
      title={m.automation_starts({}, { locale })}
    >
      <AutomationChoiceCards
        choices={choices}
        label={m.automation_when_it_starts({}, { locale })}
        onChange={form.onStart}
        testIdPrefix="automation-start"
        value={draft.start}
      />
      <div
        className="rounded-lg bg-sunken p-3.5"
        data-testid={`automation-start-inset-${draft.start}`}
      >
        {draft.start === "schedule" ? <ScheduleStart draft={draft} form={form} /> : null}
        {draft.start === "event" ? (
          <EventStart
            draft={draft}
            form={form}
            githubMissing={githubMissing}
            readyTriggers={readyTriggers}
          />
        ) : null}
        {draft.start === "webhook" ? <WebhookStart draft={draft} form={form} /> : null}
      </div>
    </AutomationFormSection>
  );
}
