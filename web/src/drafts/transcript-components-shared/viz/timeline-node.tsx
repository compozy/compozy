/**
 * AffectUI `commit-trail-clean.tsx` + `aui-event` / `aui-timeline` port.
 *
 * Two variants:
 * - `steps`: vertical hairline trail with state discs (`done` check, `current` ringed accent dot,
 *   `failed` destructive cross, `upcoming` hollow muted circle) for deliveries, deploys, pipelines.
 * - `agenda`: time-rail rows with a quiet left indicator bar (`current` emphasized), attendees as
 *   overlapping photo avatars, and category/channel badges for calendars and content schedules.
 */
import { Check, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Avatar, AvatarFallback, Pill, cn } from "@compozy/ui";

import type { CardBadgeProps, TimelineNode, TimelineState } from "../types";

const PILL_TONE_MAP = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  return `${parts[0]![0] ?? ""}${parts[parts.length - 1]![0] ?? ""}`.toUpperCase();
}

function AttendeeAvatar({ name, image }: { name: string; image?: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <Avatar className="size-5 shrink-0 ring-2 ring-card data-[size=sm]:size-5" size="sm">
      {image && !failed ? (
        <img
          alt={name}
          className="aspect-square size-full rounded-full object-cover"
          decoding="sync"
          loading="eager"
          onError={() => setFailed(true)}
          referrerPolicy="no-referrer"
          src={image}
          title={name}
        />
      ) : (
        <AvatarFallback className="text-count" title={name}>
          {initialsOf(name)}
        </AvatarFallback>
      )}
    </Avatar>
  );
}

function StepMarker({ state = "upcoming" }: { state?: TimelineState }) {
  if (state === "done") {
    return (
      <span
        aria-hidden="true"
        className="relative z-10 flex size-4 shrink-0 items-center justify-center rounded-full bg-fg text-canvas"
      >
        <Check className="size-2.5" strokeWidth={2.5} />
      </span>
    );
  }
  if (state === "current") {
    return (
      <span
        aria-hidden="true"
        className="relative z-10 flex size-4 shrink-0 items-center justify-center rounded-full bg-info-tint ring-2 ring-card"
      >
        <span className="size-2 rounded-full bg-info" />
      </span>
    );
  }
  if (state === "failed") {
    return (
      <span
        aria-hidden="true"
        className="relative z-10 flex size-4 shrink-0 items-center justify-center rounded-full bg-destructive text-canvas"
      >
        <X className="size-2.5" strokeWidth={2.5} />
      </span>
    );
  }
  return (
    <span
      aria-hidden="true"
      className="relative z-10 flex size-4 shrink-0 items-center justify-center rounded-full border border-line-strong bg-card"
    />
  );
}

function TagPill({ tag }: { tag: string | CardBadgeProps }) {
  const badge: CardBadgeProps = typeof tag === "string" ? { label: tag, tone: "neutral" } : tag;
  const tone = PILL_TONE_MAP[badge.tone ?? "neutral"];
  return (
    <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone={tone}>
      {badge.tone && badge.tone !== "neutral" ? <Pill.Dot size="sm" tone={tone} /> : null}
      <span>{badge.label}</span>
    </Pill>
  );
}

