import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { KeyRound, ShieldCheck } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Eyebrow,
  FormSection,
  Input,
  RadioCardGroup,
  RequiredMark,
  Switch,
} from "@compozy/ui";

import {
  updateProviderVertexField,
  withProviderVertexAuth,
  withProviderVertexEnabled,
} from "../lib/provider-draft";
import {
  providerVertexFamily,
  validateProviderVertexDraft,
  type ProviderVertexFamily,
  type ProviderVertexValidationErrors,
} from "../lib/provider-vertex";
import type { ProviderDraft, ProviderVertexAuth } from "../types";
import type { ProviderDraftChange } from "./provider-edit-form";
import { ModalSettingsFieldRow } from "./settings-field-row";

interface ProviderVertexFieldsProps {
  draft: ProviderDraft;
  onChange: ProviderDraftChange;
}

function vertexAuthCards(locale: Locale): ReadonlyArray<{
  value: ProviderVertexAuth;
  title: string;
  description: string;
  claudeDescription?: string;
  icon: typeof ShieldCheck;
  testId: string;
}> {
  return [
    {
      value: "adc",
      title: m.settings_providers_vertex_adc({}, { locale }),
      description: m.settings_providers_vertex_adc_hint({}, { locale }),
      icon: ShieldCheck,
      testId: "settings-providers-editor-vertex-auth-adc",
    },
    {
      value: "api_key",
      title: m.settings_providers_vertex_express({}, { locale }),
      description: m.settings_providers_vertex_express_hint({}, { locale }),
      claudeDescription: m.settings_providers_vertex_express_gemini({}, { locale }),
      icon: KeyRound,
      testId: "settings-providers-editor-vertex-auth-api_key",
    },
  ];
}

/**
 * Google Vertex AI backend settings for native Claude and Gemini ACP providers.
 *
 * Only secret references (`env:VAR` or `vault:providers/<provider>/<slot>`) are
 * accepted here; plaintext credential values are never read or stored on Vertex config.
 */
export function ProviderVertexFields({ draft, onChange }: ProviderVertexFieldsProps) {
  const locale = useLocale();
  const toggleLabelId = useId();
  const toggleDescriptionId = useId();
  const family = providerVertexFamily(draft);

  if (!family && !draft.vertex_enabled) return null;

  const errors = validateProviderVertexDraft(draft, locale);

  return (
    <FormSection
      data-testid="settings-providers-editor-vertex"
      description={m.settings_providers_vertex_route({}, { locale })}
      title={m.settings_providers_vertex_title({}, { locale })}
    >
      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <p className="text-form-label font-medium text-fg" id={toggleLabelId}>
            {m.settings_providers_vertex_use({}, { locale })}
          </p>
          <p className="text-form-hint text-muted-foreground" id={toggleDescriptionId}>
            {draft.auth_mode === "none"
              ? m.settings_providers_vertex_choose_mode({}, { locale })
              : family
                ? m.settings_providers_vertex_saved({}, { locale })
                : m.settings_providers_vertex_switch({}, { locale })}
          </p>
        </div>
        <Switch
          aria-describedby={toggleDescriptionId}
          aria-labelledby={toggleLabelId}
          checked={draft.vertex_enabled}
          disabled={draft.auth_mode === "none" && !draft.vertex_enabled}
          data-testid="settings-providers-editor-vertex-enabled"
          onCheckedChange={checked =>
            onChange(current => withProviderVertexEnabled(current, checked))
          }
        />
      </div>

      {draft.vertex_enabled && errors.unsupported ? (
        <Alert
          data-testid="settings-providers-editor-vertex-unsupported"
          role="alert"
          variant="warning"
        >
          <AlertDescription className="text-form-hint">{errors.unsupported}</AlertDescription>
        </Alert>
      ) : null}

      {draft.vertex_enabled && family ? (
        <VertexEnabledFields draft={draft} errors={errors} family={family} onChange={onChange} />
      ) : null}
    </FormSection>
  );
}

interface VertexEnabledFieldsProps {
  draft: ProviderDraft;
  errors: ProviderVertexValidationErrors;
  family: ProviderVertexFamily;
  onChange: ProviderDraftChange;
}

function VertexEnabledFields({ draft, errors, family, onChange }: VertexEnabledFieldsProps) {
  const locale = useLocale();
  const isClaude = family === "claude";
  const isADC = draft.vertex_auth === "adc";
  const locationPlaceholder = isClaude ? "us-east5" : "global";

  return (
    <>
      <ModalSettingsFieldRow
        control={
          <RadioCardGroup
            aria-label={m.settings_providers_vertex_auth_label({}, { locale })}
            className="w-full @lg/provider:grid-cols-2"
            data-testid="settings-providers-editor-vertex-auth"
            value={draft.vertex_auth}
            onValueChange={auth => onChange(current => withProviderVertexAuth(current, auth))}
            options={vertexAuthCards(locale).map(card => ({
              value: card.value,
              title: card.title,
              description: (isClaude && card.claudeDescription) || card.description,
              disabled: isClaude && card.value === "api_key",
              icon: card.icon,
              "data-testid": card.testId,
            }))}
          />
        }
        data-testid="settings-providers-editor-vertex-auth-field"
        description={
          isClaude
            ? m.settings_providers_vertex_auth_claude({}, { locale })
            : m.settings_providers_vertex_auth_gemini({}, { locale })
        }
        error={errors.auth}
        label={m.settings_providers_vertex_auth({}, { locale })}
      />

      {isADC ? (
        <VertexADCFields
          draft={draft}
          errors={errors}
          locationPlaceholder={locationPlaceholder}
          onChange={onChange}
        />
      ) : (
        <VertexExpressModeFields
          draft={draft}
          errors={errors}
          locationPlaceholder={locationPlaceholder}
          onChange={onChange}
        />
      )}
    </>
  );
}

