import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { cn, Disclosure, RunTimelineStrip } from "@compozy/ui";
import type { ReactNode } from "react";

import { chartSpans } from "../../../lib/team-run/chart-spans";
import { spansOf } from "../../../lib/team-run/run-facts";
import { teamSections, type TeamSection } from "../../../lib/team-run/team-order";
import { stateCounts } from "../../../lib/team-run/team-sentence";
import type { TeamMember, TeamNav, TeamRun } from "../../../lib/team-run/types";
import {
  countWorkStates,
  WORK_STATE_ORDER,
  memberStateLegend,
  memberStateWord,
} from "../../../lib/team-run/work-state";
import { CurrentLine } from "../parts/current-line";
import { GroupMark } from "../parts/group-mark";
import { MemberLink } from "../parts/member-link";
import { MemberMark } from "../parts/member-mark";
import { StateBadge, StateMark } from "../parts/state-badge";
import { MemberBranch, MemberChip } from "./member-card";

/** Faces on the closed fold of the finished members. */
const FACE_LIMIT = 5;

export interface TeamGroupsProps {
  run: TeamRun;
  nav: TeamNav;
  now: number;
}

/** One branch of the tree. The line goes on until the last group. */
function Branch({ mark, last, children }: { mark: ReactNode; last: boolean; children: ReactNode }) {
  return (
    <li className="grid grid-cols-[2rem_minmax(0,1fr)] gap-x-3">
      <span aria-hidden="true" className="flex flex-col items-center">
        {mark}
        {last ? null : <span className="w-px flex-1 bg-line-strong" />}
      </span>
      <div className={cn("min-w-0", !last && "pb-7")}>{children}</div>
    </li>
  );
}

function LeadBranch({ run, lead, nav, now }: TeamGroupsProps & { lead: TeamMember | undefined }) {
  const locale = useLocale();
  const timeline = run.team?.run;
  const busy = lead?.state === "working" || lead?.state === "unknown";
  const line = (busy && lead.headline) || m.swarm_team_lead_idle({}, { locale });
  return (
    <div className="relative flex min-h-8 min-w-0 items-center gap-3">
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 text-body font-medium text-fg-strong">
          {lead ? (
            <MemberLink member={lead} onOpen={nav.openMember} />
          ) : (
            overview.swarm_overview_lead({}, { locale })
          )}
        </span>
        <CurrentLine className="text-small-body text-muted-foreground" text={line} />
      </div>
      {timeline && lead ? (
        <RunTimelineStrip
          className="hidden h-2 w-32 shrink-0 @min-[30rem]/team:block"
          color="brand"
          live={run.state === "open"}
          range={{ from: timeline.from, to: Math.max(timeline.from + 1, run.endedAt ?? now) }}
          spans={chartSpans(spansOf(timeline, lead.name))}
        />
      ) : null}
      {lead ? (
        <StateBadge live={run.state === "open"} state={lead.state} text={lead.stateText} />
      ) : null}
    </div>
  );
}

function GroupCounts({ members }: { members: readonly TeamMember[] }) {
  const locale = useLocale();
  const counts = countWorkStates(members);
  return (
    <span className="flex shrink-0 items-center gap-3 text-meta text-fg-2 tabular-nums">
      {WORK_STATE_ORDER.map(state =>
        counts[state] > 0 ? (
          <span
            className="flex items-center gap-1.5"
            key={state}
            title={`${counts[state]} ${memberStateLegend(state, counts[state], locale)}`}
          >
            <StateMark label={memberStateWord(state, locale)} state={state} />
            {counts[state].toLocaleString(locale)}
          </span>
        ) : null
      )}
    </span>
  );
}

function Chips({ members, nav }: { members: readonly TeamMember[]; nav: TeamNav }) {
  return (
    <div className="flex flex-wrap gap-2">
      {members.map(member => (
        <MemberChip key={member.name} member={member} nav={nav} />
      ))}
    </div>
  );
}

/** The members that finished or closed. They stay readable, but they do not fill the tab. */
function OverFold({ members, nav }: { members: readonly TeamMember[]; nav: TeamNav }) {
  const locale = useLocale();
  return (
    <Disclosure
      label={
        <span className="flex min-w-0 items-center gap-2.5">
          <span aria-hidden="true" className="flex shrink-0 -space-x-1.5">
            {members.slice(0, FACE_LIMIT).map(member => (
              <MemberMark key={member.name} name={member.name} size={20} />
            ))}
          </span>
          <span className="truncate">{stateCounts(members, locale)}</span>
        </span>
      }
      size="md"
    >
      <Chips members={members} nav={nav} />
    </Disclosure>
  );
}

function GroupBranch({
  section,
  title,
  run,
  nav,
  now,
}: TeamGroupsProps & {
  section: TeamSection;
  title: string;
}) {
  const { active, ready, over, members } = section;
  return (
    <section aria-label={title} className="flex flex-col gap-3">
      <header className="flex min-h-8 items-center gap-3">
        <h3
          className="m-0 min-w-0 flex-1 truncate text-body font-medium text-fg-strong"
          title={title}
        >
          {title}
        </h3>
        <GroupCounts members={members} />
      </header>
      {active.length > 0 ? (
        <div className="grid grid-cols-1 gap-3 @min-[30rem]/team:grid-cols-2 @min-[50rem]/team:grid-cols-3 @min-[74rem]/team:grid-cols-4">
          {active.map(branch => (
            <MemberBranch branch={branch} key={branch.member.name} nav={nav} now={now} run={run} />
          ))}
        </div>
      ) : null}
      {ready.length > 0 ? <Chips members={ready} nav={nav} /> : null}
      {over.length > 0 ? <OverFold members={over} nav={nav} /> : null}
    </section>
  );
}

/** The team as the lead built it: the lead first, then one branch for each group in its color. */
export function TeamGroups({ run, nav, now }: TeamGroupsProps) {
  const locale = useLocale();
  const sections = teamSections(run);
  const lead = run.members.find(member => member.role === "lead");
  const leadName = lead?.name ?? overview.swarm_overview_lead({}, { locale });
  return (
    <div className="@container/team min-w-0">
      <ul
        aria-label={m.swarm_team_by_group({}, { locale })}
        className="m-0 flex list-none flex-col p-0"
      >
        <Branch
          last={sections.length === 0}
          mark={<MemberMark name={leadName} provider={lead?.provider} size={32} />}
        >
          <LeadBranch lead={lead} nav={nav} now={now} run={run} />
        </Branch>
        {sections.map((section, index) => (
          <Branch
            key={section.group?.id ?? ""}
            last={index === sections.length - 1}
            mark={<GroupMark groupId={section.group?.id} run={run} size="md" />}
          >
            <GroupBranch
              nav={nav}
              now={now}
              run={run}
              section={section}
              title={section.group?.title ?? overview.swarm_overview_no_group({}, { locale })}
            />
          </Branch>
        ))}
      </ul>
    </div>
  );
}
