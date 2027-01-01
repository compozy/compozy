/** The automation editor with the new blocks, between the sections that it has today. */
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Bot, Check, Eye, Radar, Repeat2, Zap } from "@compozy/ui/icons";
import { useEffect, useState, type ReactNode } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  EntityDialogToolbar,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Pill,
  Textarea,
} from "@compozy/ui";

import {
  AutomationChoiceCards,
  AutomationLockLine,
} from "@/systems/automation/components/automation-form/automation-choice-cards";
import { AutomationEditorSentenceBar } from "@/systems/automation/components/automation-form/automation-editor-sentence-bar";
import { AutomationFormSection } from "@/systems/automation/components/automation-form/automation-form-section";
import { AutomationOptions } from "@/systems/automation/components/automation-form/automation-options";
import { AlwaysOnScheduleFields } from "@/systems/automation/components/automation-form/does/always-on-schedule-fields";
import { AutomationDelivery } from "@/systems/automation/components/automation-form/does/automation-delivery";
import { StartsSection } from "@/systems/automation/components/automation-form/starts/starts-section";
import { AutomationSentenceText } from "@/systems/automation/components/automation-row-parts";
import { scheduleDeliveryMode } from "@/systems/automation/lib/automation-drafts";
import {
  automationJobToFormDraft,
  automationTriggerToFormDraft,
} from "@/systems/automation/lib/automation-form-draft";
import {
  describeAutomation,
  type AutomationSentence,
} from "@/systems/automation/lib/automation-sentence";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { PROJECT } from "../always-on-parity-shared/world";
import { CheckFirstSection, type CheckResult } from "./check-first";
import { AUTOMATION_COPY, type CheckKind } from "./copy";
import { TEMPLATES, type TemplateId } from "./filter-rules";
import { FilterSection } from "./filter-section";
import { BLOCKED, THEN_RUN_ACTION, ThenRun, type ThenRunState } from "./then-run";
import { TriggerStart } from "./trigger-start";
import { useDraftForm } from "./use-draft-form";
import { CONTEXT, lateOrdersJob, templateTrigger } from "./world";

const WIDE_CONTENT_CLASS = `text-fg grid-rows-[auto_minmax(0,1fr)] ${dialogShellClass("lg", {
  fill: true,
})}`;

/** The block that a state shows comes into view when the editor opens. */
export type EditorFocus = "check" | "then-run" | "starts" | "filter";

