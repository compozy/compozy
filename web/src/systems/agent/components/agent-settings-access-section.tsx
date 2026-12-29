import { useLocale } from "@compozy/i18n/react";
import { ShieldCheck } from "@compozy/ui/icons";

import { FormSection } from "@compozy/ui";

import { agentAccessCopy } from "../lib/agent-access-copy";
import type { AgentSettingsDraft } from "../lib/agent-settings-draft";
import { AgentSettingsWorkspaceAccessField } from "./agent-settings-workspace-access-field";
import { TokenListField } from "./token-list-field";

export interface AgentSettingsAccessSectionProps {
  draft: AgentSettingsDraft;
  /** The level the agent runs at while its definition sets none; absent when it is not known. */
  defaultLevel?: string;
  disabled: boolean;
  readOnly: boolean;
  onPatch: (patch: Partial<AgentSettingsDraft>) => void;
}

export function AgentSettingsAccessSection({
  draft,
  defaultLevel,
  disabled,
  readOnly,
  onPatch,
}: AgentSettingsAccessSectionProps) {
  const locale = useLocale();
  const copy = agentAccessCopy(locale);
  return (
    <FormSection data-testid="agent-settings-access" icon={ShieldCheck} title={copy.title}>
      <AgentSettingsWorkspaceAccessField
        disabled={disabled}
        draft={draft}
        level={draft.permissions || (draft.permissions === null ? undefined : defaultLevel)}
        onPatch={onPatch}
        readOnly={readOnly}
      />
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-3.5">
        <TokenListField
          description={copy.tools.description}
          help={copy.tools.help}
          disabled={disabled}
          readOnly={readOnly}
          label={copy.tools.label}
          onChange={tools => onPatch({ tools })}
          placeholder={copy.tools.placeholder}
          testId="agent-settings-tools"
          values={draft.tools}
        />
        <TokenListField
          description={copy.toolsets.description}
          help={copy.toolsets.help}
          disabled={disabled}
          readOnly={readOnly}
          label={copy.toolsets.label}
          onChange={toolsets => onPatch({ toolsets })}
          placeholder={copy.toolsets.placeholder}
          testId="agent-settings-toolsets"
          values={draft.toolsets}
        />
        <TokenListField
          description={copy.denyTools.description}
          help={copy.denyTools.help}
          disabled={disabled}
          readOnly={readOnly}
          label={copy.denyTools.label}
          onChange={denyTools => onPatch({ denyTools })}
          placeholder={copy.denyTools.placeholder}
          testId="agent-settings-deny-tools"
          values={draft.denyTools}
        />
        <TokenListField
          description={copy.disabledSkills.description}
          help={copy.disabledSkills.help}
          disabled={disabled}
          readOnly={readOnly}
          label={copy.disabledSkills.label}
          onChange={disabledSkills => onPatch({ disabledSkills })}
          placeholder={copy.disabledSkills.placeholder}
          testId="agent-settings-disabled-skills"
          values={draft.disabledSkills}
        />
      </div>
    </FormSection>
  );
}