interface VertexAuthModeFieldsProps {
  draft: ProviderDraft;
  errors: ProviderVertexValidationErrors;
  locationPlaceholder: string;
  onChange: ProviderDraftChange;
}

function VertexADCFields({
  draft,
  errors,
  locationPlaceholder,
  onChange,
}: VertexAuthModeFieldsProps) {
  const locale = useLocale();
  return (
    <>
      <VertexProjectLocationFields
        draft={draft}
        errors={errors}
        locationPlaceholder={locationPlaceholder}
        onChange={onChange}
        required
      />
      <ModalSettingsFieldRow
        control={
          <Input
            className="w-full font-mono"
            data-testid="settings-providers-editor-vertex-credentials-file-ref-input"
            onChange={event =>
              onChange(current =>
                updateProviderVertexField(
                  current,
                  "vertex_credentials_file_ref",
                  event.target.value
                )
              )
            }
            placeholder="env:GOOGLE_APPLICATION_CREDENTIALS"
            value={draft.vertex_credentials_file_ref}
          />
        }
        data-testid="settings-providers-editor-vertex-credentials-file-ref"
        description={m.settings_providers_vertex_file_hint(
          { reference: "vault:providers/<provider>/<slot>" },
          { locale }
        )}
        error={errors.credentials_file_ref}
        label={
          <>
            {m.settings_providers_vertex_file_ref({}, { locale })}
            <Eyebrow className="ms-1.5 text-subtle">
              {m.settings_providers_optional({}, { locale })}
            </Eyebrow>
          </>
        }
      />
    </>
  );
}

function VertexExpressModeFields({
  draft,
  errors,
  locationPlaceholder,
  onChange,
}: VertexAuthModeFieldsProps) {
  const locale = useLocale();
  return (
    <>
      <ModalSettingsFieldRow
        control={
          <Input
            aria-required="true"
            className="w-full font-mono"
            data-testid="settings-providers-editor-vertex-api-key-ref-input"
            onChange={event =>
              onChange(current =>
                updateProviderVertexField(current, "vertex_api_key_ref", event.target.value)
              )
            }
            placeholder="vault:providers/gemini/api-key"
            value={draft.vertex_api_key_ref}
          />
        }
        data-testid="settings-providers-editor-vertex-api-key-ref"
        description={m.settings_providers_vertex_key_hint(
          { reference: "vault:providers/gemini/<slot>" },
          { locale }
        )}
        error={draft.vertex_api_key_ref.trim() ? errors.api_key_ref : undefined}
        label={
          <>
            {m.settings_providers_vertex_key_ref({}, { locale })}
            <RequiredMark />
          </>
        }
      />
      <ModalSettingsFieldRow
        control={
          <Input
            className="w-full font-mono"
            type="url"
            data-testid="settings-providers-editor-vertex-express-endpoint-input"
            value={draft.vertex_express_discovery_endpoint}
            onChange={event =>
              onChange(current =>
                updateProviderVertexField(
                  current,
                  "vertex_express_discovery_endpoint",
                  event.target.value
                )
              )
            }
          />
        }
        data-testid="settings-providers-editor-vertex-express-endpoint"
        label={m.settings_providers_vertex_endpoint({}, { locale })}
        description={m.settings_providers_vertex_endpoint_hint({}, { locale })}
        error={errors.express_discovery_endpoint}
      />
      <VertexProjectLocationFields
        draft={draft}
        errors={errors}
        locationPlaceholder={locationPlaceholder}
        onChange={onChange}
        required={false}
      />
    </>
  );
}

interface VertexProjectLocationFieldsProps {
  draft: ProviderDraft;
  errors: ProviderVertexValidationErrors;
  locationPlaceholder: string;
  required: boolean;
  onChange: ProviderDraftChange;
}

function VertexProjectLocationFields({
  draft,
  errors,
  locationPlaceholder,
  required,
  onChange,
}: VertexProjectLocationFieldsProps) {
  const locale = useLocale();
  return (
    <div className="grid gap-4 @lg/provider:grid-cols-2">
      <ModalSettingsFieldRow
        control={
          <Input
            aria-required={required}
            className="w-full font-mono"
            data-testid="settings-providers-editor-vertex-project-input"
            onChange={event =>
              onChange(current =>
                updateProviderVertexField(current, "vertex_project", event.target.value)
              )
            }
            placeholder={m.settings_providers_vertex_project_example({}, { locale })}
            value={draft.vertex_project}
          />
        }
        data-testid="settings-providers-editor-vertex-project"
        error={draft.vertex_project.trim() ? errors.project : undefined}
        label={
          <>
            {m.settings_providers_vertex_project_id({}, { locale })}
            {required ? (
              <RequiredMark />
            ) : (
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            )}
          </>
        }
      />

      <ModalSettingsFieldRow
        control={
          <Input
            aria-required={required}
            className="w-full font-mono"
            data-testid="settings-providers-editor-vertex-location-input"
            onChange={event =>
              onChange(current =>
                updateProviderVertexField(current, "vertex_location", event.target.value)
              )
            }
            placeholder={locationPlaceholder}
            value={draft.vertex_location}
          />
        }
        data-testid="settings-providers-editor-vertex-location"
        error={draft.vertex_location.trim() ? errors.location : undefined}
        label={
          <>
            {m.settings_providers_vertex_region({}, { locale })}
            {required ? (
              <RequiredMark />
            ) : (
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            )}
          </>
        }
      />
    </div>
  );
}
