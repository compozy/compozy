import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import type * as React from "react";

import { Bot } from "@compozy/ui/icons";

import {
  Field,
  FieldError,
  FieldHeader,
  FieldLabel,
  FormSection,
  HelpTip,
  Input,
  RequiredMark,
  Textarea,
} from "@compozy/ui";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";

export interface AgentCreateDefinitionSectionProps {
  draft: AgentCreateDialogDraft;
  errors: Record<string, string | undefined>;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
  /** Runtime + catalog pair, which belongs to naming the agent rather than to a section of its own. */
  children?: React.ReactNode;
}

/**
 * Simple tier: who this agent is and what it is responsible for.
 *
 * Name and prompt are the only fields the create contract rejects when empty,
 * so they stay in Simple — Advanced never hides a required field.
 */
export function AgentCreateDefinitionSection({
  draft,
  errors,
  onDraftChange,
  children,
}: AgentCreateDefinitionSectionProps) {
  const locale = useLocale();

  return (
    <FormSection
      data-testid="agent-create-definition"
      help={m.agent_name_and_instructions_are_required_everything_else_uses({}, { locale })}
      icon={Bot}
      title={m.agent_basics({}, { locale })}
    >
      <Field data-invalid={Boolean(errors.name)}>
        <FieldLabel htmlFor="agent-create-name">
          {m.agent_agent_name({}, { locale })}
          <RequiredMark />
        </FieldLabel>
        <Input
          aria-invalid={Boolean(errors.name)}
          autoFocus
          className="font-mono"
          data-testid="agent-create-name"
          id="agent-create-name"
          onChange={event => onDraftChange({ ...draft, name: event.target.value })}
          placeholder="release-captain"
          value={draft.name}
        />
        <FieldError data-testid="agent-create-name-error">{errors.name}</FieldError>
      </Field>

      <Field data-invalid={Boolean(errors.prompt)}>
        <FieldHeader>
          <FieldLabel htmlFor="agent-create-prompt">
            {m.agent_instructions({}, { locale })}
            <RequiredMark />
          </FieldLabel>
          <HelpTip label={m.agent_about_instructions({}, { locale })}>
            {m.agent_what_the_agent_is_responsible_for_its_limits({}, { locale })}
          </HelpTip>
        </FieldHeader>
        <Textarea
          aria-invalid={Boolean(errors.prompt)}
          className="min-h-40"
          data-testid="agent-create-prompt"
          id="agent-create-prompt"
          onChange={event => onDraftChange({ ...draft, prompt: event.target.value })}
          placeholder={m.agent_you_are_responsible_for_release_readiness({}, { locale })}
          value={draft.prompt}
        />
        <FieldError data-testid="agent-create-prompt-error">{errors.prompt}</FieldError>
      </Field>

      {children}
    </FormSection>
  );
}
