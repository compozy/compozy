/**
 * Pending skeleton and render-failure marker states for `ComponentBlockView` (map §3.6).
 * Split from `component-block-view.tsx` to keep every source file comfortably under 500 lines.
 */
import {
  CircleSlash,
  ClockAlert,
  RefreshCw,
  TriangleAlert,
  type LucideIcon,
} from "@compozy/ui/icons";

import {
  Card,
  CardAction,
  CardContent,
  CardFooter,
  CardHeader,
  Marker,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  cn,
  type MarkerTone,
} from "@compozy/ui";

import { ExtensionMark } from "./extension-mark";
import type { ComponentFailureReason, ComponentProvenance } from "./types";

/**
 * Card-sized pending skeleton (visualization-map §3.6).
 * Matches the resolved Linear card footprint (~360 px: header, 3-col raised fact strip, tag pills,
 * 4 prose lines, actions, and real provenance footer when known by the daemon) using `@compozy/ui`
 * `SkeletonRegion` + `Skeleton`.
 */
export function ComponentBlockSkeleton({
  label = "Loading card",
  nested = false,
  provenance,
  className,
}: {
  label?: string;
  nested?: boolean;
  /** Daemon-known provenance rendered directly in the footer while the card body loads. */
  provenance?: ComponentProvenance;
  className?: string;
}) {
  if (nested) {
    return (
      <SkeletonRegion className={cn("min-w-0", className)} label={label}>
        <section
          className="flex min-w-0 flex-col gap-2.5 border-t border-line-soft pt-3"
          data-slot="component-block-nested-skeleton"
        >
          <div className="flex min-w-0 items-start justify-between gap-2.5">
            <div className="flex min-w-0 flex-1 items-start gap-2.5">
              {provenance ? (
                <span
                  className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-muted-foreground"
                  title={`From ${provenance.extensionTitle}`}
                >
                  <ExtensionMark
                    extensionId={provenance.extensionId}
                    extensionTitle={provenance.extensionTitle}
                    size="xs"
                  />
                </span>
              ) : (
                <Skeleton className="mt-0.5 size-5 shrink-0 rounded-xs" />
              )}
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                <Skeleton className="h-4 w-3/4 max-w-72 rounded-xs" />
                <Skeleton className="h-3 w-36 rounded-xs" />
              </div>
            </div>
            <Skeleton className="mt-0.5 h-pill-xs w-20 shrink-0 rounded-xxs" />
          </div>
          <div className="grid grid-cols-1 divide-y divide-line-soft overflow-hidden rounded-md bg-surface-2/60 shadow-hairline-inset @[360px]/card:grid-cols-3 @[360px]/card:divide-x @[360px]/card:divide-y-0">
            {[0, 1, 2].map(cell => (
              <div className="flex flex-col gap-1.5 px-3.5 py-2.5" key={cell}>
                <Skeleton className="h-2.5 w-14 rounded-xs" />
                <Skeleton className="h-4 w-24 rounded-xs" />
              </div>
            ))}
          </div>
        </section>
      </SkeletonRegion>
    );
  }

  return (
    <SkeletonRegion
      className={cn("@container/card w-full max-w-[640px] min-w-0", className)}
      label={label}
    >
      <Card className="gap-3 py-3.5" data-slot="component-block-skeleton">
        <CardHeader className="gap-x-3 gap-y-0.5 px-4">
          <div className="flex min-w-0 items-start gap-2.5">
            <Skeleton className="mt-0.5 size-5 shrink-0 rounded-xs" />
            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
              <Skeleton className="h-4 w-3/4 max-w-80 rounded-xs" />
              <Skeleton className="h-3 w-40 rounded-xs" />
            </div>
          </div>
          <CardAction className="pt-0.5">
            <Skeleton className="h-pill-xs w-20 rounded-xxs" />
          </CardAction>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 px-4">
          <div className="grid grid-cols-1 divide-y divide-line-soft overflow-hidden rounded-md bg-surface-2/60 shadow-hairline-inset @[360px]/card:grid-cols-3 @[360px]/card:divide-x @[360px]/card:divide-y-0">
            {[0, 1, 2].map(cell => (
              <div className="flex flex-col gap-1.5 px-3.5 py-2.5" key={cell}>
                <Skeleton className="h-2.5 w-14 rounded-xs" />
                <Skeleton className="h-4 w-24 rounded-xs" />
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Skeleton className="h-pill-xs w-16 rounded-xxs" />
            <Skeleton className="h-pill-xs w-8 rounded-xxs" />
            <Skeleton className="h-pill-xs w-16 rounded-xxs" />
          </div>
          <div className="flex flex-col gap-2">
            <SkeletonText className="text-small-body" lastLineWidth={0.82} lines={2} />
            <SkeletonText className="text-small-body" lastLineWidth={0.68} lines={2} />
          </div>
          <div className="flex items-center gap-2 pt-0.5">
            <Skeleton className="h-button-sm w-28 rounded-pill" />
            <Skeleton className="h-button-sm w-28 rounded-pill" />
            <Skeleton className="h-button-sm w-20 rounded-pill" />
          </div>
        </CardContent>
        <CardFooter className="px-4 py-2.5 text-meta text-subtle">
          {provenance ? (
            <span className="inline-flex min-w-0 items-center gap-1.5">
              <ExtensionMark
                extensionId={provenance.extensionId}
                extensionTitle={provenance.extensionTitle}
                size="xs"
              />
              <span className="truncate">
                From{" "}
                <span className="font-medium text-muted-foreground">
                  {provenance.extensionTitle}
                </span>
              </span>
            </span>
          ) : (
            <div className="flex items-center gap-2">
              <Skeleton className="size-3.5 rounded-xs" />
              <Skeleton className="h-3 w-24 rounded-xs" />
            </div>
          )}
        </CardFooter>
      </Card>
    </SkeletonRegion>
  );
}

interface FailureDescriptor {
  icon: LucideIcon;
  tone: MarkerTone;
  reasonText: string;
}

/** Plain one-sentence notices from `_user_stories.md` (US-003) and `_dx.md` errors. */
const FAILURE_COPY: Record<ComponentFailureReason, FailureDescriptor> = {
  timeout: {
    icon: ClockAlert,
    tone: "warning",
    reasonText: "the extension didn't respond in time.",
  },
  invalid: {
    icon: TriangleAlert,
    tone: "warning",
    reasonText: "the extension returned an invalid component.",
  },
  unavailable: {
    icon: ClockAlert,
    tone: "warning",
    reasonText: "the extension didn't respond in time.",
  },
  disabled: {
    icon: CircleSlash,
    tone: "neutral",
    reasonText: "the extension is disabled.",
  },
  interrupted: {
    icon: RefreshCw,
    tone: "neutral",
    reasonText: "rendering was interrupted.",
  },
};

export interface ComponentBlockFailureNoticeProps {
  /** Component title from manifest, e.g. "Linear issue", "CI run", "Sentry error". */
  componentTitle: string;
  reason: ComponentFailureReason;
  className?: string;
}

/**
 * Quiet one-line render-failure notice composed from `@compozy/ui` `Marker` (map §3.6, US-003).
 * Tone stays in the 12 px glyph only; never an `Alert`, never a red card, no fake Retry link,
 * and no raw JSON paths in product UI.
 */
export function ComponentBlockFailureNotice({
  componentTitle,
  reason,
  className,
}: ComponentBlockFailureNoticeProps) {
  const descriptor = FAILURE_COPY[reason];
  const Glyph = descriptor.icon;

  return (
    <Marker
      className={cn("max-w-[640px] items-center", className)}
      data-reason={reason}
      data-slot="component-block-failure"
      icon={<Glyph aria-hidden="true" />}
      tone={descriptor.tone}
    >
      <span>
        Couldn&apos;t show <b>{componentTitle}</b>: {descriptor.reasonText}
      </span>
    </Marker>
  );
}

/**
 * One-line unavailable notice for an extension node referenced inside an `openui` fence while
 * its extension is disabled (US-004.EC-5). Renders as a hairline section inside a parent card.
 */
export function ComponentBlockFenceUnavailableNotice({
  componentTitle,
  className,
}: {
  componentTitle: string;
  className?: string;
}) {
  return (
    <section
      className={cn("border-t border-line-soft pt-2.5", className)}
      data-slot="component-block-fence-unavailable"
    >
      <Marker
        className="items-center py-0.5"
        icon={<CircleSlash aria-hidden="true" />}
        tone="neutral"
      >
        <span>
          <b>{componentTitle}</b> unavailable: the extension is disabled.
        </span>
      </Marker>
    </section>
  );
}

/**
 * One-line fallback for each extension node after the 20-node limit in an `openui` fence
 * (US-004.EC-3). Renders as a hairline-divided quiet row aligned with the card's text column.
 */
export function ComponentBlockLimitFallback({ className }: { className?: string }) {
  return (
    <section
      className={cn("border-t border-line-soft pt-2.5", className)}
      data-slot="component-block-limit-fallback"
    >
      <p className="m-0 py-0.5 text-meta text-subtle">Component not shown (limit reached)</p>
    </section>
  );
}
