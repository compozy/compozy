import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, Puzzle, RotateCcw } from "@compozy/ui/icons";
import { useId } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  dialogShellClass,
  Disclosure,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  FormSection,
  Input,
  MetadataList,
  MetadataListRow,
} from "@compozy/ui";

import type { MCPOverrideDraft, MCPOverrideErrors } from "../lib/mcp-override-model";
import type { SettingsMCPServerEntry } from "../types";

import { MCPOverridePairsEditor } from "./mcp-override-pairs-editor";
import { formatCommandLine } from "../lib/mcp-editor-paste";
import { isOAuthCapable } from "../lib/mcp-status-view-model";
import { mcpAddedByWords, mcpEntryScopeWords, mcpOwnerExtensionName } from "./mcp-server-labels";

export interface MCPOverrideEditorProps {
  open: boolean;
  /** The extension-provided definition being overridden; never a manual server. */
  entry: SettingsMCPServerEntry;
  /** Full definition identity (owner · name · scope), stable across same-name rows. */
  identity: string;
  draft: MCPOverrideDraft;
  errors: MCPOverrideErrors;
  isValid: boolean;
  isSaving: boolean;
  saveError: string | null;
  onChange: (draft: MCPOverrideDraft) => void;
  onClose: () => void;
  onSave: () => void;
  /** Removes the stored override; the extension and its package stay untouched. */
  onReset: () => void;
}

/**
 * "Set up <server>" for an extension-provided MCP server. The package declaration — name, owner,
 * runtime name, command or URL, auth — is read-only and sits under "Technical details"; the
 * dialog edits only the override record the daemon applies on top of it: settings for a local
 * program, headers and an optional address for a remote one. A blank address inherits the
 * manifest. Reset deletes the override, never the extension.
 */
export function MCPOverrideEditor({
  open,
  entry,
  identity,
  draft,
  errors,
  isValid,
  isSaving,
  saveError,
  onChange,
  onClose,
  onSave,
  onReset,
}: MCPOverrideEditorProps) {
  const locale = useLocale();

  if (!open) return null;
  const hasStoredOverride = Boolean(
    entry.override &&
    (Object.keys(entry.override.env ?? {}).length > 0 ||
      Object.keys(entry.override.headers ?? {}).length > 0 ||
      entry.override.url?.trim())
  );
  const extension = mcpOwnerExtensionName(entry.owner) ?? entry.owner ?? "";
  // The runtime reports when the server can't start as declared; nothing else claims "missing".
  const needsSetup = entry.runtime_status?.configured === false;

  return (
    <Dialog
      open={open}
      onOpenChange={next => {
        if (!next) onClose();
      }}
    >
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-identity={identity}
        data-testid="settings-mcp-override-editor"
        data-transport={entry.transport}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={
            needsSetup
              ? m.settings_mcp_the_extension_extension_added_this_server_it_needs(
                  { extension },
                  { locale }
                )
              : m.settings_mcp_the_extension_extension_added_this_server_what_you(
                  { extension },
                  { locale }
                )
          }
          icon={Puzzle}
          onClose={isSaving ? undefined : onClose}
          title={
            <span data-testid="settings-mcp-override-editor-title">
              {m.settings_mcp_set_up({}, { locale })}
              {entry.name}
            </span>
          }
        />

        <EntityDialogBody className="flex flex-col" data-testid="settings-mcp-override-editor-body">
          <MCPOverrideFields
            draft={draft}
            entry={entry}
            errors={errors}
            isSaving={isSaving}
            needsSetup={needsSetup}
            onChange={onChange}
          />
          <MCPTechnicalDetails entry={entry} />
          {saveError ? (
            <Alert
              className="mt-6"
              data-testid="settings-mcp-override-editor-error"
              role="alert"
              variant="destructive"
            >
              <AlertDescription>{saveError}</AlertDescription>
            </Alert>
          ) : null}
        </EntityDialogBody>

        <EntityDialogFooter
          cancelDisabled={isSaving}
          cancelTestId="settings-mcp-override-editor-cancel"
          isSaving={isSaving}
          leading={
            hasStoredOverride ? (
              <Button
                className="-ms-2"
                data-testid="settings-mcp-override-editor-reset"
                disabled={isSaving}
                onClick={onReset}
                size="sm"
                type="button"
                variant="ghost"
              >
                <RotateCcw data-icon="inline-start" />
                {m.settings_mcp_reset_to_extension_defaults({}, { locale })}
              </Button>
            ) : undefined
          }
          leadingTestId="settings-mcp-override-editor-leading"
          onCancel={onClose}
          onPrimary={onSave}
          primaryDisabled={!isValid || isSaving}
          primaryLabel={
            isSaving ? m.settings_mcp_saving({}, { locale }) : m.settings_mcp_save({}, { locale })
          }
          primaryTestId="settings-mcp-override-editor-save"
        />
      </DialogContent>
    </Dialog>
  );
}

