import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import {
  Button,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  FormSection,
  Input,
  KindIcon,
  Pill,
  RadioCardGroup,
} from "@compozy/ui";
import { ClipboardPaste, Globe, KeyRound, Plug, Terminal } from "@compozy/ui/icons";

import type { MCPDraft, MCPDraftErrors, MCPTransport } from "../lib/mcp-editor-model";
import {
  applyParsedServer,
  applySourceLine,
  mcpSourceLine,
  parseMCPServersJSON,
  suggestMCPName,
} from "../lib/mcp-editor-paste";

import { MCPEditorJSONPaste } from "./mcp-editor-json-paste";

/** Required fields whose errors wait until the operator has touched them. */
export type MCPRequiredField = "name" | "command" | "url";

export interface MCPEditorConnectionSectionProps {
  draft: MCPDraft;
  errors: MCPDraftErrors;
  isCreate: boolean;
  /** The transport the person picked; `null` lets the source line decide. */
  picked: MCPTransport | null;
  /** The name follows the source until the person types one. */
  autoName: boolean;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
  /** A card click: picks the transport and replaces the launch fields. */
  onPick: (transport: MCPTransport) => void;
  /** Pasted JSON already set the draft's transport; record it as picked. */
  onAdopt: (transport: MCPTransport) => void;
  /**
   * While the JSON view is open and its JSON supplies no picked server, a draft filled before it
   * opened must not be saved; `false` blocks Save, `true` clears the block.
   */
  onPasteSettled: (settled: boolean) => void;
  onTouch: (field: MCPRequiredField) => void;
}

function hasSource(draft: MCPDraft): boolean {
  return mcpSourceLine(draft).trim() !== "";
}

/**
 * "How it connects": Remote server or Local program, then one source field. Until a card is
 * picked the field takes either a URL or a command and the line decides; "Paste JSON instead"
 * reads the `mcpServers` block from a server's docs. Switching transport replaces the launch
 * configuration — `toRequest` omits the other branch's fields entirely.
 */
export function MCPEditorConnectionSection({
  draft,
  errors,
  isCreate,
  picked,
  autoName,
  onChange,
  onPick,
  onAdopt,
  onPasteSettled,
  onTouch,
}: MCPEditorConnectionSectionProps) {
  const locale = useLocale();

  const line = mcpSourceLine(draft);
  // The field keeps what was typed ("npx " mid-word); it follows the draft only when another
  // control (args, JSON paste, a transport switch) changes the launch fields.
  const [text, setText] = useState(line);
  const [syncedLine, setSyncedLine] = useState(line);
  if (line !== syncedLine) {
    setSyncedLine(line);
    if (mcpSourceLine(applySourceLine(draft, text, draft.transport)) !== line) setText(line);
  }
  // The JSON being pasted, or `null` while the one-line source field shows.
  const [pasting, setPasting] = useState<string | null>(null);

  const shown: MCPTransport | null = picked ?? (hasSource(draft) ? draft.transport : null);
  const isRemote = draft.transport === "http";
  const field: MCPRequiredField = isRemote ? "url" : "command";
  const error = isRemote ? errors.url : errors.command;

  const writeLine = (next: string) => {
    setText(next);
    onTouch(field);
    onChange(current => {
      const applied = applySourceLine(current, next, picked);
      return autoName ? { ...applied, name: suggestMCPName(applied) } : applied;
    });
  };

  // Pasted JSON opens the JSON view; a single server fills the draft right away.
  const pasteJSON = (pasted: string) => {
    const parsed = parseMCPServersJSON(pasted);
    const only = parsed.ok && parsed.servers.length === 1 ? parsed.servers[0] : null;
    if (only) {
      onAdopt(only.transport);
      onChange(current => applyParsedServer(current, only, !autoName));
    }
    onPasteSettled(only !== null);
    setPasting(pasted);
  };
  // Leaving the JSON view keeps whatever the draft holds, the earlier server included.
  const showSource = () => {
    onPasteSettled(true);
    setPasting(null);
  };

  return (
    <FormSection
      data-testid="settings-mcp-editor-connection"
      icon={Plug}
      title={m.settings_mcp_how_it_connects({}, { locale })}
    >
      <MCPTransportPicker onPick={onPick} shown={shown} />

      {pasting !== null ? (
        <MCPEditorJSONPaste
          autoName={autoName}
          initialText={pasting}
          onAdopt={onAdopt}
          onChange={onChange}
          onDone={showSource}
          onSelect={onPasteSettled}
        />
      ) : (
        <MCPEditorSourceField
          error={error}
          isCreate={isCreate}
          isRemote={isRemote}
          onBlur={() => onTouch(field)}
          onLine={writeLine}
          onPasteJSON={pasteJSON}
          onStartPaste={() => {
            onPasteSettled(false);
            setPasting("");
          }}
          remoteError={errors.remoteFields}
          shown={shown}
          text={text}
        />
      )}

      {hasSource(draft) ? <MCPServerPreview draft={draft} /> : null}
    </FormSection>
  );
}

