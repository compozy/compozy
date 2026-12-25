import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Plug } from "@compozy/ui/icons";
import { FormSection } from "@compozy/ui";
import type { AgentPayload } from "../types";
import type { AgentSettingsDraft } from "../lib/agent-settings-draft";
import { AgentMcpServersPanel } from "./agent-mcp-servers-panel";
import { AgentMCPAddDialog } from "./agent-mcp-add-dialog";
import { useState } from "react";

export function AgentSettingsMcpSection({
  agent,
  draft,
  onPatch,
  readOnly,
  workspaceId,
}: {
  agent: AgentPayload;
  draft: AgentSettingsDraft;
  onPatch: (patch: Partial<AgentSettingsDraft>) => void;
  readOnly: boolean;
  workspaceId?: string | null;
}) {
  const locale = useLocale();

  const [adding, setAdding] = useState(false);
  const additions = draft.mcpAdditions ?? [];
  const removals = draft.mcpRemovals ?? [];
  const removedNames = new Set(removals);
  return (
    <FormSection
      data-testid="agent-settings-mcp"
      icon={Plug}
      title={m.agent_mcp_servers({}, { locale })}
      help={m.agent_attach_a_configured_server_or_add_a_connection({}, { locale })}
    >
      <AgentMcpServersPanel
        agent={{
          ...agent,
          mcp_servers: [
            ...(agent.mcp_servers ?? []).filter(server => !removedNames.has(server.name)),
            ...additions.map(server => ({
              ...server,
              auth: server.auth
                ? {
                    ...server.auth,
                    client_secret_configured: Boolean(server.auth.client_secret_ref),
                  }
                : null,
            })),
          ],
        }}
        bare
        readOnly={readOnly}
        onAdd={() => setAdding(true)}
        pendingNames={additions.map(server => server.name)}
        onRemoveSaved={name => onPatch({ mcpRemovals: [...removals, name] })}
        onRemovePending={name =>
          onPatch({ mcpAdditions: additions.filter(server => server.name !== name) })
        }
      />
      {adding && !readOnly ? (
        <AgentMCPAddDialog
          agent={agent}
          workspaceId={workspaceId}
          additions={additions}
          removals={removals}
          onClose={() => setAdding(false)}
          onSave={(next, detached = []) => {
            onPatch({ mcpAdditions: next, mcpRemovals: detached });
            setAdding(false);
          }}
        />
      ) : null}
    </FormSection>
  );
}
