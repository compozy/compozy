import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Pill, Skeleton, SkeletonText, Switch } from "@compozy/ui";
import { ChevronRight, Pencil, Plug } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { deriveMCPEnablementFilter, mcpDefinitionKey } from "../lib/mcp-management-target";
import {
  isMCPApprovalWaiting,
  mcpApprovalReason,
  type MCPApprovalNote,
} from "../lib/mcp-runtime-view-model";
import { composeMCPRowStatus } from "../lib/mcp-status-view-model";
import type { SettingsMCPServerEntry } from "../types";

import { MCPApprovalCell } from "./mcp-approval-cell";
import {
  mcpOwnerExtensionName,
  mcpServerProvenanceLine,
  mcpServerRowTestId,
} from "./mcp-server-labels";

// Share the column tracks between the header and rows. Stack actions in the smallest panes.
const ROW_GRID = "@2xl/mcp:grid-cols-[minmax(0,1fr)_minmax(0,0.75fr)_13rem]";
const TABLE_CLASS =
  "overflow-hidden rounded-lg bg-card shadow-card @max-2xl/mcp:bg-transparent @max-2xl/mcp:shadow-none";
const HEADER_CLASS = cn(
  "hidden min-h-9 items-center gap-x-3.5 border-b border-line px-3.5 @2xl/mcp:grid",
  ROW_GRID
);
const ROW_CLASS = cn(
  "grid grid-cols-1 gap-x-3.5 @sm/mcp:grid-cols-2 gap-y-3 border-t border-line-soft p-3.5 transition-colors motion-reduce:transition-none",
  ROW_GRID,
  "@2xl/mcp:min-h-setting-row @2xl/mcp:items-center @2xl/mcp:gap-y-0",
  "@max-2xl/mcp:rounded-lg @max-2xl/mcp:bg-card @max-2xl/mcp:shadow-card"
);
const SERVER_CELL_CLASS =
  "@sm/mcp:col-span-2 flex min-w-0 items-center gap-2.5 @2xl/mcp:col-span-1";
const SKELETON_ROWS = ["first", "second", "third", "fourth"] as const;

export interface MCPServersTableProps {
  servers: SettingsMCPServerEntry[];
  /** Full definition identity (`mcpDefinitionKey`), never a bare name: names repeat across owners. */
  selectedServer?: string;
  onSelect: (entry: SettingsMCPServerEntry) => void;
  onEdit: (entry: SettingsMCPServerEntry) => void;
  /** Sign in / Reauthorize; `trigger` is the button the sign-in panel opens beside. */
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  /** Reviews a project-file server waiting for approval; rows without it show no Allow. */
  onAllow?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  /** Opens why a server is not working, with Check again, beside its row button. */
  onCheck?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onSetEnabled?: (entry: SettingsMCPServerEntry, enabled: boolean) => void;
  changingEnablement?: boolean;
  /** Definition key of the row whose Allow is in flight. */
  allowingServer?: string;
  /** Per definition key: why the row waits and the last refused Allow. */
  approvalNotes?: Readonly<Record<string, MCPApprovalNote>>;
  /** Definition key of a row to highlight (a server just copied in). */
  highlightedServer?: string;
  /** Group heading above the column header (the CompozyOS group). */
  heading?: ReactNode;
}

export function MCPServersTable({
  servers,
  selectedServer,
  onSelect,
  onEdit,
  onAuthorize,
  onAllow,
  onCheck,
  onSetEnabled,
  changingEnablement,
  allowingServer,
  approvalNotes,
  highlightedServer,
  heading,
}: MCPServersTableProps) {
  const locale = useLocale();

  return (
    <section
      aria-label={m.settings_mcp_mcp_servers({}, { locale })}
      data-testid="settings-page-mcp-servers-list"
      className="@container/mcp"
    >
      <div className={TABLE_CLASS}>
        {heading}
        <MCPServersTableHeader />
        <div className="@max-2xl/mcp:flex @max-2xl/mcp:flex-col @max-2xl/mcp:gap-2">
          {servers.map(server => (
            <MCPServerRow
              key={mcpDefinitionKey(server)}
              server={server}
              selected={mcpDefinitionKey(server) === selectedServer}
              highlighted={mcpDefinitionKey(server) === highlightedServer}
              onSelect={onSelect}
              onEdit={onEdit}
              onAuthorize={onAuthorize}
              onAllow={onAllow}
              onCheck={onCheck}
              onSetEnabled={onSetEnabled}
              changingEnablement={changingEnablement}
              allowing={mcpDefinitionKey(server) === allowingServer}
              approvalNote={approvalNotes?.[mcpDefinitionKey(server)]}
            />
          ))}
        </div>
      </div>
    </section>
  );
}

