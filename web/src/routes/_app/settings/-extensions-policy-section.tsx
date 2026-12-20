import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import type { Dispatch, SetStateAction } from "react";
import { Link } from "@tanstack/react-router";

import {
  SettingLinkRow,
  SettingsAdvancedFold,
  SettingsFieldRow,
  SettingsGroup,
  SettingsLiveChip,
  type SettingsHooksExtensionsSection,
} from "@/systems/settings";
import { Input, Switch } from "@compozy/ui";

type PolicyConfig = SettingsHooksExtensionsSection["config"];

interface PolicySectionProps {
  draft: PolicyConfig;
  setDraft: Dispatch<SetStateAction<PolicyConfig>>;
  canMutate: boolean;
}

/** Where extensions come from / Trust / Manage — the prototype's three-group split. */
export function PolicySection({ draft, setDraft, canMutate }: PolicySectionProps) {
  const locale = useLocale();

  return (
    <>
      <SettingsGroup
        data-testid="settings-page-extensions-source-section"
        title={m.web_routes_where_extensions_come_from({}, { locale })}
      >
        <SettingsFieldRow
          data-testid="settings-page-extensions-policy-github-enabled"
          help={m.web_routes_install_extensions_from_github_releases({}, { locale })}
          label="GitHub"
          control={
            <Switch
              aria-label="GitHub"
              checked={draft.sources.github.enabled}
              data-testid="settings-page-extensions-policy-github-enabled-input"
              disabled={!canMutate}
              onCheckedChange={enabled =>
                setDraft(current => ({
                  ...current,
                  sources: {
                    ...current.sources,
                    github: { ...current.sources.github, enabled },
                  },
                }))
              }
              size="sm"
            />
          }
        />
        <SettingsFieldRow
          data-testid="settings-page-extensions-policy-git-enabled"
          help={m.web_routes_install_extensions_by_cloning_a_git_repository({}, { locale })}
          label="Git"
          control={
            <Switch
              aria-label="Git"
              checked={draft.sources.git.enabled}
              data-testid="settings-page-extensions-policy-git-enabled-input"
              disabled={!canMutate}
              onCheckedChange={enabled =>
                setDraft(current => ({
                  ...current,
                  sources: { ...current.sources, git: { ...current.sources.git, enabled } },
                }))
              }
              size="sm"
            />
          }
        />
      </SettingsGroup>

      <SettingsGroup
        data-testid="settings-page-extensions-trust-section"
        description={m.web_routes_unverified_extensions_run_with_the_same_access_as({}, { locale })}
        title={m.web_routes_trust({}, { locale })}
      >
        <SettingsFieldRow
          data-testid="settings-page-extensions-policy-allow-unverified"
          help={m.web_routes_unverified_extensions_can_be_installed_after_an_explicit(
            {},
            { locale }
          )}
          description={<SettingsLiveChip />}
          label={m.web_routes_allow_unverified_extensions({}, { locale })}
          control={
            <Switch
              aria-label={m.web_routes_allow_unverified_extensions({}, { locale })}
              checked={draft.trust.allow_unverified}
              data-testid="settings-page-extensions-policy-allow-unverified-input"
              disabled={!canMutate}
              onCheckedChange={allowUnverified =>
                setDraft(current => ({
                  ...current,
                  trust: { ...current.trust, allow_unverified: allowUnverified },
                }))
              }
              size="sm"
            />
          }
        />
      </SettingsGroup>

      <SettingsGroup
        data-testid="settings-page-extensions-manage-section"
        title={m.web_routes_manage({}, { locale })}
      >
        <SettingLinkRow
          data-testid="settings-page-extensions-link-installed"
          label={m.web_routes_installed_extensions({}, { locale })}
          render={<Link to="/marketplace" />}
        />
      </SettingsGroup>

      <SettingsAdvancedFold data-testid="settings-page-extensions-advanced">
        <SettingsFieldRow
          data-testid="settings-page-extensions-policy-github-base-url"
          help={m.web_routes_endpoint_used_for_github_installs_and_search({}, { locale })}
          label={m.web_routes_github_api_url({}, { locale })}
          control={
            <Input
              className="w-72 font-mono"
              data-testid="settings-page-extensions-policy-github-base-url-input"
              disabled={!canMutate}
              onChange={event =>
                setDraft(current => ({
                  ...current,
                  sources: {
                    ...current.sources,
                    github: { ...current.sources.github, base_url: event.target.value },
                  },
                }))
              }
              placeholder="https://api.github.com"
              value={draft.sources.github.base_url}
            />
          }
        />
      </SettingsAdvancedFold>
    </>
  );
}
