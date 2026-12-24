import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import { use } from "react";

import { ArrowLeft, ArrowRight } from "../../../icons";
import { Pill } from "../pill";
import type { PillTone } from "../pill-types";
import { TalkKindIcon } from "./talk-kinds";
import { type TalkMapMoment, TalkMapMomentContext } from "./talk-map-moment";
import { inOrder, pairWeight } from "./talk-model";
import { messageCountText, namesText } from "./talk-texts";
import type { RenderTalkMark, TalkNode, TalkNodeState } from "./talk-types";

const RECENT = 4;

const STATE_TONE: Record<TalkNodeState, PillTone> = {
  working: "brand",
  attention: "attn",
  waiting: "neutral",
  idle: "neutral",
  failed: "destructive",
  done: "success",
};

/** The last messages of a participant, newest first. */
function RecentMessages({ id, messages, nodes, now }: TalkMapMoment & { id: string }) {
  const locale = useLocale();
  const nameOf = (other: string) => nodes.get(other)?.name ?? other;
  const recent = inOrder(
    messages.filter(
      message => message.at <= now && (message.from === id || message.to.includes(id))
    )
  )
    .slice(-RECENT)
    .reverse();
  if (recent.length === 0) return null;
  return (
    <ul className="m-0 flex list-none flex-col gap-1 border-t border-line-soft p-0 pt-2">
      {recent.map(message => {
        const sent = message.from === id;
        const Direction = sent ? ArrowRight : ArrowLeft;
        const other = sent ? message.to.map(nameOf) : [nameOf(message.from)];
        return (
          <li className="flex min-w-0 items-center gap-1.5 text-meta" key={message.seq}>
            <Direction aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            <TalkKindIcon className="size-3" kind={message.kind} />
            <span className="max-w-24 shrink-0 truncate font-medium text-fg-2">
              {namesText(other, locale)}
            </span>
            <span className="min-w-0 truncate text-muted-foreground">{message.headline}</span>
          </li>
        );
      })}
    </ul>
  );
}

export interface TalkMapCardProps extends Pick<
  TalkNode,
  "id" | "name" | "detail" | "state" | "stateText" | "doing"
> {
  renderMark: RenderTalkMark;
}

/** The preview of a node: what it does, and its talk until the shown moment. */
export function TalkMapCard({
  id,
  name,
  detail,
  state,
  stateText,
  doing,
  renderMark,
}: TalkMapCardProps) {
  const locale = useLocale();
  const moment = use(TalkMapMomentContext);
  const own = moment.pairs.filter(pair => pair.a === id || pair.b === id);
  const partners = own.map(pair => {
    const other = pair.a === id ? pair.b : pair.a;
    return moment.nodes.get(other)?.name ?? other;
  });
  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-center gap-2.5">
        <span className="grid size-7 shrink-0 place-items-center">{renderMark(id, 24)}</span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-medium text-fg-strong">{name}</span>
          {detail ? (
            <span className="truncate text-meta text-muted-foreground">{detail}</span>
          ) : null}
        </span>
        <Pill className="shrink-0" size="xs" tone={STATE_TONE[state]}>
          {stateText}
        </Pill>
      </div>
      {doing || partners.length > 0 ? (
        <p className="m-0 text-meta text-fg-2">
          {doing ??
            m.ui_trace_charts_talks_with({ names: namesText(partners, locale) }, { locale })}
        </p>
      ) : null}
      <RecentMessages {...moment} id={id} />
      <span className="text-meta text-muted-foreground tabular-nums">
        {messageCountText(
          own.reduce((sum, pair) => sum + pairWeight(pair), 0),
          locale
        )}
      </span>
    </div>
  );
}
