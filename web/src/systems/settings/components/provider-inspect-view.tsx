import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Eyebrow, MetadataList, MetadataListRow, MonoId, Pill, type PillTone } from "@compozy/ui";

import { providerAuthStateLabel, providerVertexAuthLabel } from "../lib/provider-copy";
import { providerShowsLogin } from "../lib/provider-state";
import {
  effectiveProviderVertexAuth,
  hasProviderVertexConfig,
  isProviderVertexEnabled,
} from "../lib/provider-vertex";
import type { SettingsProviderEntry } from "../types";
import { ProviderAdapterSection } from "./provider-adapter-section";
import { ProviderLoginDescriptorView } from "./provider-login-descriptor";
import { ProviderModelCatalogStatus } from "./provider-model-catalog-status";
import { ProviderStatusSummary } from "./provider-status-summary";
import { SettingsAdvancedFold } from "./settings-advanced-fold";
import { SettingsSourceBadge } from "./settings-source-badge";

interface ProviderInspectViewProps {
  provider: SettingsProviderEntry;
  onRefreshCatalog: () => void;
  /** Runs the status summary's next step when it opens the editor (the Configure tab). */
  onAction?: () => void;
}

/**
 * Provider overview: a status summary that answers "is it working, and what do
 * I do?", with the raw configuration behind a closed "Technical details" fold.
 */
export function ProviderInspectView({ provider, onAction }: ProviderInspectViewProps) {
  const locale = useLocale();

  const showLogin = providerShowsLogin(provider, locale);
  return (
    <div className="flex flex-col gap-5">
      <ProviderStatusSummary onAction={onAction} provider={provider} />
      <ProviderAdapterSection providerId={provider.name} />

      <SettingsAdvancedFold
        bare
        data-testid="provider-detail-technical"
        label={m.settings_providers_technical_details({}, { locale })}
      >
        <ProviderTechnicalDetails provider={provider} showLogin={!showLogin} />
      </SettingsAdvancedFold>
    </div>
  );
}

function ProviderTechnicalDetails({
  provider,
  showLogin,
}: {
  provider: SettingsProviderEntry;
  showLogin: boolean;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-5 pb-1">
      <RuntimeSection provider={provider} />
      <CuratedModelsSection provider={provider} />
      <AuthenticationSection provider={provider} showLogin={showLogin} />
      <VertexSection provider={provider} />
      <CredentialsSection provider={provider} />
      <SessionEnvironmentSection provider={provider} />

      <InspectSection id="source" label={m.settings_providers_defined_in({}, { locale })}>
        <SettingsSourceBadge
          data-testid="inspect-source"
          source={provider.source_metadata.effective_source}
          shadowed={provider.source_metadata.shadowed_sources ?? []}
        />
      </InspectSection>

      <section className="flex min-w-0 flex-col gap-2.5" data-section="catalog">
        <Eyebrow className="text-subtle">{m.settings_providers_model_list({}, { locale })}</Eyebrow>
        <ProviderModelCatalogStatus
          providerId={provider.name}
          enabled={provider.command_available}
          testId="inspect-catalog"
          variant="inspector"
        />
      </section>
    </div>
  );
}