export function TimelineNodeView({ variant, entries }: TimelineNode["props"]) {
  if (entries.length === 0) return null;

  if (variant === "agenda") {
    return (
      <ol
        className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0"
        data-slot="component-block-timeline-agenda"
      >
        {entries.map(entry => {
          const isCurrent = entry.state === "current";
          const isDone = entry.state === "done";
          const barClass = isCurrent
            ? "bg-info"
            : entry.state === "failed"
              ? "bg-destructive"
              : isDone
                ? "bg-line-strong"
                : "bg-fg/35";

          return (
            <li
              className={cn(
                "flex min-h-12 items-start gap-3 py-2.5 transition-colors duration-100",
                isCurrent && "-mx-2 rounded-sm bg-surface-2/60 px-2"
              )}
              key={entry.id ?? `${entry.time ?? ""}-${entry.title}`}
            >
              {/* Left time rail + vertical accent bar */}
              {entry.time ? (
                <div className="flex w-[76px] shrink-0 flex-col pt-0.5 text-transcript-caption leading-4 tabular-nums">
                  <span
                    className={cn(
                      "font-medium",
                      isCurrent ? "text-info" : isDone ? "text-subtle" : "text-fg"
                    )}
                  >
                    {entry.time}
                  </span>
                  {entry.end ? <span className="text-faint">{entry.end}</span> : null}
                </div>
              ) : null}

              <span
                aria-hidden="true"
                className={cn("mt-0.5 w-0.5 shrink-0 self-stretch rounded-full", barClass)}
              />

              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span
                    className={cn(
                      "text-small-body leading-5 font-medium [overflow-wrap:anywhere]",
                      isDone ? "text-muted-foreground" : "text-fg-strong"
                    )}
                  >
                    {entry.title}
                  </span>
                  {isCurrent ? (
                    <Pill
                      className="rounded-xxs px-1.5 font-medium"
                      form="tint"
                      size="xs"
                      tone="info"
                    >
                      <Pill.Dot size="sm" tone="info" />
                      Now
                    </Pill>
                  ) : null}
                </div>
                {entry.detail ? (
                  <p className="m-0 mt-0.5 text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
                    {entry.detail}
                  </p>
                ) : null}
              </div>

              <div className="flex shrink-0 items-center gap-2 pt-0.5">
                {entry.avatars && entry.avatars.length > 0 ? (
                  <div className="flex -space-x-1.5">
                    {entry.avatars.slice(0, 4).map((person, pIdx) => (
                      <AttendeeAvatar
                        image={person.image}
                        key={`${person.name}-${pIdx}`}
                        name={person.name}
                      />
                    ))}
                  </div>
                ) : null}
                {entry.tag ? <TagPill tag={entry.tag} /> : null}
              </div>
            </li>
          );
        })}
      </ol>
    );
  }

  return (
    <ol className="m-0 flex list-none flex-col p-0" data-slot="component-block-timeline-steps">
      {entries.map((entry, index) => {
        const isLast = index === entries.length - 1;
        const state = entry.state ?? "upcoming";
        const isDone = state === "done";
        const isCurrent = state === "current";
        const isUpcoming = state === "upcoming";

        return (
          <li
            className="relative grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-3 pb-4 last:pb-0"
            key={entry.id ?? entry.title}
          >
            {/* Vertical rail column */}
            <div className="relative flex flex-col items-center self-stretch pt-0.5">
              <StepMarker state={state} />
              {!isLast ? (
                <span
                  aria-hidden="true"
                  className={cn("mt-1 w-px flex-1", isDone ? "bg-fg/40" : "bg-line-soft")}
                />
              ) : null}
            </div>

            {/* Title & detail */}
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span
                  className={cn(
                    "text-small-body leading-5 font-medium [overflow-wrap:anywhere]",
                    isUpcoming ? "text-muted-foreground" : "text-fg-strong"
                  )}
                >
                  {entry.title}
                </span>
                {entry.tag ? <TagPill tag={entry.tag} /> : null}
              </div>
              {entry.detail ? (
                <p className="m-0 mt-0.5 text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
                  {entry.detail}
                </p>
              ) : null}
            </div>

            {/* Right timestamp */}
            {entry.time ? (
              <span
                className={cn(
                  "shrink-0 pt-0.5 text-right text-transcript-caption leading-4 whitespace-nowrap tabular-nums",
                  isCurrent ? "font-medium text-info" : "text-subtle"
                )}
              >
                {entry.time}
              </span>
            ) : (
              <span />
            )}
          </li>
        );
      })}
    </ol>
  );
}
