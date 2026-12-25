import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Field, FieldLabel, RequiredMark } from "@compozy/ui";

import { AgentCommandSelect } from "@/systems/agent/components/agent-command-select";
import type { AgentPayload } from "@/systems/agent/types";

interface SessionCreateSimpleSectionProps {
  agents: AgentPayload[];
  selectedAgentName: string;
  onAgentChange: (agentName: string) => void;
  /** Resolved from the workspace payload by the dialog — the single source of truth. */
  workspaceSelected: boolean;
  isSubmitting: boolean;
}

/**
 * Simple tier of the session launcher: choose the agent. Workspace and launch
 * details remain available as the single Advanced disclosure tier.
 */
function SessionCreateSimpleSection({
  agents,
  selectedAgentName,
  onAgentChange,
  workspaceSelected,
  isSubmitting,
}: SessionCreateSimpleSectionProps) {
  const locale = useLocale();

  const trimmedSelectedAgentName = selectedAgentName.trim();
  const hasAgents = agents.length > 0;
  const agentPlaceholder = !workspaceSelected
    ? m.session_dialogs_select_a_workspace_first({}, { locale })
    : hasAgents
      ? m.session_dialogs_select_an_agent({}, { locale })
      : m.session_dialogs_no_agents_available({}, { locale });

  return (
    <Field>
      <FieldLabel htmlFor="session-create-agent">
        {m.session_dialogs_agent({}, { locale })}
        <RequiredMark />
      </FieldLabel>
      <AgentCommandSelect
        agents={agents}
        disabled={!workspaceSelected || !hasAgents || isSubmitting}
        fieldLabel={m.session_dialogs_agent({}, { locale })}
        onChange={next => onAgentChange(next ?? "")}
        placeholder={agentPlaceholder}
        triggerId="session-create-agent"
        triggerTestId="session-create-agent-select"
        value={workspaceSelected ? trimmedSelectedAgentName || null : null}
      />
    </Field>
  );
}

export { SessionCreateSimpleSection };
