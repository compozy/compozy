import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Waypoints } from "@compozy/ui/icons";
import { useState } from "react";

import { FormSection, Input, SecretField, Switch } from "@compozy/ui";
import type { ProviderProxyStatus } from "@/systems/provider-usage";

import { useSaveProviderProxy } from "../hooks/use-settings-provider-proxy";
import {
  isProviderProxySaved,
  providerProxyAddressKind,
  providerProxyChange,
  providerProxyDraft,
  savedProviderProxyRoutes,
  type ProviderProxyDraft,
  type ProviderProxyRoutes,
} from "../lib/provider-proxy";
import {
  providerProxyFormError,
  type ProviderProxyField,
  type ProviderProxyFormError,
} from "../lib/provider-proxy-error";
import { providerProxyExceptions } from "../lib/provider-proxy-view";
import type { SettingsProviderEntry } from "../types";
import { ProviderProxyCleartextAlert } from "./provider-proxy-cleartext-alert";
import { ModalSettingRow, SettingRow } from "./setting-row";
import { SettingsEditorDialog } from "./settings-editor-dialog";

const FIELD_ID: Record<ProviderProxyField, string> = {
  address: "settings-provider-proxy-address",
  client_key: "settings-provider-proxy-client-key",
  management_key: "settings-provider-proxy-management-key",
};

/** Each switch reads as this title and then its provider: "Use the direct sign-in Codex". */
const EXCEPTIONS_TITLE_ID = "settings-provider-proxy-exceptions-title";

export interface ProviderProxyDialogProps {
  status: ProviderProxyStatus;
  providers: readonly SettingsProviderEntry[];
  /** The field that the operator came to fill. */
  field: ProviderProxyField;
  onClose: () => void;
}

/**
 * Connects the proxy, or edits the connection. Mount it only while it is open: the keys that the
 * operator types exist in this form and in its request, and they go when it unmounts.
 */
export function ProviderProxyDialog({
  status,
  providers,
  field,
  onClose,
}: ProviderProxyDialogProps) {
  const locale = useLocale();
  const save = useSaveProviderProxy();
  const [draft, setDraft] = useState(() => providerProxyDraft(status));
  const saved = isProviderProxySaved(status);
  const change = providerProxyChange(draft, status);
  const error = providerProxyFormError(save.error, draft.address, locale);
  const update = (next: Partial<ProviderProxyDraft>) => {
    // The refusal is about the values that were sent, not about the new ones.
    if (save.isError) save.reset();
    setDraft(current => ({ ...current, ...next }));
  };
  const contacts = change?.kind === "connect" || !saved;

  return (
    <SettingsEditorDialog
      canSave={change !== null && !save.isPending}
      error={error?.field === null ? error.message : null}
      icon={Waypoints}
      initialFocus={() => document.getElementById(FIELD_ID[field])}
      isSaving={save.isPending}
      mode={saved ? "edit" : "create"}
      onOpenChange={open => {
        if (!open && !save.isPending) onClose();
      }}
      onSave={() => {
        if (change) save.mutate(change, { onSuccess: onClose });
      }}
      open
      saveLabel={
        contacts ? m.settings_providers_proxy_check_and_connect({}, { locale }) : undefined
      }
      savingLabel={contacts ? m.settings_providers_proxy_checking({}, { locale }) : undefined}
      size="md"
      slug="provider-proxy"
      title={
        saved
          ? m.settings_providers_proxy_edit_title({}, { locale })
          : m.settings_providers_proxy_connect_title({}, { locale })
      }
    >
      <div className="flex flex-col gap-5">
        <ProxyAddressField
          address={draft.address}
          disabled={save.isPending}
          error={error}
          onChange={address => update({ address })}
        />
        {providerProxyAddressKind(draft.address) === "private" ? (
          <ProviderProxyCleartextAlert />
        ) : null}
        <ProxyKeyField
          error={error}
          field="client_key"
          initiallyOpen={field === "client_key"}
          label={m.settings_providers_proxy_client_key({}, { locale })}
          onValueChange={clientKey => update({ clientKey })}
          present={status.has_client_key}
          required
          saving={save.isPending}
          value={draft.clientKey}
        />
        <ProxyKeyField
          description={m.settings_providers_proxy_management_key_hint({}, { locale })}
          error={error}
          field="management_key"
          initiallyOpen={field === "management_key"}
          label={m.settings_providers_proxy_management_key({}, { locale })}
          onValueChange={managementKey => update({ managementKey })}
          present={status.has_management_key}
          saving={save.isPending}
          value={draft.managementKey}
        />
      </div>
      {saved ? (
        <ProxyExceptions
          disabled={save.isPending}
          onChange={routes => update({ routes })}
          providers={providers}
          routes={draft.routes}
          status={status}
        />
      ) : null}
    </SettingsEditorDialog>
  );
}

