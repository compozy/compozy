"use client";

import { useRender } from "@base-ui/react/use-render";
import * as React from "react";

import { cn } from "../../lib/utils";
import type { PillTone } from "./pill";

type IconComponent = React.ComponentType<{ className?: string; size?: number }>;

export interface TimelineEventProps extends Omit<useRender.ComponentProps<"li">, "title"> {
  /** Compact events share the second line between the description and metadata. */
  variant?: "default" | "compact";
  title: React.ReactNode;
  /** Body / description rendered under the title. */
  description?: React.ReactNode;
  /** Time stamp (relative or absolute) rendered top-right. */
  time?: React.ReactNode;
  /** Trailing meta row (kind chip, ids, etc.). */
  meta?: React.ReactNode;
  icon?: IconComponent;
  tone?: PillTone;
  /** Show or hide the leading column dot/icon. Defaults to true. */
  hasMarker?: boolean;
}

const TONE_DOT: Record<PillTone, string> = {
  neutral: "bg-muted-foreground",
  brand: "bg-brand",
  attn: "bg-attn",
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  info: "bg-info",
};

const TONE_ICON: Record<PillTone, string> = {
  neutral: "text-muted-foreground",
  brand: "text-brand",
  attn: "text-attn",
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
  info: "text-info",
};

function TimelineEvent({
  title,
  render,
  variant = "default",
  description,
  time,
  meta,
  icon: Icon,
  tone = "neutral",
  hasMarker = true,
  className,
  children,
  ...props
}: TimelineEventProps) {
  const compact = variant === "compact";
  const details = (
    <>
      {description ? (
        <p
          data-slot="timeline-event-description"
          className={cn(
            "text-form-label text-muted-foreground",
            compact ? "truncate" : "wrap-anywhere"
          )}
        >
          {description}
        </p>
      ) : null}
      {meta ? (
        <div
          data-slot="timeline-event-meta"
          className={cn(
            "min-w-0 text-form-hint text-subtle",
            compact
              ? "relative ms-auto max-w-1/2 truncate"
              : "flex flex-wrap items-center gap-2 wrap-anywhere"
          )}
        >
          {meta}
        </div>
      ) : null}
    </>
  );
  const body = (
    <>
      {hasMarker ? (
        <span
          aria-hidden="true"
          data-slot="timeline-event-marker"
          className="absolute start-2 top-2 inline-flex size-2 -translate-x-1/2 rtl:translate-x-1/2 items-center justify-center"
        >
          {Icon ? (
            <span
              className={cn(
                "inline-flex size-3 items-center justify-center rounded-full bg-canvas",
                TONE_ICON[tone]
              )}
            >
              <Icon className="size-3" />
            </span>
          ) : (
            <span className={cn("size-1.5 rounded-full", TONE_DOT[tone])} />
          )}
        </span>
      ) : null}
      <div
        data-slot="timeline-event-body"
        className={cn("flex min-w-0 flex-1 flex-col", compact ? "gap-0 py-1" : "gap-1 pb-3")}
      >
        <div
          className={cn("flex min-w-0 items-baseline gap-x-2 gap-y-0.5", !compact && "flex-wrap")}
        >
          <div
            data-slot="timeline-event-title"
            className={cn(
              "min-w-0 text-small-body font-medium tracking-eyebrow text-fg-strong",
              compact ? "flex-1 truncate" : "wrap-anywhere"
            )}
          >
            {title}
          </div>
          {time ? (
            <span
              data-slot="timeline-event-time"
              className={cn(
                "ms-auto min-w-0 font-mono text-mono-id tabular-nums text-subtle",
                compact ? "relative shrink-0" : "wrap-anywhere"
              )}
            >
              {time}
            </span>
          ) : null}
        </div>
        {compact && (description || meta) ? (
          <div className="flex min-w-0 items-center justify-between gap-2">{details}</div>
        ) : (
          details
        )}
        {children}
      </div>
    </>
  );
  return useRender({
    defaultTagName: "li",
    render,
    state: { slot: "timeline-event", tone, variant },
    props: {
      ...props,
      className: cn("relative flex min-w-0 gap-3 ps-6", className),
      children: body,
    },
  });
}

export { TimelineEvent };
