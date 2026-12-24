import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertDescription,
  Button,
  cn,
  Empty,
  MonoId,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Spinner,
} from "@compozy/ui";
import { Blocks, ClockAlert, RotateCcw, TriangleAlert, Unplug } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { PanelFailure } from "../lib/panel-session";

const SKELETON_ROWS = ["r1", "r2", "r3"] as const;

/** `opening`: the loaded panel's geometry with no content yet. */
export function PanelOpeningSkeleton({ title }: { title: string }) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden px-4 py-3"
      data-testid="session-panel-opening"
      label={m.panels_opening_title_panel({ title }, { locale })}
    >
      <div className="flex flex-col gap-1.5">
        <SkeletonText className="w-40 text-item-title" />
        <SkeletonText className="w-3/5 text-meta" />
      </div>
      {SKELETON_ROWS.map(row => (
        <div className="flex flex-col gap-1.5" key={row}>
          <SkeletonText className="w-24 text-eyebrow" />
          <Skeleton className="h-9 w-full rounded-md" />
        </div>
      ))}
    </SkeletonRegion>
  );
}

function RetryButton({ onRetry, size = "sm" }: { onRetry: () => void; size?: "xs" | "sm" }) {
  const locale = useLocale();

  return (
    <Button
      data-testid="session-panel-retry"
      onClick={onRetry}
      size={size}
      type="button"
      variant={size === "xs" ? "outline" : "secondary"}
    >
      <RotateCcw aria-hidden="true" className={size === "xs" ? "size-3" : "size-3.5"} />
      {m.panels_retry({}, { locale })}
    </Button>
  );
}

function VersionPair({ rows }: { rows: readonly { label: string; value: string }[] }) {
  return (
    <dl className="mt-1 grid w-full max-w-xs grid-cols-[minmax(0,1fr)_minmax(0,auto)] gap-x-4 gap-y-1.5 rounded-md border border-line bg-sunken px-3.5 py-2.5 text-left text-micro">
      {rows.map(row => (
        <div className="contents" key={row.label}>
          <dt className="text-muted-foreground">{row.label}</dt>
          <dd className="m-0 min-w-0 text-right wrap-anywhere">
            <MonoId value={row.value} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

function detailVersion(details: Record<string, unknown>, key: string): string {
  const value = details[key];
  return typeof value === "number" || typeof value === "string" ? `v${value}` : "unknown";
}

/** A panel that never drew: timeout, version mismatch, missing requirement or another failure. */
export function PanelBlockedState({
  phase,
  title,
  extensionName,
  failure,
  missing,
  hostSupports,
  onRetry,
}: {
  phase: "timeout" | "mismatch" | "missing" | "unavailable";
  title: string;
  extensionName: string;
  failure: PanelFailure | null;
  missing: readonly string[];
  hostSupports: readonly string[];
  onRetry: () => void;
}) {
  const locale = useLocale();

  if (phase === "mismatch") {
    const details = failure?.details ?? {};
    return (
      <Empty
        className="px-6 py-10"
        data-testid="session-panel-mismatch"
        description={m.panels_the_extension_name_extension_uses_another_panel_protocol(
          { extension_name: extensionName },
          { locale }
        )}
        icon={Unplug}
        nextSteps={
          <VersionPair
            rows={[
              {
                label: m.panels_extension_protocol({}, { locale }),
                value: detailVersion(details, "requested"),
              },
              {
                label: m.panels_host_protocol({}, { locale }),
                value: detailVersion(details, "host"),
              },
            ]}
          />
        }
        size="compact"
        title={m.panels_panel_protocol_mismatch({}, { locale })}
      />
    );
  }
  if (phase === "missing") {
    return (
      <Empty
        className="px-6 py-10"
        data-testid="session-panel-missing"
        description={m.panels_the_extension_name_extension_needs_a_part_of(
          { extension_name: extensionName },
          { locale }
        )}
        icon={Blocks}
        nextSteps={
          <VersionPair
            rows={[
              { label: m.panels_required({}, { locale }), value: missing.join(", ") },
              { label: m.panels_host_supports({}, { locale }), value: hostSupports.join(", ") },
            ]}
          />
        }
        size="compact"
        title={m.panels_missing_host_capability({}, { locale })}
      />
    );
  }
  const timedOut = phase === "timeout";
  const message =
    failure?.code === "not_connected"
      ? m.panels_this_window_isnt_connected_to_the_project_yet({}, { locale })
      : (failure?.message ??
        (failure?.code === "unavailable"
          ? m.panels_the_panel_is_unavailable({}, { locale })
          : undefined));
  return (
    <Empty
      action={
        failure?.code === "profile_switch_required" ? undefined : <RetryButton onRetry={onRetry} />
      }
      className="px-6 py-10"
      data-testid={timedOut ? "session-panel-timeout" : "session-panel-unavailable"}
      description={
        timedOut
          ? m.panels_the_extension_name_extension_did_not_answer_in(
              { extension_name: extensionName },
              { locale }
            )
          : (message ??
            m.panels_the_extension_name_extension_is_not_available(
              { extension_name: extensionName },
              { locale }
            ))
      }
      icon={timedOut ? ClockAlert : TriangleAlert}
      size="compact"
      title={
        timedOut
          ? m.panels_title_panel_timed_out({ title }, { locale })
          : m.panels_title_panel_is_not_available({ title }, { locale })
      }
    />
  );
}

/** `crashed`: one calm error band over the last good content, which stays dimmed and inert. */
export function PanelCrashBand({
  extensionName,
  onRetry,
}: {
  extensionName: string;
  onRetry: () => void;
}) {
  const locale = useLocale();

  return (
    <Alert
      className="shrink-0 rounded-none border-x-0 border-t-0 px-4 py-2.5"
      data-testid="session-panel-crash-band"
      role="alert"
      variant="destructive"
    >
      <TriangleAlert aria-hidden="true" className="size-4" />
      <div className="flex min-w-0 flex-1 items-start justify-between gap-3">
        <AlertDescription className="min-w-0 flex-1 text-micro leading-relaxed wrap-anywhere text-fg">
          {m.panels_the({}, { locale })} {extensionName}{" "}
          {m.panels_extension_stopped_this_is_the_last_update_your({}, { locale })}
        </AlertDescription>
        <RetryButton onRetry={onRetry} size="xs" />
      </div>
    </Alert>
  );
}

export function PanelDimmed({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div
      aria-disabled="true"
      className={cn("pointer-events-none opacity-45 select-none", className)}
      inert
    >
      {children}
    </div>
  );
}

/** A crashed panel shows the crash band above its dimmed header. */
export function PanelHeaderSlot({ header, crash }: { header: ReactNode; crash?: ReactNode }) {
  if (!crash) return header;
  return (
    <>
      {crash}
      {header ? <PanelDimmed>{header}</PanelDimmed> : null}
    </>
  );
}

/** `reconnecting`: a quiet cue beside the title; no band and no error state. */
export function PanelReconnectingCue() {
  const locale = useLocale();

  return (
    <span
      className="inline-flex items-center gap-1.5 text-micro text-subtle"
      data-testid="session-panel-reconnecting"
      role="status"
    >
      <Spinner aria-hidden="true" className="size-3" />
      <span>{m.panels_reconnecting({}, { locale })}</span>
    </span>
  );
}
