import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { cn, PillGroup } from "@compozy/ui";
import {
  ChartBar,
  Coins,
  ListTree,
  MessagesSquare,
  Network,
  type LucideIcon,
} from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { useEffect, useRef } from "react";

import { useActivityModel, type ActivityModel } from "../../../hooks/use-activity-model";
import type { ActivityPages } from "../../../hooks/use-activity-pages";
import type { ActivityPairs } from "../../../hooks/use-activity-pairs";
import { useReplayClock } from "../../../hooks/use-replay-clock";
import { isOlderTurn } from "../../../lib/team-run/activity-moment";
import { memberTalk, pairsOf, talkMessages } from "../../../lib/team-run/activity-talk";
import { tokenRowsAt } from "../../../lib/team-run/activity-tokens";
import type { TeamActivity, TeamActivityView, TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { SideColumn } from "../parts/side-column";
import { ActivitySide } from "./activity-side";
import { MapView } from "./map-view";
import { MessagesView } from "./messages-view";
import { ReplayBar } from "./replay-bar";
import { TimelineView } from "./timeline-view";
import { TokensView } from "./tokens-view";
import { TraceView } from "./trace-view";

/** From this width the column beside the chart is visible. It is the 56rem of `team-panel`. */
const WIDE_PX = 896;

const VIEWS: readonly {
  view: TeamActivityView;
  icon: LucideIcon;
  word: typeof m.swarm_activity_view_timeline;
}[] = [
  { view: "timeline", icon: ChartBar, word: m.swarm_activity_view_timeline },
  { view: "trace", icon: ListTree, word: m.swarm_activity_view_trace },
  { view: "map", icon: Network, word: m.swarm_activity_view_map },
  { view: "messages", icon: MessagesSquare, word: m.swarm_activity_view_messages },
  { view: "tokens", icon: Coins, word: m.swarm_activity_view_tokens },
];

function viewItems(locale: Locale) {
  return VIEWS.map(({ view, icon: Icon, word }) => ({
    value: view,
    label: (
      <span className="flex items-center gap-1.5">
        <Icon aria-hidden="true" className="size-3.5" />
        {word({}, { locale })}
      </span>
    ),
  }));
}

function sideLabel({ view, turn }: ActivityModel, locale: Locale): string {
  if (view === "map") return m.swarm_activity_side_pairs({}, { locale });
  if (view === "messages") return m.swarm_activity_side_message({}, { locale });
  if (view === "tokens") return m.swarm_activity_side_members({}, { locale });
  return turn === null
    ? m.swarm_activity_side_moment({}, { locale })
    : m.swarm_activity_side_turn({}, { locale });
}

/**
 * A narrow panel shows the column under the map and the tokens, and the turn over the chart. The turn
 * holds its own place there, so the column leaves no box.
 */
function sideClass({ view, turn, moment }: ActivityModel): string {
  if (view === "map" || view === "tokens") return "px-5 pb-6";
  const picked = view !== "messages" && moment.spans.some(span => span.id === turn);
  return picked ? "contents @min-[56rem]/team-panel:block" : "hidden @min-[56rem]/team-panel:block";
}

/** The bar above tells that an older part loads or failed. This one tells that no older part can come. */
function TurnTooOld({ model, pages }: { model: ActivityModel; pages: ActivityPages }) {
  const locale = useLocale();
  if (pages.loading || pages.failed || !isOlderTurn(model.held, model)) return null;
  return (
    <p className="m-0 text-small-body text-muted-foreground" role="status">
      {m.swarm_activity_turn_too_old({}, { locale })}
    </p>
  );
}

export interface ActivityViewProps {
  run: TeamRun;
  activity: TeamActivity;
  nav: TeamNav;
  now: number;
  store: TeamActivityStore;
  pages: ActivityPages;
  morePairs: ActivityPairs;
}

/** The charts of a run that has a turn. */
function ActivityCharts({ run, activity, nav, now, store, pages, morePairs }: ActivityViewProps) {
  const locale = useLocale();
  const ref = useRef<HTMLDivElement>(null);
  const model = useActivityModel(store, run, now);
  const { clock, moment, people, range, shown, turn, view } = model;
  useReplayClock({
    playing: clock.playing,
    speed: clock.speed,
    length: range.to - range.from,
    ref,
    onTick: by => store.trigger.ticked({ by, end: range.to }),
  });
  const turnShows = moment.spans.some(span => span.id === turn);
  // On a narrow panel the turn covers the lower part, so the picked bar moves above it. The turn can
  // come with an older page.
  useEffect(() => {
    if (!turnShows) return;
    ref.current?.querySelector("[data-selected]")?.scrollIntoView({ block: "nearest" });
  }, [turn, turnShows]);

  // A wide panel reads the message beside the chart. A narrow one has no room for both, and the chart
  // does not have a message that is older than the loaded part.
  const readMessage = (message: number) => {
    const narrow = (ref.current?.clientWidth ?? 0) < WIDE_PX;
    const loaded = moment.marks.some(mark => mark.number === message);
    if (narrow || !loaded) nav.openMessage(message);
    else store.trigger.messagePicked({ message });
  };
  const pickTurn = (id: string) => store.trigger.turnPicked({ turn: id });
  const messages = memberTalk(talkMessages(moment.marks));
  const pairs = pairsOf(moment, activity, morePairs.pairs);
  const tokens = tokenRowsAt(activity, people, moment, shown.spans);
  return (
    <div
      className="flex min-h-full flex-[1_0_auto] flex-col @min-[56rem]/team-panel:grid @min-[56rem]/team-panel:grid-cols-[minmax(0,1fr)_minmax(20rem,32%)]"
      data-testid="team-activity"
      ref={ref}
    >
      <div className="flex min-w-0 flex-col">
        <div className="sticky top-0 z-20 flex flex-col gap-3 bg-background px-5 pt-4 pb-3 @min-[56rem]/team-panel:px-8">
          <ReplayBar model={model} pages={pages} store={store} />
          <div className="-mx-5 overflow-x-auto px-5">
            <PillGroup
              aria-label={m.swarm_activity_view_label({}, { locale })}
              className="self-start"
              items={viewItems(locale)}
              onChange={next => store.trigger.viewChanged({ view: next })}
              size="sm"
              value={view}
            />
          </div>
        </div>
        <div
          className={cn(
            "flex min-w-0 flex-1 flex-col gap-4 px-5 pt-1 pb-6 @min-[56rem]/team-panel:px-8",
            // The clock covers the top of the panel, and the open turn covers the bottom of a narrow one.
            "[&_[data-selected]]:scroll-mt-52 [&_[data-selected]]:scroll-mb-96 @min-[56rem]/team-panel:[&_[data-selected]]:scroll-mb-4"
          )}
        >
          {view === "timeline" || view === "trace" ? (
            <TurnTooOld model={model} pages={pages} />
          ) : null}
          {view === "timeline" ? (
            <TimelineView
              model={model}
              nav={nav}
              onPickTurn={pickTurn}
              onReadMessage={readMessage}
              run={run}
              store={store}
            />
          ) : null}
          {view === "trace" ? <TraceView model={model} nav={nav} run={run} store={store} /> : null}
          {view === "map" ? (
            <MapView model={model} nav={nav} pairs={pairs} run={run} store={store} />
          ) : null}
          {view === "messages" ? <MessagesView model={model} onReadMessage={readMessage} /> : null}
          {view === "tokens" ? (
            <TokensView cut={activity.tokensCut} model={model} rows={tokens} run={run} />
          ) : null}
        </div>
      </div>
      <SideColumn
        className={cn(
          "@min-[56rem]/team-panel:px-6 @min-[56rem]/team-panel:pt-5 @min-[56rem]/team-panel:pb-8",
          sideClass(model)
        )}
        label={sideLabel(model, locale)}
      >
        <ActivitySide
          messages={messages}
          model={model}
          morePairs={morePairs}
          nav={nav}
          onReadMessage={readMessage}
          pages={pages}
          pairs={pairs}
          run={run}
          store={store}
          tokens={tokens}
        />
      </SideColumn>
    </div>
  );
}

/** The run as pictures. One clock moves every chart and the column beside it. */
export function ActivityView(props: ActivityViewProps) {
  const locale = useLocale();
  const empty = useSelector(props.store, ({ context }) => context.held.spans.length === 0);
  if (!empty) return <ActivityCharts {...props} />;
  return (
    <p className="m-0 px-5 py-6 text-small-body text-muted-foreground" data-testid="team-activity">
      {m.swarm_activity_no_turns({}, { locale })}
    </p>
  );
}
