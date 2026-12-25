import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Button, MetadataList, MetadataListRow } from "@compozy/ui";
import { Pencil, Trash2 } from "@compozy/ui/icons";

import { composeMCPRowStatus } from "../lib/mcp-status-view-model";
import type { SettingsMCPServerEntry } from "../types";

import {
  isExtensionOwnedMCPServer,
  mcpAllocatedRuntimeName,
  mcpServerRowTestId,
  mcpTransportLabel,
} from "./mcp-server-labels";
import { MCPStatusCell } from "./mcp-status-cell";

export interface MCPServerDetailProps {
  /** The selected definition: full identity, so a same-name row never stands in for it. */
  server: SettingsMCPServerEntry;
  onEdit: (entry: SettingsMCPServerEntry) => void;
  /** Present for manual definitions only; extension-provided servers leave through the extension. */
  onRemove?: (entry: SettingsMCPServerEntry) => void;
}

/**
 * What a server row opens below itself: how the server runs, the signals that the one status of
 * the row summarizes, and the actions on exactly that definition. The row keeps the name, the
 * source and the status, so the detail does not repeat them.
 */
export function MCPServerDetail({ server, onEdit, onRemove }: MCPServerDetailProps) {
  const locale = useLocale();

  const runtimeName = mcpAllocatedRuntimeName(server);
  const status = composeMCPRowStatus(server, locale);
  const rowTestId = mcpServerRowTestId(server);
  const endpoint =
    server.transport === "stdio"
      ? [server.command, ...(server.args ?? [])].filter(Boolean).join(" ")
      : server.url;
  return (
    <section
      aria-label={server.name}
      className="flex min-w-0 flex-col gap-3"
      data-testid="settings-page-mcp-selection"
    >
      <MetadataList>
        <MetadataListRow label={mcpTransportLabel(server.transport, locale)}>
          <span
            className="block font-mono wrap-anywhere text-mono-id"
            data-testid={`${rowTestId}-endpoint`}
          >
            {endpoint || "-"}
          </span>
        </MetadataListRow>
        {runtimeName ? (
          <MetadataListRow label={m.settings_mcp_agents_see({}, { locale })}>
            <span className="font-mono text-mono-id" data-testid={`${rowTestId}-runtime-name`}>
              {runtimeName}
            </span>
          </MetadataListRow>
        ) : null}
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
      <div className="flex min-w-0 flex-wrap items-center justify-end gap-x-3 gap-y-2">
        {isExtensionOwnedMCPServer(server) ? (
          <p
            className="min-w-0 grow basis-72 text-form-hint text-pretty text-subtle"
            data-testid="settings-page-mcp-selection-provenance"
          >
            {m.settings_mcp_your_edits_are_saved_on_top_of_the({}, { locale })}
          </p>
        ) : null}
        <div className="flex shrink-0 items-center gap-1.5">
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
        </div>
      </div>
    </section>
  );
}
