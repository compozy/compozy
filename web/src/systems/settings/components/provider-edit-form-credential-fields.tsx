import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Plus, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Eyebrow, Input, RequiredMark, SecretField, Switch } from "@compozy/ui";

import {
  addProviderCredentialSlot,
  isVaultSecretRef,
  providerCredentialSecretValue,
  removeProviderCredentialSlot,
  setProviderCredentialSecretValue,
  updateProviderCredentialSlot,
} from "../lib/provider-draft";
import type { ProviderCredentialSlotDraft, ProviderDraft, SettingsProviderEntry } from "../types";
import type { ProviderDraftChange } from "./provider-edit-form";
import { ModalSettingsFieldRow } from "./settings-field-row";

interface ProviderCredentialFieldsProps {
  mode: "create" | "edit";
  draft: ProviderDraft;
  entry: SettingsProviderEntry | null;
  onChange: ProviderDraftChange;
}

type CredentialPresence = { present: boolean; secretRef: string };

/**
 * Credential slots for `auth_mode = bound_secret`.
 *
 * Only a `vault:` ref can hold a value CompozyOS writes; an `env:` ref is read from
 * the operator environment at launch, so no write control is offered for it.
 * On edit the stored value is never read back — presence comes from
 * `entry.credentials[].present` and replacing it is an explicit rotation.
 */
export function ProviderCredentialFields({
  mode,
  draft,
  entry,
  onChange,
}: ProviderCredentialFieldsProps) {
  const locale = useLocale();

  const [rotating, setRotating] = useState<Record<number, boolean>>({});
  const presence = credentialPresence(entry);

  const removeSlot = (index: number) => {
    onChange(current => removeProviderCredentialSlot(current, index));
    setRotating(current => shiftRotationState(current, index));
  };

  return (
    <div className="flex flex-col gap-3" data-testid="settings-providers-editor-credential-slots">
      {draft.credential_slots.map((slot, index) => (
        <CredentialSlotBlock
          index={index}
          isEditing={Boolean(rotating[index])}
          key={slot.key}
          mode={mode}
          onChange={onChange}
          onEditingChange={editing => setRotating(current => ({ ...current, [index]: editing }))}
          onRemove={
            draft.vertex_enabled || draft.credential_slots.length > 1
              ? () => removeSlot(index)
              : undefined
          }
          presence={presence.get(slot.name.trim())}
          secretValue={providerCredentialSecretValue(draft, index)}
          slot={slot}
        />
      ))}
      <Button
        className="w-fit"
        data-testid="settings-providers-editor-add-credential-slot"
        onClick={() => onChange(addProviderCredentialSlot)}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus aria-hidden="true" />
        {m.settings_providers_add_credential_slot({}, { locale })}
      </Button>
    </div>
  );
}

interface CredentialSlotBlockProps {
  index: number;
  mode: "create" | "edit";
  slot: ProviderCredentialSlotDraft;
  secretValue: string;
  presence: CredentialPresence | undefined;
  isEditing: boolean;
  onEditingChange: (editing: boolean) => void;
  onChange: ProviderDraftChange;
  onRemove?: () => void;
}

