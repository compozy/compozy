import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, ReactNode } from "react";
import { Bell, Check, CircleAlert } from "@compozy/ui/icons";

import { Button, cn, Empty, Eyebrow, Icon, SkeletonRegion } from "@compozy/ui";

import {
  hasBulkClearableNotifications,
  type OsAttentionRow,
  type OsAttentionSections,
} from "../lib/attention-model";
import { AttentionBellRow, AttentionBellRowSkeleton } from "./attention-bell-row";

function BellSection({
  label,
  rows,
  onSelect,
  testId,
  onAcknowledge,
  disabled,
}: {
  label: string;
  rows: readonly OsAttentionRow[];
  onSelect: (row: OsAttentionRow) => void;
  testId: string;
  onAcknowledge?: (row?: OsAttentionRow) => void;
  disabled: boolean;
}) {
  const locale = useLocale();
  if (rows.length === 0) return null;
  return (
    <section
      className="flex flex-col border-line pt-1.5 first:pt-0 [&+&]:mt-1 [&+&]:border-t"
      data-testid={testId}
    >
      <Eyebrow className="flex items-center gap-1.5 px-2.5 pt-1.5 pb-1 text-subtle">
        {label}
        <span className="font-mono text-meta text-muted-foreground tabular-nums">
          {rows.length}
        </span>
      </Eyebrow>
      {rows.map(row => (
        <div
          className="flex min-w-0 items-start"
          key={row.notificationId ?? `${row.kind}:${row.id}`}
        >
          <AttentionBellRow
            row={row}
            // A layout upgrade has nowhere to open: activating it marks it read.
            onSelect={row.kind === "layout-upgrade" ? next => onAcknowledge?.(next) : onSelect}
          />
          <Button
            size="icon-sm"
            variant="quiet"
            aria-label={m.shell_mark_as_read({ title: row.title }, { locale })}
            disabled={disabled || !row.notificationId || !onAcknowledge}
            onClick={() => onAcknowledge?.(row)}
          >
            <Check aria-hidden="true" />
          </Button>
        </div>
      ))}
    </section>
  );
}

export interface AttentionBellProps extends Omit<ComponentProps<"div">, "onSelect"> {
  sections: OsAttentionSections;
  total?: number;
  page?: { number: number; canAdvance: boolean; onChange: (page: number) => void };
  pending?: boolean;
  error?: string | null;
  onAcknowledge?: (row?: OsAttentionRow) => void;
  /** False when no row can be cleared in one go: Clear all hides instead of doing nothing. */
  clearable?: boolean;
  sessionsDisconnected: boolean;
  loopRequestsDisconnected?: boolean;
  loading: boolean;
  onSelect: (row: OsAttentionRow) => void;
  /** Devices that wait for a confirmation, above the scripts. */
  devices?: ReactNode;
  deviceCount?: number;
  /** Scripts waiting for approval, grouped above Needs you; they never mark notifications read. */
  scripts?: ReactNode;
  scriptCount?: number;
  /** The scripts' list never loaded, so the bell can't call itself quiet. */
  scriptsUnavailable?: boolean;
}

