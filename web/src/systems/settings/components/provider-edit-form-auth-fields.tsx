import { useId } from "react";
import { KeyRound, ShieldOff, TerminalSquare } from "@compozy/ui/icons";

import { Alert, AlertDescription, Eyebrow, FormSection, Input, RadioCard } from "@compozy/ui";

import { providerAuthStateLabel } from "../lib/provider-copy";
import { withProviderAuthMode } from "../lib/provider-draft";
import type { ProviderAuthMode, ProviderDraft, SettingsProviderEntry } from "../types";
import type { ProviderDraftChange } from "./provider-edit-form";
import { ProviderCredentialFields } from "./provider-edit-form-credential-fields";
import { ProviderLoginDescriptorView } from "./provider-login-descriptor";
import { ModalSettingsFieldRow } from "./settings-field-row";

interface ProviderAuthFieldsProps {
  mode: "create" | "edit";
  draft: ProviderDraft;
  entry: SettingsProviderEntry | null;
  onChange: ProviderDraftChange;
}

const AUTH_CARDS: ReadonlyArray<{
  value: ProviderAuthMode;
  title: string;
  description: string;
  icon: typeof KeyRound;
  testId: string;
}> = [
  {
    value: "native_cli",
    title: "Provider's own sign-in",
    description: "You sign in with the provider's app. CompozyOS never asks for keys.",
    icon: TerminalSquare,
    testId: "settings-providers-editor-auth-mode-native_cli",
  },
  {
    value: "bound_secret",
    title: "Key saved in CompozyOS",
    description: "CompozyOS passes your saved key to the provider when it starts.",
    icon: KeyRound,
    testId: "settings-providers-editor-auth-mode-bound_secret",
  },
  {
    value: "none",
    title: "No sign-in",
    description: "The provider starts without any keys from CompozyOS.",
    icon: ShieldOff,
    testId: "settings-providers-editor-auth-mode-none",
  },
];

/**
 * Auth ownership and everything it governs.
 *
 * The mode is a security boundary, not a disclosure: CompozyOS may offer credential
 * inputs only under `bound_secret`, and under `native_cli` it may do no more
 * than surface its safe login descriptor (`internal/CLAUDE.md` § Provider
 * auth boundary). The gate is therefore mount/unmount, never
 * disabled fields — a disabled credential input still says CompozyOS wants the key.
 */
export function ProviderAuthFields({ mode, draft, entry, onChange }: ProviderAuthFieldsProps) {
  const warningId = useId();
  const warning = authChangeWarning(draft);

  if (draft.vertex_enabled) {
    if (!draft.credential_slots.length) return null;
    return (
      <FormSection title="Additional credentials">
        <ProviderCredentialFields draft={draft} entry={entry} mode={mode} onChange={onChange} />
      </FormSection>
    );
  }

  return (
    <FormSection
      data-testid="settings-providers-editor-auth"
      description="CompozyOS asks for keys only when it manages them for you."
      title="Who owns authentication?"
    >
      <div
        aria-label="Authentication ownership"
        className="grid gap-2 @xl/provider:grid-cols-3"
        data-testid="settings-providers-editor-auth-mode"
        role="radiogroup"
      >
        {AUTH_CARDS.map(card => (
          <RadioCard
            data-testid={card.testId}
            aria-describedby={warning && draft.auth_mode !== card.value ? warningId : undefined}
            description={card.description}
            icon={card.icon}
            key={card.value}
            onSelect={() => onChange(current => withProviderAuthMode(current, card.value))}
            selected={draft.auth_mode === card.value}
            title={card.title}
            titleClassName="text-pretty wrap-anywhere"
          />
        ))}
      </div>

      {warning ? (
        <Alert variant="warning" role="note" id={warningId}>
          <AlertDescription className="text-form-hint">{warning}</AlertDescription>
        </Alert>
      ) : null}

      {draft.auth_mode === "native_cli" ? (
        <ProviderNativeAuthFields
          draft={draft}
          entry={mode === "edit" ? entry : null}
          onChange={onChange}
        />
      ) : null}

      {draft.auth_mode === "bound_secret" ? (
        <ProviderCredentialFields draft={draft} entry={entry} mode={mode} onChange={onChange} />
      ) : null}
    </FormSection>
  );
}

function authChangeWarning(draft: ProviderDraft) {
  if (draft.auth_mode === "bound_secret" && draft.credential_slots.length > 0) {
    return "Switching sign-in modes clears credential slots and unsaved keys from this draft.";
  }
  if (draft.auth_mode === "native_cli" && draft.auth_acp_method.trim()) {
    return "Switching sign-in modes clears the sign-in method from this draft.";
  }
  return null;
}

interface ProviderNativeAuthFieldsProps {
  draft: ProviderDraft;
  entry: SettingsProviderEntry | null;
  onChange: ProviderDraftChange;
}

/**
 * Provider-owned login exposes one editable status command, one optional
 * protocol-owned sign-in method for ACP harnesses, and one safe, read-only
 * descriptor for the write-only login command.
 */
function ProviderNativeAuthFields({ draft, entry, onChange }: ProviderNativeAuthFieldsProps) {
  const authStatus = entry?.auth_status ?? null;
  const supportsProtocolMethod = draft.harness === "acp";
  const statusLabel = authStatus?.state ? providerAuthStateLabel(authStatus.state) : null;
  const message = authStatus?.message?.trim();

  return (
    <>
      {statusLabel ? (
        <Alert data-testid="settings-providers-editor-auth-status" variant="info" role="status">
          <AlertDescription className="flex flex-col gap-1 text-form-hint">
            <span>Sign-in status: {statusLabel}</span>
            {message && message !== statusLabel ? (
              <span className="wrap-anywhere text-muted-foreground">{message}</span>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

      <div className={supportsProtocolMethod ? "grid gap-4 @lg/provider:grid-cols-2" : undefined}>
        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full font-mono"
              data-testid="settings-providers-editor-auth-status-command-input"
              onChange={event =>
                onChange(current => ({ ...current, auth_status_command: event.target.value }))
              }
              placeholder="codex auth status"
              value={draft.auth_status_command}
            />
          }
          data-testid="settings-providers-editor-auth-status-command"
          description="Command CompozyOS runs to check whether you're signed in."
          label={
            <>
              Status command
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
            </>
          }
        />

        {supportsProtocolMethod ? (
          <ModalSettingsFieldRow
            control={
              <Input
                className="w-full font-mono"
                data-testid="settings-providers-editor-auth-acp-method-input"
                onChange={event =>
                  onChange(current => ({ ...current, auth_acp_method: event.target.value }))
                }
                placeholder="oauth-personal"
                value={draft.auth_acp_method}
              />
            }
            data-testid="settings-providers-editor-auth-acp-method"
            description="Leave empty to use the built-in default."
            help="Use a sign-in method advertised by the provider through ACP."
            helpLabel="About sign-in method"
            label={
              <>
                Sign-in method
                <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
              </>
            }
          />
        ) : null}
      </div>
      <ModalSettingsFieldRow
        control={
          <ProviderLoginDescriptorView
            login={authStatus?.login ?? null}
            testId="settings-providers-editor-auth-login-descriptor"
          />
        }
        data-testid="settings-providers-editor-auth-login"
        help="Only the app name and whether it's installed are shown here."
        label="Sign-in app"
      />
    </>
  );
}
