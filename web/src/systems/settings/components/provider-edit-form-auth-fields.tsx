import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { KeyRound, ShieldOff, TerminalSquare } from "@compozy/ui/icons";

import { Alert, AlertDescription, Eyebrow, FormSection, Input, RadioCardGroup } from "@compozy/ui";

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

const AUTH_CARDS = (
  locale: Locale
): ReadonlyArray<{
  value: ProviderAuthMode;
  title: string;
  description: string;
  icon: typeof KeyRound;
  testId: string;
}> => [
  {
    value: "native_cli",
    get title() {
      return m.settings_providers_providers_own_sign_in({}, { locale });
    },
    get description() {
      return m.settings_providers_you_sign_in_with_the_providers_app_compozyos({}, { locale });
    },
    icon: TerminalSquare,
    testId: "settings-providers-editor-auth-mode-native_cli",
  },
  {
    value: "bound_secret",
    get title() {
      return m.settings_providers_key_saved_in_compozyos({}, { locale });
    },
    get description() {
      return m.settings_providers_compozyos_passes_your_saved_key_to_the_provider({}, { locale });
    },
    icon: KeyRound,
    testId: "settings-providers-editor-auth-mode-bound_secret",
  },
  {
    value: "none",
    get title() {
      return m.settings_providers_no_sign_in({}, { locale });
    },
    get description() {
      return m.settings_providers_the_provider_starts_without_any_keys_from_compozyos(
        {},
        { locale }
      );
    },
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
  const locale = useLocale();

  const warningId = useId();
  const warning = authChangeWarning(draft, locale);

  if (draft.vertex_enabled) {
    if (!draft.credential_slots.length) return null;
    return (
      <FormSection title={m.settings_providers_vertex_additional({}, { locale })}>
        <ProviderCredentialFields draft={draft} entry={entry} mode={mode} onChange={onChange} />
      </FormSection>
    );
  }

  return (
    <FormSection
      data-testid="settings-providers-editor-auth"
      description={m.settings_providers_compozyos_asks_for_keys_only_when_it_manages(
        {},
        { locale }
      )}
      title={m.settings_providers_who_owns_authentication({}, { locale })}
    >
      <RadioCardGroup
        aria-label={m.settings_providers_authentication_ownership({}, { locale })}
        className="@xl/provider:grid-cols-3"
        data-testid="settings-providers-editor-auth-mode"
        onValueChange={next => onChange(current => withProviderAuthMode(current, next))}
        options={AUTH_CARDS(locale).map(card => ({
          value: card.value,
          title: card.title,
          titleClassName: "text-pretty wrap-anywhere",
          description: card.description,
          icon: card.icon,
          // An arrow key changes the mode at once, so the chosen card also carries the warning.
          "aria-describedby": warning ? warningId : undefined,
          "data-testid": card.testId,
        }))}
        value={draft.auth_mode}
      />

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

function authChangeWarning(draft: ProviderDraft, locale: Locale = getLocale()) {
  if (draft.auth_mode === "bound_secret" && draft.credential_slots.length > 0) {
    return m.settings_providers_switching_sign_in_modes_clears_credential_slots_and({}, { locale });
  }
  if (draft.auth_mode === "native_cli" && draft.auth_acp_method.trim()) {
    return m.settings_providers_switching_sign_in_modes_clears_the_sign_in({}, { locale });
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
  const locale = useLocale();

  const authStatus = entry?.auth_status ?? null;
  const supportsProtocolMethod = draft.harness === "acp";
  const statusLabel = authStatus?.state ? providerAuthStateLabel(authStatus.state, locale) : null;
  const message = authStatus?.message?.trim();

  return (
    <>
      {statusLabel ? (
        <Alert data-testid="settings-providers-editor-auth-status" variant="info" role="status">
          <AlertDescription className="flex flex-col gap-1 text-form-hint">
            <span>
              {m.settings_providers_sign_in_status({}, { locale })}
              {statusLabel}
            </span>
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
          description={m.settings_providers_command_compozyos_runs_to_check_whether_youre_signed(
            {},
            { locale }
          )}
          label={
            <>
              {m.settings_providers_status_command({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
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
            description={m.settings_providers_leave_empty_to_use_the_built_in_default(
              {},
              { locale }
            )}
            help={m.settings_providers_use_a_sign_in_method_advertised_by_the({}, { locale })}
            helpLabel={m.settings_providers_about_sign_in_method({}, { locale })}
            label={
              <>
                {m.settings_providers_sign_in_method({}, { locale })}
                <Eyebrow className="ms-1.5 text-subtle">
                  {m.settings_providers_optional({}, { locale })}
                </Eyebrow>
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
        help={m.settings_providers_only_the_app_name_and_whether_its_installed({}, { locale })}
        label={m.settings_providers_sign_in_app({}, { locale })}
      />
    </>
  );
}
