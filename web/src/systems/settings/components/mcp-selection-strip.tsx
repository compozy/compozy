import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  MetadataList,
  MetadataListRow,
} from "@compozy/ui";
import { Pencil, Trash2 } from "@compozy/ui/icons";

import { composeMCPRowStatus } from "../lib/mcp-status-view-model";
import type { SettingsMCPServerEntry } from "../types";

import {
  mcpAllocatedRuntimeName,
  mcpOwnerExtensionName,
  mcpServerProvenanceLine,
  mcpServerRowTestId,
  mcpTransportLabel,
} from "./mcp-server-labels";
import { MCPStatusCell } from "./mcp-status-cell";

export interface MCPSelectionStripProps {
  /** The selected definition — full identity, so a same-name row never stands in for it. */
  server: SettingsMCPServerEntry;
  onEdit: (entry: SettingsMCPServerEntry) => void;
  /** Present for manual definitions only; extension-provided servers leave through the extension. */
  onRemove?: (entry: SettingsMCPServerEntry) => void;
  /** Clears the selection when the page model can drop it. */
  onClear?: () => void;
}

/**
 * Selection surface for the row a name click chose: where it comes from, how it runs, the
 * per-signal status breakdown the row's single status summarizes, and the actions that act on
 * exactly that definition. Delete is offered for manual definitions only; an extension-provided
 * server is removed by removing the extension.
 */
export function MCPSelectionStrip({ server, onEdit, onRemove, onClear }: MCPSelectionStripProps) {
  const locale = useLocale();

  const extension = mcpOwnerExtensionName(server.owner);
  const runtimeName = mcpAllocatedRuntimeName(server);
  const status = composeMCPRowStatus(server, locale);
  const rowTestId = mcpServerRowTestId(server);
  const endpoint =
    server.transport === "stdio"
      ? [server.command, ...(server.args ?? [])].filter(Boolean).join(" ")
      : server.url;
  return (
    <Alert data-testid="settings-page-mcp-selection" role="region" aria-label={server.name}>
      <AlertTitle>
        <span className="font-mono wrap-anywhere">{server.name}</span>
        {extension ? (
          <span className="ms-1.5 font-normal text-muted-foreground">
            {m.settings_mcp_from({}, { locale })}
            {extension}
          </span>
        ) : null}
      </AlertTitle>
      <AlertDescription className="flex min-w-0 flex-col gap-3 wrap-anywhere">
        <span data-testid="settings-page-mcp-selection-provenance">
          {mcpServerProvenanceLine(server, locale)}
          {runtimeName
            ? m.settings_mcp_agents_see_it_as_runtime_name(
                { runtime_name: runtimeName },
                { locale }
              )
            : null}
          {extension ? m.settings_mcp_your_edits_are_saved_on_top_of_the({}, { locale }) : null}
        </span>
        <MetadataList>
          <MetadataListRow label={mcpTransportLabel(server.transport, locale)}>
            <span
              className="block font-mono wrap-anywhere text-mono-id text-muted-foreground"
              data-testid={`${rowTestId}-endpoint`}
            >
              {endpoint || "-"}
            </span>
          </MetadataListRow>
          {runtimeName ? (
            <MetadataListRow label={m.settings_mcp_agents_see({}, { locale })}>
              <span
                className="font-mono text-mono-id text-muted-foreground"
                data-testid={`${rowTestId}-runtime-name`}
              >
                {runtimeName}
              </span>
            </MetadataListRow>
          ) : null}
          <MetadataListRow label={m.settings_mcp_setup({}, { locale })}>
            <MCPStatusCell cell={status.config} testId={`${rowTestId}-config`} />
          </MetadataListRow>
          <MetadataListRow label={m.settings_mcp_sign_in({}, { locale })}>
            <MCPStatusCell cell={status.auth} testId={`${rowTestId}-auth`} />
          </MetadataListRow>
          <MetadataListRow label={m.settings_mcp_connection({}, { locale })}>
            <MCPStatusCell cell={status.runtime} testId={`${rowTestId}-runtime`} />
          </MetadataListRow>
          <MetadataListRow label={m.settings_mcp_tools({}, { locale })}>
            <MCPStatusCell cell={status.probe} testId={`${rowTestId}-probe`} />
          </MetadataListRow>
        </MetadataList>
      </AlertDescription>
      <AlertActions>
        <Button
          data-testid="settings-page-mcp-selection-edit"
          onClick={() => onEdit(server)}
          size="sm"
          type="button"
          variant="ghost"
        >
          <Pencil aria-hidden="true" />
          {m.settings_mcp_edit({}, { locale })}
        </Button>
        {onRemove ? (
          <Button
            className="text-destructive"
            data-testid="settings-page-mcp-selection-delete"
            onClick={() => onRemove(server)}
            size="sm"
            type="button"
            variant="ghost"
          >
            <Trash2 aria-hidden="true" />
            {m.settings_mcp_delete({}, { locale })}
          </Button>
        ) : null}
        {onClear ? (
          <Button
            data-testid="settings-page-mcp-selection-clear"
            onClick={onClear}
            size="sm"
            type="button"
            variant="ghost"
          >
            {m.settings_mcp_clear({}, { locale })}
          </Button>
        ) : null}
      </AlertActions>
    </Alert>
  );
}
