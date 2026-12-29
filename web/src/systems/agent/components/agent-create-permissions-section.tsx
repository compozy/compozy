import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Settings2, ShieldCheck } from "@compozy/ui/icons";

import { Field, FormSection, Pill, RadioCardGroup, type RadioCardGroupOption } from "@compozy/ui";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";
import {
  agentPermissionLevels,
  followSettingsLabel,
  isAgentPermissionLevel,
  ALWAYS_ON_DEFAULT_PERMISSION,
  NEW_ALWAYS_ON_PERMISSION,
} from "../lib/agent-permissions";

/** The radio value for "Follow Settings", which stores no `permissions`. */
const INHERIT = "inherit";

export interface AgentCreatePermissionsSectionProps {
  duplicate: boolean;
  noModel: boolean;
  draft: AgentCreateDialogDraft;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
}

/**
 * Advanced tier: the permission level every session inherits. An on-demand agent can leave it to
 * Settings by omitting `permissions`. A duplicate retains the original level.
 */
export function AgentCreatePermissionsSection({
  draft,
  duplicate,
  noModel,
  onDraftChange,
}: AgentCreatePermissionsSectionProps) {
  const locale = useLocale();

  const alwaysOn = draft.kind === "always_on";
  const defaultLevel = duplicate ? ALWAYS_ON_DEFAULT_PERMISSION : NEW_ALWAYS_ON_PERMISSION;
  const unset = draft.permissions === "";
  const shown = unset ? (alwaysOn ? defaultLevel : INHERIT) : draft.permissions;
  const options: RadioCardGroupOption<string>[] = [
    ...(alwaysOn
      ? []
      : [
          {
            value: INHERIT,
            title: followSettingsLabel({}, { locale }),
            description: m.agent_editors_uses_the_level_in_your_settings({}, { locale }),
            icon: Settings2,
            "data-testid": "agent-create-permissions-inherit",
          },
        ]),
    ...agentPermissionLevels(locale, { alwaysOn, noModel }).map(option => ({
      value: option.value,
      title: option.label,
      description: option.description,
      icon: option.icon,
      "data-testid": `agent-create-permissions-${option.value}`,
      badge:
        alwaysOn && unset && option.value === defaultLevel ? (
          <Pill size="sm" tone="neutral">
            {m.agent_editors_default({}, { locale })}
          </Pill>
        ) : undefined,
    })),
  ];
  return (
    <FormSection
      data-testid="agent-create-permissions-section"
      help={m.agent_editors_applies_to_new_sessions_with_this_agent({}, { locale })}
      icon={ShieldCheck}
      title={m.agent_editors_what_can_it_do_on_its_own({}, { locale })}
    >
      <Field>
        <RadioCardGroup
          aria-label={m.agent_editors_permission_level({}, { locale })}
          className="flex flex-col"
          data-testid="agent-create-permissions"
          onValueChange={next =>
            onDraftChange({ ...draft, permissions: isAgentPermissionLevel(next) ? next : "" })
          }
          options={options}
          value={shown}
        />
      </Field>
    </FormSection>
  );
}
