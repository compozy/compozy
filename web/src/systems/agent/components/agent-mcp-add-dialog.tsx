import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Button, Input, Label } from "@compozy/ui";
import { MCPServerEditor, toRequest } from "@/systems/settings";
import { useAgentMCPAddDialog } from "../hooks/use-agent-mcp-add-dialog";
import { AgentMCPPickerDialog } from "./agent-mcp-picker-dialog";

/** Creates the per-mount controller for staging an agent MCP attachment. */
export function AgentMCPAddDialog(props: Parameters<typeof useAgentMCPAddDialog>[0]) {
  return <AgentMCPAddDialogView {...useAgentMCPAddDialog(props)} />;
}

/** Picks configured servers by name, or creates an agent-local one through the shared editor. */
export function AgentMCPAddDialogView({
  mode,
  onNewServer,
  onBackToPicker,
  draft,
  onDraftChange,
  query,
  onQueryChange,
  rows,
  visibleRows,
  checkedCount,
  onToggleServer,
  headers,
  onHeaderAdd,
  onHeaderChange,
  onHeaderRemove,
  servers,
  vault,
  validation,
  nameConflict,
  errors,
  validHeaders,
  headerError,
  headerErrors,
  agent,
  onSave,
  onCreate,
  onClose,
}: ReturnType<typeof useAgentMCPAddDialog>) {
  if (mode === "new")
    return (
      <MCPServerEditor
        open
        mode="create"
        draft={draft}
        scope={agent.origin === "workspace" ? "workspace" : "user"}
        target="sidecar"
        availableTargets={["sidecar"]}
        entry={null}
        errors={errors}
        isValid={validation.valid && !nameConflict && validHeaders}
        isSaving={false}
        saveError={null}
        vaultInventory={
          vault.isPending
            ? { status: "loading" }
            : vault.error
              ? { status: "error", message: vault.error.message, retry: () => void vault.refetch() }
              : {
                  status: "ready",
                  refs: (vault.data ?? []).flatMap(secret =>
                    secret.ref.startsWith("vault:mcp/shared/") ? [secret.ref] : []
                  ),
                }
        }
        onChange={onDraftChange}
        onTargetChange={() => {}}
        onClose={onBackToPicker}
        onSave={() => {
          const request = toRequest(draft);
          onCreate({
            ...request.server,
            ...(request.secret_values?.secret_env
              ? { secret_env_values: request.secret_values.secret_env }
              : {}),
            ...(draft.transport === "http" && headers.length
              ? {
                  secret_header_values: Object.fromEntries(
                    headers.map(header => [header.key.trim(), header.value])
                  ),
                }
              : {}),
          });
        }}
      >
        {draft.transport === "http" ? (
          <AgentMCPHeaderFields
            headers={headers}
            onHeaderAdd={onHeaderAdd}
            onHeaderChange={onHeaderChange}
            onHeaderRemove={onHeaderRemove}
            headerError={headerError}
            headerErrors={headerErrors}
          />
        ) : null}
      </MCPServerEditor>
    );

  return (
    <AgentMCPPickerDialog
      agentLabel={agent.label || agent.name}
      query={query}
      onQueryChange={onQueryChange}
      rows={rows}
      visibleRows={visibleRows}
      checkedCount={checkedCount}
      loading={servers.isPending}
      error={servers.error?.message ?? null}
      onToggleServer={onToggleServer}
      onNewServer={onNewServer}
      onSave={onSave}
      onClose={onClose}
    />
  );
}

/** Edits write-only header rows and displays the owning policy errors. */
function AgentMCPHeaderFields({
  headers,
  onHeaderAdd,
  onHeaderChange,
  onHeaderRemove,
  headerError,
  headerErrors,
}: Pick<
  ReturnType<typeof useAgentMCPAddDialog>,
  "headers" | "onHeaderAdd" | "onHeaderChange" | "onHeaderRemove" | "headerError" | "headerErrors"
>) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-3">
      <Label>{m.agent_header_credentials({}, { locale })}</Label>
      {headerError ? (
        <p role="alert" className="text-form-hint text-destructive">
          {headerError}
        </p>
      ) : null}
      {headers.map((header, index) => (
        <div className="flex flex-col gap-2" key={header.id}>
          <div className="flex gap-2">
            <Input
              aria-label={m.agent_header_name_value({ value: String(index + 1) }, { locale })}
              value={header.key}
              onChange={event => onHeaderChange(header.id, { key: event.target.value })}
            />
            <Input
              aria-label={m.agent_header_secret_value({ value: String(index + 1) }, { locale })}
              type="password"
              autoComplete="new-password"
              value={header.value}
              onChange={event => onHeaderChange(header.id, { value: event.target.value })}
            />
            <Button
              type="button"
              variant="ghost"
              aria-label={m.agent_remove_header_value({ value: String(index + 1) }, { locale })}
              onClick={() => onHeaderRemove(header.id)}
            >
              {m.agent_remove({}, { locale })}
            </Button>
          </div>
          {headerErrors[index] ? (
            <p role="alert" className="text-form-hint text-destructive">
              {headerErrors[index]}
            </p>
          ) : null}
        </div>
      ))}
      <Button type="button" variant="secondary" onClick={onHeaderAdd}>
        {m.agent_add_header_credential({}, { locale })}
      </Button>
      <p className="text-form-hint text-muted-foreground">
        {m.agent_credentials_are_saved_in_vault_when_you_save({}, { locale })}
      </p>
    </div>
  );
}
