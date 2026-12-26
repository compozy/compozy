import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Plug } from "@compozy/ui/icons";

import { Button, Empty, ListingRow, Pill, Section, cn } from "@compozy/ui";

import type { AgentMCPServer, AgentPayload } from "../types";

export interface AgentMcpServersPanelProps {
  agent: AgentPayload;
  readOnly?: boolean;
  onAdd?: () => void;
  pendingNames?: string[];
  onRemoveSaved?: (name: string) => void;
  onRemovePending?: (name: string) => void;
  className?: string;
  /** When true, omit the section chrome (used inside Configuration tab Section). */
  bare?: boolean;
}

function envKeyNames(server: AgentMCPServer): string[] {
  return Object.keys(server.env ?? {});
}

function secretKeyNames(server: AgentMCPServer): string[] {
  return Object.keys(server.secret_env ?? {});
}

export function AgentMcpServersPanel({
  agent,
  className,
  bare = false,
  readOnly = true,
  onAdd,
  pendingNames = [],
  onRemovePending,
  onRemoveSaved,
}: AgentMcpServersPanelProps) {
  const locale = useLocale();

  const mcpServers = agent.mcp_servers ?? [];
  const pending = new Set(pendingNames);

  const list =
    mcpServers.length === 0 ? (
      <Empty
        icon={Plug}
        title={m.agent_no_mcp_servers({}, { locale })}
        description={m.agent_this_agent_does_not_declare_any_mcp_servers({}, { locale })}
        data-testid="agent-mcp-empty"
        fill={false}
        className="px-4 py-8"
      />
    ) : (
      <ul data-testid="agent-mcp-list">
        {mcpServers.map(server => {
          const transport = server.transport ?? "stdio";
          const commandOrUrl = server.url ?? server.command;
          const envKeys = envKeyNames(server);
          const secretKeys = [
            ...secretKeyNames(server),
            ...Object.keys(server.secret_headers ?? {}),
          ];
          return (
            <li key={server.name} className="border-b border-line-soft last:border-b-0">
              <ListingRow
                className="border-b-0"
                interactive={false}
                data-testid={`agent-mcp-row-${server.name}`}
              >
                <ListingRow.Icon>
                  <Plug className="size-4" />
                </ListingRow.Icon>
                <ListingRow.Main className="@max-md/listing-row:col-[2/-1]">
                  <ListingRow.Name mono>
                    <ListingRow.Title className="whitespace-normal wrap-anywhere">
                      {server.name}
                    </ListingRow.Title>
                  </ListingRow.Name>
                  {commandOrUrl ? (
                    <ListingRow.Description className="font-mono tracking-mono">
                      {commandOrUrl}
                    </ListingRow.Description>
                  ) : null}
                  {envKeys.length > 0 || secretKeys.length > 0 ? (
                    <ListingRow.Meta data-testid={`agent-mcp-keys-${server.name}`}>
                      {envKeys.map(key => (
                        <Pill
                          className="h-auto min-h-pill-sm max-w-full whitespace-normal rounded-md py-0.5 wrap-anywhere leading-tight"
                          key={`env:${key}`}
                          mono
                          size="sm"
                          tone="neutral"
                        >
                          {key}
                        </Pill>
                      ))}
                      {secretKeys.map(key => (
                        <Pill
                          className="h-auto min-h-pill-sm max-w-full whitespace-normal rounded-md py-0.5 wrap-anywhere leading-tight"
                          key={`secret:${key}`}
                          mono
                          size="sm"
                          tone="warning"
                        >
                          {key}
                        </Pill>
                      ))}
                    </ListingRow.Meta>
                  ) : null}
                </ListingRow.Main>
                <ListingRow.Trail className="empty:hidden @max-md/listing-row:col-span-full @max-md/listing-row:justify-end">
                  {!readOnly &&
                  !agent.package_owned &&
                  agent.can_remove_mcp_servers &&
                  !pending.has(server.name) &&
                  onRemoveSaved ? (
                    <Button
                      type="button"
                      variant={server.broken_reference ? "secondary" : "ghost"}
                      size="sm"
                      aria-label={m.agent_remove_saved_mcp({ name: server.name }, { locale })}
                      onClick={() => onRemoveSaved(server.name)}
                    >
                      {m.agent_remove({}, { locale })}
                    </Button>
                  ) : null}
                  {!readOnly && pending.has(server.name) && onRemovePending ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      aria-label={m.agent_remove_pending_name({ name: server.name }, { locale })}
                      onClick={() => onRemovePending(server.name)}
                    >
                      {m.agent_remove({}, { locale })}
                    </Button>
                  ) : null}
                  <Pill
                    mono
                    size="sm"
                    tone={server.broken_reference ? "warning" : "info"}
                    data-testid={`agent-mcp-transport-${server.name}`}
                  >
                    {server.broken_reference
                      ? m.agent_broken_reference({}, { locale })
                      : server.reference
                        ? m.agent_reference({}, { locale })
                        : transport}
                  </Pill>
                </ListingRow.Trail>
              </ListingRow>
            </li>
          );
        })}
      </ul>
    );

  const action =
    !readOnly && onAdd ? (
      <Button type="button" variant="secondary" size="sm" onClick={onAdd}>
        {m.agent_add_mcp_server({}, { locale })}
      </Button>
    ) : null;

  if (bare) {
    return (
      <div className={cn("min-w-0", className)} data-testid="agent-mcp-servers-panel">
        {action}
        {list}
      </div>
    );
  }

  return (
    <Section
      label={m.agent_mcp_servers({}, { locale })}
      className={cn("min-w-0", className)}
      data-testid="agent-mcp-servers-panel"
    >
      {action}
      {list}
    </Section>
  );
}
