import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { inlineMessage } from "@/lib/inline-message";
import { isSingular } from "@/lib/plural";
import { useSettingsSkillsPage } from "@/systems/settings/hooks/use-settings-skills-page";
import {
  SettingsAdvancedFold,
  SettingsDisabledSkillsSection,
  SettingsPageFrame,
  SettingsPageState,
  SettingsRuntimeUnavailable,
  SettingsInlineSaveControls,
  SettingsSaveBar,
  SettingsSkillsScopeNotice,
  SettingsSkillsEngineSection,
  SettingsSkillsInstallPolicySection,
  SettingsSkillsDiscoverySection,
  SettingsSkillSourcesSection,
  SettingsSkillsScopeSelector,
  useSettingsSaveBarState,
  useSettingsTopbar,
} from "@/systems/settings";

export function SkillsSettingsPage() {
  const page = useSettingsSkillsPage();
  useSettingsTopbar();
  const policySaveState = useSettingsSaveBarState({
    isDirty: page.isPolicyDirty,
    isSaving: page.isSavingPolicy,
    isConflict: page.isPolicyConflict,
    error: page.savePolicyError,
    warnings: page.policyWarnings,
    lastAppliedLabel: page.lastPolicyLabel,
  });

  if (page.isLoading) {
    return <SettingsPageState slug="skills" state="loading" />;
  }

  if (page.error || !page.envelope || !page.draft) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="skills"
        state="error"
      />
    );
  }

  return (
    <SkillsSettingsContent
      page={page}
      envelope={page.envelope}
      draft={page.draft}
      policySaveState={policySaveState}
    />
  );
}

type SkillsPageModel = ReturnType<typeof useSettingsSkillsPage>;
type LoadedSkillsProps = {
  page: SkillsPageModel;
  envelope: NonNullable<SkillsPageModel["envelope"]>;
  draft: NonNullable<SkillsPageModel["draft"]>;
};
function SkillsSettingsContent({
  page,
  envelope,
  draft,
  policySaveState,
}: LoadedSkillsProps & { policySaveState: ReturnType<typeof useSettingsSaveBarState> }) {
  const locale = useLocale();

  const { setDraft, restart } = page;
  const isPersonalPolicyScope = page.selection.scope === "user";
  const scopeLabel = skillsScopeLabel(page, locale);

  return (
    <SettingsPageFrame
      meta={[
        ...(envelope.runtime_available
          ? [
              {
                key: "discovered",
                content: (
                  <span>
                    {inlineMessage(
                      count =>
                        isSingular(envelope.discovered_count, locale)
                          ? m.web_routes_skills_discovered_one({ count }, { locale })
                          : m.web_routes_skills_discovered_other({ count }, { locale }),
                      <span className="font-medium text-muted-foreground">
                        {envelope.discovered_count}
                      </span>
                    )}
                  </span>
                ),
              },
              {
                key: "disabled",
                content: (
                  <span>
                    {inlineMessage(
                      count =>
                        isSingular(envelope.disabled_count, locale)
                          ? m.web_routes_skills_disabled_one({ count }, { locale })
                          : m.web_routes_skills_disabled_other({ count }, { locale }),
                      <span className="font-medium text-muted-foreground">
                        {envelope.disabled_count}
                      </span>
                    )}
                  </span>
                ),
              },
            ]
          : [
              {
                key: "runtime",
                content: <span>{m.web_routes_compozyos_isnt_reachable({}, { locale })}</span>,
              },
            ]),
        {
          key: "scope",
          content: (
            <span data-testid="settings-page-skills-scope-label">
              {m.web_routes_showing({}, { locale })}
              {scopeLabel}
            </span>
          ),
        },
      ]}
      restart={restart}
      saveBar={
        isPersonalPolicyScope ? (
          <SettingsSaveBar
            onReapply={page.handleReapplyPolicy}
            onReload={page.handleReloadPolicy}
            onReset={page.handleResetPolicy}
            onSave={page.handleSavePolicy}
            slug="skills"
            state={policySaveState}
          />
        ) : undefined
      }
      slug="skills"
    >
      {!envelope.runtime_available ? (
        <SettingsRuntimeUnavailable
          slug="skills"
          description={m.web_routes_compozyos_isnt_reachable_right_now_skill_counts_are(
            {},
            { locale }
          )}
        />
      ) : null}
      <SettingsSkillsScopeSelector
        selection={page.selection}
        availableScopes={page.availableScopes}
        personalLabel={page.personalLabel}
        agents={page.agents}
        workspaces={page.workspaces}
        onSelectUser={page.selectUser}
        onSelectWorkspaceScope={page.selectWorkspaceScope}
        onSelectAgentScope={page.selectAgentScope}
        onSelectAgent={page.selectAgent}
        onSelectWorkspace={page.selectWorkspace}
      />
      {isPersonalPolicyScope ? (
        <SettingsSkillsEngineSection draft={draft} onChange={setDraft} />
      ) : null}
      <SettingsSkillSourcesSection model={page.sources} />
      {isPersonalPolicyScope ? (
        <SettingsSkillsDiscoverySection draft={draft} onChange={setDraft} />
      ) : null}
      <SkillsDisabledPolicy page={page} envelope={envelope} draft={draft} />
      {isPersonalPolicyScope ? (
        <SettingsAdvancedFold
          data-testid="settings-page-skills-advanced"
          label={m.web_routes_advanced_install_policy({}, { locale })}
          padded
        >
          <SettingsSkillsInstallPolicySection draft={draft} onChange={setDraft} />
        </SettingsAdvancedFold>
      ) : page.selection.scope === "agent" ? (
        <SettingsSkillsScopeNotice kind="agent" />
      ) : page.isRepositoryProfile ? (
        <SettingsSkillsScopeNotice kind="repository-profile" />
      ) : null}
    </SettingsPageFrame>
  );
}