function RuntimeSection({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();

  const harness = provider.settings.harness ?? null;
  const runtime = provider.settings.runtime_provider ?? null;
  return (
    <InspectSection id="runtime" label={m.settings_providers_how_it_runs({}, { locale })}>
      <MetadataListRow label={m.settings_providers_name({}, { locale })}>
        <MonoId preserveCase value={provider.name} />
      </MetadataListRow>
      <MetadataListRow
        label={m.settings_providers_command({}, { locale })}
        valueProps={{ "data-testid": "inspect-command" }}
      >
        {provider.settings.command ? (
          <code className="font-mono text-mono-id break-all text-fg">
            {provider.settings.command}
          </code>
        ) : (
          "—"
        )}
      </MetadataListRow>
      {harness ? (
        <MetadataListRow
          label={m.settings_providers_adapter({}, { locale })}
          valueProps={{ "data-testid": "inspect-harness" }}
        >
          <MonoId preserveCase value={harness} />
          {runtime && runtime !== harness ? (
            <span className="ml-2 text-subtle">
              {m.settings_providers_via({}, { locale })}
              <MonoId preserveCase value={runtime} />
            </span>
          ) : null}
        </MetadataListRow>
      ) : null}
    </InspectSection>
  );
}

function CuratedModelsSection({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();

  const curated = (provider.settings.models?.curated ?? []).flatMap(model =>
    model.id ? [model.id] : []
  );
  if (curated.length === 0) return null;
  return (
    <InspectSection id="models" label={m.settings_providers_models({}, { locale })}>
      <MetadataListRow label={m.settings_providers_available({}, { locale })}>
        <ul className="flex flex-wrap gap-1.5" data-testid="inspect-curated-models">
          {curated.map(id => (
            <li key={id}>
              <Pill mono size="xs" tone="neutral">
                {id}
              </Pill>
            </li>
          ))}
        </ul>
      </MetadataListRow>
    </InspectSection>
  );
}

function AuthenticationSection({
  provider,
  showLogin,
}: {
  provider: SettingsProviderEntry;
  showLogin: boolean;
}) {
  const locale = useLocale();

  const authStatus = provider.auth_status;
  return (
    <InspectSection id="authentication" label={m.settings_providers_sign_in({}, { locale })}>
      <MetadataListRow label={m.settings_providers_mode({}, { locale })}>
        <code className="font-mono text-mono-id text-fg" data-testid="inspect-auth-mode">
          {provider.settings.auth_mode ?? "—"}
        </code>
      </MetadataListRow>
      <MetadataListRow label={m.settings_providers_env_policy({}, { locale })}>
        <MonoId preserveCase value={provider.settings.env_policy ?? "—"} />
      </MetadataListRow>
      <MetadataListRow label={m.settings_providers_home_policy({}, { locale })}>
        <MonoId preserveCase value={provider.settings.home_policy ?? "—"} />
      </MetadataListRow>
      {authStatus?.state ? (
        <MetadataListRow label={m.settings_providers_status({}, { locale })}>
          <span className="flex flex-col gap-1" data-testid="inspect-auth-status">
            <span className="text-fg">
              {providerAuthStateLabel(authStatus.state, locale, authStatus.unverified)}
            </span>
            {authStatus.message ? <span>{authStatus.message}</span> : null}
          </span>
        </MetadataListRow>
      ) : null}
      {showLogin && authStatus?.login ? (
        <MetadataListRow label={m.settings_providers_login_app({}, { locale })}>
          <ProviderLoginDescriptorView login={authStatus.login} testId="inspect-login-descriptor" />
        </MetadataListRow>
      ) : null}
    </InspectSection>
  );
}

function VertexSection({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();
  const vertex = provider.settings.vertex;
  if (!hasProviderVertexConfig(vertex)) return null;

  const enabled = isProviderVertexEnabled(vertex);
  const auth = effectiveProviderVertexAuth(vertex);
  const project = vertex.project?.trim() ?? "";
  const location = vertex.location?.trim() ?? "";
  const credentialsFileRef = vertex.credentials_file_ref?.trim() ?? "";
  const apiKeyRef = vertex.api_key_ref?.trim() ?? "";

  return (
    <InspectSection id="vertex" label={m.settings_providers_vertex_title({}, { locale })}>
      <MetadataListRow
        label={m.settings_providers_status({}, { locale })}
        valueProps={{ "data-testid": "inspect-vertex-enabled" }}
      >
        <Pill form="plain" tone={enabled ? "success" : "neutral"}>
          <Pill.Dot />
          {enabled
            ? m.settings_providers_enabled({}, { locale })
            : m.settings_providers_disabled({}, { locale })}
        </Pill>
      </MetadataListRow>
      <MetadataListRow
        label={m.settings_providers_vertex_auth_short({}, { locale })}
        valueProps={{ "data-testid": "inspect-vertex-auth" }}
      >
        <span className="text-fg">{providerVertexAuthLabel(auth, locale)}</span>
      </MetadataListRow>
      <MetadataListRow
        label={m.settings_providers_vertex_project({}, { locale })}
        valueProps={{ "data-testid": "inspect-vertex-project" }}
      >
        {project ? <MonoId preserveCase value={project} /> : "—"}
      </MetadataListRow>
      <MetadataListRow
        label={m.settings_providers_vertex_location({}, { locale })}
        valueProps={{ "data-testid": "inspect-vertex-location" }}
      >
        {location ? <MonoId preserveCase value={location} /> : "—"}
      </MetadataListRow>
      {credentialsFileRef ? (
        <MetadataListRow
          label={m.settings_providers_vertex_file_ref({}, { locale })}
          valueProps={{ "data-testid": "inspect-vertex-credentials-file-ref" }}
        >
          <MonoId preserveCase value={credentialsFileRef} />
        </MetadataListRow>
      ) : null}
      {vertex.express_discovery_endpoint ? (
        <MetadataListRow label={m.settings_providers_vertex_endpoint({}, { locale })}>
          <MonoId preserveCase value={vertex.express_discovery_endpoint} />
        </MetadataListRow>
      ) : null}
      {apiKeyRef ? (
        <MetadataListRow
          label={m.settings_providers_vertex_key_ref({}, { locale })}
          valueProps={{ "data-testid": "inspect-vertex-api-key-ref" }}
        >
          <MonoId preserveCase value={apiKeyRef} />
        </MetadataListRow>
      ) : null}
    </InspectSection>
  );
}

function CredentialsSection({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();

  const credentials = provider.credentials ?? [];
  const credentialSlots = provider.settings.credential_slots ?? [];
  if (credentials.length === 0 && credentialSlots.length === 0) return null;
  return (
    <InspectSection
      id="credentials"
      label={m.settings_providers_keys_value(
        { value: String(credentials.length || credentialSlots.length) },
        { locale }
      )}
    >
      <CredentialList slots={credentialSlots} credentials={credentials} />
    </InspectSection>
  );
}

function SessionEnvironmentSection({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();

  const statuses = provider.session_env_status ?? [];
  if (statuses.length === 0) return null;
  return (
    <InspectSection
      id="session-environment"
      label={m.settings_providers_session_environment_length(
        { length: statuses.length },
        { locale }
      )}
    >
      <CredentialList slots={[]} credentials={statuses} />
    </InspectSection>
  );
}

function InspectSection({
  id,
  label,
  children,
}: {
  id: string;
  label: string;
  children: ReactNode;
}) {
  return (
    <section className="flex flex-col gap-2.5" data-section={id}>
      <Eyebrow className="text-subtle">{label}</Eyebrow>
      <MetadataList>{children}</MetadataList>
    </section>
  );
}

type CredentialSlot = NonNullable<
  NonNullable<SettingsProviderEntry["settings"]["credential_slots"]>
>[number];

type CredentialStatus = NonNullable<SettingsProviderEntry["credentials"]>[number];

function CredentialList({
  slots,
  credentials,
}: {
  slots: readonly CredentialSlot[];
  credentials: readonly CredentialStatus[];
}) {
  const locale = useLocale();

  const byName = new Map<string, CredentialStatus>(credentials.map(item => [item.name, item]));
  const items = slots.length > 0 ? slots : credentials.map(toSlotShape);

  return (
    <ul className="flex flex-col gap-2">
      {items.map(slot => {
        const status = byName.get(slot.name);
        const present = status?.present ?? false;
        const required = slot.required ?? status?.required ?? false;
        const stateLabel: string =
          required && !present
            ? m.settings_providers_missing({}, { locale })
            : present
              ? m.settings_providers_set({}, { locale })
              : m.settings_providers_optional_9({}, { locale });
        const stateTone: PillTone = required && !present ? "warning" : "neutral";
        return (
          <li
            key={slot.name}
            className="flex flex-col gap-1.5 rounded-lg bg-sunken px-3 py-2.5"
            data-testid={`inspect-credential-${slot.name}`}
          >
            <div className="flex items-center justify-between gap-2">
              <MonoId preserveCase value={slot.name} />
              <Pill form="plain" tone={stateTone}>
                <Pill.Dot />
                {stateLabel}
              </Pill>
            </div>
            <MetadataList>
              <MetadataListRow label={m.settings_providers_variable({}, { locale })}>
                <MonoId preserveCase value={slot.target_env} />
              </MetadataListRow>
              <MetadataListRow label={m.settings_providers_stored_in({}, { locale })}>
                <MonoId preserveCase value={slot.secret_ref} />
              </MetadataListRow>
            </MetadataList>
          </li>
        );
      })}
    </ul>
  );
}

function toSlotShape(credential: CredentialStatus): CredentialSlot {
  return {
    name: credential.name,
    target_env: credential.target_env,
    secret_ref: credential.secret_ref,
    kind: credential.kind,
    required: credential.required,
  };
}
