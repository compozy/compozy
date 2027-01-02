import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  NativeSelect,
  NativeSelectOption,
  Textarea,
} from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import {
  alwaysOnTargetModel,
  type AlwaysOnTargetStatus,
} from "../../../lib/automation-always-on-target";
import { scheduleDeliveryMode } from "../../../lib/automation-drafts";
import { AutomationDelivery } from "./automation-delivery";
import { AlwaysOnScheduleFields } from "./always-on-schedule-fields";
import { ThenRun } from "./then-run";
import { useAgentInstancesState } from "@/systems/agent";
import { useProfileReadScope } from "@/systems/profiles";

interface AlwaysOnTargetProps {
  agent: string;
  draft: AutomationFormDraft;
  prompt: string;
  /** The trigger's or job's own scope: `""` for User. */
  workspaceId: string;
  locked: boolean;
  form: AutomationFormModel;
}

type AlwaysOnTargetModel = ReturnType<typeof alwaysOnTargetModel>;

function StatusNote({ status }: { status: AlwaysOnTargetStatus }) {
  const locale = useLocale();

  switch (status.kind) {
    case "missing":
      return (
        <FieldError data-testid="automation-always-on-missing">
          {status.agent} {m.automation_isnt_running_in({}, { locale })} {status.scope}
          {m.automation_start_it_there_or_pick_where_it_runs({}, { locale })}
        </FieldError>
      );
    case "paused":
      return (
        <FieldDescription data-testid="automation-always-on-paused">
          {status.label} {m.automation_is_paused_events_wait_for_its_next_check({}, { locale })}
        </FieldDescription>
      );
    case "no-checks":
      return (
        <FieldDescription data-testid="automation-always-on-no-checks">
          {status.label} {m.automation_has_heartbeat_off_so_no_check_will_read({}, { locale })}
        </FieldDescription>
      );
    default:
      return null;
  }
}

function agentPlaceholderLabel(settled: boolean, count: number, locale = getLocale()): string {
  if (!settled) return m.automation_loading_agents({}, { locale });
  return count === 0
    ? m.automation_no_always_on_agents_yet({}, { locale })
    : m.automation_choose_an_agent({}, { locale });
}

function AlwaysOnAgentSelectField({
  agent,
  agents,
  settled,
  locked,
  onAgentChange,
}: {
  agent: string;
  agents: AlwaysOnTargetModel["agents"];
  settled: boolean;
  locked: boolean;
  onAgentChange: (next: string) => void;
}) {
  const locale = useLocale();

  const showUnlistedAgent = Boolean(agent) && !agents.some(option => option.name === agent);
  return (
    <Field>
      <FieldLabel htmlFor="automation-always-on-agent">
        {m.automation_always_on_agent({}, { locale })}
      </FieldLabel>
      <NativeSelect
        data-testid="automation-always-on-agent"
        disabled={locked || agents.length === 0}
        id="automation-always-on-agent"
        onChange={event => onAgentChange(event.target.value)}
        value={agent}
      >
        <NativeSelectOption value="">
          {agentPlaceholderLabel(settled, agents.length, locale)}
        </NativeSelectOption>
        {agents.map(option => (
          <NativeSelectOption key={option.name} value={option.name}>
            {option.label}
          </NativeSelectOption>
        ))}
        {showUnlistedAgent ? <NativeSelectOption value={agent}>{agent}</NativeSelectOption> : null}
      </NativeSelect>
    </Field>
  );
}

