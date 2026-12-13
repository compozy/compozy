import { useId } from "react";
import { KeyRound, ShieldCheck } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  cn,
  Eyebrow,
  FormSection,
  Input,
  RadioCard,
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

const VERTEX_AUTH_CARDS: ReadonlyArray<{
  value: ProviderVertexAuth;
  title: string;
  description: string;
  claudeDescription?: string;
  icon: typeof ShieldCheck;
  testId: string;
}> = [
  {
    value: "adc",
    title: "ADC (gcloud / Service Account)",
    description: "Uses local gcloud ADC or an explicit service account credentials file ref.",
    icon: ShieldCheck,
    testId: "settings-providers-editor-vertex-auth-adc",
  },
  {
    value: "api_key",
    title: "API key (Express Mode)",
    description: "Authenticates Gemini with a Vertex AI Express Mode API key ref.",
    claudeDescription: "Gemini only. Claude on Google Vertex AI uses ADC.",
    icon: KeyRound,
    testId: "settings-providers-editor-vertex-auth-api_key",
  },
];

/**
 * Google Vertex AI backend settings for native Claude and Gemini ACP providers.
 *
 * Only secret references (`env:VAR` or `vault:providers/<provider>/<slot>`) are
 * accepted here; plaintext credential values are never read or stored on Vertex config.
 */
export function ProviderVertexFields({ draft, onChange }: ProviderVertexFieldsProps) {
  const toggleLabelId = useId();
  const toggleDescriptionId = useId();
  const family = providerVertexFamily(draft);

  if (!family && !draft.vertex_enabled) return null;

  const errors = validateProviderVertexDraft(draft);

  return (
    <FormSection
      data-testid="settings-providers-editor-vertex"
      description="Route this provider through Google Cloud Vertex AI instead of the default endpoint."
      title="Google Vertex AI"
    >
      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <p className="text-form-label font-medium text-fg" id={toggleLabelId}>
            Use Google Vertex AI
          </p>
          <p className="text-form-hint text-muted-foreground" id={toggleDescriptionId}>
            {family
              ? "Disabling keeps your saved Vertex AI settings so you can turn it back on later."
              : "Turn off Google Vertex AI or switch back to an eligible acp provider."}
          </p>
        </div>
        <Switch
          aria-describedby={toggleDescriptionId}
          aria-labelledby={toggleLabelId}
          checked={draft.vertex_enabled}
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
  const isClaude = family === "claude";
  const isADC = draft.vertex_auth === "adc";
  const locationPlaceholder = isClaude ? "us-east5" : "global";

  return (
    <>
      <ModalSettingsFieldRow
        control={
          <div
            className="grid w-full gap-2 @lg/provider:grid-cols-2"
            data-testid="settings-providers-editor-vertex-auth"
            role="radiogroup"
          >
            {VERTEX_AUTH_CARDS.map(card => {
              const disabled = isClaude && card.value === "api_key";
              return (
                <RadioCard
                  className={cn(disabled && "cursor-not-allowed opacity-55")}
                  data-testid={card.testId}
                  description={
                    disabled ? (card.claudeDescription ?? card.description) : card.description
                  }
                  disabled={disabled}
                  icon={card.icon}
                  key={card.value}
                  onSelect={() => {
                    if (disabled) return;
                    onChange(current => withProviderVertexAuth(current, card.value));
                  }}
                  selected={draft.vertex_auth === card.value}
                  title={card.title}
                  titleClassName="text-pretty wrap-anywhere"
                />
              );
            })}
          </div>
        }
        data-testid="settings-providers-editor-vertex-auth-field"
        description={
          isClaude
            ? "Claude on Google Vertex AI uses ADC."
            : "Choose how Gemini authenticates to Google Vertex AI."
        }
        error={errors.auth}
        label="Authentication"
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
        description="Leave empty to use local gcloud ADC, or set env:VAR or vault:providers/<provider>/<slot>."
        error={errors.credentials_file_ref}
        label={
          <>
            Credentials file ref
            <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
        description="Reference only: env:GOOGLE_API_KEY or vault:providers/gemini/<slot>."
        error={draft.vertex_api_key_ref.trim() ? errors.api_key_ref : undefined}
        label={
          <>
            API key ref
            <RequiredMark />
          </>
        }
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
            placeholder="my-gcp-project"
            value={draft.vertex_project}
          />
        }
        data-testid="settings-providers-editor-vertex-project"
        error={draft.vertex_project.trim() ? errors.project : undefined}
        label={
          <>
            Project ID
            {required ? (
              <RequiredMark />
            ) : (
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
            Location / Region
            {required ? (
              <RequiredMark />
            ) : (
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
            )}
          </>
        }
      />
    </div>
  );
}
