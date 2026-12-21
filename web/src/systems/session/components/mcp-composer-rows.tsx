import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  cn,
  Disclosure,
  SkeletonRegion,
  SkeletonText,
  StatusDot,
} from "@compozy/ui";

import { ProviderLogo } from "@/systems/settings/components/provider-logo";

import type {
  SessionMCPServerRow,
  SessionMCPServerTarget,
  SessionRuntimeMCPRow,
} from "../adapters/session-mcp-api";
import {
  sameSessionMCPServer,
  sessionMCPRuntimeProvider,
  sessionMCPRuntimeStateView,
  sessionMCPToolCount,
  type SessionMCPRowView,
  type SessionMCPControlView,
  type SessionMCPRowAction,
} from "../lib/session-mcp-view";
import { SessionMCPHostedIssueAction } from "./session-composer-mcp-panels";

// One row geometry for CompozyOS rows, runtime rows and their placeholders. Rows line up with the
// disclosure arrows, so nothing indents deeper than the section toggles.
const ROW = "flex min-h-8 items-center gap-2 rounded-md px-2 py-1";
const NAME = "min-w-0 flex-1 truncate text-small-body text-fg";
const SIDE_TEXT = "shrink-0 text-meta text-faint tabular-nums";
const PLACEHOLDER_WIDTHS = ["w-28", "w-20", "w-32"] as const;

export type MCPComposerRowActionHandler = (
  row: SessionMCPServerRow,
  action: SessionMCPRowAction,
  trigger: HTMLElement
) => void;

export interface MCPComposerRowsProps {
  view: SessionMCPControlView;
  onAction?: MCPComposerRowActionHandler;
  /** The server (name and owner) whose action is in flight. */
  actingServer?: SessionMCPServerTarget | null;
  /** Actions wait until their target can be resolved. */
  actionsDisabled?: boolean;
  /** The server (name and owner) whose row panel is open beside it. */
  activeServer?: SessionMCPServerTarget | null;
  /** The coding agent's own servers start folded. */
  runtimeOpen?: boolean;
}

function RowAction({
  row,
  action,
  disabled,
  onAction,
}: {
  row: SessionMCPServerRow;
  action: SessionMCPRowAction;
  disabled: boolean;
  onAction: MCPComposerRowActionHandler;
}) {
  const locale = useLocale();

  const press = (event: { currentTarget: HTMLElement }) =>
    onAction(row, action, event.currentTarget);
  if (action === "check") {
    return (
      <Button
        type="button"
        size="xs"
        variant="quiet"
        className="shrink-0 text-muted-foreground"
        aria-label={m.composer_name_is_not_working({ name: row.name }, { locale })}
        disabled={disabled}
        onClick={press}
      >
        {m.composer_not_working({}, { locale })}
        <ChevronRight data-icon="inline-end" />
      </Button>
    );
  }
  const label =
    action === "sign_in" ? m.composer_sign_in({}, { locale }) : m.composer_review({}, { locale });
  return (
    <Button
      type="button"
      size="xs"
      variant="neutral"
      className="shrink-0"
      aria-label={`${label} ${row.name}`}
      disabled={disabled}
      onClick={press}
    >
      {label}
    </Button>
  );
}

interface CompozyRowProps {
  row: SessionMCPRowView;
  onAction?: MCPComposerRowActionHandler;
  acting: boolean;
  active: boolean;
}

function CompozyRowSide({ row, onAction, acting }: Omit<CompozyRowProps, "active">) {
  const locale = useLocale();
  const { server, status, issue } = row;
  if (issue) return <SessionMCPHostedIssueAction issue={issue} />;
  if (row.state === "ready" && server) {
    return <span className={SIDE_TEXT}>{sessionMCPToolCount(server.tool_count, locale)}</span>;
  }
  if (row.state === "applies_next_message" || row.state === "waiting") {
    return (
      <span className="flex shrink-0 items-center gap-1.5 text-meta text-muted-foreground">
        <StatusDot tone="info" size="sm" />
        {status.label}
      </span>
    );
  }
  if (status.action && server && onAction) {
    return <RowAction row={server} action={status.action} disabled={acting} onAction={onAction} />;
  }
  return status.label ? <span className={SIDE_TEXT}>{status.label}</span> : null;
}

function CompozyRow({ row, onAction, acting, active }: CompozyRowProps) {
  const { server, status, issue } = row;
  return (
    <li
      className={cn(
        ROW,
        (issue || row.overflow) && "flex-wrap gap-y-0",
        issue && "has-aria-expanded:bg-surface-2",
        active && "bg-surface-2",
        status.quiet && "opacity-60"
      )}
      data-testid={`composer-mcp-${row.target.name}`}
      data-state={row.state}
    >
      {status.attention ? <StatusDot tone={status.attention} size="sm" /> : null}
      <span className={cn(NAME, issue && "flex-auto")}>{row.name}</span>
      {row.state === "off" && server?.reason ? (
        <span className="min-w-0 text-meta text-muted-foreground">{server.reason}</span>
      ) : null}
      <CompozyRowSide row={row} onAction={onAction} acting={acting} />
      {row.overflow ? (
        <span className="basis-full text-meta text-muted-foreground wrap-anywhere">
          {row.overflow}
        </span>
      ) : null}
    </li>
  );
}