function AlwaysOnScopeSelectField({
  model,
  locked,
  onInstanceScope,
}: {
  model: AlwaysOnTargetModel;
  locked: boolean;
  onInstanceScope: (next: string) => void;
}) {
  const locale = useLocale();

  const missing = model.status.kind === "missing";
  return (
    <Field data-invalid={missing || undefined}>
      <FieldLabel htmlFor="automation-always-on-scope">
        {m.automation_where_it_runs({}, { locale })}
      </FieldLabel>
      <NativeSelect
        data-testid="automation-always-on-scope"
        disabled={locked || model.scopes.length === 0}
        id="automation-always-on-scope"
        onChange={event => onInstanceScope(event.target.value)}
        value={model.selectedScope ?? "@none"}
      >
        {model.selectedScope === null ? (
          <NativeSelectOption disabled value="@none">
            {m.automation_choose_where({}, { locale })}
          </NativeSelectOption>
        ) : null}
        {model.scopes.map(scope => (
          <NativeSelectOption key={scope.workspaceId || "@global"} value={scope.workspaceId}>
            {scope.label}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    </Field>
  );
}

function AlwaysOnPromptField({
  act,
  isSchedule,
  prompt,
  onPromptChange,
}: {
  /** The scheduled run does the work itself, so it needs an instruction. */
  act: boolean;
  isSchedule: boolean;
  prompt: string;
  onPromptChange: (next: string) => void;
}) {
  const locale = useLocale();

  return (
    <Field>
      <FieldLabel htmlFor="automation-always-on-prompt">
        {act
          ? m.automation_jobs_instruction({}, { locale })
          : isSchedule
            ? m.automation_what_to_look_for_optional({}, { locale })
            : m.automation_what_to_look_for({}, { locale })}
      </FieldLabel>
      <Textarea
        className="min-h-20"
        data-testid="automation-always-on-prompt"
        id="automation-always-on-prompt"
        onChange={event => onPromptChange(event.target.value)}
        required={act}
        value={prompt}
      />
      <FieldDescription>
        {act
          ? m.automation_jobs_instruction_hint({}, { locale })
          : isSchedule
            ? m.automation_optional_focus_instructions_for_this_scheduled_check({}, { locale })
            : m.automation_the_agent_reads_this_with_the_event_the({}, { locale })}
      </FieldDescription>
    </Field>
  );
}

/**
 * Tell an always-on agent (S10): the event waits for the agent's next check, which reads it and
 * proposes what to do. Nothing runs on its own; unattended work stays with Ask an agent.
 */
export function AlwaysOnTarget({
  agent,
  draft,
  prompt,
  workspaceId,
  locked,
  form,
}: AlwaysOnTargetProps) {
  const locale = useLocale();

  const { instances, settled } = useAgentInstancesState();
  const { destination } = useProfileReadScope();
  const profile = form.profile || destination;
  const model = alwaysOnTargetModel(
    {
      instances: instances.filter(instance => instance.profile_name === profile),
      agent,
      workspaceId,
    },
    locale
  );
  const isSchedule = draft.start === "schedule";
  const delivery = scheduleDeliveryMode(draft.delivery_mode);
  return (
    <div className="flex flex-col gap-4" data-testid="automation-always-on-target">
      <div className="grid grid-cols-1 gap-3 @lg/automation:grid-cols-2">
        <AlwaysOnAgentSelectField
          agent={agent}
          agents={model.agents}
          locked={locked}
          onAgentChange={form.onAgentChange}
          settled={settled}
        />
        <AlwaysOnScopeSelectField
          locked={locked}
          model={model}
          onInstanceScope={form.onInstanceScope}
        />
      </div>
      {settled && (!isSchedule || model.status.kind === "missing") ? (
        <StatusNote status={model.status} />
      ) : null}
      {settled && isSchedule && model.status.kind === "paused" ? (
        <FieldDescription>
          {m.automation_jobs_paused({ agent: model.status.label }, { locale })}
        </FieldDescription>
      ) : null}
      <AutomationDelivery start={draft.start} value={delivery} onChange={form.onDeliveryMode} />
      {form.thenRun ? (
        <ThenRun
          action={draft.action_id ?? ""}
          actions={form.thenRun}
          agent={{
            name: agent,
            label: model.agents.find(option => option.name === agent)?.label ?? agent,
            workspaceId,
            profile,
            computerId: draft.computerId,
          }}
          onActionChange={form.onActionChange}
        />
      ) : null}
      {isSchedule ? <AlwaysOnScheduleFields draft={draft} form={form} /> : null}
      <AlwaysOnPromptField
        act={isSchedule && delivery === "act"}
        isSchedule={isSchedule}
        onPromptChange={form.onPromptChange}
        prompt={prompt}
      />
    </div>
  );
}
