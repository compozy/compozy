import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * Non-content states for `ComponentBlock`: the card-sized pending skeleton, the one-line
 * failure notice keyed by the daemon error code, and the node-limit fallback. Copy comes from
 * the transcript-components user stories; no raw codes or JSON paths reach the UI.
 */
import { CircleSlash, ClockAlert, RefreshCw, TriangleAlert, type LucideIcon } from "../../../icons";
import { cn } from "../../../lib/utils";
import { Card, CardAction, CardContent, CardFooter, CardHeader } from "../../card";
import { Skeleton, SkeletonRegion, SkeletonText } from "../../skeleton";
import { Marker } from "../marker";
import { ProvenanceMark } from "./provenance-footer";
import type { ComponentBlockErrorCode, ComponentProvenance } from "./types";

const FACT_CELLS = ["first", "second", "third"] as const;

export interface ComponentBlockLoadingProps {
  /** Accessible name of the loading region. */
  label?: string;
  /** Daemon-known provenance shown in the footer while the body loads. */
  provenance?: ComponentProvenance;
  /**
   * `true` draws a hairline section inside a parent card (an extension node of an `openui`
   * fence) instead of a card.
   */
  nested?: boolean;
  className?: string;
}

function FactCellsSkeleton() {
  return (
    <div className="grid grid-cols-1 divide-y divide-line-soft overflow-hidden rounded-md bg-surface-2/60 shadow-hairline-inset @[360px]/card:grid-cols-3 @[360px]/card:divide-x @[360px]/card:divide-y-0">
      {FACT_CELLS.map(cell => (
        <div className="flex flex-col gap-1.5 px-3.5 py-2.5" key={cell}>
          <Skeleton className="h-2.5 w-14 rounded-xs" />
          <Skeleton className="h-4 w-24 rounded-xs" />
        </div>
      ))}
    </div>
  );
}

function NestedLoading({ label, provenance, className }: ComponentBlockLoadingProps) {
  const locale = useLocale();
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
                className="mt-0.5 flex size-5 shrink-0 items-center justify-center"
                title={m.ui_content_from({ extensionTitle: provenance.extensionTitle }, { locale })}
              >
                <ProvenanceMark className="size-4" provenance={provenance} />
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
        <FactCellsSkeleton />
      </section>
    </SkeletonRegion>
  );
}

/** Card-sized pending skeleton that reserves the footprint of a resolved card. */
export function ComponentBlockLoading({
  label: providedLabel,
  provenance,
  nested = false,
  className,
}: ComponentBlockLoadingProps) {
  const locale = useLocale();
  const label =
    providedLabel === undefined ? m.ui_content_loading_component({}, { locale }) : providedLabel;
  if (nested) return <NestedLoading className={className} label={label} provenance={provenance} />;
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
          <FactCellsSkeleton />
          <div className="flex flex-col gap-2">
            <SkeletonText className="text-small-body" lastLineWidth={0.82} lines={2} />
            <SkeletonText className="text-small-body" lastLineWidth={0.68} lines={2} />
          </div>
          <div className="flex items-center gap-2 pt-0.5">
            <Skeleton className="h-button-sm w-28 rounded-pill" />
            <Skeleton className="h-button-sm w-20 rounded-pill" />
          </div>
        </CardContent>
        <CardFooter className="px-4 py-2.5 text-meta text-subtle">
          {provenance ? (
            <span className="inline-flex min-w-0 items-center gap-1.5">
              <ProvenanceMark provenance={provenance} />
              <span className="truncate">
                {m.ui_content_from_2({}, { locale })}{" "}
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

interface NoticeCopy {
  icon: LucideIcon;
  tone: "warning" | "neutral";
  reason: typeof m.ui_content_the_extension_didnt_respond_in_time;
}

const NOTICE_COPY: Record<ComponentBlockErrorCode, NoticeCopy> = {
  component_render_timeout: {
    icon: ClockAlert,
    tone: "warning",
    reason: m.ui_content_the_extension_didnt_respond_in_time,
  },
  component_extension_unavailable: {
    icon: ClockAlert,
    tone: "warning",
    reason: m.ui_content_the_extension_didnt_respond_in_time,
  },
  component_block_invalid: {
    icon: TriangleAlert,
    tone: "warning",
    reason: m.ui_content_the_extension_returned_an_invalid_component,
  },
  component_extension_inactive: {
    icon: CircleSlash,
    tone: "neutral",
    reason: m.ui_content_the_extension_is_disabled,
  },
  component_render_interrupted: {
    icon: RefreshCw,
    tone: "neutral",
    reason: m.ui_content_rendering_was_interrupted,
  },
};

export interface ComponentBlockNoticeProps {
  /** Component title from the manifest, for example "Linear issue". */
  title: string;
  /** Daemon error code of the failed render. */
  code: ComponentBlockErrorCode;
  /**
   * `true` draws the notice as a hairline row inside a parent card (an extension node in an
   * `openui` fence). An inactive extension then reads "{title} unavailable: …".
   */
  inline?: boolean;
  className?: string;
}

/** One quiet sentence for a render failure. Tone stays in the glyph; there is no retry link. */
export function ComponentBlockNotice({
  title,
  code,
  inline = false,
  className,
}: ComponentBlockNoticeProps) {
  const locale = useLocale();
  const copy = NOTICE_COPY[code] ?? NOTICE_COPY.component_block_invalid;
  const Glyph = copy.icon;
  const sentence =
    inline && code === "component_extension_inactive" ? (
      <span>
        <b>{title}</b> {m.ui_content_unavailable({}, { locale })} {copy.reason({}, { locale })}
      </span>
    ) : (
      <span>
        {m.ui_content_couldnt_show({}, { locale })} <b>{title}</b>: {copy.reason({}, { locale })}
      </span>
    );
  const marker = (
    <Marker
      className={cn(
        inline ? "items-center py-0.5" : "max-w-[640px] items-center",
        !inline && className
      )}
      data-code={code}
      data-slot="component-block-notice"
      icon={<Glyph aria-hidden="true" />}
      tone={copy.tone}
    >
      {sentence}
    </Marker>
  );
  if (!inline) return marker;
  return <section className={cn("border-t border-line-soft pt-2.5", className)}>{marker}</section>;
}

/** One quiet row for each extension node past the per-fence limit. */
export function ComponentBlockLimitNotice({ className }: { className?: string }) {
  const locale = useLocale();
  return (
    <section
      className={cn("border-t border-line-soft pt-2.5", className)}
      data-slot="component-block-limit-fallback"
    >
      <p className="m-0 py-0.5 text-meta text-subtle">
        {m.ui_content_component_not_shown_limit_reached({}, { locale })}
      </p>
    </section>
  );
}
