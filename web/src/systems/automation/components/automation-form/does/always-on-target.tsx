import {
  Alert,
  AlertDescription,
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
import { AlwaysOnScheduleFields } from "./always-on-schedule-fields";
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
  switch (status.kind) {
    case "missing":
      return (
        <FieldError data-testid="automation-always-on-missing">
          {status.agent} isn't running in {status.scope}. Start it there, or pick where it runs.
        </FieldError>
      );
    case "paused":
      return (
        <FieldDescription data-testid="automation-always-on-paused">
          {status.label} is paused. Events wait for its next check after you resume it.
        </FieldDescription>
      );
    case "no-checks":
      return (
        <FieldDescription data-testid="automation-always-on-no-checks">
          {status.label} has heartbeat off, so no check will read these events.
        </FieldDescription>
      );
    default:
      return null;
  }
}

function agentPlaceholderLabel(settled: boolean, count: number): string {
  if (!settled) return "Loading agents…";
  return count === 0 ? "No always-on agents yet" : "Choose an agent…";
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
  const showUnlistedAgent = Boolean(agent) && !agents.some(option => option.name === agent);
  return (
    <Field>
      <FieldLabel htmlFor="automation-always-on-agent">Always-on agent</FieldLabel>
      <NativeSelect
        data-testid="automation-always-on-agent"
        disabled={locked || agents.length === 0}
        id="automation-always-on-agent"
        onChange={event => onAgentChange(event.target.value)}
        value={agent}
      >
        <NativeSelectOption value="">
          {agentPlaceholderLabel(settled, agents.length)}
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
  const missing = model.status.kind === "missing";
  return (
    <Field data-invalid={missing || undefined}>
      <FieldLabel htmlFor="automation-always-on-scope">Where it runs</FieldLabel>
      <NativeSelect
        data-testid="automation-always-on-scope"
        disabled={locked || model.scopes.length === 0}
        id="automation-always-on-scope"
        onChange={event => onInstanceScope(event.target.value)}
        value={model.selectedScope ?? "@none"}
      >
        {model.selectedScope === null ? (
          <NativeSelectOption disabled value="@none">
            Choose where…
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
  const { instances, settled } = useAgentInstancesState();
  const { destination } = useProfileReadScope();
  const profile = form.profile || destination;
  const model = alwaysOnTargetModel({
    instances: instances.filter(instance => instance.profile_name === profile),
    agent,
    workspaceId,
  });
  const isSchedule = draft.start === "schedule";
  return (
    <div className="flex flex-col gap-4" data-testid="automation-always-on-target">
      <Alert variant="info">
        <AlertDescription>
          {isSchedule
            ? "Runs an isolated read-only check on this always-on agent and proposes actions or posts a briefing. Writes always stay gated for your review."
            : "The agent reads the event at its next check and proposes what to do. It doesn't act on its own. For work that should run unattended, choose Ask an agent."}
        </AlertDescription>
      </Alert>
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
      {settled ? <StatusNote status={model.status} /> : null}
      {isSchedule ? <AlwaysOnScheduleFields draft={draft} form={form} /> : null}
      <Field>
        <FieldLabel htmlFor="automation-always-on-prompt">
          {isSchedule ? "What to look for (optional)" : "What to look for"}
        </FieldLabel>
        <Textarea
          className="min-h-20"
          data-testid="automation-always-on-prompt"
          id="automation-always-on-prompt"
          onChange={event => form.onPromptChange(event.target.value)}
          value={prompt}
        />
        <FieldDescription>
          {isSchedule
            ? "Optional focus instructions for this scheduled check."
            : "The agent reads this with the event. The event itself is only data."}
        </FieldDescription>
      </Field>
    </div>
  );
}