function Editor({
  name,
  sentence,
  ready,
  onlyReports = false,
  focus,
  onClose,
  children,
}: {
  name: string;
  sentence: AutomationSentence;
  ready: boolean;
  /** The chosen action has no permission, so a run reports and does nothing else. */
  onlyReports?: boolean;
  focus: EditorFocus;
  onClose: () => void;
  children: ReactNode;
}) {
  const locale = useLocale();
  useEffect(() => {
    // After the dialog gives the focus to its first field, which also scrolls.
    const timer = window.setTimeout(
      () =>
        document
          .querySelector(`[data-focus="${focus}"]`)
          ?.scrollIntoView({ block: "start", behavior: "instant" }),
      60
    );
    return () => window.clearTimeout(timer);
  }, [focus]);

  return (
    <Dialog onOpenChange={open => (open ? undefined : onClose())} open>
      <DialogContent className={WIDE_CONTENT_CLASS} unframed>
        <EntityDialogHeader
          description={m.automation_changes_apply_from_the_next_run({}, { locale })}
          eyebrow={m.automation_automation({}, { locale })}
          icon={Zap}
          title={m.automation_edit_automation({}, { locale })}
        />
        <form className="flex min-h-0 flex-col" onSubmit={event => event.preventDefault()}>
          {ready && onlyReports ? (
            <OnlyReportsBar sentence={sentence} />
          ) : (
            <AutomationEditorSentenceBar ready={ready} sentence={sentence} />
          )}
          <EntityDialogBody className="@container/automation">
            <AutomationFormSection
              description={m.automation_how_youll_find_it_in_the_list({}, { locale })}
              number={1}
              title={m.automation_name({}, { locale })}
            >
              <Input
                aria-label={m.automation_automation_name({}, { locale })}
                className="font-mono"
                defaultValue={name}
              />
            </AutomationFormSection>
            {children}
          </EntityDialogBody>
          <EntityDialogFooter
            hint={
              <span className="text-form-hint text-muted-foreground">
                {m.automation_saves_to({}, { locale })}{" "}
                <span className="font-medium text-fg">{PROJECT}</span>.
              </span>
            }
            leading={
              <Button size="sm" type="button" variant="ghost">
                <Eye aria-hidden="true" className="size-3.5" />
                {m.automation_show_preview({}, { locale })}
              </Button>
            }
            onCancel={onClose}
            primaryDisabled={!ready}
            primaryIcon={Check}
            primaryLabel={m.automation_save_changes({}, { locale })}
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** `AutomationEditorSentenceBar` has no third status yet, so this is the same bar with a neutral one. */
function OnlyReportsBar({ sentence }: { sentence: AutomationSentence }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <EntityDialogToolbar
      className="flex-nowrap border-b border-line-soft bg-sunken"
      leading={
        <p
          aria-live="polite"
          className="min-w-0 flex-1 wrap-anywhere text-small-body leading-snug text-muted-foreground"
        >
          <AutomationSentenceText sentence={sentence} />
        </p>
      }
      trailing={<Pill tone="neutral">{t.onlyReports}</Pill>}
    />
  );
}

function DoesCards({ does, name }: { does: "agent" | "always-on"; name: string }) {
  const locale = useLocale();
  const locked = m.automation_locked({}, { locale });
  const nameLine = <AutomationLockLine>{name}</AutomationLockLine>;
  return (
    <AutomationChoiceCards
      choices={[
        {
          value: "agent",
          icon: Bot,
          title: m.automation_ask_an_agent_2({}, { locale }),
          description: nameLine,
          lockedReason: does === "agent" ? undefined : locked,
        },
        {
          value: "always-on",
          icon: Radar,
          title: m.automation_tell_an_always_on_agent_2({}, { locale }),
          description: nameLine,
          lockedReason: does === "always-on" ? undefined : locked,
        },
        {
          value: "loop",
          icon: Repeat2,
          title: m.automation_start_a_loop({}, { locale }),
          description: "",
          lockedReason: locked,
        },
      ]}
      label={m.automation_what_it_does({}, { locale })}
      onChange={() => undefined}
      testIdPrefix="automation-does"
      value={does}
    />
  );
}

export function JobEditor({
  check,
  result,
  scriptChanged,
  thenRun,
  focus,
  onClose,
}: {
  check: CheckKind;
  result: CheckResult;
  scriptChanged: boolean;
  thenRun: ThenRunState;
  focus: EditorFocus;
  onClose: () => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const { draft, form } = useDraftForm(automationJobToFormDraft(lateOrdersJob(t)));
  const [action, setAction] = useState(THEN_RUN_ACTION[thenRun]);
  const [optionsOpen, setOptionsOpen] = useState(false);
  const sentence = describeAutomation(
    {
      start: "schedule",
      schedule: draft.schedule,
      target: {
        kind: "always-on",
        agentName: draft.agent_name,
        deliveryMode: draft.delivery_mode ?? undefined,
        prompt: draft.prompt ?? "",
      },
      workspaceId: draft.workspace_id ?? undefined,
    },
    CONTEXT,
    locale
  );
  return (
    <Editor
      focus={focus}
      name={draft.name}
      onClose={onClose}
      ready={!scriptChanged && result !== "refused" && action !== "gone"}
      onlyReports={action === BLOCKED}
      sentence={sentence}
    >
      <StartsSection draft={draft} form={form} mode="edit" number={2} readyTriggers />
      <CheckFirstSection initialKind={check} initialResult={result} scriptChanged={scriptChanged} />
      <AutomationFormSection
        description={m.automation_the_agent_and_the_kind_of_target_stay({}, { locale })}
        number={4}
        title={m.automation_does({}, { locale })}
      >
        <DoesCards does="always-on" name="Assistant" />
        <div className="flex flex-col gap-4 rounded-lg bg-sunken p-3.5">
          <AutomationDelivery
            onChange={form.onDeliveryMode}
            start="schedule"
            value={scheduleDeliveryMode(draft.delivery_mode)}
          />
          <div className="scroll-mt-3" data-focus="then-run">
            <ThenRun action={action} onAction={setAction} state={thenRun} />
          </div>
          <AlwaysOnScheduleFields draft={draft} form={form} />
          <Field>
            <FieldLabel htmlFor="automation-always-on-prompt">
              {m.automation_what_to_look_for_optional({}, { locale })}
            </FieldLabel>
            <Textarea
              className="min-h-20"
              id="automation-always-on-prompt"
              onChange={event => form.onPromptChange(event.target.value)}
              value={draft.prompt ?? ""}
            />
          </Field>
        </div>
      </AutomationFormSection>
      <AutomationOptions
        draft={draft}
        form={form}
        onOpenChange={setOptionsOpen}
        open={optionsOpen}
      />
    </Editor>
  );
}

export function TriggerEditor({
  template: initialTemplate,
  githubMissing,
  sampleLoading,
  focus,
  onClose,
}: {
  template: TemplateId;
  githubMissing: boolean;
  sampleLoading: boolean;
  focus: EditorFocus;
  onClose: () => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const [template, setTemplate] = useState(initialTemplate);
  const [rows, setRows] = useState([...TEMPLATES[initialTemplate].rows]);
  const trigger = templateTrigger(t, template, true);
  const { draft, form } = useDraftForm(automationTriggerToFormDraft(trigger));
  const [optionsOpen, setOptionsOpen] = useState(false);
  const agent = CONTEXT.agentLabel?.(trigger.agent_name) ?? trigger.agent_name;
  const blocked = template === "issue" && githubMissing;
  return (
    <Editor
      focus={focus}
      name={trigger.name}
      onClose={onClose}
      ready={!blocked && rows.every(row => row.value.trim() !== "")}
      sentence={triggerSentence(t, template, agent)}
    >
      <TriggerStart
        githubMissing={githubMissing}
        onTemplate={next => {
          setTemplate(next);
          setRows([...TEMPLATES[next].rows]);
        }}
        template={template}
      />
      {blocked ? null : (
        <FilterSection
          key={template}
          onRows={setRows}
          rows={rows}
          sampleLoading={sampleLoading}
          template={template}
        />
      )}
      <AutomationFormSection
        description={m.automation_the_agent_and_the_kind_of_target_stay({}, { locale })}
        number={blocked ? 3 : 4}
        title={m.automation_does({}, { locale })}
      >
        <DoesCards does="agent" name={agent} />
        <div className="flex flex-col gap-4 rounded-lg bg-sunken p-3.5">
          <Field>
            <FieldLabel htmlFor="automation-agent">{m.automation_agent({}, { locale })}</FieldLabel>
            <NativeSelect className="w-full" disabled id="automation-agent">
              <NativeSelectOption>{agent}</NativeSelectOption>
            </NativeSelect>
          </Field>
          <Field>
            <FieldLabel htmlFor="automation-prompt">
              {m.automation_message({}, { locale })}
            </FieldLabel>
            <Textarea
              className="min-h-20"
              defaultValue={trigger.prompt}
              id="automation-prompt"
              key={template}
            />
            <FieldDescription>
              {m.automation_add_details_from_the_event({}, { locale })}
            </FieldDescription>
          </Field>
        </div>
      </AutomationFormSection>
      <AutomationOptions
        draft={draft}
        form={form}
        onOpenChange={setOptionsOpen}
        open={optionsOpen}
      />
    </Editor>
  );
}

export function triggerSentence(
  t: (typeof AUTOMATION_COPY)["en"],
  template: TemplateId,
  agent: string
): AutomationSentence {
  return [
    { text: template === "file" ? t.whenFile : t.whenIssue, emphasis: true },
    { text: t.ask, emphasis: false },
    { text: agent, emphasis: true },
    { text: t.inProject, emphasis: false },
    { text: PROJECT, emphasis: true },
    { text: ".", emphasis: false },
  ];
}