function CredentialSlotBlock({
  index,
  mode,
  slot,
  secretValue,
  presence,
  isEditing,
  onEditingChange,
  onChange,
  onRemove,
}: CredentialSlotBlockProps) {
  const locale = useLocale();

  const testId = `settings-providers-editor-credential-slot-${index}`;
  const vaultBacked = isVaultSecretRef(slot.secret_ref);
  const present = mode === "edit" && Boolean(presence?.present);

  return (
    <section
      className="flex min-w-0 flex-col gap-3 rounded-md bg-sunken px-3 py-3"
      data-testid={testId}
    >
      <header className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-mono text-mono-id tracking-normal text-muted-foreground">
          {slot.name.trim() ||
            m.settings_providers_slot_value({ value: String(index + 1) }, { locale })}
        </span>
        {onRemove ? (
          <Button
            aria-label={m.settings_providers_remove_credential_slot_value(
              { value: String(index + 1) },
              { locale }
            )}
            data-testid={`${testId}-remove`}
            onClick={onRemove}
            size="icon-sm"
            type="button"
            variant="ghost"
          >
            <X aria-hidden="true" />
          </Button>
        ) : null}
      </header>

      <div className="grid gap-4 @lg/provider:grid-cols-2">
        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid={`${testId}-name-input`}
              onChange={event =>
                onChange(current =>
                  updateProviderCredentialSlot(current, index, { name: event.target.value })
                )
              }
              placeholder="api_key"
              value={slot.name}
            />
          }
          data-testid={`${testId}-name`}
          help={m.settings_providers_use_the_slot_name_declared_by_the_provider({}, { locale })}
          helpLabel={m.settings_providers_about_credential_slot_value_name(
            { value: String(index + 1) },
            { locale }
          )}
          label={
            <>
              {m.settings_providers_slot_name({}, { locale })}
              <RequiredMark />
            </>
          }
        />

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid={`${testId}-target-env-input`}
              onChange={event =>
                onChange(current =>
                  updateProviderCredentialSlot(current, index, { target_env: event.target.value })
                )
              }
              placeholder="OPENAI_API_KEY"
              value={slot.target_env}
            />
          }
          data-testid={`${testId}-target-env`}
          description={m.settings_providers_passed_to_the_agent_when_it_starts({}, { locale })}
          label={
            <>
              {m.settings_providers_variable_name({}, { locale })}
              <RequiredMark />
            </>
          }
        />
      </div>
      <ModalSettingsFieldRow
        control={
          <Input
            className="w-full font-mono"
            data-testid={`${testId}-secret-ref-input`}
            onChange={event =>
              onChange(current =>
                updateProviderCredentialSlot(current, index, { secret_ref: event.target.value })
              )
            }
            placeholder="vault:providers/openai/api-key"
            value={slot.secret_ref}
          />
        }
        data-testid={`${testId}-secret-ref`}
        description={m.settings_providers_use_env_to_read_an_environment_variable_or(
          {},
          { locale }
        )}
        label={
          <>
            {m.settings_providers_key_source({}, { locale })}
            <RequiredMark />
          </>
        }
      />

      {vaultBacked ? (
        <SecretField
          badges={
            <Eyebrow className="text-subtle">
              {m.settings_providers_write_only({}, { locale })}
            </Eyebrow>
          }
          description={
            present
              ? m.settings_providers_the_stored_value_is_never_revealed_rotate_only({}, { locale })
              : m.settings_providers_stored_in_the_compozyos_vault_under_this_ref({}, { locale })
          }
          editing={isEditing}
          id={`${testId}-value`}
          label={m.settings_providers_credential_value({}, { locale })}
          onEditingChange={onEditingChange}
          onValueChange={next =>
            onChange(current => setProviderCredentialSecretValue(current, index, next))
          }
          placeholder={m.settings_providers_enter_write_only_value({}, { locale })}
          present={present}
          presenceLabel={`${presence?.secretRef || slot.secret_ref} → ${slot.target_env}`}
          replaceLabel={m.settings_providers_rotate({}, { locale })}
          testIdPrefix={`${testId}-value`}
          value={secretValue}
        />
      ) : (
        <p className="text-form-hint text-subtle" data-testid={`${testId}-value-unavailable`}>
          {m.settings_providers_set_a_value_only_when_the_ref_is({}, { locale })}
        </p>
      )}

      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <p className="text-form-label font-medium text-fg">
            {m.settings_providers_required_credential({}, { locale })}
          </p>
          <p className="text-form-hint text-muted-foreground" id={`${testId}-required-description`}>
            {m.settings_providers_when_required_a_missing_credential_prevents_the_provider(
              {},
              { locale }
            )}
          </p>
        </div>
        <Switch
          aria-describedby={`${testId}-required-description`}
          aria-label={m.settings_providers_credential_slot_value_required(
            { value: String(index + 1) },
            { locale }
          )}
          checked={slot.required}
          data-testid={`${testId}-required`}
          onCheckedChange={checked =>
            onChange(current => updateProviderCredentialSlot(current, index, { required: checked }))
          }
        />
      </div>
    </section>
  );
}

function credentialPresence(entry: SettingsProviderEntry | null): Map<string, CredentialPresence> {
  const presence = new Map<string, CredentialPresence>();
  for (const credential of entry?.credentials ?? []) {
    presence.set(credential.name, {
      present: credential.present,
      secretRef: credential.secret_ref,
    });
  }
  return presence;
}

/** Keeps open rotations attached to their slot after one is removed. */
function shiftRotationState(
  rotating: Record<number, boolean>,
  removedIndex: number
): Record<number, boolean> {
  const next: Record<number, boolean> = {};
  for (const [key, value] of Object.entries(rotating)) {
    const index = Number(key);
    if (index === removedIndex) continue;
    next[index > removedIndex ? index - 1 : index] = value;
  }
  return next;
}