/** "What it needs": the override values, the only part of the server this dialog writes. */
function MCPOverrideFields({
  entry,
  draft,
  errors,
  isSaving,
  needsSetup,
  onChange,
}: Pick<MCPOverrideEditorProps, "entry" | "draft" | "errors" | "isSaving" | "onChange"> & {
  needsSetup: boolean;
}) {
  const locale = useLocale();

  const urlId = useId();
  const isRemote = entry.transport !== "stdio";
  return (
    <FormSection
      data-testid="settings-mcp-override-editor-fields"
      description={
        isRemote
          ? m.settings_mcp_headers_go_with_every_request_secrets_dont_belong({}, { locale })
          : m.settings_mcp_settings_are_added_to_the_program_the_extension({}, { locale })
      }
      icon={KeyRound}
      rightLabel={needsSetup ? m.settings_mcp_not_set_up_yet({}, { locale }) : undefined}
      title={m.settings_mcp_what_it_needs({}, { locale })}
    >
      {isRemote ? (
        <>
          <Field data-invalid={errors.url ? "true" : undefined}>
            <FieldLabel htmlFor={urlId}>{m.settings_mcp_address({}, { locale })}</FieldLabel>
            <Input
              aria-describedby={errors.url ? `${urlId}-error` : `${urlId}-description`}
              aria-invalid={errors.url ? true : undefined}
              className="font-mono"
              data-testid="settings-mcp-override-editor-url"
              disabled={isSaving}
              id={urlId}
              onChange={event => onChange({ ...draft, url: event.target.value })}
              placeholder={entry.url ?? "https://"}
              value={draft.url}
            />
            {errors.url ? (
              <FieldError id={`${urlId}-error`}>{errors.url}</FieldError>
            ) : (
              <FieldDescription id={`${urlId}-description`}>
                {m.settings_mcp_leave_it_blank_to_use_the_extensions_address({}, { locale })}
              </FieldDescription>
            )}
          </Field>
          <MCPOverridePairsEditor
            addLabel={m.settings_mcp_add_header({}, { locale })}
            disabled={isSaving}
            errors={errors.headers}
            field="headers"
            keyPlaceholder={m.settings_mcp_header({}, { locale })}
            label={m.settings_mcp_headers({}, { locale })}
            pairs={draft.headers}
            onChange={headers => onChange({ ...draft, headers })}
          />
        </>
      ) : (
        <MCPOverridePairsEditor
          addLabel={m.settings_mcp_add_setting({}, { locale })}
          disabled={isSaving}
          errors={errors.env}
          field="env"
          keyPlaceholder={m.settings_mcp_env_key_placeholder({}, { locale })}
          label={m.settings_mcp_settings({}, { locale })}
          pairs={draft.env}
          onChange={env => onChange({ ...draft, env })}
        />
      )}
    </FormSection>
  );
}

const CODE_VALUE = { className: "truncate font-mono" };

/** The package declaration, read-only: where it runs, how agents call it, which version. */
function MCPTechnicalDetails({ entry }: { entry: SettingsMCPServerEntry }) {
  const locale = useLocale();

  const address =
    entry.transport === "stdio"
      ? formatCommandLine(entry.command ?? "", entry.args ?? [])
      : (entry.url ?? "");
  const version =
    entry.catalog_entry && entry.catalog_version
      ? `${entry.catalog_entry}@${entry.catalog_version}`
      : entry.catalog_version;
  return (
    <Disclosure
      className="mt-6"
      label={m.settings_mcp_technical_details({}, { locale })}
      variant="framed"
    >
      <MetadataList className="p-4" data-testid="settings-mcp-override-editor-identity">
        <MetadataListRow
          label={
            entry.transport === "stdio"
              ? m.settings_mcp_command({}, { locale })
              : m.settings_mcp_address({}, { locale })
          }
          valueProps={CODE_VALUE}
        >
          {address || "—"}
        </MetadataListRow>
        <MetadataListRow
          label={m.settings_mcp_agents_call_it({}, { locale })}
          valueProps={CODE_VALUE}
        >
          {`mcp__${entry.runtime_name?.trim() || entry.name}__*`}
        </MetadataListRow>
        <MetadataListRow label={m.settings_mcp_added_by({}, { locale })}>
          {mcpAddedByWords(entry.owner, locale)}
        </MetadataListRow>
        <MetadataListRow label={m.settings_mcp_used_in({}, { locale })}>
          {mcpEntryScopeWords(entry, locale)}
        </MetadataListRow>
        <MetadataListRow label={m.settings_mcp_sign_in({}, { locale })}>
          {entry.auth
            ? m.settings_mcp_oauth_from_the_extension({}, { locale })
            : isOAuthCapable(entry)
              ? m.settings_mcp_oauth_discovered_from_the_server({}, { locale })
              : m.settings_mcp_none({}, { locale })}
        </MetadataListRow>
        {version ? (
          <MetadataListRow label={m.settings_mcp_version({}, { locale })} valueProps={CODE_VALUE}>
            {version}
          </MetadataListRow>
        ) : null}
      </MetadataList>
    </Disclosure>
  );
}
