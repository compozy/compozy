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
import { ModalSettingsFieldRow } from "@/systems/settings/components/settings-field-row";
import { SettingsEditorDialog } from "@/systems/settings/components/settings-editor-dialog";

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
      title="New secret"
      slug="vault"
      description="Save an API key or token. Agents and extensions use it by name."
      hint="You won't be able to see this value again after saving."
      error={error}
      canSave={canSave}
      isSaving={isSaving}
      saveLabel="Save secret"
      onSave={onSave}
      onOpenChange={next => {
        if (!next) onClose();
      }}
    >
      <div className="flex flex-col gap-4.5">
        <ModalSettingsFieldRow
          label="Namespace"
          control={
            <NativeSelect
              aria-label="Namespace"
              value={namespace ?? ""}
              disabled={isSaving}
              onChange={event => {
                const path = namespace ? name.slice(namespace.length + 1) : name;
                const ref = event.target.value + "/" + path;
                onChange(current => ({ ...current, ref, overwriteConfirmed: false }));
              }}
            >
              <option value="" disabled>
                Choose a namespace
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
              Name
              <RequiredMark />
            </>
          }
          help={nameHelp ?? "Enter the namespace and path, for example browser/checkout-reader."}
          error={browserSecretNameError(savedAs)}
          helpLabel="About name"
          description={
            savedAs ? (
              <span data-testid="settings-vault-editor-ref-preview">
                Saved as <MonoId preserveCase value={savedAs} />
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
              A secret with this name already exists. Saving replaces its value everywhere it's
              used.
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
                Replace it
              </label>
            </AlertActions>
          </Alert>
        ) : null}
        <SecretField
          id="settings-vault-editor-secret-value"
          label="Secret value"
          placeholder="Paste the secret value"
          required
          saving={isSaving}
          testIdPrefix="settings-vault-editor-secret-value"
          value={draft.secretValue}
          onValueChange={next => onChange(current => ({ ...current, secretValue: next }))}
        />
        <Disclosure
          data-testid="settings-vault-editor-more"
          label="More options"
          contentProps={{ className: "pt-3" }}
        >
          <ModalSettingsFieldRow
            label="Label (optional)"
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
