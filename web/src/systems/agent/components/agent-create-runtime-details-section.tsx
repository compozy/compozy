import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Terminal } from "@compozy/ui/icons";

import { Field, FieldHeader, FieldLabel, FormSection, HelpTip, Input } from "@compozy/ui";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";

export interface AgentCreateRuntimeDetailsSectionProps {
  draft: AgentCreateDialogDraft;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
}

/** Advanced tier: a custom command for starting this agent's provider. */
export function AgentCreateRuntimeDetailsSection({
  draft,
  onDraftChange,
}: AgentCreateRuntimeDetailsSectionProps) {
  const locale = useLocale();

  return (
    <FormSection
      data-testid="agent-create-runtime-details"
      help={m.agent_applies_only_to_this_agent_leave_it_empty({}, { locale })}
      icon={Terminal}
      title={m.agent_advanced_custom_command({}, { locale })}
    >
      <Field>
        <FieldHeader>
          <FieldLabel htmlFor="agent-create-command">{m.agent_command({}, { locale })}</FieldLabel>
          <HelpTip label={m.agent_about_command({}, { locale })}>
            {m.agent_the_program_compozyos_starts_for_this_agents_provider({}, { locale })}
          </HelpTip>
        </FieldHeader>
        <Input
          className="font-mono"
          data-testid="agent-create-command"
          id="agent-create-command"
          onChange={event => onDraftChange({ ...draft, command: event.target.value })}
          placeholder={m.agent_provider_default({}, { locale })}
          value={draft.command}
        />
      </Field>
    </FormSection>
  );
}
