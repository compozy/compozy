import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Input, Switch } from "@compozy/ui";

import type { SettingsSkillsSection } from "../types";
import { SettingsFieldRow } from "./settings-field-row";
import { SettingsGroup } from "./settings-group";

type SkillsConfig = SettingsSkillsSection["config"];

export interface SettingsSkillsDraftSectionProps {
  draft: SkillsConfig;
  onChange: (next: SkillsConfig) => void;
}

export function SettingsSkillsEngineSection({ draft, onChange }: SettingsSkillsDraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup
      title={m.settings_forms_skills_engine({}, { locale })}
      description={m.settings_forms_applies_after_compozyos_restarts({}, { locale })}
    >
      <SettingsFieldRow
        data-testid="settings-page-skills-enabled"
        label={m.settings_forms_use_skills({}, { locale })}
        control={
          <Switch
            data-testid="settings-page-skills-enabled-switch"
            checked={draft.enabled}
            onCheckedChange={checked => onChange({ ...draft, enabled: checked })}
          />
        }
      />
    </SettingsGroup>
  );
}

export function SettingsSkillsDiscoverySection({
  draft,
  onChange,
}: SettingsSkillsDraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.settings_forms_discovery({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-skills-poll-interval"
        label={m.settings_forms_scan_sources_every({}, { locale })}
        help={m.settings_forms_how_often_installed_skill_sources_are_scanned({}, { locale })}
        control={
          <Input
            className="w-32 font-mono"
            data-testid="settings-page-skills-poll-interval-input"
            value={draft.poll_interval ?? ""}
            placeholder="5m"
            onChange={event => onChange({ ...draft, poll_interval: event.target.value })}
          />
        }
      />
    </SettingsGroup>
  );
}