function SkillsDisabledPolicy({ page, envelope, draft }: LoadedSkillsProps) {
  const locale = useLocale();

  return (
    <SettingsDisabledSkillsSection
      baselineDisabled={envelope.config.disabled_skills ?? []}
      disabled={draft.disabled_skills ?? []}
      note={
        page.isRepositoryProfile
          ? m.web_routes_read_only_set_by_the_active_profile({}, { locale })
          : page.selection.scope === "agent"
            ? m.web_routes_applies_immediately_scoped_to_value_value_1(
                {
                  value: String(page.selectedAgent?.name ?? page.selection.agentName),
                  value_1: String(
                    page.selectedWorkspace
                      ? m.web_routes_via_workspace(
                          { name: page.selectedWorkspace.name },
                          { locale }
                        )
                      : ""
                  ),
                },
                { locale }
              )
            : m.web_routes_applies_right_away_no_restart_needed({}, { locale })
      }
      emptyTitle={
        page.selection.scope === "agent"
          ? m.web_routes_no_skills_turned_off_for_this_agent({}, { locale })
          : m.web_routes_no_skills_turned_off({}, { locale })
      }
      emptyDescription={
        page.selection.scope === "agent"
          ? m.web_routes_this_agent_uses_the_same_skills_as_everywhere({}, { locale })
          : m.web_routes_every_skill_here_is_turned_on({}, { locale })
      }
      onToggle={page.toggleDisabled}
      readOnly={page.isRepositoryProfile}
      controls={
        page.isRepositoryProfile ? undefined : (
          <SettingsInlineSaveControls
            controlTestIdPrefix="settings-page-skills-disabled"
            testId="settings-page-skills-disabled-controls"
            saveLabel={m.web_routes_apply_now({}, { locale })}
            isConflict={page.isDisabledConflict}
            isDirty={page.isDisabledDirty}
            isSaving={page.isSavingDisabled}
            error={page.saveDisabledError}
            warnings={page.disabledWarnings}
            lastAppliedLabel={page.lastDisabledLabel}
            onReapply={page.handleReapplyDisabled}
            onReload={page.handleReloadDisabled}
            onSave={page.handleSaveDisabled}
            onReset={page.handleResetDisabled}
          />
        )
      }
    />
  );
}

function skillsScopeLabel(page: SkillsPageModel, locale: Locale = getLocale()): string {
  return page.selection.scope === "user"
    ? page.personalLabel.toLowerCase()
    : page.selection.scope === "workspace"
      ? m.web_routes_project_value(
          {
            value: String(page.selectedWorkspace?.name ?? page.selection.workspaceId),
          },
          { locale }
        )
      : m.web_routes_agent_value(
          {
            value: String(page.selectedAgent?.name ?? page.selection.agentName),
          },
          { locale }
        );
}
