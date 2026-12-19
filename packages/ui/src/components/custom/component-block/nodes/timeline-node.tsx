import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `timeline` node, ported from AffectUI `commit-trail-clean.tsx`:
 * - `steps`: a vertical hairline trail with state discs (`done` check, `current` ringed dot,
 *   `failed` cross, `upcoming` hollow circle) for deliveries, deploys, and pipelines;
 * - `agenda`: time-rail rows with a quiet indicator bar, people avatars, and a tag.
 */
import { BlockAvatar } from "./image-node";
import { Check, X } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { AvatarGroup } from "../../../avatar";
import { Pill, PillDot } from "../../pill";
import type { TimelineEntry, TimelineNode, TimelinePerson, TimelineState } from "../types";
import { BadgeNodeView } from "./badge-node";

const STATE_LABEL = {
  done: m.ui_content_done,
  current: m.ui_content_in_progress_2,
  upcoming: m.ui_content_upcoming,
  failed: m.ui_content_failed,
} satisfies Record<TimelineState, () => string>;

interface KeyedEntry {
  key: string;
  entry: TimelineEntry;
  last: boolean;
}

function keyEntries(entries: readonly TimelineEntry[]): KeyedEntry[] {
  const keyed: KeyedEntry[] = [];
  for (const [index, entry] of entries.entries()) {
    keyed.push({ key: `${index}:${entry.title}`, entry, last: index === entries.length - 1 });
  }
  return keyed;
}

function StepMarker({ state }: { state: TimelineState }) {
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

const AGENDA_BAR_CLASS = {
  current: "bg-info",
  failed: "bg-destructive",
  done: "bg-line-strong",
  upcoming: "bg-fg/35",
} satisfies Record<TimelineState, () => string>;

function agendaTimeClass(state: TimelineState): string {
  if (state === "current") return "text-info";
  return state === "done" ? "text-subtle" : "text-fg";
}

function AgendaTime({ time, end, state }: { time: string; end?: string; state: TimelineState }) {
  return (
    <div className="flex w-[76px] shrink-0 flex-col pt-0.5 text-transcript-caption leading-4 tabular-nums">
      <span className={cn("font-medium", agendaTimeClass(state))}>{time}</span>
      {end ? <span className="text-faint">{end}</span> : null}
    </div>
  );
}

function AgendaBody({ entry, state }: { entry: TimelineEntry; state: TimelineState }) {
  const locale = useLocale();
  return (
    <div className="min-w-0 flex-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span
          className={cn(
            "text-small-body leading-5 font-medium [overflow-wrap:anywhere]",
            state === "done" ? "text-muted-foreground" : "text-fg-strong"
          )}
        >
          {entry.title}
        </span>
        {state === "current" ? (
          <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone="info">
            <PillDot size="sm" tone="info" />
            {m.ui_content_now({}, { locale })}
          </Pill>
        ) : null}
        {state === "failed" ? (
          <span className="sr-only">{STATE_LABEL.failed({}, { locale })}</span>
        ) : null}
      </div>
      {entry.detail ? (
        <p className="m-0 mt-0.5 text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
          {entry.detail}
        </p>
      ) : null}
    </div>
  );
}

function AgendaTrailing({ people, tag }: { people: readonly TimelinePerson[]; tag?: string }) {
  if (people.length === 0 && !tag) return null;
  return (
    <div className="flex shrink-0 items-center gap-2 pt-0.5">
      {people.length > 0 ? (
        <AvatarGroup className="-space-x-1 *:data-[slot=avatar]:ring-card">
          {people.map(person => (
            <BlockAvatar
              key={`${person.name}:${person.image ?? ""}`}
              standalone
              name={person.name}
              image={person.image}
            />
          ))}
        </AvatarGroup>
      ) : null}
      {tag ? <BadgeNodeView label={tag} tone="neutral" /> : null}
    </div>
  );
}

function AgendaRow({ entry }: { entry: TimelineEntry }) {
  const state = entry.state ?? "upcoming";
  const current = state === "current";
  return (
    <li className={cn("flex min-h-12 items-start gap-3 py-2.5", current && "bg-surface-2/60")}>
      {entry.time ? <AgendaTime end={entry.end} state={state} time={entry.time} /> : null}
      <span
        aria-hidden="true"
        className={cn("mt-0.5 w-0.5 shrink-0 self-stretch rounded-full", AGENDA_BAR_CLASS[state])}
      />
      <AgendaBody entry={entry} state={state} />
      <AgendaTrailing people={(entry.people ?? []).slice(0, 4)} tag={entry.tag} />
    </li>
  );
}

function StepRow({ entry, last }: { entry: TimelineEntry; last: boolean }) {
  const locale = useLocale();
  const state = entry.state ?? "upcoming";
  return (
    <li className="relative grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-3 pb-4 last:pb-0">
      <div className="relative flex flex-col items-center self-stretch pt-0.5">
        <StepMarker state={state} />
        {last ? null : (
          <span
            aria-hidden="true"
            className={cn("mt-1 w-px flex-1", state === "done" ? "bg-fg/40" : "bg-line-soft")}
          />
        )}
      </div>
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={cn(
              "text-small-body leading-5 font-medium [overflow-wrap:anywhere]",
              state === "upcoming" ? "text-muted-foreground" : "text-fg-strong"
            )}
          >
            {entry.title}
          </span>
          <span className="sr-only">{STATE_LABEL[state]({}, { locale })}</span>
          {entry.tag ? <BadgeNodeView label={entry.tag} tone="neutral" /> : null}
        </div>
        {entry.detail ? (
          <p className="m-0 mt-0.5 text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
            {entry.detail}
          </p>
        ) : null}
      </div>
      {entry.time ? (
        <span
          className={cn(
            "shrink-0 pt-0.5 text-right text-transcript-caption leading-4 whitespace-nowrap tabular-nums",
            state === "current" ? "font-medium text-info" : "text-subtle"
          )}
        >
          {entry.time}
          {entry.end ? ` – ${entry.end}` : ""}
        </span>
      ) : (
        <span />
      )}
    </li>
  );
}

export function TimelineNodeView({ variant, entries }: TimelineNode["props"]) {
  if (entries.length === 0) return null;
  const keyed = keyEntries(entries);

  if (variant === "agenda") {
    return (
      <ol
        className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0"
        data-slot="component-block-timeline-agenda"
      >
        {keyed.map(({ key, entry }) => (
          <AgendaRow entry={entry} key={key} />
        ))}
      </ol>
    );
  }

  return (
    <ol className="m-0 flex list-none flex-col p-0" data-slot="component-block-timeline-steps">
      {keyed.map(({ key, entry, last }) => (
        <StepRow entry={entry} key={key} last={last} />
      ))}
    </ol>
  );
}
