import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, RefreshCw } from "@compozy/ui/icons";

import { Button, Skeleton, cn } from "@compozy/ui";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

export interface ScopedComputerSkeletonProps {
  computerName: string;
  computerId?: string;
  rows?: number;
  className?: string;
}

/**
 * Per-computer loading placeholder (`_uiux.md` U5). Keeps local and other
 * connected computers interactive while one computer is still loading.
 */
export function ScopedComputerSkeleton({
  computerName,
  computerId,
  rows = 2,
  className,
}: ScopedComputerSkeletonProps) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "flex flex-col gap-1.5 rounded-md border border-line-soft bg-surface-2/40 px-2.5 py-2",
        className
      )}
      data-computer-id={computerId}
      data-testid={
        computerId ? `computer-loading-skeleton-${computerId}` : "computer-loading-skeleton"
      }
      role="status"
    >
      <span className="text-micro leading-snug wrap-anywhere text-muted-foreground rtl:text-right rtl:[unicode-bidi:plaintext]">
        {m.computers_loading_sessions_from({}, { locale })}
        {computerName}…
      </span>
      {Array.from({ length: rows }, (_, index) => (
        <Skeleton className="h-5 w-full rounded" key={index} />
      ))}
    </div>
  );
}

export interface ScopedComputerErrorProps {
  computerName: string;
  computerId?: string;
  onRetry: () => void;
  denied?: boolean;
  className?: string;
}

/**
 * Per-computer inline failure or access-denial row (`_uiux.md` U5, `#540`). Other computers stay
 * usable while transient failures offer Retry and permission denials show no Retry button.
 */
export function ScopedComputerError({
  computerName,
  computerId,
  onRetry,
  denied = false,
  className,
}: ScopedComputerErrorProps) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "flex min-w-0 items-center justify-between gap-2 rounded-md border border-line bg-surface-2/70 px-2.5 py-1.5 text-eyebrow text-muted-foreground",
        className
      )}
      data-computer-id={computerId}
      data-testid={
        computerId
          ? `${denied ? "computer-load-denied" : "computer-load-error"}-${computerId}`
          : denied
            ? "computer-load-denied"
            : "computer-load-error"
      }
      role={denied ? "status" : "alert"}
    >
      <span className="flex min-w-0 items-center gap-1.5">
        <AlertCircle aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
        <span className="min-w-0 text-pretty wrap-anywhere rtl:text-right rtl:[unicode-bidi:plaintext]">
          {computerId === LOCAL_COMPUTER_ID
            ? denied
              ? m.computers_local_sessions_denied({}, { locale })
              : m.computers_local_sessions_failed({}, { locale })
            : denied
              ? m.computers_access_to_sessions_on_computer_name_was_denied(
                  { computer_name: computerName },
                  { locale }
                )
              : m.computers_couldnt_load_sessions_from_computer_name(
                  { computer_name: computerName },
                  { locale }
                )}
        </span>
      </span>
      {denied ? null : (
        <Button className="min-h-6" onClick={onRetry} size="xs" type="button" variant="secondary">
          <RefreshCw aria-hidden="true" data-icon="inline-start" />
          {m.computers_retry({}, { locale })}
        </Button>
      )}
    </div>
  );
}

export interface ScopedComputerFailureItem {
  id: string;
  name: string;
  retry: () => void;
  denied?: boolean;
}

/** Compact strip above Kanban columns when one or more remote computers failed or were denied. */
export function ScopedComputerBoardFailureStrip({
  failures,
  className,
}: {
  failures: readonly ScopedComputerFailureItem[];
  className?: string;
}) {
  if (failures.length === 0) return null;
  return (
    <div
      className={cn("flex flex-wrap items-center gap-2 px-4 pt-2", className)}
      data-testid="board-computer-failures"
    >
      {failures.map(failure => (
        <ScopedComputerError
          computerId={failure.id}
          computerName={failure.name}
          denied={failure.denied}
          key={failure.id}
          onRetry={failure.retry}
        />
      ))}
    </div>
  );
}
