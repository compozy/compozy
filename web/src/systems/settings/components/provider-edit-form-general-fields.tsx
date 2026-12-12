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
  const isCreate = mode === "create";

  return (
    <FormSection data-testid="settings-providers-editor-basics" title="Provider basics">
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
                placeholder="e.g. claude"
                value={draft.name}
              />
            }
            data-testid="settings-providers-editor-name"
            description="Use a lowercase identifier."
            help="Agent definitions and CLI flags refer to this provider by name."
            helpLabel="About provider name"
            label={
              <>
                Name
                <RequiredMark />
              </>
            }
          />
        ) : (
          <ImmutableIdentity
            data-testid="settings-providers-editor-identity"
            hint="To use another name, create a new provider."
            rows={[{ label: "Provider", mono: true, value: draft.name }]}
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
              Display name
              <Eyebrow className="ms-1.5 text-subtle">optional</Eyebrow>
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
            ? "CompozyOS runs this command to start the provider."
            : "CompozyOS runs this command at launch. Leave empty to use the default."
        }
        label={
          <>
            Command
            {isCreate ? <RequiredMark /> : null}
          </>
        }
      />
    </FormSection>
  );
}
