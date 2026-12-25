import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import type { SettingsSkillsDraftSectionProps } from "./settings-skills-engine-sections";
import { SettingsFieldRow } from "./settings-field-row";
import { SettingsGroup } from "./settings-group";
import { SettingsProvChip } from "./settings-advanced-fold";
import { SettingsTaglistField } from "./settings-taglist-field";

export function SettingsSkillsInstallPolicySection({
  draft,
  onChange,
}: SettingsSkillsDraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup
      title={m.settings_forms_install_policy({}, { locale })}
      description={m.settings_forms_applies_after_compozyos_restarts({}, { locale })}
    >
      <SettingsFieldRow
        data-testid="settings-page-skills-allowed-hooks"
        label={m.settings_forms_allowed_hook_installs({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.settings_forms_marketplace_hook_packages_that_may_be_installed({}, { locale })}
            <SettingsProvChip>skills.allowed_marketplace_hooks</SettingsProvChip>
          </span>
        }
        control={
          <SettingsTaglistField
            data-testid="settings-page-skills-allowed-hooks-input"
            label={m.settings_forms_allowed_hook_installs({}, { locale })}
            value={draft.allowed_marketplace_hooks ?? []}
            onChange={value => onChange({ ...draft, allowed_marketplace_hooks: value })}
          />
        }
      />
    </SettingsGroup>
  );
}
