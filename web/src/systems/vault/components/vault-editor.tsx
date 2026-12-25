import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, KeyRound } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  Disclosure,
  Input,
  MonoId,
  NativeSelect,
  RequiredMark,
  SecretField,
  Switch,
} from "@compozy/ui";

import type { ReactNode } from "react";
import type { VaultDraft, VaultEditorState } from "../hooks/vault-page-logic";
import { BrowserPolicyNote } from "./vault-security-note";
import { VAULT_NAMESPACES } from "../types";
import { parseVaultNamespaceFilter } from "../lib/vault-route-search";
import { browserSecretNameError, normalizeVaultRef } from "../lib/normalize-vault-ref";
import { SettingsEditorDialog } from "@/systems/settings/components/settings-editor-dialog";
import { ModalSettingsFieldRow } from "@/systems/settings/components/settings-field-row";

interface VaultEditorProps {
  editor: VaultEditorState;
  nameHelp?: string;
  policyNotice?: ReactNode;
  isSaving: boolean;
  canSave: boolean;
  error: string | null;
  /** The normalized ref already exists, so saving rotates its stored value. */
  refExists: boolean;
  onChange: (updater: (draft: VaultDraft) => VaultDraft) => void;
  onClose: () => void;
  onSave: () => void;
}

export function VaultEditor({
  editor,
  nameHelp,
  policyNotice,
  isSaving,
  canSave,
  error,
  refExists,
  onChange,
  onClose,
  onSave,
}: VaultEditorProps) {
  const locale = useLocale();

  if (editor.mode === "closed") {
    return null;
  }

  const draft = editor.draft;
  const savedAs = normalizeVaultRef(draft.ref);
  const name = savedAs.slice("vault:".length);
  const namespace = name.includes("/") ? parseVaultNamespaceFilter(name.split("/")[0]) : undefined;

  return (
    <SettingsEditorDialog
      open
      mode="create"
      icon={KeyRound}
      size="sm"
      title={m.vault_new_secret({}, { locale })}
      slug="vault"
      description={m.vault_save_an_api_key_or_token_agents_and({}, { locale })}
      hint={m.vault_you_wont_be_able_to_see_this_value({}, { locale })}
      error={error}
      canSave={canSave}
      isSaving={isSaving}
      saveLabel={m.vault_save_secret({}, { locale })}
      onSave={onSave}
      onOpenChange={next => {
        if (!next) onClose();
      }}
    >
      <div className="flex flex-col gap-4.5">
        <ModalSettingsFieldRow
          label={m.vault_namespace({}, { locale })}
          control={
            <NativeSelect
              aria-label={m.vault_namespace({}, { locale })}
              value={namespace ?? ""}
              disabled={isSaving}
              onChange={event => {
                const path = namespace ? name.slice(namespace.length + 1) : name;
                const ref = event.target.value + "/" + path;
                onChange(current => ({ ...current, ref, overwriteConfirmed: false }));
              }}
            >
              <option value="" disabled>
                {m.vault_choose_a_namespace({}, { locale })}
              </option>
              {VAULT_NAMESPACES.map(value => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </NativeSelect>
          }
        />
        <ModalSettingsFieldRow
          label={
            <>
              {m.vault_name({}, { locale })}
              <RequiredMark />
            </>
          }
          help={
            nameHelp ?? m.vault_enter_the_namespace_and_path_for_example_browser({}, { locale })
          }
          error={browserSecretNameError(savedAs, locale)}
          helpLabel={m.vault_about_name({}, { locale })}
          description={
            savedAs ? (
              <span data-testid="settings-vault-editor-ref-preview">
                {m.vault_saved_as({}, { locale })}
                <MonoId preserveCase value={savedAs} />
              </span>
            ) : undefined
          }
          data-testid="settings-vault-editor-ref"
          control={
            <Input
              className="w-full font-mono"
              value={draft.ref}
              onChange={event => onChange(current => ({ ...current, ref: event.target.value }))}
              placeholder="providers/openai/api-key"
              data-testid="settings-vault-editor-ref-input"
            />
          }
        />
        {policyNotice ?? (namespace === "browser" && <BrowserPolicyNote />)}
        {refExists ? (
          <Alert variant="warning" data-testid="settings-vault-editor-overwrite">
            <AlertCircle className="size-4" />
            <AlertDescription>
              {m.vault_a_secret_with_this_name_already_exists_saving({}, { locale })}
            </AlertDescription>
            <AlertActions>
              <label className="flex items-center gap-2 text-form-label text-muted-foreground">
                <Switch
                  checked={draft.overwriteConfirmed}
                  data-testid="settings-vault-editor-overwrite-confirm"
                  onCheckedChange={next =>
                    onChange(current => ({ ...current, overwriteConfirmed: next === true }))
                  }
                />
                {m.vault_replace_it({}, { locale })}
              </label>
            </AlertActions>
          </Alert>
        ) : null}
        <SecretField
          id="settings-vault-editor-secret-value"
          label={m.vault_secret_value({}, { locale })}
          placeholder={m.vault_paste_the_secret_value({}, { locale })}
          required
          saving={isSaving}
          testIdPrefix="settings-vault-editor-secret-value"
          value={draft.secretValue}
          onValueChange={next => onChange(current => ({ ...current, secretValue: next }))}
        />
        <Disclosure
          data-testid="settings-vault-editor-more"
          label={m.vault_more_options({}, { locale })}
          contentProps={{ className: "pt-3" }}
        >
          <ModalSettingsFieldRow
            label={m.vault_label_optional({}, { locale })}
            data-testid="settings-vault-editor-kind"
            control={
              <Input
                className="w-48"
                value={draft.kind}
                onChange={event => onChange(current => ({ ...current, kind: event.target.value }))}
                placeholder="api_key"
                data-testid="settings-vault-editor-kind-input"
              />
            }
          />
        </Disclosure>
      </div>
    </SettingsEditorDialog>
  );
}