function ProxyAddressField({
  address,
  disabled,
  error,
  onChange,
}: {
  address: string;
  disabled: boolean;
  error: ProviderProxyFormError | null;
  onChange: (address: string) => void;
}) {
  const locale = useLocale();
  const [left, setLeft] = useState(false);
  const invalid = left && providerProxyAddressKind(address) === "invalid";
  return (
    <ModalSettingRow
      control={
        <Input
          autoCapitalize="none"
          autoComplete="off"
          className="w-full font-mono"
          disabled={disabled}
          id={FIELD_ID.address}
          onBlur={() => setLeft(true)}
          onChange={event => onChange(event.target.value)}
          placeholder="http://127.0.0.1:8317"
          spellCheck={false}
          type="text"
          value={address}
        />
      }
      data-testid="settings-provider-proxy-address-field"
      error={
        invalid
          ? m.settings_providers_proxy_address_not_allowed({}, { locale })
          : error?.field === "address"
            ? error.message
            : undefined
      }
      label={m.settings_providers_proxy_address({}, { locale })}
    />
  );
}

function ProxyKeyField({
  field,
  label,
  description,
  present,
  required,
  initiallyOpen,
  value,
  saving,
  error,
  onValueChange,
}: {
  field: Exclude<ProviderProxyField, "address">;
  label: string;
  description?: string;
  /** The daemon has this key. Its value never comes back. */
  present: boolean;
  required?: boolean;
  initiallyOpen: boolean;
  value: string;
  saving: boolean;
  error: ProviderProxyFormError | null;
  onValueChange: (value: string) => void;
}) {
  const locale = useLocale();
  const [editing, setEditing] = useState(initiallyOpen);
  return (
    <SecretField
      description={description}
      editing={editing}
      error={error?.field === field ? error.message : undefined}
      id={FIELD_ID[field]}
      label={label}
      masked={false}
      onEditingChange={setEditing}
      onValueChange={onValueChange}
      placeholder={m.settings_providers_proxy_key_placeholder({}, { locale })}
      presenceLabel={m.settings_providers_proxy_key_saved({}, { locale })}
      present={present}
      required={required}
      saving={saving}
      testIdPrefix={FIELD_ID[field]}
      value={value}
    />
  );
}

/** Each provider uses the proxy by default. A switch here keeps one on its direct sign-in. */
function ProxyExceptions({
  status,
  providers,
  routes,
  disabled,
  onChange,
}: {
  status: ProviderProxyStatus;
  providers: readonly SettingsProviderEntry[];
  routes: ProviderProxyRoutes;
  disabled: boolean;
  onChange: (routes: ProviderProxyRoutes) => void;
}) {
  const locale = useLocale();
  const current = { ...savedProviderProxyRoutes(status), ...routes };
  return (
    <FormSection
      data-testid="settings-provider-proxy-exceptions"
      description={m.settings_providers_proxy_exceptions_detail({}, { locale })}
      title={
        <span id={EXCEPTIONS_TITLE_ID}>
          {m.settings_providers_proxy_exceptions({}, { locale })}
        </span>
      }
    >
      <div className="mt-3 overflow-hidden rounded-lg bg-sunken">
        {providerProxyExceptions(status, providers, locale).map(({ id, name, locked }) => (
          <SettingRow
            control={
              <Switch
                aria-labelledby={EXCEPTIONS_TITLE_ID}
                checked={current[id] === "direct"}
                data-testid={`settings-provider-proxy-direct-${id}`}
                disabled={disabled || locked !== null}
                onCheckedChange={direct =>
                  onChange({ ...routes, [id]: direct ? "direct" : "automatic" })
                }
              />
            }
            data-testid={`settings-provider-proxy-direct-${id}-row`}
            description={locked ?? undefined}
            key={id}
            label={name}
          />
        ))}
      </div>
    </FormSection>
  );
}