/** Acknowledgement removes notifications while source actions remain available in their owning app. */
export function AttentionBell({
  sections,
  total,
  page,
  pending = false,
  error,
  onAcknowledge,
  clearable,
  sessionsDisconnected,
  loopRequestsDisconnected = false,
  loading,
  onSelect,
  devices,
  deviceCount = 0,
  scripts,
  scriptCount = 0,
  scriptsUnavailable = false,
  className,
  ...props
}: AttentionBellProps) {
  const locale = useLocale();
  const disconnected = sessionsDisconnected || loopRequestsDisconnected;
  const shown = sections.needsYou.length + sections.finished.length;
  const empty = shown === 0;
  const waiting = deviceCount + scriptCount;
  const quiet = empty && (page?.number ?? 1) === 1 && waiting === 0 && !scriptsUnavailable;
  const showClearAll = !empty && !loading && (clearable ?? hasBulkClearableNotifications(sections));

  return (
    <div
      className={cn("flex min-h-0 flex-col", className)}
      data-testid="os-attention-bell"
      {...props}
    >
      {showClearAll ? (
        <div className="flex flex-wrap items-center justify-end gap-2 border-b border-line px-1 pb-2">
          <Button
            size="sm"
            variant="ghost"
            disabled={pending || disconnected || !onAcknowledge}
            onClick={() => onAcknowledge?.()}
          >
            {pending ? m.shell_clearing({}, { locale }) : m.shell_clear_all({}, { locale })}
          </Button>
        </div>
      ) : null}
      <BellNotices
        error={error}
        total={total}
        shown={shown}
        sessionsDisconnected={sessionsDisconnected}
        loopRequestsDisconnected={loopRequestsDisconnected}
        scriptsUnavailable={scriptsUnavailable}
      />
      <div className="-mx-1 flex max-h-96 min-h-0 flex-col overflow-y-auto overscroll-contain">
        {devices}
        {scripts}
        <BellSection
          label={m.shell_needs_you({}, { locale })}
          rows={sections.needsYou}
          onSelect={onSelect}
          onAcknowledge={onAcknowledge}
          disabled={pending || disconnected}
          testId="os-bell-needs-you"
        />
        <BellSection
          label={m.shell_finished({}, { locale })}
          rows={sections.finished}
          onSelect={onSelect}
          onAcknowledge={onAcknowledge}
          disabled={pending || disconnected}
          testId="os-bell-finished"
        />
        {!loading && quiet && !disconnected ? (
          <Empty
            data-testid="os-bell-empty"
            icon={Bell}
            size="compact"
            fill={false}
            className="py-7"
            title={m.shell_all_quiet({}, { locale })}
            description={m.shell_no_unread_notifications({}, { locale })}
          />
        ) : null}
        {loading && quiet ? (
          <SkeletonRegion label={m.shell_loading_notifications({}, { locale })}>
            <AttentionBellRowSkeleton />
            <AttentionBellRowSkeleton />
          </SkeletonRegion>
        ) : null}
      </div>
      {page && (page.number > 1 || page.canAdvance) ? (
        <div className="flex items-center justify-between gap-2 border-t border-line pt-2">
          <Button
            size="sm"
            variant="ghost"
            disabled={pending || page.number <= 1}
            onClick={() => page.onChange(page.number - 1)}
          >
            {m.shell_bell_newer({}, { locale })}
          </Button>
          <span className="text-small-body text-subtle">
            {m.shell_bell_page({ number: page.number.toLocaleString(locale) }, { locale })}
          </span>
          <Button
            size="sm"
            variant="ghost"
            disabled={pending || !page.canAdvance}
            onClick={() => page.onChange(page.number + 1)}
          >
            {m.shell_bell_older({}, { locale })}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function BellNotices({
  error,
  total,
  shown,
  sessionsDisconnected,
  loopRequestsDisconnected,
  scriptsUnavailable,
}: Pick<
  AttentionBellProps,
  "error" | "total" | "sessionsDisconnected" | "loopRequestsDisconnected" | "scriptsUnavailable"
> & { shown: number }) {
  const locale = useLocale();
  const disconnected = Boolean(
    sessionsDisconnected || loopRequestsDisconnected || scriptsUnavailable
  );
  return (
    <>
      {error ? (
        <p role="alert" className="px-2 py-2 wrap-anywhere text-small-body text-destructive">
          {error}
        </p>
      ) : null}
      {total !== undefined && total > shown ? (
        <p className="px-2 py-2 text-eyebrow text-subtle">
          {m.shell_of_shown(
            { shown: shown.toLocaleString(locale), total: total.toLocaleString(locale) },
            { locale }
          )}
        </p>
      ) : null}
      {disconnected ? (
        <div
          role="status"
          className="flex items-start gap-2 rounded-md border border-warning/30 bg-warning-tint px-2.5 py-2 text-small-body text-warning"
          data-testid="os-bell-disconnected"
        >
          <Icon as={CircleAlert} size="sm" className="mt-0.5 shrink-0" />
          <span>{m.shell_some_notifications_cant_update_right_now({}, { locale })}</span>
        </div>
      ) : null}
    </>
  );
}
