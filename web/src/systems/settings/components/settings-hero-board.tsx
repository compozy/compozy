import type { ReactNode } from "react";

import { cn, Pill, Skeleton, SkeletonText, type PillTone } from "@compozy/ui";

export interface SettingsHeroStat {
  key: string;
  label: ReactNode;
  value: ReactNode;
  /** Quiet second line under the value (e.g. "1,231 received · 27 rejected"). */
  sub?: ReactNode;
}

export interface SettingsHeroBoardProps {
  /** State sentence next to the dot, e.g. "Automation running" / "Mesh ready". */
  state: ReactNode;
  tone: PillTone;
  /** Pulse the state dot while the engine is live. */
  pulse?: boolean;
  /** Optional status pill on the right edge. Omit it when the state sentence already says it. */
  pill?: ReactNode;
  /** Optional live line after the state, e.g. "Next run in 12 min". */
  sub?: ReactNode;
  /** Optional stat cells; omit them when another row on the page already owns the counts. */
  stats?: ReadonlyArray<SettingsHeroStat>;
  "data-testid"?: string;
}

const HERO_BOARD_CLASS = "flex flex-col gap-4 rounded-lg bg-card shadow-card p-4";

/**
 * Page-top status board (prototype `.board` / `.mesh`): live state line with
 * a pulse dot, optionally over a status pill and big stat cells. Values must come
 * from runtime data — the board renders state, never invents it.
 */
export function SettingsHeroBoard({
  state,
  tone,
  pulse = false,
  pill,
  sub,
  stats = [],
  "data-testid": testId,
}: SettingsHeroBoardProps) {
  return (
    <section className={HERO_BOARD_CLASS} data-testid={testId ?? "settings-hero-board"}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
        <Pill.Dot pulse={pulse} tone={tone} />
        <span className="min-w-0 wrap-anywhere text-item-title font-medium text-fg">{state}</span>
        {sub ? <span className="text-form-label tabular-nums text-subtle">{sub}</span> : null}
        {pill ? (
          <span className="ms-auto shrink-0">
            <Pill form="plain" tone={tone}>
              {pill}
            </Pill>
          </span>
        ) : null}
      </div>
      {stats.length > 0 ? (
        <div
          className={cn(
            "grid grid-cols-1 gap-4 border-t border-line-soft pt-3.5",
            stats.length >= 3 ? "@lg:grid-cols-3" : "@sm:grid-cols-2"
          )}
        >
          {stats.map(stat => (
            <div className="flex min-w-0 flex-col gap-0.5" key={stat.key}>
              <span className="wrap-anywhere text-metric-value font-semibold tabular-nums text-fg">
                {stat.value}
              </span>
              <span className="wrap-anywhere text-form-label text-muted-foreground">
                {stat.label}
              </span>
              {stat.sub ? (
                <span className="wrap-anywhere text-form-hint text-subtle">{stat.sub}</span>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}
    </section>
  );
}

/** The status line of the board in skeleton form: a dot and the state sentence's placeholder. */
export function SettingsHeroBoardSkeleton() {
  return (
    <section aria-hidden="true" className={HERO_BOARD_CLASS}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
        <Skeleton className="size-2 shrink-0 rounded-full" />
        <SkeletonText className="w-56 text-item-title font-medium" />
        <SkeletonText className="w-40 text-form-label" />
      </div>
    </section>
  );
}
