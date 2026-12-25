import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption, PillGroup } from "@compozy/ui";

import { AgentCommandSelect, type AgentPayload } from "@/systems/agent";
import type { WorkspacePayload } from "@/systems/workspace";

import type { SkillsScopeSelection, SkillsScopeValue } from "../hooks/use-settings-skills-scope";
import type { SettingsScope } from "../types";
import { SettingsFieldRow } from "./settings-field-row";
import { SettingsGroup } from "./settings-group";

interface SettingsSkillsScopeSelectorProps {
  selection: SkillsScopeSelection;
  availableScopes: readonly SettingsScope[];
  /** Personal-lane label: "User", or the acting profile's name. */
  personalLabel: string;
  agents: AgentPayload[];
  workspaces: WorkspacePayload[];
  onSelectUser: () => void;
  onSelectWorkspaceScope: () => void;
  onSelectAgentScope: () => void;
  onSelectAgent: (agentName: string) => void;
  onSelectWorkspace: (workspaceId: string) => void;
}

/**
 * Which layer is being edited. The profile dimension is deliberately absent:
 * it follows the shell's profile lens, so this page moves with the rest of the
 * app instead of offering a second, divergent selector.
 */
export function SettingsSkillsScopeSelector({
  selection,
  availableScopes,
  personalLabel,
  agents,
  workspaces,
  onSelectUser,
  onSelectWorkspaceScope,
  onSelectAgentScope,
  onSelectAgent,
  onSelectWorkspace,
}: SettingsSkillsScopeSelectorProps) {
  const locale = useLocale();

  const items: Array<{ value: SkillsScopeValue; label: string; testId: string }> = [
    { value: "user", label: personalLabel, testId: "settings-page-skills-scope-user" },
  ];
  if (availableScopes.includes("workspace") && workspaces.length > 0) {
    items.push({
      value: "workspace",
      label: m.settings_forms_project({}, { locale }),
      testId: "settings-page-skills-scope-workspace",
    });
  }
  if (availableScopes.includes("agent")) {
    items.push({
      value: "agent",
      label: m.settings_forms_agent({}, { locale }),
      testId: "settings-page-skills-scope-agent",
    });
  }

  const showContextPickers = selection.scope !== "user";
  return (
    <SettingsGroup title={m.settings_forms_applies_to({}, { locale })}>
      <div
        className="flex flex-wrap items-center gap-2 px-4 py-3"
        data-testid="settings-page-skills-scope-row"
      >
        <PillGroup<SkillsScopeValue>
          items={items}
          value={selection.scope}
          size="sm"
          aria-label={m.settings_forms_skills_scope({}, { locale })}
          onChange={next => {
            if (next === "user") onSelectUser();
            else if (next === "workspace") onSelectWorkspaceScope();
            else onSelectAgentScope();
          }}
        />
      </div>

      {showContextPickers ? (
        <div className="grid gap-4 border-t border-line-soft px-4 py-3 @xl:grid-cols-2">
          {selection.scope === "agent" ? (
            <SettingsFieldRow
              data-testid="settings-page-skills-agent-select"
              label={m.settings_forms_agent({}, { locale })}
              control={
                <AgentCommandSelect
                  agents={agents}
                  value={selection.agentName || null}
                  onChange={next => onSelectAgent(next ?? "")}
                  fieldLabel={m.settings_forms_agent({}, { locale })}
                  triggerTestId="settings-agent-select"
                  className="w-56 max-w-full"
                  placeholder={m.settings_forms_select_an_agent({}, { locale })}
                />
              }
            />
          ) : null}
          <SettingsFieldRow
            data-testid="settings-page-skills-workspace-context"
            label={m.settings_forms_project({}, { locale })}
            help={
              selection.scope === "agent"
                ? m.settings_forms_optional_the_project_this_agent_works_in({}, { locale })
                : undefined
            }
            control={
              <NativeSelect
                aria-label={m.settings_forms_project({}, { locale })}
                className="w-56 max-w-full"
                data-testid="settings-page-skills-workspace-context-input"
                value={selection.workspaceId ?? ""}
                onChange={event => onSelectWorkspace(event.target.value)}
              >
                {selection.scope === "agent" ? (
                  <NativeSelectOption value="">
                    {m.settings_forms_any_project({}, { locale })}
                  </NativeSelectOption>
                ) : null}
                {workspaces.map(workspace => (
                  <NativeSelectOption key={workspace.id} value={workspace.id}>
                    {workspace.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            }
          />
        </div>
      ) : null}
    </SettingsGroup>
  );
}

export function SettingsSkillsScopeNotice({ kind }: { kind: "agent" | "repository-profile" }) {
  const locale = useLocale();

  if (kind === "repository-profile") {
    return (
      <SettingsGroup
        title={m.settings_forms_set_by_the_active_profile({}, { locale })}
        data-testid="settings-page-skills-repository-profile-note"
      >
        <p className="px-4 py-3 text-small-body text-muted-foreground">
          {m.settings_forms_this_project_uses_the_active_profiles_settings_and({}, { locale })}
        </p>
      </SettingsGroup>
    );
  }
  return (
    <SettingsGroup
      title={m.settings_forms_other_skill_settings({}, { locale })}
      data-testid="settings-page-skills-agent-policy-note"
    >
      <p className="px-4 py-3 text-small-body text-muted-foreground">
        {m.settings_forms_for_a_single_agent_you_can_only_turn({}, { locale })}
      </p>
    </SettingsGroup>
  );
}
