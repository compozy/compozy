import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useId, type ReactNode } from "react";
import { Bot, Globe, Plus, Search, Terminal } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Checkbox,
  cn,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  KindIcon,
  StatusDot,
} from "@compozy/ui";

import type { AgentMCPPickerRow } from "../lib/agent-mcp-picker-model";

export interface AgentMCPPickerDialogProps {
  agentLabel: string;
  query: string;
  onQueryChange: (query: string) => void;
  /** Every attachable server; `visibleRows` is the search-filtered subset. */
  rows: AgentMCPPickerRow[];
  visibleRows: AgentMCPPickerRow[];
  checkedCount: number;
  loading: boolean;
  error: string | null;
  onToggleServer: (name: string, checked: boolean) => void;
  onNewServer: () => void;
  onSave: () => void;
  onClose: () => void;
}

function saveLabel(count: number, locale: Locale = getLocale()) {
  if (count === 0) return m.agent_save({}, { locale });
  return (count === 1 ? m.agent_save_servers_one : m.agent_save_servers_many)(
    {
      count: count.toLocaleString(locale),
    },
    { locale }
  );
}

/** Searchable checklist of the person's configured servers for one agent. */
export function AgentMCPPickerDialog({
  agentLabel,
  query,
  onQueryChange,
  rows,
  visibleRows,
  checkedCount,
  loading,
  error,
  onToggleServer,
  onNewServer,
  onSave,
  onClose,
}: AgentMCPPickerDialogProps) {
  const locale = useLocale();

  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        unframed
        showCloseButton={false}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="agent-mcp-picker"
      >
        <EntityDialogHeader
          icon={Bot}
          title={m.agent_tools_for_agent_label({ agent_label: agentLabel }, { locale })}
          description={m.agent_pick_the_mcp_servers_this_agent_can_use({}, { locale })}
          onClose={onClose}
        />
        <EntityDialogBody className="flex flex-col gap-3">
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}
          {rows.length > 0 ? (
            <InputGroup>
              <InputGroupAddon>
                <Search aria-hidden="true" />
              </InputGroupAddon>
              <InputGroupInput
                aria-label={m.agent_search_servers({}, { locale })}
                placeholder={m.agent_search_your_servers({}, { locale })}
                value={query}
                onChange={event => onQueryChange(event.target.value)}
              />
            </InputGroup>
          ) : null}
          <PickerList
            rows={rows}
            visibleRows={visibleRows}
            query={query}
            loading={loading}
            hasError={Boolean(error)}
            onToggleServer={onToggleServer}
          />
        </EntityDialogBody>
        <EntityDialogFooter
          leading={
            <Button type="button" size="sm" variant="ghost" className="-ml-2" onClick={onNewServer}>
              <Plus data-icon="inline-start" />
              {m.agent_add_a_new_server({}, { locale })}
            </Button>
          }
          onCancel={onClose}
          primaryLabel={saveLabel(checkedCount, locale)}
          onPrimary={onSave}
          primaryTestId="agent-mcp-picker-save"
        />
      </DialogContent>
    </Dialog>
  );
}

function PickerList({
  rows,
  visibleRows,
  query,
  loading,
  hasError,
  onToggleServer,
}: Pick<
  AgentMCPPickerDialogProps,
  "rows" | "visibleRows" | "query" | "loading" | "onToggleServer"
> & {
  hasError: boolean;
}) {
  const locale = useLocale();

  const listId = useId();
  if (loading) return <PlainNote>{m.agent_loading_your_servers({}, { locale })}</PlainNote>;
  if (rows.length === 0)
    return hasError ? null : (
      <PlainNote>{m.agent_you_have_no_servers_to_pick_yet_add({}, { locale })}</PlainNote>
    );
  if (visibleRows.length === 0)
    return (
      <PlainNote>
        {m.agent_no_servers_match_value({ value: String(query.trim()) }, { locale })}
      </PlainNote>
    );
  return (
    <ul
      className="flex flex-col overflow-hidden rounded-lg bg-sunken shadow-hairline-inset"
      data-testid="agent-mcp-picker-list"
    >
      {visibleRows.map((row, index) => (
        <li key={row.name} className="border-b border-line-soft last:border-b-0">
          <label
            className={cn(
              "flex min-h-14 cursor-default items-center gap-3 px-3 py-2 hover:bg-surface-2/60",
              row.checked && "bg-surface-2/40"
            )}
          >
            <Checkbox
              aria-label={row.name}
              aria-describedby={row.saved ? `${listId}-${index}-saved` : undefined}
              checked={row.checked}
              disabled={row.saved}
              onCheckedChange={checked => onToggleServer(row.name, checked)}
            />
            {row.saved ? (
              // A saved server can't be unchecked here; say why to a screen reader too.
              <span className="sr-only" id={`${listId}-${index}-saved`}>
                {m.agent_already_added({}, { locale })}
              </span>
            ) : null}
            <KindIcon
              aria-hidden="true"
              icon={row.transport === "remote" ? Globe : Terminal}
              tone="well"
              size="sm"
            />
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="truncate text-small-body font-medium text-fg">{row.name}</span>
              <span className="truncate text-meta text-faint">{row.source}</span>
            </span>
            <PickerStatus row={row} />
          </label>
        </li>
      ))}
    </ul>
  );
}

function PickerStatus({ row }: { row: AgentMCPPickerRow }) {
  const locale = useLocale();

  if (row.status.kind === "needs-sign-in")
    return (
      <span className="flex shrink-0 items-center gap-1.5 text-meta text-muted-foreground">
        <StatusDot aria-hidden="true" tone="warning" size="sm" />
        {m.agent_needs_sign_in({}, { locale })}
      </span>
    );
  if (row.status.kind === "tools")
    return (
      <span className="shrink-0 text-meta text-faint tabular-nums">
        {(row.status.count === 1 ? m.agent_tools_count_one : m.agent_tools_count_many)(
          { count: row.status.count.toLocaleString(locale) },
          { locale }
        )}
      </span>
    );
  return null;
}

function PlainNote({ children }: { children: ReactNode }) {
  return <p className="px-1 py-6 text-center text-small-body text-muted-foreground">{children}</p>;
}