function RuntimeSection({
  view,
  runtimeMCP,
  defaultOpen,
}: {
  view: SessionMCPControlView;
  runtimeMCP: string;
  defaultOpen: boolean;
}) {
  const locale = useLocale();

  const runtime = view.runtimeName;
  const rows = view.runtimeServers;
  const off = runtimeMCP === "off";
  const waiting = rows.some(row => row.state === "waiting_in_runtime");
  return (
    <Disclosure
      defaultOpen={defaultOpen}
      size="md"
      className="border-t border-line-soft pt-1"
      triggerProps={{
        className: "w-full rounded-md px-2 py-1.5 hover:bg-surface-2",
        "data-testid": "composer-mcp-runtime-toggle",
      }}
      contentProps={{ className: "pt-0.5" }}
      label={
        <span className="flex min-w-0 flex-1 items-center gap-2">
          <ProviderLogo provider={sessionMCPRuntimeProvider(view.runtimeId)} className="size-3.5" />
          <span className="truncate text-meta font-medium text-muted-foreground">
            {runtime}
            {m.composer_s_own_servers({}, { locale })}
          </span>
          {waiting ? (
            <StatusDot tone="warning" size="sm" label={m.composer_one_needs_you({}, { locale })} />
          ) : null}
          <span className={cn(SIDE_TEXT, "ml-auto")}>
            {off ? m.composer_off({}, { locale }) : rows.length}
          </span>
        </span>
      }
    >
      <ul className="flex flex-col">
        {rows.map(row => (
          <RuntimeRow key={row.name} row={row} runtime={runtime} />
        ))}
      </ul>
      <p className="px-2 pt-1.5 pb-1 text-meta text-faint">
        {off
          ? m.composer_turned_off_for_compozy_os_sessions_turn_them({}, { locale })
          : m.composer_runtime_loads_these_by_itself_change_them_in(
              { runtime, runtime1: runtime },
              { locale }
            )}
      </p>
    </Disclosure>
  );
}

function RuntimeRow({ row, runtime }: { row: SessionRuntimeMCPRow; runtime: string }) {
  const locale = useLocale();

  const view = sessionMCPRuntimeStateView(row, runtime, locale);
  return (
    <li
      className={cn(ROW, view?.quiet && "opacity-60")}
      data-testid={`composer-mcp-${row.name}`}
      data-state={row.state}
    >
      <span className={NAME}>{row.name}</span>
      {view?.attention ? (
        <span className="flex shrink-0 items-center gap-1.5 text-meta text-muted-foreground">
          <StatusDot tone={view.attention} size="sm" />
          {view.label}
        </span>
      ) : view ? (
        <span className={SIDE_TEXT}>{view.label}</span>
      ) : null}
    </li>
  );
}

/** Rows of a popover whose session MCP read answered. */
export function MCPComposerRows({
  view,
  runtimeMCP,
  onAction,
  actingServer = null,
  actionsDisabled = false,
  activeServer = null,
  runtimeOpen = false,
}: MCPComposerRowsProps & { runtimeMCP: string }) {
  const locale = useLocale();

  const runtime = view.runtimeName;
  return (
    <>
      {view.reloadFailed ? (
        <Alert variant="warning" className="mx-0.5">
          <AlertDescription>
            {runtime} {m.composer_couldnt_start_with_the_new_servers_your_message({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {view.compozy.length > 0 ? (
        <ul className="flex max-h-80 flex-col overflow-y-auto">
          {view.compozy.map(row => (
            <CompozyRow
              key={JSON.stringify([row.target.owner, row.target.name])}
              row={row}
              onAction={onAction}
              acting={
                actionsDisabled ||
                (actingServer !== null && sameSessionMCPServer(actingServer, row.target))
              }
              active={activeServer !== null && sameSessionMCPServer(activeServer, row.target)}
            />
          ))}
        </ul>
      ) : null}
      {view.unavailable.length > 0 ? (
        <Disclosure
          label={m.composer_off_in_this_session_length(
            { length: view.unavailable.length },
            { locale }
          )}
          className="px-2"
          contentProps={{ className: "pt-0.5" }}
        >
          <p className="pb-1 text-meta text-faint">
            {m.composer_the_session_that_started_this_one_limits_them({}, { locale })}
          </p>
          <ul className="-mx-2 flex flex-col">
            {view.unavailable.map(row => (
              <CompozyRow
                key={JSON.stringify([row.target.owner, row.target.name])}
                row={row}
                acting={false}
                active={false}
              />
            ))}
          </ul>
        </Disclosure>
      ) : null}
      {view.runtimeServers.length > 0 ? (
        <RuntimeSection view={view} runtimeMCP={runtimeMCP} defaultOpen={runtimeOpen} />
      ) : null}
    </>
  );
}

/** Placeholder rows while the first read is in flight, in the live rows' geometry. */
export function MCPComposerLoadingRows({ count }: { count: number }) {
  const locale = useLocale();

  const rows = PLACEHOLDER_WIDTHS.slice(0, Math.min(Math.max(count, 1), PLACEHOLDER_WIDTHS.length));
  return (
    <SkeletonRegion
      label={m.composer_loading_mcp_servers({}, { locale })}
      data-testid="composer-mcp-loading"
    >
      <ul aria-hidden="true" className="flex flex-col">
        {rows.map(width => (
          <li key={width} className={cn(ROW, "justify-between")}>
            <SkeletonText className={cn("text-small-body", width)} />
            <SkeletonText className="w-10 text-meta" />
          </li>
        ))}
      </ul>
    </SkeletonRegion>
  );
}

/** The first read failed: nothing is called ready, and the read can be retried. */
export function MCPComposerLoadError({ onRetry }: { onRetry?: () => void }) {
  const locale = useLocale();

  return (
    <div className="flex items-center justify-between gap-2 px-2 py-1">
      <p className="text-meta text-muted-foreground">
        {m.composer_couldnt_load_mcp_servers({}, { locale })}
      </p>
      {onRetry ? (
        <Button type="button" variant="ghost" size="xs" onClick={onRetry}>
          {m.composer_try_again({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
