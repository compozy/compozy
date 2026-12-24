import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import {
  Button,
  cn,
  PillGroup,
  Spinner,
  TalkTable,
  type TalkMessage,
  type TalkPair,
} from "@compozy/ui";
import { ArrowRightLeft, ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import type { ActivityPages } from "../../../hooks/use-activity-pages";
import type { ActivityPairs } from "../../../hooks/use-activity-pairs";
import { talkNodes } from "../../../lib/team-run/activity-nodes";
import { personById } from "../../../lib/team-run/activity-people";
import { pairCount, pairMessages, rankedPairs } from "../../../lib/team-run/activity-talk";
import type { TeamPair } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";
import { ActivityMark } from "./activity-mark";
import { PairMessages } from "./pair-messages";

const TOP = 6;

function viewItems(locale: Locale) {
  return [
    { value: "bars" as const, label: m.swarm_activity_pairs_bars({}, { locale }) },
    { value: "table" as const, label: m.swarm_activity_pairs_table({}, { locale }) },
  ];
}

interface PairRowProps {
  pair: TalkPair;
  /** Count of the heaviest pair. */
  most: number;
  model: ActivityModel;
  open: boolean;
  onToggle: () => void;
}

/** One pair with its count. The color is the one of the member that is not the lead. */
function PairRow({ pair, most, model, open, onToggle }: PairRowProps) {
  const locale = useLocale();
  const { a, b } = pair;
  const count = pairCount(pair);
  const first = personById(model.people, a);
  const second = personById(model.people, b);
  const color = (first?.lead ? second : first)?.color ?? "var(--color-group-quiet)";
  return (
    <button
      aria-expanded={open}
      className="-mx-2 grid min-h-13 w-[calc(100%+1rem)] grid-cols-[2.75rem_minmax(0,1fr)_auto_1rem] items-center gap-x-2.5 rounded-md px-2 py-2 text-left text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
      onClick={onToggle}
      type="button"
    >
      <span className="flex items-center -space-x-1.5">
        <MemberMark name={a} size={22} />
        <MemberMark name={b} size={22} />
      </span>
      <span className="flex min-w-0 flex-col gap-1.5">
        <span className="break-words text-fg">
          {m.swarm_activity_pair_and(
            { first: first?.name ?? a, second: second?.name ?? b },
            { locale }
          )}
        </span>
        <span aria-hidden="true" className="h-1 rounded-pill bg-surface-2">
          <span
            className="block h-full rounded-pill"
            style={{ width: `${(count / most) * 100}%`, background: color }}
          />
        </span>
      </span>
      <span className="min-w-6 text-right text-meta text-muted-foreground tabular-nums">
        {count.toLocaleString(locale)}
      </span>
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "size-3.5 text-subtle transition-transform duration-fast ease-out",
          open && "rotate-90"
        )}
      />
    </button>
  );
}

/** The pairs after the heaviest ones come by page. */
function MorePairs({ more }: { more: ActivityPairs }) {
  const locale = useLocale();
  if (more.loading) {
    return (
      <p className="m-0 flex items-center gap-2 text-meta text-muted-foreground" role="status">
        <Spinner aria-hidden="true" className="size-3.5" />
        {m.swarm_activity_pairs_loading({}, { locale })}
      </p>
    );
  }
  if (more.failed) {
    return (
      <div className="flex flex-wrap items-center gap-2 text-meta text-muted-foreground">
        <span role="alert">{m.swarm_activity_pairs_failed({}, { locale })}</span>
        <Button onClick={more.retry} size="sm" type="button" variant="secondary">
          {m.swarm_activity_try_again({}, { locale })}
        </Button>
      </div>
    );
  }
  if (!more.more) return null;
  return (
    <Button
      className="-ml-2.5 self-start"
      onClick={more.loadMore}
      size="sm"
      type="button"
      variant="quiet"
    >
      {m.swarm_activity_pairs_more({}, { locale })}
    </Button>
  );
}

export interface TopLinksProps {
  model: ActivityModel;
  store: TeamActivityStore;
  /** Talk between the members until the moment. */
  messages: readonly TalkMessage[];
  /** Counts of the program. Without them the list counts `messages`. */
  pairs: readonly TeamPair[] | undefined;
  more: ActivityPairs;
  pages: ActivityPages;
  onReadMessage: (number: number) => void;
}

interface PairViewProps extends Pick<
  TopLinksProps,
  "model" | "store" | "messages" | "pages" | "onReadMessage"
> {
  /** All loaded pairs, the heaviest first. */
  ranked: readonly TeamPair[];
}

