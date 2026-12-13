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
  const runtimeProviderRequired = draft.harness === "pi_acp";

  return (
    <FormSection data-testid="settings-providers-editor-runtime" title="Runtime & models">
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
          helpLabel="About harness"
          help="Runtime adapter used to launch the provider."
          label={
            <>
              Harness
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
          helpLabel="About runtime provider"
          description={runtimeProviderRequired ? "Required for pi_acp." : undefined}
          help="The provider ID used by the selected adapter."
          label={
            <>
              Runtime provider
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
          helpLabel="About transport"
          help="Provider API family or Pi models override transport."
          label={
            <>
              Transport
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
          helpLabel="About base URL"
          help="Custom API base URL for Pi-backed model overrides."
          label={
            <>
              Base URL
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
              placeholder="Leave blank to use the provider default"
              value={draft.model_default}
            />
          }
          className="@lg/provider:col-span-2"
          data-testid="settings-providers-editor-model"
          description="Used when the agent has no model set."
          label={
            <>
              Default model
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
          helpLabel="About curated models"
          description="Enter one model ID per line."
          help="These IDs are stored in models.curated for this provider."
          label={
            <>
              Curated models
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
          description="Which environment variables the agent can see."
          label={
            <>
              Env policy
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
          description="Where the provider stores its CLI settings."
          label={
            <>
              Home policy
              <RequiredMark />
            </>
          }
        />
      </div>
    </FormSection>
  );
}
