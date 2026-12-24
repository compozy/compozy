import type { TalkMessage } from "@compozy/ui";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import type { ActivityPages } from "../../../hooks/use-activity-pages";
import type { ActivityPairs } from "../../../hooks/use-activity-pairs";
import type { TeamNav, TeamPair, TeamRun, TeamTokenRow } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { MessageDetail } from "./message-detail";
import { MomentPanel } from "./moment-panel";
import { TalkSummary } from "./talk-summary";
import { TokenRanking } from "./tokens-view";
import { TopLinks } from "./top-links";
import { TurnInspector } from "./turn-inspector";

export interface ActivitySideProps {
  run: TeamRun;
  model: ActivityModel;
  nav: TeamNav;
  store: TeamActivityStore;
  pages: ActivityPages;
  morePairs: ActivityPairs;
  messages: readonly TalkMessage[];
  pairs: readonly TeamPair[] | undefined;
  tokens: readonly TeamTokenRow[];
  onReadMessage: (number: number) => void;
}

/** What stands beside the chart: the selection, or what the chart says in words. */
export function ActivitySide({
  run,
  model,
  nav,
  store,
  pages,
  morePairs,
  messages,
  pairs,
  tokens,
  onReadMessage,
}: ActivitySideProps) {
  switch (model.view) {
    case "timeline":
    case "trace": {
      const span = model.moment.spans.find(item => item.id === model.turn);
      return span ? (
        <TurnInspector
          model={model}
          nav={nav}
          onReadMessage={onReadMessage}
          run={run}
          span={span}
          store={store}
        />
      ) : (
        <MomentPanel model={model} nav={nav} onReadMessage={onReadMessage} store={store} />
      );
    }
    case "map":
      return (
        <TopLinks
          messages={messages}
          model={model}
          more={morePairs}
          onReadMessage={onReadMessage}
          pages={pages}
          pairs={pairs}
          store={store}
        />
      );
    case "messages": {
      const mark = model.moment.marks.find(item => item.number === model.message);
      return mark ? (
        <MessageDetail mark={mark} model={model} nav={nav} run={run} store={store} />
      ) : (
        <TalkSummary model={model} store={store} />
      );
    }
    case "tokens":
      return <TokenRanking model={model} nav={nav} rows={tokens} />;
  }
}
