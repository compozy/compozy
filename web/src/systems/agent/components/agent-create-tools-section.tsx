import { useLocale } from "@compozy/i18n/react";
import { Wrench } from "@compozy/ui/icons";

import { FormSection } from "@compozy/ui";

import { agentAccessCopy } from "../lib/agent-access-copy";
import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";
import { TokenListField } from "./token-list-field";

export interface AgentCreateToolsSectionProps {
  draft: AgentCreateDialogDraft;
  errors: Record<string, string | undefined>;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
}

export function AgentCreateToolsSection({
  draft,
  errors,
  onDraftChange,
}: AgentCreateToolsSectionProps) {
  const locale = useLocale();
  const copy = agentAccessCopy(locale);
  return (
    <FormSection data-testid="agent-create-tools-section" icon={Wrench} title={copy.title}>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-3.5">
        <TokenListField
          error={errors.tools}
          description={copy.tools.description}
          help={copy.tools.help}
          label={copy.tools.label}
          onChange={tools => onDraftChange({ ...draft, tools })}
          placeholder={copy.tools.placeholder}
          testId="agent-create-tools"
          values={draft.tools}
        />
        <TokenListField
          error={errors.toolsets}
          description={copy.toolsets.description}
          help={copy.toolsets.help}
          label={copy.toolsets.label}
          onChange={toolsets => onDraftChange({ ...draft, toolsets })}
          placeholder={copy.toolsets.placeholder}
          testId="agent-create-toolsets"
          values={draft.toolsets}
        />
        <TokenListField
          error={errors.denyTools}
          description={copy.denyTools.description}
          help={copy.denyTools.help}
          label={copy.denyTools.label}
          onChange={denyTools => onDraftChange({ ...draft, denyTools })}
          placeholder={copy.denyTools.placeholder}
          testId="agent-create-deny-tools"
          values={draft.denyTools}
        />
        <TokenListField
          description={copy.disabledSkills.description}
          help={copy.disabledSkills.help}
          label={copy.disabledSkills.label}
          onChange={disabledSkills => onDraftChange({ ...draft, disabledSkills })}
          placeholder={copy.disabledSkills.placeholder}
          testId="agent-create-disabled-skills"
          values={draft.disabledSkills}
        />
      </div>
    </FormSection>
  );
}
