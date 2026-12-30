import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Unplug } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  cn,
  Icon,
  Spinner,
  StatusDot,
} from "@compozy/ui";

import {
  useProviderUsagePanelModel,
  type ProviderUsagePanelModel,
} from "../hooks/use-provider-usage-panel-model";
import { useProviderUsageShortcuts } from "../hooks/use-provider-usage-shortcuts";
import { useUsageClock } from "../hooks/use-usage-clock";
import { formatClock } from "../lib/format";
import type { ProviderUsageRowAction } from "../lib/status";
import { countProviderUsageAttention, type ProviderUsageViewModel } from "../lib/view-model";

import { ProviderResetWindows } from "./provider-reset-windows";
import { ProviderUsageEmpty, type ProviderUsageEmptyReason } from "./provider-usage-empty";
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
  className?: string;
}

const NO_PENDING: ReadonlySet<string> = new Set();

type PanelState = ProviderUsageEmptyReason | "loading" | "ready";

function panelState({
  viewModel,
  loading,
  daemonUnavailable,
}: ProviderUsagePanelProps): PanelState {
  if (!viewModel) return loading && !daemonUnavailable ? "loading" : "failed";
  if (!viewModel.enabled) return "off";
  return viewModel.rows.length === 0 ? "no-providers" : "ready";
}

/** Why there is no list, or null while there is one or it is on its way. */
function emptyReason(state: PanelState): ProviderUsageEmptyReason | null {
  return state === "loading" || state === "ready" ? null : state;
}

function UnavailableNotice() {
  const locale = useLocale();
  return (
    <Alert className="mx-4 mt-2 w-auto shrink-0" variant="warning">
      <Icon as={Unplug} />
      <AlertTitle>{m.web_core_daemon_unavailable({}, { locale })}</AlertTitle>
      <AlertDescription>
        {m.web_core_showing_the_last_usage_this_window_received({}, { locale })}
      </AlertDescription>
    </Alert>
  );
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

function PanelBody({
  props,
  model,
  now,
}: {
  props: ProviderUsagePanelProps;
  model: ProviderUsagePanelModel;
  now: number;
}) {
  const { daemonUnavailable = false, wide = false } = props;
  const measured = model.total > 0;
  const noMatch = measured && model.shown.length === 0;
  const showWindows = measured && model.view === "windows";
  const list = (
    <ProviderUsageRowList
      isMacHost={props.isMacHost}
      model={model}
      now={now}
      onAction={daemonUnavailable ? undefined : props.onAction}
      pendingProviderIds={props.pendingProviderIds ?? NO_PENDING}
      remoteClient={props.remoteClient}
      unavailable={daemonUnavailable}
    />
  );
  return (
    <>
      {measured ? <ProviderUsageTabs model={model} /> : null}
      {daemonUnavailable ? <UnavailableNotice /> : null}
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

function readingsLeftText(count: number, locale: ReturnType<typeof useLocale>): string {
  return count === 1
    ? m.web_core_usage_readings_left_one({}, { locale })
    : m.web_core_usage_readings_left_many({ count: count.toLocaleString(locale) }, { locale });
}

function attentionText(count: number, locale: ReturnType<typeof useLocale>): string {
  return count === 1
    ? m.web_core_usage_needs_attention_one({}, { locale })
    : m.web_core_usage_needs_attention_many({ count: count.toLocaleString(locale) }, { locale });
}

/** An explicit refresh is in flight: how many readings are still out. */
function FootReading({ viewModel }: { viewModel: ProviderUsageViewModel }) {
  const locale = useLocale();
  const left = viewModel.rows.filter(row => row.target.refreshing).length;
  return (
    <>
      <Spinner aria-hidden="true" className="size-3" />
      {left > 0 ? readingsLeftText(left, locale) : m.web_core_usage_reading({}, { locale })}
    </>
  );
}

/** When the numbers were read, and how many sign-ins wait for the operator. */
function FootUpdated({
  viewModel,
  daemonUnavailable,
}: {
  viewModel: ProviderUsageViewModel;
  daemonUnavailable: boolean;
}) {
  const locale = useLocale();
  const { readAt } = viewModel;
  const attention = countProviderUsageAttention(viewModel.rows);
  if (readAt === null && attention === 0) return null;
  return (
    <>
      <StatusDot
        className="shrink-0"
        size="sm"
        tone={attention > 0 || daemonUnavailable ? "warning" : "success"}
      />
      <span className="truncate">
        {readAt === null ? null : (
          <span
            className={cn(attention > 0 && "@max-[26rem]/usage:hidden")}
            data-slot="provider-usage-updated"
          >
            {m.web_core_usage_updated_at({ time: formatClock(readAt, locale) }, { locale })}
            {attention > 0 ? " · " : null}
          </span>
        )}
        {attention > 0 ? attentionText(attention, locale) : null}
      </span>
    </>
  );
}

/** Where the numbers stand: still reading, read at a time, or waiting for the operator. */
function FootStatus({
  viewModel,
  refreshing = false,
  daemonUnavailable = false,
}: ProviderUsagePanelProps) {
  const locale = useLocale();
  if (!viewModel) return m.web_core_usage_reading({}, { locale });
  if (refreshing && !daemonUnavailable) return <FootReading viewModel={viewModel} />;
  return <FootUpdated daemonUnavailable={daemonUnavailable} viewModel={viewModel} />;
}

function PanelFoot({ props, loading }: { props: ProviderUsagePanelProps; loading: boolean }) {
  const locale = useLocale();
  return (
    <footer className="flex min-h-11 shrink-0 items-center gap-1 border-t border-line ps-4 pe-2">
      <span
        className="flex min-w-0 flex-1 items-center gap-2 truncate text-meta text-muted-foreground tabular-nums"
        // The loading area is the one status region until the first read answers.
        role={loading ? undefined : "status"}
      >
        <FootStatus {...props} />
      </span>
      {props.onOpenUsage ? (
        <Button onClick={props.onOpenUsage} size="sm" variant="quiet">
          {m.web_core_open_usage({}, { locale })}
        </Button>
      ) : null}
    </footer>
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
  const hasRows = state === "ready" && model.total > 0;
  // Refresh is absent, not disabled, while the daemon is unreachable.
  const onRefresh = daemonUnavailable ? undefined : props.onRefresh;
  useProviderUsageShortcuts({
    enabled: props.shortcuts ?? false,
    onSearch: hasRows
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
        onOpenSettings={props.onOpenSettings}
        onRefresh={onRefresh}
        refreshing={refreshing}
        searchRef={searchRef}
        title={title}
      />
      {empty ? (
        <ProviderUsageEmpty
          message={props.errorMessage}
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
          <PanelFoot loading={loading} props={props} />
        </>
      )}
    </section>
  );
}
