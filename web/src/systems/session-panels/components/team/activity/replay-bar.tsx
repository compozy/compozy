import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, PillGroup, RunCurve, Spinner } from "@compozy/ui";
import { Pause, Play } from "@compozy/ui/icons";

import { useShownClock, useShownTime, type ActivityModel } from "../../../hooks/use-activity-model";
import type { ActivityPages } from "../../../hooks/use-activity-pages";
import { workCounts, workersAt } from "../../../lib/team-run/activity-moment";
import { formatTeamClock, memberCount } from "../../../lib/team-run/format";
import {
  REPLAY_SPEEDS,
  type ReplaySpeed,
  type TeamActivityStore,
} from "../../../stores/team-activity-store";

const SAMPLES = 96;

function speedItems(locale: Locale) {
  return REPLAY_SPEEDS.map(speed => ({
    value: String(speed),
    label: m.swarm_activity_speed_value({ speed }, { locale }),
  }));
}

/** The loaded part begins later than the run. It says from when, and it offers the part before. */
function EarlierPart({ pages }: { pages: ActivityPages }) {
  const locale = useLocale();
  if (pages.startsAt === undefined) return null;
  const from = m.swarm_activity_from_time(
    { time: formatTeamClock(pages.startsAt, locale) },
    { locale }
  );
  return (
    <div
      className="flex min-h-8 flex-wrap items-center gap-x-2.5 gap-y-1 text-meta text-muted-foreground"
      data-testid="team-activity-from"
    >
      <span className="tabular-nums">{from}</span>
      {pages.loading ? (
        <span className="flex items-center gap-2" role="status">
          <Spinner aria-hidden="true" className="size-3.5" />
          {m.swarm_activity_loading_earlier({}, { locale })}
        </span>
      ) : null}
      {pages.failed ? (
        <>
          <span role="alert">{m.swarm_activity_earlier_failed({}, { locale })}</span>
          <Button onClick={pages.retry} size="sm" type="button" variant="secondary">
            {m.swarm_activity_try_again({}, { locale })}
          </Button>
        </>
      ) : null}
      {pages.canLoad && !pages.loading && !pages.failed ? (
        <Button onClick={pages.loadEarlier} size="sm" type="button" variant="quiet">
          {m.swarm_activity_load_earlier({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function PlayButton({ model, store }: Pick<ReplayBarProps, "model" | "store">) {
  const locale = useLocale();
  const { held, playing, waiting } = model.clock;
  const runs = playing || waiting;
  const label = runs
    ? m.swarm_activity_pause({}, { locale })
    : held
      ? m.swarm_activity_play_from_here({}, { locale })
      : m.swarm_activity_play({}, { locale });
  const Icon = runs ? Pause : Play;
  return (
    <Button
      aria-label={label}
      onClick={() => store.trigger.playToggled()}
      size="icon-sm"
      type="button"
      variant="secondary"
    >
      <Icon aria-hidden="true" />
    </Button>
  );
}

type ReplayClockProps = Pick<ReplayBarProps, "model" | "store">;

/** The moment in words: a clock time, or "Now" while the run goes on. */
function clockText({ clock, over }: ActivityModel, time: string, locale: Locale): string {
  return clock.held || over ? time : m.swarm_activity_now({}, { locale });
}

function ReplayTime({ model, store }: ReplayClockProps) {
  const locale = useLocale();
  const time = useShownClock(store, model);
  return (
    <span
      className="text-small-body font-medium text-fg-strong tabular-nums"
      data-testid="team-activity-time"
    >
      {clockText(model, time, locale)}
    </span>
  );
}

function ReplayCurve({
  model,
  store,
  counts,
  working,
}: ReplayClockProps & { counts: readonly number[]; working: string }) {
  const locale = useLocale();
  const { clock, over, range } = model;
  const at = useShownTime(store, model);
  const time = clockText(model, useShownClock(store, model), locale);
  return (
    <RunCurve
      compact
      counts={counts}
      label={m.swarm_activity_curve({}, { locale })}
      live={!over}
      onLive={() => store.trigger.liveRequested()}
      onSeek={next => store.trigger.seeked({ at: next, end: range.to })}
      position={clock.held ? at : null}
      range={range}
      valueText={
        clock.held || over ? m.swarm_activity_curve_value({ time, working }, { locale }) : time
      }
    />
  );
}

export interface ReplayBarProps {
  model: ActivityModel;
  pages: ActivityPages;
  store: TeamActivityStore;
}

/** The one clock of the tab: play the run again, or hold one moment for every chart. */
export function ReplayBar({ model, pages, store }: ReplayBarProps) {
  const locale = useLocale();
  const { clock, moment, over, people, range, shown } = model;
  const { counts, peak } = workCounts(shown.spans, people, range, SAMPLES);
  const working = workersAt(people, moment).length.toLocaleString(locale);
  const { held } = clock;
  const full = over && !held;
  const most = peak.toLocaleString(locale);
  const members = people.filter(person => !person.lead).length;
  return (
    <section
      aria-label={m.swarm_activity_replay({}, { locale })}
      className="flex flex-col gap-2.5 rounded-lg bg-card p-3 shadow-card"
      data-testid="team-activity-replay"
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2">
        <PlayButton model={model} store={store} />
        <p className="m-0 flex min-w-36 flex-1 flex-wrap items-baseline gap-x-2">
          <ReplayTime model={model} store={store} />
          <span className="truncate text-meta text-muted-foreground tabular-nums">
            {full
              ? m.swarm_activity_members_at_most(
                  { members: memberCount(members, locale), peak: most },
                  { locale }
                )
              : m.swarm_activity_working_at_most({ working, peak: most }, { locale })}
          </span>
        </p>
        {held ? (
          <>
            <PillGroup
              aria-label={m.swarm_activity_speed({}, { locale })}
              items={speedItems(locale)}
              onChange={next => store.trigger.speedChanged({ speed: Number(next) as ReplaySpeed })}
              size="sm"
              value={String(clock.speed)}
            />
            <Button
              onClick={() => store.trigger.liveRequested()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {over
                ? m.swarm_activity_show_all({}, { locale })
                : m.swarm_activity_back_to_now({}, { locale })}
            </Button>
          </>
        ) : null}
      </div>
      <ReplayCurve counts={counts} model={model} store={store} working={working} />
      <EarlierPart pages={pages} />
    </section>
  );
}
