import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import {
  Button,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  RadioCardGroup,
  Textarea,
} from "@compozy/ui";
import { FileText, Globe, Terminal } from "@compozy/ui/icons";

import type { MCPDraft, MCPTransport } from "../lib/mcp-editor-model";
import {
  applyParsedServer,
  clearPastedServer,
  parseMCPServersJSON,
  type MCPJSONParseResult,
  type ParsedMCPServer,
} from "../lib/mcp-editor-paste";

export interface MCPEditorJSONPasteProps {
  /** JSON already pasted into the source field, applied before this view opened. */
  initialText: string;
  autoName: boolean;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
  /** Records the pasted server's transport as the picked one, without touching the draft. */
  onAdopt: (transport: MCPTransport) => void;
  /** Whether the JSON on screen now supplies the server the draft holds. */
  onSelect: (selected: boolean) => void;
  onDone: () => void;
}

/** Fill the draft from one pasted server; the caller's single draft update for this event. */
function adoptPastedServer(
  server: ParsedMCPServer,
  autoName: boolean,
  onChange: MCPEditorJSONPasteProps["onChange"],
  onAdopt: MCPEditorJSONPasteProps["onAdopt"]
) {
  onAdopt(server.transport);
  onChange(current => applyParsedServer(current, server, !autoName));
}

/**
 * Parse pasted JSON and fill the draft when it holds exactly one server. Otherwise a server an
 * earlier paste filled in is taken back out, so the form never shows a pick the JSON no longer
 * holds. Returns whether the draft now holds a pasted server.
 */
function adoptPastedJSON(
  text: string,
  autoName: boolean,
  filled: boolean,
  onChange: MCPEditorJSONPasteProps["onChange"],
  onAdopt: MCPEditorJSONPasteProps["onAdopt"]
): boolean {
  const result: MCPJSONParseResult | null = text.trim() ? parseMCPServersJSON(text) : null;
  if (result?.ok && result.servers.length === 1) {
    adoptPastedServer(result.servers[0]!, autoName, onChange, onAdopt);
    return true;
  }
  if (filled) onChange(current => clearPastedServer(current, !autoName));
  return false;
}

function feedback(
  result: MCPJSONParseResult | null,
  chosen: ParsedMCPServer | null,
  locale: Locale = getLocale()
): string {
  if (!result)
    return m.settings_mcp_paste_the_mcpservers_block_from_the_servers_docs({}, { locale });
  if (!result.ok) return "";
  const count = result.servers.length;
  const ignored = chosen?.ignored.includes("headers")
    ? m.settings_mcp_its_headers_werent_copied({}, { locale })
    : "";
  if (count === 1)
    return m.settings_mcp_found_1_server_in_the_json_and_filled({ ignored }, { locale });
  if (!chosen) return m.settings_mcp_found_count_servers_pick_the_one_to_add({ count }, { locale });
  return m.settings_mcp_found_count_servers_and_filled_in_name_ignored(
    {
      count,
      name: chosen.name,
      ignored,
    },
    { locale }
  );
}

function parseError(
  result: MCPJSONParseResult | null,
  locale: Locale = getLocale()
): string | null {
  if (!result || result.ok) return null;
  return result.reason === "invalid-json"
    ? m.settings_mcp_this_isnt_valid_json_yet({}, { locale })
    : m.settings_mcp_no_mcp_servers_in_this_json({}, { locale });
}

interface MCPEditorJSONServerPickerProps {
  servers: ParsedMCPServer[];
  chosenIndex: number | null;
  onPick: (index: number, server: ParsedMCPServer) => void;
}

