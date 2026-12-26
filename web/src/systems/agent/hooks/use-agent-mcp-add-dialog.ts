import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useSelector, useStore } from "@xstate/store-react";
import { useQuery } from "@tanstack/react-query";
import { settingsMCPServersListOptions, validateDraft, type MCPDraft } from "@/systems/settings";
import { vaultSecretsListOptions } from "@/systems/vault";
import { useProfileReadScope } from "@/systems/profiles";
import type { AgentPayload } from "../types";
import { agentMCPAddDialogLogic } from "../stores/agent-mcp-add-dialog-store";
import {
  agentMCPPickerRows,
  filterAgentMCPPickerRows,
  nextAgentMCPAdditions,
  type ServerInput,
} from "../lib/agent-mcp-picker-model";

export type { ServerInput };

/** Binds one dialog store to scoped Query data and derives validation without storing it. */
export function useAgentMCPAddDialog({
  agent,
  additions,
  removals = [],
  workspaceId,
  onSave,
  onClose,
}: {
  agent: AgentPayload;
  additions: ServerInput[];
  removals?: string[];
  workspaceId?: string | null;
  /** Receives the full next staged list: picker toggles plus any server created here. */
  onSave: (additions: ServerInput[], removals?: string[]) => void;
  onClose: () => void;
}) {
  const locale = useLocale();

  const store = useStore(agentMCPAddDialogLogic);
  const { mode, query, overrides, draft, headers } = useSelector(
    store,
    snapshot => snapshot.context
  );
  const { destination } = useProfileReadScope();
  const servers = useQuery(
    settingsMCPServersListOptions({
      ...(workspaceId ? { scope: "workspace", workspace_id: workspaceId } : {}),
      profile: destination,
    })
  );
  const vault = useQuery(vaultSecretsListOptions({ namespace: "mcp" }));
  const saved = new Set((agent.mcp_servers ?? []).map(server => server.name));
  const selection = { ...Object.fromEntries(removals.map(name => [name, false])), ...overrides };
  const saveSelection = (next: ServerInput[]) => {
    if (!agent.can_remove_mcp_servers || agent.package_owned) return onSave(next);
    onSave(
      next,
      [...saved].filter(name => selection[name] === false)
    );
  };
  const pickedAdditions = () => nextAgentMCPAdditions(additions, overrides, saved);
  // Taken names are what Save would keep: saved servers plus the picks still checked. A staged
  // name the person unchecked is free again.
  const used = new Set([...saved, ...pickedAdditions().map(server => server.name)]);
  const rows = agentMCPPickerRows(
    {
      entries: servers.data?.mcp_servers ?? [],
      agent,
      additions,
      overrides: selection,
    },
    locale
  );
  const visibleRows = filterAgentMCPPickerRows(rows, query);
  const checkedCount = rows.filter(row => row.checked).length;
  const validation = validateDraft(draft, locale);
  const nameConflict = used.has(draft.name.trim());
  const errors = nameConflict
    ? { ...validation.errors, name: m.agent_this_agent_already_has_this_server({}, { locale }) }
    : validation.errors;
  const headerNames = headers.flatMap(header => {
    const name = header.key.trim().toLowerCase();
    return name ? [name] : [];
  });
  const duplicateHeaders = new Set(headerNames).size !== headerNames.length;
  const headerError =
    draft.transport === "http" && duplicateHeaders
      ? m.agent_header_names_must_be_unique({}, { locale })
      : null;
  const headerErrors = headers.map(header =>
    draft.transport === "http"
      ? validateHeaderCredential(header, draft.oauth.enabled, locale)
      : null
  );
  const validHeaders =
    draft.transport !== "http" ||
    (!duplicateHeaders &&
      headers.every(
        (header, index) => header.key.trim() && header.value.trim() && !headerErrors[index]
      ));

  return {
    mode,
    onNewServer: () => store.trigger.newServerRequested(),
    draft,
    onDraftChange: (update: (draft: MCPDraft) => MCPDraft) =>
      store.trigger.draftChanged({ draft: update(store.getSnapshot().context.draft) }),
    onBackToPicker: () => store.trigger.pickerRequested(),
    query,
    onQueryChange: (next: string) => store.trigger.queryChanged({ query: next }),
    rows,
    visibleRows,
    checkedCount,
    onToggleServer: (name: string, checked: boolean) =>
      store.trigger.serverToggled({ name, checked }),
    headers,
    onHeaderAdd: () => store.trigger.headerAdded({ id: crypto.randomUUID() }),
    onHeaderChange: (id: string, patch: { key?: string; value?: string }) =>
      store.trigger.headerChanged({ id, patch }),
    onHeaderRemove: (id: string) => store.trigger.headerRemoved({ id }),
    servers,
    vault,
    validation,
    nameConflict,
    errors,
    validHeaders,
    headerError,
    headerErrors,
    agent,
    onSave: () => saveSelection(pickedAdditions()),
    onCreate: (server: ServerInput) => saveSelection([...pickedAdditions(), server]),
    onClose,
  };
}

/** Mirrors the daemon header policy before a connection becomes a pending addition. */
function validateHeaderCredential(
  header: { key: string; value: string },
  oauthEnabled: boolean,
  locale: Locale = getLocale()
) {
  const name = header.key.trim();
  if (name && !/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(name))
    return m.agent_use_a_valid_http_header_name({}, { locale });
  const normalized = name.toLowerCase();
  if (normalized === "content-type" || normalized.startsWith("mcp-"))
    return m.agent_this_header_is_managed_by_the_mcp_connection({}, { locale });
  if (["cookie", "proxy-authorization", "set-cookie"].includes(normalized))
    return m.agent_use_authorization_for_header_credentials({}, { locale });
  if (normalized === "authorization" && oauthEnabled)
    return m.agent_authorization_is_managed_by_oauth({}, { locale });
  if (/[\r\n]/.test(header.value))
    return m.agent_remove_line_breaks_from_the_header_value({}, { locale });
  return null;
}
