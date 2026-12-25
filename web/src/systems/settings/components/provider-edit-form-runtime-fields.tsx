import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import {
  Eyebrow,
  FormSection,
  Input,
  NativeSelect,
  NativeSelectOption,
  RequiredMark,
  Textarea,
} from "@compozy/ui";

import type { ProviderDraft } from "../types";
import type { ProviderDraftChange } from "./provider-edit-form";
import { ModalSettingsFieldRow } from "./settings-field-row";

interface ProviderRuntimeFieldsProps {
  draft: ProviderDraft;
  onChange: ProviderDraftChange;
}

const HARNESSES = ["acp", "pi_acp"] as const;
const ENV_POLICIES = ["filtered", "isolated"] as const;
const HOME_POLICIES = ["operator", "isolated"] as const;

/**
 * Advanced tier: how the provider is launched and which models it offers.
 *
 * `RuntimeSelector` is forbidden here — this surface configures a provider, it
 * does not choose one (`MODAL-STANDARD.md` § Forbidden drift).
 */
export function ProviderRuntimeFields({ draft, onChange }: ProviderRuntimeFieldsProps) {
  const locale = useLocale();

  const runtimeProviderRequired = draft.harness === "pi_acp";

  return (
    <FormSection
      data-testid="settings-providers-editor-runtime"
      title={m.settings_providers_runtime_models({}, { locale })}
    >
      <div className="grid gap-4 @lg/provider:grid-cols-2">
        <ModalSettingsFieldRow
          control={
            <NativeSelect
              className="w-full font-mono"
              data-testid="settings-providers-editor-harness-input"
              onChange={event => onChange(current => ({ ...current, harness: event.target.value }))}
              value={draft.harness}
            >
              {HARNESSES.map(option => (
                <NativeSelectOption key={option} value={option}>
                  {option}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
          data-testid="settings-providers-editor-harness"
          helpLabel={m.settings_providers_about_harness({}, { locale })}
          help={m.settings_providers_runtime_adapter_used_to_launch_the_provider({}, { locale })}
          label={
            <>
              {m.settings_providers_harness({}, { locale })}
              <RequiredMark />
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              aria-required={runtimeProviderRequired}
              data-testid="settings-providers-editor-runtime-provider-input"
              onChange={event =>
                onChange(current => ({ ...current, runtime_provider: event.target.value }))
              }
              placeholder="openrouter"
              value={draft.runtime_provider}
            />
          }
          data-testid="settings-providers-editor-runtime-provider"
          helpLabel={m.settings_providers_about_runtime_provider({}, { locale })}
          description={
            runtimeProviderRequired
              ? m.settings_providers_required_for_pi_acp({}, { locale })
              : undefined
          }
          help={m.settings_providers_the_provider_id_used_by_the_selected_adapter({}, { locale })}
          label={
            <>
              {m.settings_providers_runtime_provider({}, { locale })}
              {runtimeProviderRequired ? (
                <RequiredMark />
              ) : (
                <Eyebrow className="ms-1.5 text-subtle">pi</Eyebrow>
              )}
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid="settings-providers-editor-transport-input"
              onChange={event =>
                onChange(current => ({ ...current, transport: event.target.value }))
              }
              placeholder="openai"
              value={draft.transport}
            />
          }
          data-testid="settings-providers-editor-transport"
          helpLabel={m.settings_providers_about_transport({}, { locale })}
          help={m.settings_providers_provider_api_family_or_pi_models_override_transport(
            {},
            { locale }
          )}
          label={
            <>
              {m.settings_providers_transport({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid="settings-providers-editor-base-url-input"
              onChange={event =>
                onChange(current => ({ ...current, base_url: event.target.value }))
              }
              placeholder="https://openrouter.ai/api/v1"
              type="url"
              value={draft.base_url}
            />
          }
          data-testid="settings-providers-editor-base-url"
          helpLabel={m.settings_providers_about_base_url({}, { locale })}
          help={m.settings_providers_custom_api_base_url_for_pi_backed_model({}, { locale })}
          label={
            <>
              {m.settings_providers_base_url({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid="settings-providers-editor-model-input"
              onChange={event =>
                onChange(current => ({ ...current, model_default: event.target.value }))
              }
              placeholder={m.settings_providers_leave_blank_to_use_the_provider_default(
                {},
                { locale }
              )}
              value={draft.model_default}
            />
          }
          className="@lg/provider:col-span-2"
          data-testid="settings-providers-editor-model"
          description={m.settings_providers_used_when_the_agent_has_no_model_set({}, { locale })}
          label={
            <>
              {m.settings_providers_model_default({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Textarea
              className="min-h-24 w-full font-mono text-eyebrow"
              data-testid="settings-providers-editor-curated-models-input"
              onChange={event =>
                onChange(current => ({ ...current, curated_models: event.target.value }))
              }
              value={draft.curated_models}
            />
          }
          className="@lg/provider:col-span-2"
          data-testid="settings-providers-editor-curated-models"
          helpLabel={m.settings_providers_about_curated_models({}, { locale })}
          description={m.settings_providers_enter_one_model_id_per_line({}, { locale })}
          help={m.settings_providers_these_ids_are_stored_in_models_curated_for({}, { locale })}
          label={
            <>
              {m.settings_providers_curated_models({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <NativeSelect
              className="w-full font-mono"
              data-testid="settings-providers-editor-env-policy-input"
              onChange={event =>
                onChange(current => ({ ...current, env_policy: event.target.value }))
              }
              value={draft.env_policy}
            >
              {ENV_POLICIES.map(option => (
                <NativeSelectOption key={option} value={option}>
                  {option}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
          data-testid="settings-providers-editor-env-policy"
          description={m.settings_providers_which_environment_variables_the_agent_can_see(
            {},
            { locale }
          )}
          label={
            <>
              {m.settings_providers_env_policy({}, { locale })}
              <RequiredMark />
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <NativeSelect
              className="w-full font-mono"
              data-testid="settings-providers-editor-home-policy-input"
              onChange={event =>
                onChange(current => ({ ...current, home_policy: event.target.value }))
              }
              value={draft.home_policy}
            >
              {HOME_POLICIES.map(option => (
                <NativeSelectOption key={option} value={option}>
                  {option}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
          data-testid="settings-providers-editor-home-policy"
          description={m.settings_providers_where_the_provider_stores_its_cli_settings(
            {},
            { locale }
          )}
          label={
            <>
              {m.settings_providers_home_policy({}, { locale })}
              <RequiredMark />
            </>
          }
        />
      </div>
    </FormSection>
  );
}
