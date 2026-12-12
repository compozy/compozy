"use client";

import * as React from "react";

import { cn } from "../../lib/utils";
import type { PillTone } from "./pill";

type IconComponent = React.ComponentType<{ className?: string; size?: number }>;

export interface TimelineEventProps extends Omit<React.ComponentProps<"li">, "title"> {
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
  return (
    <li
      data-slot="timeline-event"
      data-tone={tone}
      className={cn("relative flex min-w-0 gap-3 ps-6", className)}
      {...props}
    >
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
      <div data-slot="timeline-event-body" className="flex min-w-0 flex-1 flex-col gap-1 pb-3">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <div
            data-slot="timeline-event-title"
            className="min-w-0 wrap-anywhere text-small-body font-medium tracking-eyebrow text-fg-strong"
          >
            {title}
          </div>
          {time ? (
            <span
              data-slot="timeline-event-time"
              className="ms-auto min-w-0 wrap-anywhere font-mono text-mono-id tabular-nums text-subtle"
            >
              {time}
            </span>
          ) : null}
        </div>
        {description ? (
          <p
            data-slot="timeline-event-description"
            className="text-form-label wrap-anywhere text-muted-foreground"
          >
            {description}
          </p>
        ) : null}
        {meta ? (
          <div
            data-slot="timeline-event-meta"
            className="flex min-w-0 flex-wrap items-center gap-2 wrap-anywhere text-form-hint text-subtle"
          >
            {meta}
          </div>
        ) : null}
        {children}
      </div>
    </li>
  );
}

export { TimelineEvent };