function MCPServersTableHeader() {
  const locale = useLocale();
  const columns = [
    m.settings_mcp_server({}, { locale }),
    m.settings_mcp_status({}, { locale }),
    m.settings_mcp_actions({}, { locale }),
  ];
  return (
    <div aria-hidden="true" className={HEADER_CLASS}>
      {columns.map((column, index) => (
        <span
          key={column}
          className={cn(
            "eyebrow text-muted-foreground",
            index === columns.length - 1 && "text-end"
          )}
        >
          {column}
        </span>
      ))}
    </div>
  );
}

/**
 * The table in skeleton form: the real header columns over placeholder rows with the same grid,
 * icon well, name and source lines, status and action slots.
 */
export function MCPServersTableSkeleton() {
  return (
    <section aria-hidden="true" className="@container/mcp">
      <div className={TABLE_CLASS}>
        <MCPServersTableHeader />
        <div className="@max-2xl/mcp:flex @max-2xl/mcp:flex-col @max-2xl/mcp:gap-2">
          {SKELETON_ROWS.map(row => (
            <div className={ROW_CLASS} key={row}>
              <div className={SERVER_CELL_CLASS}>
                <Skeleton className="size-8 shrink-0 rounded-md" />
                <div className="min-w-0">
                  <SkeletonText className="w-40 text-small-body font-medium" />
                  <SkeletonText className="mt-0.5 w-56 text-eyebrow" />
                </div>
              </div>
              <div className="min-w-0">
                <Skeleton className="h-4 w-20 rounded-pill" />
              </div>
              <div className="flex min-w-0 flex-wrap items-center justify-start gap-1.5 @sm/mcp:justify-end">
                <Skeleton className="size-button-icon-sm rounded-pill" />
              </div>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

/**
 * One definition per row. Manual and extension-provided servers of the same name coexist: the
 * owner word after the name and the provenance line tell them apart, and every action carries
 * the full definition, never the name alone.
 */
function MCPServerRow({
  server,
  selected,
  highlighted,
  onSelect,
  onEdit,
  onAuthorize,
  onAllow,
  onCheck,
  onSetEnabled,
  changingEnablement,
  allowing,
  approvalNote,
}: {
  server: SettingsMCPServerEntry;
  selected: boolean;
  highlighted: boolean;
  onSelect: (entry: SettingsMCPServerEntry) => void;
  onEdit: (entry: SettingsMCPServerEntry) => void;
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onAllow?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onCheck?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onSetEnabled?: MCPServersTableProps["onSetEnabled"];
  changingEnablement?: boolean;
  allowing: boolean;
  approvalNote?: MCPApprovalNote;
}) {
  const locale = useLocale();

  const status = composeMCPRowStatus(server, locale);
  const waiting = !server.disabled && onAllow !== undefined && isMCPApprovalWaiting(server);
  const extension = mcpOwnerExtensionName(server.owner);
  const sourceLine = mcpServerProvenanceLine(server, locale);
  const rowTestId = mcpServerRowTestId(server);
  const accessibleName = extension
    ? m.settings_mcp_name_from_extension({ name: server.name, extension }, { locale })
    : server.name;

  return (
    <div
      data-testid={rowTestId}
      data-owner={server.owner ?? "manual"}
      data-approval={waiting ? "waiting" : undefined}
      data-highlighted={highlighted && !selected ? "" : undefined}
      className={cn(
        ROW_CLASS,
        selected ? "bg-selected" : highlighted ? "bg-success-tint" : "hover:bg-surface-2"
      )}
    >
      <div className={SERVER_CELL_CLASS}>
        <span
          aria-hidden="true"
          className="grid size-8 shrink-0 place-items-center rounded-md bg-surface-2 text-muted-foreground"
        >
          <Plug className="size-4" />
        </span>
        <div className="min-w-0">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <button
              type="button"
              aria-current={selected ? "true" : undefined}
              aria-label={m.settings_mcp_select_accessible_name(
                { accessible_name: accessibleName },
                { locale }
              )}
              onClick={() => onSelect(server)}
              data-testid={`${rowTestId}-name`}
              className="min-w-0 rounded-xs text-start wrap-anywhere font-mono text-small-body font-medium text-fg hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
            >
              {server.name}
            </button>
            {extension ? (
              <span
                className="text-form-hint wrap-anywhere text-muted-foreground"
                data-testid={`${rowTestId}-owner`}
              >
                {m.settings_mcp_from({}, { locale })}
                {extension}
              </span>
            ) : null}
          </div>
          <div
            className="mt-0.5 text-form-hint wrap-anywhere text-subtle"
            data-testid={`${rowTestId}-source`}
          >
            {sourceLine}
          </div>
        </div>
      </div>
      <div className="min-w-0" data-testid={`${rowTestId}-status`}>
        <MCPServerRowStatus
          server={server}
          status={status}
          waiting={waiting}
          approvalNote={approvalNote}
        />
      </div>
      <MCPServerRowActions
        server={server}
        status={status}
        waiting={waiting}
        allowing={allowing}
        accessibleName={accessibleName}
        rowTestId={rowTestId}
        onEdit={onEdit}
        onAuthorize={onAuthorize}
        onAllow={onAllow}
        onCheck={onCheck}
        enablement={
          onSetEnabled && deriveMCPEnablementFilter(server) ? (
            <Switch
              aria-label={m.settings_mcp_enable_accessible_name(
                { accessible_name: accessibleName },
                { locale }
              )}
              checked={!server.disabled}
              disabled={changingEnablement}
              onCheckedChange={enabled => onSetEnabled(server, enabled)}
              size="sm"
            />
          ) : null
        }
      />
    </div>
  );
}

type MCPRowStatus = ReturnType<typeof composeMCPRowStatus>;

function MCPServerRowStatus({
  server,
  status,
  waiting,
  approvalNote,
}: {
  server: SettingsMCPServerEntry;
  status: MCPRowStatus;
  waiting: boolean;
  approvalNote?: MCPApprovalNote;
}) {
  if (waiting) {
    return (
      <MCPApprovalCell
        error={approvalNote?.error}
        reason={approvalNote?.reason ?? mcpApprovalReason(server)}
      />
    );
  }
  const pill = (
    <Pill form="plain" tone={status.summary.tone}>
      <Pill.Dot />
      {status.summary.label}
    </Pill>
  );
  if (!status.summary.code) return pill;
  return (
    <div className="min-w-0">
      {pill}
      <div
        className="mt-0.5 text-form-hint wrap-anywhere text-subtle"
        data-testid={`${mcpServerRowTestId(server)}-status-reason`}
        title={status.summary.code}
      >
        {status.summary.code}
      </div>
    </div>
  );
}

function MCPServerRowActions({
  server,
  status,
  waiting,
  allowing,
  accessibleName,
  rowTestId,
  onEdit,
  onAuthorize,
  onAllow,
  onCheck,
  enablement,
}: {
  server: SettingsMCPServerEntry;
  status: MCPRowStatus;
  waiting: boolean;
  allowing: boolean;
  accessibleName: string;
  rowTestId: string;
  onEdit: (entry: SettingsMCPServerEntry) => void;
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onAllow?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onCheck?: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  enablement: ReactNode;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-wrap items-center justify-start gap-1.5 @sm/mcp:justify-end">
      {waiting ? (
        <Button
          type="button"
          variant="neutral"
          size="sm"
          aria-label={m.settings_mcp_allow_accessible_name(
            { accessible_name: accessibleName },
            { locale }
          )}
          disabled={allowing}
          onClick={event => onAllow?.(server, event.currentTarget)}
          data-testid={`${rowTestId}-allow`}
        >
          {m.settings_mcp_allow({}, { locale })}
        </Button>
      ) : status.repairable && status.authorizeLabel ? (
        <Button
          type="button"
          variant="neutral"
          size="sm"
          aria-label={`${status.authorizeLabel} ${accessibleName}`}
          onClick={event => onAuthorize(server, event.currentTarget)}
          data-testid={`${rowTestId}-authorize`}
        >
          {status.authorizeLabel}
        </Button>
      ) : onCheck && status.summary.tone === "destructive" ? (
        <Button
          type="button"
          variant="quiet"
          size="sm"
          className="text-muted-foreground"
          aria-label={m.settings_mcp_accessible_name_is_not_working(
            { accessible_name: accessibleName },
            { locale }
          )}
          onClick={event => onCheck(server, event.currentTarget)}
          data-testid={`${rowTestId}-issue`}
        >
          {m.settings_mcp_not_working({}, { locale })}
          <ChevronRight data-icon="inline-end" />
        </Button>
      ) : null}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        onClick={() => onEdit(server)}
        aria-label={m.settings_mcp_edit_accessible_name(
          { accessible_name: accessibleName },
          { locale }
        )}
        data-testid={`${rowTestId}-edit`}
      >
        <Pencil className="size-3.5" />
      </Button>
      {enablement}
    </div>
  );
}