function MCPTransportPicker({
  shown,
  onPick,
}: {
  shown: MCPTransport | null;
  onPick: (transport: MCPTransport) => void;
}) {
  const locale = useLocale();

  return (
    <RadioCardGroup
      aria-label={m.settings_mcp_how_it_connects({}, { locale })}
      className="grid-cols-1 @sm/editor:grid-cols-2"
      data-testid="settings-mcp-servers-editor-transport"
      iconWellSize="lg"
      onValueChange={value => onPick(value)}
      options={[
        {
          value: "http",
          icon: Globe,
          title: m.settings_mcp_remote_server({}, { locale }),
          "data-testid": "settings-mcp-servers-editor-transport-remote",
        },
        {
          value: "stdio",
          icon: Terminal,
          title: m.settings_mcp_local_program({}, { locale }),
          "data-testid": "settings-mcp-servers-editor-transport-stdio",
        },
      ]}
      value={shown}
    />
  );
}

function sourceLabel(shown: MCPTransport | null, locale: Locale): string {
  if (shown === null) return m.settings_mcp_url_or_command({}, { locale });
  return shown === "http"
    ? m.settings_mcp_server_url({}, { locale })
    : m.settings_mcp_command({}, { locale });
}

function sourcePlaceholder(shown: MCPTransport | null, locale: Locale): string {
  if (shown === null) return m.settings_mcp_command_or_url_example({}, { locale });
  return shown === "http" ? "https://…" : "npx …";
}

interface MCPEditorSourceFieldProps {
  shown: MCPTransport | null;
  isRemote: boolean;
  isCreate: boolean;
  text: string;
  error: string | undefined;
  remoteError: string | undefined;
  onLine: (next: string) => void;
  onBlur: () => void;
  onStartPaste: () => void;
  onPasteJSON: (pasted: string) => void;
}

/** The one-line source field: a URL or a command, with "Paste JSON instead" while creating. */
function MCPEditorSourceField({
  shown,
  isRemote,
  isCreate,
  text,
  error,
  remoteError,
  onLine,
  onBlur,
  onStartPaste,
  onPasteJSON,
}: MCPEditorSourceFieldProps) {
  const locale = useLocale();

  return (
    <Field data-invalid={error ? "true" : undefined}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <FieldLabel htmlFor="mcp-editor-source">{sourceLabel(shown, locale)}</FieldLabel>
        {isCreate ? (
          <Button
            className="h-auto px-0"
            data-testid="settings-mcp-servers-editor-paste-json"
            onClick={onStartPaste}
            size="xs"
            type="button"
            variant="link"
          >
            <ClipboardPaste data-icon="inline-start" />
            {m.settings_mcp_paste_json_instead({}, { locale })}
          </Button>
        ) : null}
      </div>
      <Input
        aria-invalid={error ? true : undefined}
        className="font-mono"
        data-testid={
          isRemote
            ? "settings-mcp-servers-editor-url-input"
            : "settings-mcp-servers-editor-command-input"
        }
        id="mcp-editor-source"
        onBlur={onBlur}
        onChange={event => onLine(event.target.value)}
        onPaste={event => {
          const pasted = event.clipboardData.getData("text").trim();
          if (isCreate && pasted.startsWith("{")) {
            event.preventDefault();
            onPasteJSON(pasted);
          }
        }}
        placeholder={sourcePlaceholder(shown, locale)}
        value={text}
      />
      {error ? <FieldError>{error}</FieldError> : null}
      {remoteError ? (
        <FieldError data-testid="settings-mcp-editor-remote-error">{remoteError}</FieldError>
      ) : null}
      {shown === null ? (
        <FieldDescription>
          {m.settings_mcp_copy_it_from_the_servers_docs_or_readme({}, { locale })}
        </FieldDescription>
      ) : null}
    </Field>
  );
}

/** What is about to be added, as the list will show it. */
function MCPServerPreview({ draft }: { draft: MCPDraft }) {
  const locale = useLocale();

  const remote = draft.transport === "http";
  const keys = draft.secretEnv.filter(entry => entry.key.trim()).length;
  return (
    <div
      className="flex items-start gap-3 rounded-lg bg-sunken p-3 shadow-hairline-inset"
      data-testid="settings-mcp-servers-editor-preview"
    >
      <KindIcon aria-hidden="true" icon={remote ? Globe : Terminal} size="sm" tone="well" />
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex min-w-0 flex-col">
          <span className="wrap-anywhere text-small-body font-medium text-fg-strong">
            {draft.name.trim() || m.settings_mcp_unnamed_server({}, { locale })}
          </span>
          <span className="wrap-anywhere font-mono text-mono-id text-subtle">
            {mcpSourceLine(draft)}
          </span>
        </div>
        <div className="flex flex-wrap gap-1">
          {remote ? (
            <Pill size="xs" tone="neutral">
              <KeyRound aria-hidden="true" className="size-3 text-faint" />
              {m.settings_mcp_sign_in_after_adding_if_it_asks({}, { locale })}
            </Pill>
          ) : keys > 0 ? (
            <Pill size="xs" tone="neutral">
              <KeyRound aria-hidden="true" className="size-3 text-faint" />
              {keys === 1
                ? m.settings_mcp_needs_1_key({}, { locale })
                : m.settings_mcp_needs_keys_keys({ keys }, { locale })}
            </Pill>
          ) : null}
          <Pill size="xs" tone="neutral">
            <Plug aria-hidden="true" className="size-3 text-faint" />
            {m.settings_mcp_tools_appear_once_it_connects({}, { locale })}
          </Pill>
        </div>
      </div>
    </div>
  );
}
