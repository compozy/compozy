import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { FolderTree } from "@compozy/ui/icons";

import {
  Field,
  FieldError,
  FieldHeader,
  FieldLabel,
  FormSection,
  HelpTip,
  Input,
} from "@compozy/ui";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";

export interface AgentCreateOrganizeSectionProps {
  draft: AgentCreateDialogDraft;
  errors: Record<string, string | undefined>;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
}

/**
 * Advanced tier: where the agent files in the catalog. It changes nothing about
 * how the agent runs, so Simple leaves it out.
 */
export function AgentCreateOrganizeSection({
  draft,
  errors,
  onDraftChange,
}: AgentCreateOrganizeSectionProps) {
  const locale = useLocale();

  return (
    <FormSection
      data-testid="agent-create-organize"
      icon={FolderTree}
      title={m.agent_organize({}, { locale })}
    >
      <Field data-invalid={Boolean(errors.categoryPath)}>
        <FieldHeader>
          <FieldLabel htmlFor="agent-create-category-path">
            {m.agent_group({}, { locale })}
          </FieldLabel>
          <HelpTip label={m.agent_about_group({}, { locale })}>
            {m.agent_use_to_nest_e_g_operations_incident_it({}, { locale })}
          </HelpTip>
        </FieldHeader>
        <Input
          aria-invalid={Boolean(errors.categoryPath)}
          data-testid="agent-create-category-path"
          id="agent-create-category-path"
          onChange={event => onDraftChange({ ...draft, categoryPath: event.target.value })}
          placeholder="operations/incident"
          value={draft.categoryPath}
        />
        <FieldError data-testid="agent-create-category-path-error">
          {errors.categoryPath}
        </FieldError>
      </Field>
    </FormSection>
  );
}
