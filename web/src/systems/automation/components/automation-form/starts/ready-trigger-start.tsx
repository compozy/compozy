import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { FilePenLine, Puzzle } from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";
import { Link } from "@tanstack/react-router";
import { useId } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  RadioCardGroup,
} from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { useGithubTriggerMissing } from "../../../hooks/use-github-trigger-source";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import {
  READY_TRIGGERS,
  readyTriggerDescription,
  readyTriggerEvery,
  readyTriggerIntervalLabel,
  readyTriggerIntervals,
  readyTriggerLabel,
  readyTriggerTarget,
  type ReadyTriggerId,
} from "../../../lib/automation-trigger-templates";
import { ProjectPathField } from "../check-first/check-source-fields";

const READY_ICONS = {
  "file.changed": FilePenLine,
  "github.issue_opened": GithubLogo,
} as const satisfies Record<ReadyTriggerId, unknown>;

interface ReadyTriggerStartProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}

/** The ready triggers: CompozyOS looks at a source and starts for each new item. */
export function ReadyTriggerStart({ draft, form }: ReadyTriggerStartProps) {
  const locale = useLocale();
  const labelId = useId();
  const githubMissing = useGithubTriggerMissing(draft.computerId);
  const hasProject = form.effectiveScope === "workspace";
  const needsGithub = m.automation_needs_github_extension({}, { locale });
  const describe = (id: ReadyTriggerId) => {
    if (id === "github.issue_opened" && githubMissing) return needsGithub;
    if (id === "file.changed" && !hasProject) return m.automation_needs_project({}, { locale });
    return readyTriggerDescription(id, locale);
  };

  return (
    <>
      <div className="flex flex-col gap-2.5">
        <span className="text-small-body font-medium text-fg" id={labelId}>
          {m.automation_ready_triggers({}, { locale })}
        </span>
        <RadioCardGroup<ReadyTriggerId>
          aria-labelledby={labelId}
          className="grid-cols-1 @lg/automation:grid-cols-2"
          iconWellSize="lg"
          onValueChange={form.onReadyTrigger}
          options={READY_TRIGGERS.map(id => ({
            value: id,
            title: readyTriggerLabel(id, locale),
            description: describe(id),
            icon: READY_ICONS[id],
            disabled: id === "file.changed" && !hasProject,
            "data-testid": `automation-ready-trigger-${id}`,
          }))}
          value={form.readyTrigger}
        />
      </div>
      {form.readyTrigger === "github.issue_opened" && githubMissing ? (
        <Alert data-testid="automation-github-missing" variant="warning">
          <Puzzle aria-hidden="true" className="size-4" />
          <AlertTitle>{needsGithub}</AlertTitle>
          <AlertDescription>{m.automation_needs_github_hint({}, { locale })}</AlertDescription>
          <AlertActions>
            <Button
              nativeButton={false}
              render={<Link search={{}} to="/marketplace" />}
              size="xs"
              variant="secondary"
            >
              {m.automation_get_github_extension({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      ) : form.readyTrigger ? (
        <ReadyTriggerSource draft={draft} form={form} id={form.readyTrigger} />
      ) : null}
    </>
  );
}

/** What to read, and how often. */
function ReadyTriggerSource({ draft, form, id }: ReadyTriggerStartProps & { id: ReadyTriggerId }) {
  const locale = useLocale();
  const target = readyTriggerTarget(draft);
  return (
    <div className="grid grid-cols-1 gap-3 @lg/automation:grid-cols-[minmax(0,1fr)_12rem]">
      {id === "file.changed" ? (
        <ProjectPathField
          hint={m.automation_path_hint({}, { locale })}
          id="automation-trigger-path"
          label={m.automation_files({}, { locale })}
          onChange={path => form.onTemplateConfig({ path })}
          value={target}
        />
      ) : (
        <Field>
          <FieldLabel htmlFor="automation-trigger-repository">
            {m.automation_repository({}, { locale })}
          </FieldLabel>
          <Input
            aria-describedby="automation-trigger-repository-hint"
            className="font-mono text-form-label"
            data-testid="automation-trigger-repository"
            id="automation-trigger-repository"
            onChange={event => form.onTemplateConfig({ repo: event.target.value.trim() })}
            placeholder="acme/storefront"
            value={target}
          />
          <FieldDescription id="automation-trigger-repository-hint">
            {m.automation_repository_hint({}, { locale })}
          </FieldDescription>
        </Field>
      )}
      <Field>
        <FieldLabel htmlFor="automation-trigger-every">
          {m.automation_look_every({}, { locale })}
        </FieldLabel>
        <NativeSelect
          className="w-full"
          data-testid="automation-trigger-every"
          id="automation-trigger-every"
          onChange={event => form.onTemplateConfig({ every: event.target.value })}
          value={readyTriggerEvery(draft)}
        >
          {readyTriggerIntervals(draft).map(every => (
            <NativeSelectOption key={every} value={every}>
              {readyTriggerIntervalLabel(every, locale)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Field>
    </div>
  );
}