function MCPEditorJSONServerPicker({
  servers,
  chosenIndex,
  onPick,
}: MCPEditorJSONServerPickerProps) {
  const locale = useLocale();

  return (
    <RadioCardGroup
      aria-label={m.settings_mcp_server_to_add({}, { locale })}
      className="grid-cols-1 @sm/editor:grid-cols-2"
      data-testid="settings-mcp-servers-editor-json-servers"
      onValueChange={value => {
        const index = Number(value);
        const server = servers[index];
        if (server) onPick(index, server);
      }}
      options={servers.map((server, index) => ({
        value: String(index),
        icon: server.transport === "http" ? Globe : Terminal,
        title: server.name || m.settings_mcp_server_value({ value: String(index + 1) }, { locale }),
        titleClassName: "min-w-0 flex-1 wrap-anywhere whitespace-normal font-mono",
      }))}
      value={chosenIndex === null ? null : String(chosenIndex)}
    />
  );
}

function openingPasteFilled(initialText: string): boolean {
  const opening = initialText.trim() ? parseMCPServersJSON(initialText) : null;
  return Boolean(opening?.ok && opening.servers.length === 1);
}

/**
 * "Config from the docs": accepts the `mcpServers` JSON people copy from a server's README. One
 * server fills the form at once; several let the person pick which one this dialog adds.
 */
export function MCPEditorJSONPaste({
  initialText,
  autoName,
  onChange,
  onAdopt,
  onSelect,
  onDone,
}: MCPEditorJSONPasteProps) {
  const locale = useLocale();

  const [text, setText] = useState(initialText);
  const result = text.trim() ? parseMCPServersJSON(text) : null;
  const servers = result?.ok ? result.servers : [];
  const [chosenIndex, setChosenIndex] = useState<number | null>(null);
  // Whether the draft holds a server from this JSON; `null` until an edit, when the opening paste
  // (applied already) decides. Read only by handlers, so it lives in a ref rather than render state.
  const filled = useRef<boolean | null>(null);
  const chosen = servers.length === 1 ? servers[0]! : (servers[chosenIndex ?? -1] ?? null);
  const error = parseError(result, locale);

  return (
    <div className="flex flex-col gap-4" data-testid="settings-mcp-servers-editor-json">
      <Field data-invalid={error ? "true" : undefined}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <FieldLabel htmlFor="mcp-editor-json">
            {m.settings_mcp_config_from_the_docs({}, { locale })}
          </FieldLabel>
          <Button
            className="h-auto px-0"
            data-testid="settings-mcp-servers-editor-paste-json-cancel"
            onClick={onDone}
            size="xs"
            type="button"
            variant="link"
          >
            {m.settings_mcp_type_a_url_or_command_instead({}, { locale })}
          </Button>
        </div>
        <Textarea
          aria-invalid={error ? true : undefined}
          className="min-h-0 resize-none"
          data-testid="settings-mcp-servers-editor-json-input"
          id="mcp-editor-json"
          onChange={event => {
            const next = event.target.value;
            setText(next);
            setChosenIndex(null);
            filled.current = adoptPastedJSON(
              next,
              autoName,
              filled.current ?? openingPasteFilled(initialText),
              onChange,
              onAdopt
            );
            onSelect(filled.current);
          }}
          placeholder={'{\n  "mcpServers": { … }\n}'}
          rows={8}
          spellCheck={false}
          value={text}
          variant="mono"
        />
        {error ? (
          <FieldError>{error}</FieldError>
        ) : (
          <FieldDescription
            className="flex items-center gap-1.5"
            data-testid="settings-mcp-servers-editor-json-feedback"
          >
            {result ? <FileText aria-hidden="true" className="size-3.5 shrink-0" /> : null}
            {feedback(result, chosen, locale)}
          </FieldDescription>
        )}
      </Field>
      {servers.length > 1 ? (
        <MCPEditorJSONServerPicker
          chosenIndex={chosenIndex}
          onPick={(index, server) => {
            setChosenIndex(index);
            filled.current = true;
            adoptPastedServer(server, autoName, onChange, onAdopt);
            onSelect(true);
          }}
          servers={servers}
        />
      ) : null}
    </div>
  );
}