function isPicked({ a, b }: TalkPair, { pair }: ActivityModel): boolean {
  return pair?.a === a && pair.b === b;
}

/** The messages of the open pair. */
function PairTalk({
  pair,
  model,
  messages,
  pages,
  onReadMessage,
}: Omit<PairViewProps, "ranked" | "store"> & { pair: TeamPair }) {
  return (
    <PairMessages
      messages={pairMessages(messages, pair)}
      onReadMessage={onReadMessage}
      pages={pages}
      pair={pair}
      people={model.people}
    />
  );
}

/** Who writes to whom, with the messages of the picked pair under the table. */
function PairTable({
  pairs,
  ranked,
  store,
  ...talk
}: PairViewProps & Pick<TopLinksProps, "pairs">) {
  const locale = useLocale();
  const { messages, model } = talk;
  const { moment, pair: selected, people, shown } = model;
  const open = ranked.find(pair => isPicked(pair, model));
  // A pair from the map or from the bars has no direction, so the table marks one that has messages.
  const from = open && (selected?.from ?? (open.ab > 0 ? open.a : open.b));
  return (
    <>
      <TalkTable
        messages={messages}
        nodes={talkNodes(people, moment, shown.spans, locale)}
        now={moment.at}
        onSelect={next =>
          store.trigger.pairPicked({
            pair:
              next &&
              (next.from < next.to
                ? { a: next.from, b: next.to, from: next.from }
                : { a: next.to, b: next.from, from: next.from }),
          })
        }
        pairs={pairs}
        renderMark={(id, size) => <ActivityMark id={id} people={people} size={size} />}
        selected={open && from ? { from, to: from === open.a ? open.b : open.a } : null}
      />
      {open ? <PairTalk {...talk} pair={open} /> : null}
    </>
  );
}

/** The heaviest pairs and the picked one, or all pairs. */
function PairBars({
  all,
  most,
  ranked,
  store,
  ...talk
}: PairViewProps & Pick<PairRowProps, "most"> & { all: boolean }) {
  const { model } = talk;
  const listed = all
    ? ranked
    : ranked.filter((pair, index) => index < TOP || isPicked(pair, model));
  return (
    <ul className="m-0 flex list-none flex-col p-0">
      {listed.map(pair => {
        const open = isPicked(pair, model);
        return (
          <li key={`${pair.a}|${pair.b}`}>
            <PairRow
              model={model}
              most={most}
              onToggle={() => store.trigger.pairPicked({ pair: open ? null : pair })}
              open={open}
              pair={pair}
            />
            {open ? <PairTalk {...talk} pair={pair} /> : null}
          </li>
        );
      })}
    </ul>
  );
}

function PairsToggle({
  all,
  count,
  onToggle,
}: {
  all: boolean;
  count: number;
  onToggle: () => void;
}) {
  const locale = useLocale();
  return (
    <Button
      className="-ml-2.5 self-start"
      onClick={onToggle}
      size="sm"
      type="button"
      variant="quiet"
    >
      {all
        ? m.swarm_activity_pairs_fewer({}, { locale })
        : m.swarm_activity_pairs_all({ count: count.toLocaleString(locale) }, { locale })}
    </Button>
  );
}

/** The pairs that write the most, as bars or as a table. A pair opens to its own messages. */
export function TopLinks({ pairs, more, ...view }: TopLinksProps) {
  const locale = useLocale();
  const [all, setAll] = useState(false);
  const { model, store, messages } = view;
  const { pairView } = model;
  const ranked = rankedPairs(pairs, messages);
  const [heaviest] = ranked;
  if (!heaviest) return null;
  const title = m.swarm_activity_pairs_title({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-pairs">
      <SectionHead
        aside={
          <PillGroup
            aria-label={m.swarm_activity_pairs_as({}, { locale })}
            className="mr-2.5"
            items={viewItems(locale)}
            onChange={next => store.trigger.pairViewChanged({ view: next })}
            size="sm"
            value={pairView}
          />
        }
        count={ranked.length}
        icon={ArrowRightLeft}
        title={title}
      />
      {pairView === "table" ? (
        <PairTable {...view} pairs={pairs} ranked={ranked} />
      ) : (
        <PairBars {...view} all={all} most={pairCount(heaviest)} ranked={ranked} />
      )}
      {pairView === "bars" && ranked.length > TOP ? (
        <PairsToggle
          all={all}
          count={ranked.length}
          onToggle={() => setAll(shownAll => !shownAll)}
        />
      ) : null}
      {pairs && (all || pairView === "table") ? <MorePairs more={more} /> : null}
    </section>
  );
}
