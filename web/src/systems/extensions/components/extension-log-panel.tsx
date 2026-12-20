import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  Eyebrow,
  Section,
  SkeletonRegion,
  SkeletonText,
  Spinner,
  Switch,
} from "@compozy/ui";

import type { ExtensionLogsModel, ExtensionLogStreamStatus } from "../hooks/use-extension-logs";

const logClock = (locale: string) =>
  new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });

const statusTextForLocale = (locale = getLocale()): Record<ExtensionLogStreamStatus, string> => ({
  connecting: m.extensions_connecting_to_the_log_stream({}, { locale }),
  idle: m.extensions_not_following({}, { locale }),
  live: m.extensions_following_live({}, { locale }),
  paused: m.extensions_paused_showing_retained_lines({}, { locale }),
  reconnecting: m.extensions_reconnecting_showing_retained_lines({}, { locale }),
});

function formatLogClock(timestamp: string, clock: Intl.DateTimeFormat): string {
  const parsed = Date.parse(timestamp);
  return Number.isFinite(parsed) ? clock.format(parsed) : "--:--:--";
}

/**
 * Mirrors the daemon's redacted per-instance ring. Follow is operator-controlled, retained lines
 * survive a reconnect, and only the connection status is announced — never individual lines.
 */
export function ExtensionLogPanel({
  logs,
  name,
  bare = false,
}: {
  logs: ExtensionLogsModel;
  name: string;
  /** Drop the section chrome and card frame when nested in a framed surface. */
  bare?: boolean;
}) {
  const locale = useLocale();

  const followLabelId = `extension-logs-follow-${name}`;
  const body = (
    <div
      className={cn(!bare && "overflow-hidden rounded-lg bg-sunken")}
      data-testid="extension-logs-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-b border-line-soft px-4 py-2.5">
        <span
          className="flex min-w-0 items-center gap-2"
          data-testid="extension-logs-status"
          role="status"
        >
          {logs.status === "connecting" ? <Spinner aria-hidden="true" className="size-3" /> : null}
          <span className="text-pretty text-eyebrow text-muted-foreground">
            {statusTextForLocale(locale)[logs.status]}
          </span>
        </span>
        <span className="ms-auto flex shrink-0 items-center gap-2">
          <Eyebrow className="text-muted-foreground" id={followLabelId}>
            {m.extensions_follow({}, { locale })}
          </Eyebrow>
          <Switch
            aria-labelledby={followLabelId}
            checked={logs.follow}
            data-testid="extension-logs-follow"
            onCheckedChange={logs.setFollow}
          />
        </span>
      </div>
      <ExtensionLogBody logs={logs} />
    </div>
  );
  if (bare) return body;
  return <Section label={m.extensions_logs({}, { locale })}>{body}</Section>;
}

const LOG_SKELETON_IDS = ["log-skeleton-1", "log-skeleton-2", "log-skeleton-3"] as const;

/** Retained-line placeholders in the real two-line row: the clock and sequence, then the message. */
function ExtensionLogSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.extensions_loading_logs({}, { locale })}>
      <ol className="divide-y divide-line-soft">
        {LOG_SKELETON_IDS.map(id => (
          <li aria-hidden="true" className="grid animate-skeleton-reveal gap-1 px-4 py-2" key={id}>
            <span className="font-mono text-mono-id">
              <SkeletonText className="w-24" />
            </span>
            <span className="font-mono text-eyebrow">
              <SkeletonText className="w-full" />
            </span>
          </li>
        ))}
      </ol>
    </SkeletonRegion>
  );
}

function ExtensionLogBody({ logs }: { logs: ExtensionLogsModel }) {
  const locale = useLocale();

  const clock = logClock(locale);
  if (logs.isLoading && logs.entries.length === 0) {
    return <ExtensionLogSkeleton />;
  }
  if (logs.error && logs.entries.length === 0) {
    return (
      <div className="space-y-2 px-4 py-3">
        <p className="text-small-body font-medium text-destructive">
          {m.extensions_logs_could_not_be_loaded({}, { locale })}
        </p>
        <p className="text-eyebrow wrap-anywhere text-muted-foreground">{logs.error.message}</p>
        <Button onClick={logs.refetch} size="sm" type="button" variant="secondary">
          {m.extensions_retry_logs({}, { locale })}
        </Button>
      </div>
    );
  }
  if (logs.entries.length === 0) {
    return (
      <p className="px-4 py-3 text-small-body text-muted-foreground">
        {m.extensions_no_log_lines_have_been_recorded_for_this({}, { locale })}
      </p>
    );
  }
  return (
    <ol
      aria-live="off"
      className="max-h-64 divide-y divide-line-soft overflow-y-auto"
      data-testid="extension-logs-lines"
    >
      {logs.entries.map(entry => (
        <li
          className="grid grid-cols-1 gap-1 px-4 py-2"
          key={`${entry.stream_epoch}:${entry.sequence}`}
        >
          <span className="flex items-center gap-2 font-mono text-mono-id text-muted-foreground tabular-nums">
            <span>{formatLogClock(entry.timestamp, clock)}</span>
            <span aria-hidden="true">·</span>
            <span>{entry.sequence}</span>
          </span>
          <span className="wrap-anywhere font-mono text-eyebrow text-fg">{entry.message}</span>
        </li>
      ))}
    </ol>
  );
}
