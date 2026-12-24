import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Coins } from "@compozy/ui/icons";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import { personById } from "../../../lib/team-run/activity-people";
import { rankTokens } from "../../../lib/team-run/activity-tokens";
import { formatTeamTokens } from "../../../lib/team-run/format";
import type { TeamNav, TeamRun, TeamTokenRow } from "../../../lib/team-run/types";
import { MemberMark } from "../parts/member-mark";
import { RunTokens } from "../parts/run-tokens";
import { SectionHead } from "../parts/section-head";

const HEIGHT_PX = 400;
const RANKED = 10;

export interface TokensViewProps {
  run: TeamRun;
  model: ActivityModel;
  rows: readonly TeamTokenRow[];
  /** The program sent only a part of its rows. The rows of an earlier moment come from the turns. */
  cut?: boolean;
}

/** Where the tokens went until the moment. */
export function TokensView({ run, model, rows, cut = false }: TokensViewProps) {
  const locale = useLocale();
  if (rows.length === 0) {
    return (
      <p className="m-0 py-4 text-small-body text-muted-foreground">
        {m.swarm_activity_no_tokens({}, { locale })}
      </p>
    );
  }
  const { live } = model.moment;
  return (
    <RunTokens
      cut={live && cut}
      height={HEIGHT_PX}
      held={!live}
      live={live && run.state === "open"}
      rows={rows}
      run={run}
    />
  );
}

export interface TokenRankingProps extends Pick<TokensViewProps, "model" | "rows"> {
  nav: TeamNav;
}

/** The members that used the most tokens. */
export function TokenRanking({ model, rows, nav }: TokenRankingProps) {
  const locale = useLocale();
  const ranked = rankTokens(rows).slice(0, RANKED);
  const most = ranked[0]?.tokens ?? 1;
  if (ranked.length === 0) return null;
  const title = m.swarm_activity_members_by_tokens({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-token-ranking">
      <SectionHead icon={Coins} title={title} />
      <ul className="m-0 flex list-none flex-col p-0">
        {ranked.map(({ member, tokens }) => {
          const person = personById(model.people, member);
          return (
            <li key={member}>
              <button
                className="-mx-2 grid min-h-9 w-[calc(100%+1rem)] grid-cols-[1.5rem_minmax(0,10rem)_minmax(3rem,1fr)_auto] items-center gap-x-2.5 rounded-md px-2 text-left text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset disabled:hover:bg-transparent"
                disabled={!person?.canOpen}
                onClick={() => nav.openMember(member)}
                type="button"
              >
                <MemberMark name={member} size={22} />
                <span className="truncate text-fg" title={member}>
                  {person?.name ?? member}
                </span>
                <span aria-hidden="true" className="h-1.5 rounded-pill bg-surface-2">
                  <span
                    className="block h-full rounded-pill"
                    style={{ width: `${(tokens / most) * 100}%`, background: person?.color }}
                  />
                </span>
                <span className="min-w-13 text-right text-meta text-muted-foreground tabular-nums">
                  {formatTeamTokens(tokens, locale)}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
