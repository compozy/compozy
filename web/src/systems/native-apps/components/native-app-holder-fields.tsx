import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button, Field, FieldLabel, NativeSelect, NativeSelectOption } from "@compozy/ui";
import { useId } from "react";

import { agentIdentityOf } from "@/systems/agent/lib/agent-identity";

import type { NativeAppPickerView } from "../hooks/use-native-app-picker";

/** A permission belongs to one agent in one project, so the person chooses both. */
export function NativeAppHolderFields({ picker }: { picker: NativeAppPickerView }) {
  const locale = useLocale();
  const id = useId();
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <Field>
        <FieldLabel htmlFor={`${id}-project`}>{m.desktop_apps_project({}, { locale })}</FieldLabel>
        <NativeSelect
          className="w-full"
          id={`${id}-project`}
          onChange={event => picker.chooseProject(event.target.value)}
          value={picker.workspaceId}
        >
          <NativeSelectOption value="">
            {m.desktop_apps_user_scope({}, { locale })}
          </NativeSelectOption>
          {picker.projects.map(project => (
            <NativeSelectOption key={project.id} value={project.id}>
              {project.name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-agent`}>{m.desktop_apps_agent({}, { locale })}</FieldLabel>
        {picker.agentsState === "failed" ? (
          <div className="flex min-h-8 flex-wrap items-center gap-2" role="alert">
            <span className="text-form-hint text-destructive">
              {m.desktop_apps_agents_failed({}, { locale })}
            </span>
            <Button onClick={picker.retryAgents} size="xs" type="button" variant="secondary">
              {m.desktop_apps_retry({}, { locale })}
            </Button>
          </div>
        ) : (
          <AgentSelect id={`${id}-agent`} picker={picker} />
        )}
      </Field>
    </div>
  );
}

function AgentSelect({ id, picker }: { id: string; picker: NativeAppPickerView }) {
  const locale = useLocale();
  if (picker.agentsState !== "ready") {
    return (
      <NativeSelect className="w-full" disabled id={id} value="">
        <NativeSelectOption value="">
          {picker.agentsState === "loading"
            ? m.desktop_apps_agents_loading({}, { locale })
            : m.desktop_apps_agents_none({}, { locale })}
        </NativeSelectOption>
      </NativeSelect>
    );
  }
  return (
    <NativeSelect
      className="w-full"
      id={id}
      onChange={event => picker.chooseAgent(event.target.value)}
      value={picker.holder?.agentName}
    >
      {picker.agents.map(agent => (
        <NativeSelectOption key={agent.name} value={agent.name}>
          {agentIdentityOf(agent).label}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}
