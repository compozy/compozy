import * as m from "@compozy/i18n/messages/settings_forms";
import { ui_details } from "@compozy/i18n/messages/ui";
import { useLocale } from "@compozy/i18n/react";
import { FolderTree } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Disclosure, Empty, MonoId, Pill, Section } from "@compozy/ui";

import type {
  SettingsSkillSourcesModel,
  SkillSourceKey,
  SkillSourceKeyPosture,
} from "../hooks/use-settings-skill-sources";
import { SettingsSkillCustomSources } from "./settings-skill-custom-sources";
import { SettingsSkillSourceRow } from "./settings-skill-source-row";
import { SettingsInlineSaveControls } from "./settings-inline-save-controls";

interface SettingsSkillSourcesSectionProps {
  model: SettingsSkillSourcesModel;
}

const TEST_ID = "settings-page-skills-sources";

/**
 * Which folder conventions CompozyOS scans. Rows, counts, and folder states are
 * the daemon's measurement; the switches and the folder list are policy, so they
 * stay editable even when nothing could be measured.
 */
export function SettingsSkillSourcesSection({ model }: SettingsSkillSourcesSectionProps) {
  const locale = useLocale();

  const { groups } = model;
  const anyOptionalOn = groups.presets.some(source => !source.alwaysOn && source.enabled);
  const defaultsOnly = !anyOptionalOn && model.customEntries.length === 0;

  return (
    <Section
      bodyClassName="gap-3"
      divided
      label={m.settings_forms_sources({}, { locale })}
      right={
        model.readOnly ? undefined : (
          <SettingsInlineSaveControls
            controlTestIdPrefix={TEST_ID}
            // The alert below the controls names the error, so the controls keep the state of the draft.
            error={null}
            isConflict={model.isConflict}
            isDirty={model.isDirty}
            isSaving={model.isSaving}
            lastAppliedLabel={model.lastLabel}
            onReapply={model.reapply}
            onReload={model.reloadLatest}
            onReset={model.reset}
            onSave={model.save}
            saveLabel={m.settings_forms_apply_now({}, { locale })}
            testId={`${TEST_ID}-controls`}
          />
        )
      }
    >
      {model.readOnly ? (
        <p className="text-small-body text-muted-foreground" data-testid={`${TEST_ID}-read-only`}>
          {model.readOnlyReason === "repository-profile"
            ? m.settings_forms_this_project_uses_the_active_profiles_settings_and({}, { locale })
            : m.settings_forms_sources_are_set_for_you_or_for_a({}, { locale })}
        </p>
      ) : null}
      {(model.saveError ?? model.inheritError) ? (
        <div
          className="flex min-w-0 flex-col gap-1 text-small-body text-destructive"
          data-testid={`${TEST_ID}-save-error`}
          role="alert"
        >
          <p className="wrap-anywhere">
            <b>{m.settings_forms_couldnt_save({}, { locale })}</b>{" "}
            {model.saveError ?? model.inheritError}
            {m.settings_forms_your_changes_are_still_here({}, { locale })}
          </p>
          {model.saveErrorCode !== null ? (
            <Disclosure keepMounted label={ui_details({}, { locale })}>
              <MonoId preserveCase value={model.saveErrorCode} />
            </Disclosure>
          ) : null}
        </div>
      ) : null}
      <SourceKeyGroup
        model={model}
        posture={postureFor(model.postures, "sources")}
        title={m.settings_forms_presets({}, { locale })}
      >
        <div
          className="overflow-hidden rounded-lg bg-card shadow-card"
          data-testid={`${TEST_ID}-list`}
        >
          {groups.presets.map(source => (
            <SettingsSkillSourceRow
              disabled={model.readOnly}
              key={source.slug}
              onToggle={
                source.alwaysOn ? undefined : enabled => model.togglePreset(source.slug, enabled)
              }
              source={source}
            />
          ))}
        </div>
      </SourceKeyGroup>
      <SourceKeyGroup
        model={model}
        posture={postureFor(model.postures, "custom_sources")}
        title={m.settings_forms_your_folders({}, { locale })}
      >
        <div className="overflow-hidden rounded-lg bg-card shadow-card">
          <SettingsSkillCustomSources
            disabled={model.readOnly}
            entries={model.customEntries}
            onAdd={model.addCustom}
            onRemove={model.removeCustom}
            sources={groups.custom}
            validate={model.validateEntry}
          />
        </div>
      </SourceKeyGroup>
      {defaultsOnly ? (
        <Empty
          data-testid={`${TEST_ID}-defaults-only`}
          description={m.settings_forms_only_compozyoss_built_in_folders_are_on_turn(
            {},
            { locale }
          )}
          icon={FolderTree}
          title={m.settings_forms_defaults_only({}, { locale })}
        />
      ) : null}
    </Section>
  );
}

function postureFor(
  postures: SkillSourceKeyPosture[] | null,
  key: SkillSourceKey
): SkillSourceKeyPosture | null {
  return postures?.find(posture => posture.key === key) ?? null;
}

/**
 * One config key. At workspace scope each key states whether it follows the
 * layer above and offers the single control that changes that.
 */
function SourceKeyGroup({
  model,
  posture,
  title,
  children,
}: {
  model: SettingsSkillSourcesModel;
  posture: SkillSourceKeyPosture | null;
  title: string;
  children: ReactNode;
}) {
  const locale = useLocale();

  const testId = `${TEST_ID}-key-${posture?.key ?? title.toLowerCase().replace(/\s+/u, "-")}`;
  return (
    <div className="flex min-w-0 flex-col gap-2" data-testid={testId}>
      {posture !== null ? (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="text-body font-medium text-fg">{title}</span>
          <Pill size="xs" data-testid={`${testId}-posture`}>
            {posture.inherited
              ? m.settings_forms_inherited({}, { locale })
              : m.settings_forms_custom_for_this_project({}, { locale })}
          </Pill>
          {model.readOnly ? null : posture.inherited && !posture.armed ? (
            <Button
              data-testid={`${testId}-customize`}
              onClick={() => model.customize(posture.key)}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.settings_forms_customize({}, { locale })}
            </Button>
          ) : (
            <Button
              data-testid={`${testId}-use-inherited`}
              disabled={model.inheritPendingKey !== null}
              onClick={() => model.restoreInherited(posture.key)}
              size="sm"
              type="button"
              variant="ghost"
            >
              {model.inheritPendingKey === posture.key
                ? m.settings_forms_applying({}, { locale })
                : m.settings_forms_use_inherited({}, { locale })}
            </Button>
          )}
        </div>
      ) : null}
      {children}
    </div>
  );
}
