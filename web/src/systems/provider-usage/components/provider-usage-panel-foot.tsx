import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, buttonVariants, cn, Icon, Spinner, StatusDot } from "@compozy/ui";

import type { ProviderProxyConnection } from "../hooks/use-provider-proxy";
import { formatClock } from "../lib/format";
import { needsManagementKey } from "../lib/proxy-state";
import { countProviderUsageAttention, type ProviderUsageViewModel } from "../lib/view-model";

function readingsLeftText(count: number, locale: Locale): string {
  return count === 1
    ? m.web_core_usage_readings_left_one({}, { locale })
    : m.web_core_usage_readings_left_many({ count: count.toLocaleString(locale) }, { locale });
}

function attentionText(count: number, locale: Locale): string {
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
function FootUpdated({ viewModel }: { viewModel: ProviderUsageViewModel }) {
  const locale = useLocale();
  const { readAt } = viewModel;
  const attention = countProviderUsageAttention(viewModel.rows);
  if (readAt === null && attention === 0) return null;
  return (
    <>
      <StatusDot className="shrink-0" size="sm" tone={attention > 0 ? "warning" : "success"} />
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

function FootLine({ tone, text }: { tone: "success" | "warning"; text: string }) {
  return (
    <>
      <StatusDot className="shrink-0" size="sm" tone={tone} />
      <span className="truncate">{text}</span>
    </>
  );
}

/** Where the numbers stand: still reading, read at a time, old, or waiting for the operator. */
function FootStatus({
  viewModel,
  refreshing,
  daemonUnavailable,
}: Omit<ProviderUsagePanelFootProps, "connection" | "loading" | "onOpenUsage">) {
  const locale = useLocale();
  if (!viewModel) return m.web_core_usage_reading({}, { locale });
  const { proxy } = viewModel;
  const old = daemonUnavailable || (proxy?.state === "offline" && proxy.readAt !== null);
  if (old) {
    return <FootLine text={m.web_core_usage_offline_last_known({}, { locale })} tone="warning" />;
  }
  if (refreshing) return <FootReading viewModel={viewModel} />;
  if (needsManagementKey(proxy)) {
    return <FootLine text={m.web_core_usage_proxy_connected({}, { locale })} tone="success" />;
  }
  return <FootUpdated viewModel={viewModel} />;
}

export interface ProviderUsagePanelFootProps {
  viewModel: ProviderUsageViewModel | null;
  /** The provider proxy itself, for the link to its own page. */
  connection?: ProviderProxyConnection;
  loading: boolean;
  refreshing: boolean;
  daemonUnavailable: boolean;
  onOpenUsage?: () => void;
}

/** The state of the numbers, then the ways out of the panel. */
export function ProviderUsagePanelFoot({
  connection,
  loading,
  onOpenUsage,
  ...status
}: ProviderUsagePanelFootProps) {
  const locale = useLocale();
  const pageUrl = status.viewModel?.proxy ? connection?.pageUrl : null;
  return (
    <footer className="flex min-h-11 shrink-0 items-center gap-1 border-t border-line ps-4 pe-2">
      <span
        className="flex min-w-0 flex-1 items-center gap-2 truncate text-meta text-muted-foreground tabular-nums"
        // The loading area is the one status region until the first read answers.
        role={loading ? undefined : "status"}
      >
        <FootStatus {...status} />
      </span>
      {onOpenUsage ? (
        <Button onClick={onOpenUsage} size="sm" variant="quiet">
          {m.web_core_open_usage({}, { locale })}
        </Button>
      ) : null}
      {pageUrl ? (
        <a
          className={buttonVariants({ size: "sm", variant: "quiet" })}
          href={pageUrl}
          rel="noreferrer"
          target="_blank"
        >
          {m.web_core_usage_proxy_open({}, { locale })}
          <Icon as={ArrowUpRight} />
        </a>
      ) : null}
    </footer>
  );
}
