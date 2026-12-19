import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Eyebrow, FormSection, ImmutableIdentity, Input, RequiredMark } from "@compozy/ui";

import type { ProviderDraft } from "../types";
import type { ProviderDraftChange } from "./provider-edit-form";
import { ModalSettingsFieldRow } from "./settings-field-row";

interface ProviderGeneralFieldsProps {
  mode: "create" | "edit";
  draft: ProviderDraft;
  onChange: ProviderDraftChange;
}

/**
 * Provider basics — name, display name, and the launch command.
 *
 * On edit the name renders as `ImmutableIdentity`: `PutSettingsProvider` keys
 * the overlay by its path name, so renaming is a create, and a disabled input
 * is forbidden as a data display (`MODAL-STANDARD.md` § Component grammar).
 */
export function ProviderGeneralFields({ mode, draft, onChange }: ProviderGeneralFieldsProps) {
  const locale = useLocale();

  const isCreate = mode === "create";

  return (
    <FormSection
      data-testid="settings-providers-editor-basics"
      title={m.settings_providers_provider_basics({}, { locale })}
    >
      <div className={isCreate ? "grid gap-4 @lg/provider:grid-cols-2" : "grid gap-4"}>
        {isCreate ? (
          <ModalSettingsFieldRow
            control={
              <Input
                autoFocus
                aria-required="true"
                className="w-full font-mono"
                data-testid="settings-providers-editor-name-input"
                onChange={event => onChange(current => ({ ...current, name: event.target.value }))}
                placeholder={m.settings_providers_e_g_claude({}, { locale })}
                value={draft.name}
              />
            }
            data-testid="settings-providers-editor-name"
            description={m.settings_providers_use_a_lowercase_identifier({}, { locale })}
            help={m.settings_providers_agent_definitions_and_cli_flags_refer_to_this(
              {},
              { locale }
            )}
            helpLabel={m.settings_providers_about_provider_name({}, { locale })}
            label={
              <>
                {m.settings_providers_name({}, { locale })}
                <RequiredMark />
              </>
            }
          />
        ) : (
          <ImmutableIdentity
            data-testid="settings-providers-editor-identity"
            hint={m.settings_providers_to_use_another_name_create_a_new_provider({}, { locale })}
            rows={[
              {
                label: m.settings_providers_provider({}, { locale }),
                mono: true,
                value: draft.name,
              },
            ]}
          />
        )}

        <ModalSettingsFieldRow
          control={
            <Input
              className="w-full"
              data-testid="settings-providers-editor-display-name-input"
              onChange={event =>
                onChange(current => ({ ...current, display_name: event.target.value }))
              }
              placeholder="OpenRouter"
              value={draft.display_name}
            />
          }
          data-testid="settings-providers-editor-display-name"
          label={
            <>
              {m.settings_providers_display_name({}, { locale })}
              <Eyebrow className="ms-1.5 text-subtle">
                {m.settings_providers_optional({}, { locale })}
              </Eyebrow>
            </>
          }
        />
      </div>
      <ModalSettingsFieldRow
        control={
          <Input
            className="w-full font-mono"
            aria-required={isCreate}
            data-testid="settings-providers-editor-command-input"
            onChange={event =>
              onChange(current => ({
                ...current,
                command: event.target.value,
                command_dirty: true,
              }))
            }
            placeholder="npx @agentclientprotocol/claude-agent-acp@latest"
            value={draft.command}
          />
        }
        data-testid="settings-providers-editor-command"
        description={
          isCreate
            ? m.settings_providers_compozyos_runs_this_command_to_start_the_provider({}, { locale })
            : m.settings_providers_compozyos_runs_this_command_at_launch_leave_empty({}, { locale })
        }
        label={
          <>
            {m.settings_providers_command({}, { locale })}
            {isCreate ? <RequiredMark /> : null}
          </>
        }
      />
    </FormSection>
  );
}
