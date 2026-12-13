import {
  Alert,
  AlertDescription,
  Button,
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
  return (
    <SkeletonRegion
      className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden px-4 py-3"
      data-testid="session-panel-opening"
      label={`Opening ${title} panel`}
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
  return (
    <Button
      data-testid="session-panel-retry"
      onClick={onRetry}
      size={size}
      type="button"
      variant={size === "xs" ? "outline" : "secondary"}
    >
      <RotateCcw aria-hidden="true" className={size === "xs" ? "size-3" : "size-3.5"} />
      Retry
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
  if (phase === "mismatch") {
    const details = failure?.details ?? {};
    return (
      <Empty
        className="px-6 py-10"
        data-testid="session-panel-mismatch"
        description={`The ${extensionName} extension uses another panel protocol version. Update CompozyOS or the extension so both use the same version.`}
        icon={Unplug}
        nextSteps={
          <VersionPair
            rows={[
              { label: "Extension protocol", value: detailVersion(details, "requested") },
              { label: "Host protocol", value: detailVersion(details, "host") },
            ]}
          />
        }
        size="compact"
        title="Panel protocol mismatch"
      />
    );
  }
  if (phase === "missing") {
    return (
      <Empty
        className="px-6 py-10"
        data-testid="session-panel-missing"
        description={`The ${extensionName} extension needs a part of the panel host that this version does not have. Update CompozyOS or use a version of the extension that fits.`}
        icon={Blocks}
        nextSteps={
          <VersionPair
            rows={[
              { label: "Required", value: missing.join(", ") },
              { label: "Host supports", value: hostSupports.join(", ") },
            ]}
          />
        }
        size="compact"
        title="Missing host capability"
      />
    );
  }
  const timedOut = phase === "timeout";
  return (
    <Empty
      action={
        failure?.code === "profile_switch_required" ? undefined : <RetryButton onRetry={onRetry} />
      }
      className="px-6 py-10"
      data-testid={timedOut ? "session-panel-timeout" : "session-panel-unavailable"}
      description={
        timedOut
          ? `The ${extensionName} extension did not answer in time. Your session is not affected.`
          : (failure?.message ?? `The ${extensionName} extension is not available.`)
      }
      icon={timedOut ? ClockAlert : TriangleAlert}
      size="compact"
      title={timedOut ? `${title} panel timed out` : `${title} panel is not available`}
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
          The {extensionName} extension stopped. This is the last update. Your session keeps
          running.
        </AlertDescription>
        <RetryButton onRetry={onRetry} size="xs" />
      </div>
    </Alert>
  );
}

export function PanelDimmed({ children }: { children: ReactNode }) {
  return (
    <div aria-disabled="true" className="pointer-events-none opacity-45 select-none" inert>
      {children}
    </div>
  );
}

/** `reconnecting`: a quiet cue beside the title; no band and no error state. */
export function PanelReconnectingCue() {
  return (
    <span
      className="inline-flex items-center gap-1.5 text-micro text-subtle"
      data-testid="session-panel-reconnecting"
      role="status"
    >
      <Spinner aria-hidden="true" className="size-3" />
      <span>Reconnecting</span>
    </span>
  );
}
