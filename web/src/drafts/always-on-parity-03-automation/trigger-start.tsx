/** Starts, when something happens: the two ready triggers first, then the events of today. */
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import {
  Anchor,
  CirclePlay,
  CircleStop,
  Clock3,
  FilePenLine,
  Puzzle,
  Radio,
  Webhook,
} from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Disclosure,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  RadioCardGroup,
} from "@compozy/ui";

import { AutomationChoiceCards } from "@/systems/automation/components/automation-form/automation-choice-cards";
import { AutomationFormSection } from "@/systems/automation/components/automation-form/automation-form-section";
import { EDITOR_EVENT_CARDS } from "@/systems/automation/lib/automation-form-events";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { AUTOMATION_COPY } from "./copy";
import type { TemplateId } from "./filter-rules";

const EVENT_ICONS = {
  "session.created": CirclePlay,
  "session.stopped": CircleStop,
  "hook.completed": Anchor,
  ext: Puzzle,
} as const;

const INTERVALS: Record<TemplateId, readonly string[]> = {
  file: ["1", "5", "15", "60"],
  issue: ["5", "15", "30", "60"],
};

export function TriggerStart({
  template,
  githubMissing,
  onTemplate,
}: {
  template: TemplateId;
  githubMissing: boolean;
  onTemplate: (template: TemplateId) => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const blocked = template === "issue" && githubMissing;
  return (
    <AutomationFormSection
      data-focus="starts"
      description={m.automation_when_should_it_run({}, { locale })}
      number={2}
      title={m.automation_starts({}, { locale })}
    >
      <AutomationChoiceCards
        choices={[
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
        ]}
        label={m.automation_when_it_starts({}, { locale })}
        onChange={() => undefined}
        testIdPrefix="automation-start"
        value="event"
      />
      <div className="flex flex-col gap-4 rounded-lg bg-sunken p-3.5">
        <div className="flex flex-col gap-2.5">
          <span className="text-small-body font-medium text-fg" id="ready-triggers">
            {t.ready}
          </span>
          <RadioCardGroup<TemplateId>
            aria-labelledby="ready-triggers"
            className="grid-cols-1 @lg/automation:grid-cols-2"
            iconWellSize="lg"
            onValueChange={onTemplate}
            options={[
              { value: "file", title: t.fileTitle, description: t.fileLine, icon: FilePenLine },
              {
                value: "issue",
                title: t.issueTitle,
                description: githubMissing ? t.needsGithub : t.issueLine,
                icon: GithubLogo,
              },
            ]}
            value={template}
          />
        </div>

        {blocked ? (
          <Alert variant="warning">
            <Puzzle aria-hidden="true" className="size-4" />
            <AlertTitle>{t.needsGithub}</AlertTitle>
            <AlertDescription>{t.getGithubBody}</AlertDescription>
            <AlertActions>
              <Button size="xs" type="button" variant="secondary">
                {t.getGithub}
              </Button>
            </AlertActions>
          </Alert>
        ) : (
          <div className="grid grid-cols-1 gap-3 @lg/automation:grid-cols-[minmax(0,1fr)_12rem]">
            <Field>
              <FieldLabel htmlFor="trigger-source">
                {template === "file" ? t.files : t.repository}
              </FieldLabel>
              <Input
                className="font-mono text-form-label"
                defaultValue={
                  template === "file" ? "catalog/prices/**/*.csv" : "northwind/storefront"
                }
                id="trigger-source"
                key={template}
              />
              {template === "file" ? <FieldDescription>{t.pathHint}</FieldDescription> : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="trigger-every">{t.every}</FieldLabel>
              <NativeSelect className="w-full" id="trigger-every" key={template}>
                {INTERVALS[template].map(count => (
                  <NativeSelectOption key={count} value={count}>
                    {t.minutes(count)}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Field>
          </div>
        )}

        <Disclosure label={t.otherEvents}>
          <RadioCardGroup
            aria-label={t.otherEvents}
            className="grid-cols-1 pt-2 @lg/automation:grid-cols-2"
            iconWellSize="lg"
            onValueChange={() => undefined}
            options={EDITOR_EVENT_CARDS(locale).map(card => ({
              value: card.id as string,
              title: card.label,
              description: card.description,
              icon: EVENT_ICONS[card.id],
            }))}
            value={null}
          />
        </Disclosure>
      </div>
    </AutomationFormSection>
  );
}
