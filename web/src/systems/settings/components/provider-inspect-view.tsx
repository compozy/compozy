import type { ReactNode } from "react";

import { Eyebrow, MetadataList, MetadataListRow, MonoId, Pill, type PillTone } from "@compozy/ui";

import { providerAuthStateLabel } from "../lib/provider-copy";
import { providerShowsLogin } from "../lib/provider-state";
import type { SettingsProviderEntry } from "../types";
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
  const showLogin = providerShowsLogin(provider);
  return (
    <div className="flex flex-col gap-5">
      <ProviderStatusSummary onAction={onAction} provider={provider} />

      <SettingsAdvancedFold bare data-testid="provider-detail-technical" label="Technical details">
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
  return (
    <div className="flex flex-col gap-5 pb-1">
      <RuntimeSection provider={provider} />
      <CuratedModelsSection provider={provider} />
      <AuthenticationSection provider={provider} showLogin={showLogin} />
      <CredentialsSection provider={provider} />
      <SessionEnvironmentSection provider={provider} />

      <InspectSection id="source" label="Defined in">
        <SettingsSourceBadge
          data-testid="inspect-source"
          source={provider.source_metadata.effective_source}
          shadowed={provider.source_metadata.shadowed_sources ?? []}
        />
      </InspectSection>

      <section className="flex min-w-0 flex-col gap-2.5" data-section="catalog">
        <Eyebrow className="text-subtle">Model list</Eyebrow>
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
  const harness = provider.settings.harness ?? null;
  const runtime = provider.settings.runtime_provider ?? null;
  return (
    <InspectSection id="runtime" label="How it runs">
      <MetadataListRow label="Name">
        <MonoId preserveCase value={provider.name} />
      </MetadataListRow>
      <MetadataListRow label="Command" valueProps={{ "data-testid": "inspect-command" }}>
        {provider.settings.command ? (
          <code className="font-mono text-mono-id break-all text-fg">
            {provider.settings.command}
          </code>
        ) : (
          "—"
        )}
      </MetadataListRow>
      {harness ? (
        <MetadataListRow label="Adapter" valueProps={{ "data-testid": "inspect-harness" }}>
          <MonoId preserveCase value={harness} />
          {runtime && runtime !== harness ? (
            <span className="ml-2 text-subtle">
              via <MonoId preserveCase value={runtime} />
            </span>
          ) : null}
        </MetadataListRow>
      ) : null}
    </InspectSection>
  );
}

function CuratedModelsSection({ provider }: { provider: SettingsProviderEntry }) {
  const curated = (provider.settings.models?.curated ?? []).flatMap(model =>
    model.id ? [model.id] : []
  );
  if (curated.length === 0) return null;
  return (
    <InspectSection id="models" label="Models">
      <MetadataListRow label="Available">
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
  const authStatus = provider.auth_status;
  return (
    <InspectSection id="authentication" label="Sign-in">
      <MetadataListRow label="Mode">
        <code className="font-mono text-mono-id text-fg" data-testid="inspect-auth-mode">
          {provider.settings.auth_mode ?? "—"}
        </code>
      </MetadataListRow>
      <MetadataListRow label="Env policy">
        <MonoId preserveCase value={provider.settings.env_policy ?? "—"} />
      </MetadataListRow>
      <MetadataListRow label="Home policy">
        <MonoId preserveCase value={provider.settings.home_policy ?? "—"} />
      </MetadataListRow>
      {authStatus?.state ? (
        <MetadataListRow label="Status">
          <span className="flex flex-col gap-1" data-testid="inspect-auth-status">
            <span className="text-fg">{providerAuthStateLabel(authStatus.state)}</span>
            {authStatus.message ? <span>{authStatus.message}</span> : null}
          </span>
        </MetadataListRow>
      ) : null}
      {showLogin && authStatus?.login ? (
        <MetadataListRow label="Login app">
          <ProviderLoginDescriptorView login={authStatus.login} testId="inspect-login-descriptor" />
        </MetadataListRow>
      ) : null}
    </InspectSection>
  );
}

function CredentialsSection({ provider }: { provider: SettingsProviderEntry }) {
  const credentials = provider.credentials ?? [];
  const credentialSlots = provider.settings.credential_slots ?? [];
  if (credentials.length === 0 && credentialSlots.length === 0) return null;
  return (
    <InspectSection
      id="credentials"
      label={`Keys (${credentials.length || credentialSlots.length})`}
    >
      <CredentialList slots={credentialSlots} credentials={credentials} />
    </InspectSection>
  );
}

function SessionEnvironmentSection({ provider }: { provider: SettingsProviderEntry }) {
  const statuses = provider.session_env_status ?? [];
  if (statuses.length === 0) return null;
  return (
    <InspectSection id="session-environment" label={`Session environment (${statuses.length})`}>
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
  const byName = new Map<string, CredentialStatus>(credentials.map(item => [item.name, item]));
  const items = slots.length > 0 ? slots : credentials.map(toSlotShape);

  return (
    <ul className="flex flex-col gap-2">
      {items.map(slot => {
        const status = byName.get(slot.name);
        const present = status?.present ?? false;
        const required = slot.required ?? status?.required ?? false;
        const stateLabel: string = required && !present ? "Missing" : present ? "Set" : "Optional";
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
              <MetadataListRow label="Variable">
                <MonoId preserveCase value={slot.target_env} />
              </MetadataListRow>
              <MetadataListRow label="Stored in">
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
