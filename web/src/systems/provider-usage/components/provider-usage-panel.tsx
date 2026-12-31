import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";

import { cn } from "@compozy/ui";

import type { ProviderProxyConnection } from "../hooks/use-provider-proxy";
import {
  useProviderUsagePanelModel,
  type ProviderUsagePanelModel,
} from "../hooks/use-provider-usage-panel-model";
import { useProviderUsageShortcuts } from "../hooks/use-provider-usage-shortcuts";
import { useUsageClock } from "../hooks/use-usage-clock";
import { isProxySilent } from "../lib/proxy-state";
import type { ProviderUsageRowAction } from "../lib/status";
import {
  listsProviderUsage,
  type ProviderUsageProxyModel,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { ProviderResetWindows } from "./provider-reset-windows";
import { ProviderUsageEmpty, type ProviderUsageEmptyReason } from "./provider-usage-empty";
import {
  ProviderProxyAccountsHidden,
  ProviderProxySilentNotice,
  ProviderUsageUnavailableNotice,
} from "./provider-usage-notices";
import { ProviderUsagePanelFoot } from "./provider-usage-panel-foot";
import {
  ProviderUsageControlLine,
  ProviderUsagePanelHead,
  ProviderUsageTabs,
} from "./provider-usage-panel-head";
import { ProviderUsageNoMatch, ProviderUsageRowList } from "./provider-usage-row-list";
import { ProviderUsageRowsSkeleton } from "./provider-usage-skeleton";

export interface ProviderUsagePanelProps {
  viewModel: ProviderUsageViewModel | null;
  /** First read in flight with nothing cached. */
  loading?: boolean;
  /** The daemon cannot be reached: cached rows stay, Refresh and row actions go. */
  daemonUnavailable?: boolean;
  /** Why the read failed, shown when there is nothing cached. */
  errorMessage?: string | null;
  /** Reads again after a failed first read. */
  onRetry?: () => void;
  /** The popover's own title, or the heading of the Usage window. */
  title: React.ReactNode;
  /** The Usage window: rows and reset windows side by side when it has the room. */
  wide?: boolean;
  /** Search and refresh answer the keyboard: the Usage window has the focus. */
  shortcuts?: boolean;
  /** Head Refresh (explicit intent). Absent hides the button. */
  onRefresh?: () => void;
  /** An explicit head refresh is in flight. */
  refreshing?: boolean;
  onAction?: (providerId: string, action: ProviderUsageRowAction) => void;
  pendingProviderIds?: ReadonlySet<string>;
  isMacHost: boolean;
  remoteClient?: boolean;
  /** Foot: opens the Usage window (the OS layer owns windows). */
  onOpenUsage?: () => void;
  /** Opens the provider usage settings: from the menu, or from the body when there is no list. */
  onOpenSettings?: () => void;
  /** The provider proxy itself: its page and the check. Used while a provider uses it. */
  connection?: ProviderProxyConnection;
  /** Opens the provider proxy settings, which replace the usage settings while a provider uses it. */
  onOpenProxySettings?: () => void;
  /** Opens the form for the management key, while it is the one thing that is missing. */
  onAddManagementKey?: () => void;
  className?: string;
}

type PanelState = ProviderUsageEmptyReason | "loading" | "ready";

function panelState({
  viewModel,
  loading,
  daemonUnavailable,
}: ProviderUsagePanelProps): PanelState {
  if (!viewModel) return loading && !daemonUnavailable ? "loading" : "failed";
  if (!viewModel.enabled) return "off";
  return listsProviderUsage(viewModel) ? "ready" : "no-providers";
}

/** Why there is no list, or null while there is one or it is on its way. */
function emptyReason(state: PanelState): ProviderUsageEmptyReason | null {
  return state === "loading" || state === "ready" ? null : state;
}

/** The sign-ins or the reset windows; both side by side in a window with the room. */
function PanelColumns({
  list,
  windows = null,
  showWindows = false,
  wide,
}: {
  list: React.ReactNode;
  windows?: React.ReactNode;
  showWindows?: boolean;
  wide: boolean;
}) {
  return (
    <div
      className={cn(
        "flex min-h-0 flex-1 border-t border-line",
        wide && "@4xl/usage:divide-x @4xl/usage:divide-line"
      )}
    >
      <div
        className={cn(
          "flex min-h-0 min-w-0 flex-1 flex-col",
          showWindows && "hidden",
          wide && "@4xl/usage:flex"
        )}
      >
        {list}
      </div>
      {windows ? (
        <div
          className={cn(
            "min-h-0 min-w-0 flex-1 flex-col pt-2",
            showWindows ? "flex" : "hidden",
            wide && "@4xl/usage:flex"
          )}
        >
          {windows}
        </div>
      ) : null}
    </div>
  );
}

/** What the head can reach in this state. */
function panelReach(
  props: ProviderUsagePanelProps,
  { proxy, total, query }: ProviderUsagePanelModel,
  state: PanelState
) {
  // Refresh is absent, not disabled, while the daemon or the proxy cannot answer it.
  const silent = props.daemonUnavailable || isProxySilent(proxy);
  return {
    /** There are rows to search and sort. */
    hasRows: state === "ready" && total > 0 && proxy?.state !== "hidden",
    /** The search field is on screen. It stays until it is closed, also when its last row leaves. */
    searching: state === "ready" && query !== null,
    onRefresh: silent ? undefined : props.onRefresh,
    onOpenSettings: proxy ? props.onOpenProxySettings : props.onOpenSettings,
  };
}

/** What does not answer. Without the daemon there is no news of the proxy either. */
function PanelNotice({
  proxy,
  connection,
  daemonUnavailable,
}: {
  proxy: ProviderUsagePanelModel["proxy"];
  connection?: ProviderProxyConnection;
  daemonUnavailable: boolean;
}) {
  if (daemonUnavailable) return <ProviderUsageUnavailableNotice />;
  return proxy && isProxySilent(proxy) ? (
    <ProviderProxySilentNotice connection={connection} proxy={proxy} />
  ) : null;
}

/** The accounts of the proxy cannot be read: why, then the direct sign-ins in one column. */
function HiddenAccounts({
  props,
  proxy,
  children,
}: {
  props: ProviderUsagePanelProps;
  proxy: ProviderUsageProxyModel;
  children: React.ReactNode;
}) {
  return (
    <div className="min-h-0 flex-1 overflow-y-auto [scrollbar-width:thin]">
      <div className={cn(props.wide && "mx-auto w-full max-w-176")}>
        {props.daemonUnavailable ? <ProviderUsageUnavailableNotice /> : null}
        <ProviderProxyAccountsHidden
          // The proxy accepts a change only from the local operator.
          onAddManagementKey={props.remoteClient ? undefined : props.onAddManagementKey}
          onOpenSettings={props.remoteClient ? undefined : props.onOpenProxySettings}
          proxy={proxy}
        />
        {children}
      </div>
    </div>
  );
}

function PanelBody({
  props,
  model,
  now,
}: {
  props: ProviderUsagePanelProps;
  model: ProviderUsagePanelModel;
  now: number;
}) {
  const { connection, daemonUnavailable = false, wide = false } = props;
  const { proxy } = model;
  const measured = model.total > 0;
  const noMatch = measured && model.shown.length === 0;
  const showWindows = measured && model.view === "windows";
  const list = (
    <ProviderUsageRowList
      accountTest={daemonUnavailable ? undefined : (connection?.accountTest ?? undefined)}
      isMacHost={props.isMacHost}
      model={model}
      now={now}
      onAction={daemonUnavailable ? undefined : props.onAction}
      pendingProviderIds={props.pendingProviderIds}
      remoteClient={props.remoteClient}
      unavailable={daemonUnavailable}
    />
  );
  if (proxy?.state === "hidden") {
    return (
      <HiddenAccounts props={props} proxy={proxy}>
        {list}
      </HiddenAccounts>
    );
  }
  return (
    <>
      {measured ? <ProviderUsageTabs model={model} /> : null}
      <PanelNotice connection={connection} daemonUnavailable={daemonUnavailable} proxy={proxy} />
      {measured ? <ProviderUsageControlLine model={model} wide={wide} /> : null}
      {noMatch ? (
        <PanelColumns list={<ProviderUsageNoMatch model={model} />} wide={wide} />
      ) : (
        <PanelColumns
          list={list}
          showWindows={showWindows}
          wide={wide}
          windows={
            measured && (wide || showWindows) ? (
              <ProviderResetWindows model={model} now={now} unavailable={daemonUnavailable} />
            ) : null
          }
        />
      )}
    </>
  );
}

/**
 * Usage: head, provider tabs, control line, sign-ins or reset windows, foot. The menu bar popover
 * and, with `wide`, the Usage window show this one panel.
 */
export function ProviderUsagePanel(props: ProviderUsagePanelProps) {
  const locale = useLocale();
  const { viewModel, daemonUnavailable = false, title, wide = false, refreshing = false } = props;
  const model = useProviderUsagePanelModel(viewModel);
  const now = useUsageClock();
  const searchRef = useRef<HTMLInputElement>(null);
  const state = panelState(props);
  const loading = state === "loading";
  const empty = emptyReason(state);
  const bare = empty !== null;
  const { hasRows, searching, onRefresh, onOpenSettings } = panelReach(props, model, state);
  useProviderUsageShortcuts({
    enabled: props.shortcuts ?? false,
    onSearch:
      hasRows || searching
        ? () => {
            model.openSearch();
            // A field that opens now takes the focus itself; one that is open already does not.
            searchRef.current?.focus();
          }
        : undefined,
    onRefresh: bare || loading || refreshing ? undefined : onRefresh,
  });

  return (
    <section
      aria-label={m.web_core_usage({}, { locale })}
      className={cn("@container/usage flex min-h-0 min-w-0 flex-col", props.className)}
      data-slot="provider-usage-panel"
      data-state={state}
    >
      <ProviderUsagePanelHead
        bare={bare}
        hasRows={hasRows}
        loading={loading}
        model={model}
        onOpenSettings={onOpenSettings}
        onRefresh={onRefresh}
        refreshing={refreshing}
        searching={searching}
        searchRef={searchRef}
        title={title}
      />
      {empty ? (
        <ProviderUsageEmpty
          message={
            daemonUnavailable ? m.web_core_daemon_unavailable({}, { locale }) : props.errorMessage
          }
          onOpenSettings={props.onOpenSettings}
          onRetry={props.onRetry}
          reason={empty}
        />
      ) : (
        <>
          {loading ? (
            <ProviderUsageRowsSkeleton wide={wide} />
          ) : (
            <PanelBody model={model} now={now} props={props} />
          )}
          <ProviderUsagePanelFoot
            connection={props.connection}
            daemonUnavailable={daemonUnavailable}
            loading={loading}
            onOpenUsage={props.onOpenUsage}
            refreshing={refreshing}
            viewModel={viewModel}
          />
        </>
      )}
    </section>
  );
}
