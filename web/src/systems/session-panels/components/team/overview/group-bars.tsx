import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { taskMembers } from "../../../lib/team-run/identity";
import type { TeamMember, TeamNav, TeamRun, WorkState } from "../../../lib/team-run/types";
import {
  countWorkStates,
  WORK_STATE_LOOK,
  workStateLegend,
  workStateWord,
} from "../../../lib/team-run/work-state";
import { GroupMark } from "../parts/group-mark";
import { StateMark } from "../parts/state-badge";

/** From done to not started, so a bar reads as progress from the start. */
const BAR_ORDER: readonly WorkState[] = [
  "finished",
  "working",
  "needs_you",
  "failed",
  "waiting",
  "restarting",
  "unknown",
  "idle",
  "closed",
  "ready",
];

interface BarRow {
  id: string;
  groupId?: string;
  title: string;
  members: readonly TeamMember[];
}

function barRows(run: TeamRun, locale: Locale): readonly BarRow[] {
  const members = [...taskMembers(run)].sort(
    (a, b) => BAR_ORDER.indexOf(a.state) - BAR_ORDER.indexOf(b.state)
  );
  const rows: BarRow[] = run.groups.map(group => ({
    id: group.id,
    groupId: group.id,
    title: group.title,
    members: members.filter(member => member.groupId === group.id),
  }));
  const known = new Set(run.groups.map(group => group.id));
  const alone = members.filter(member => !member.groupId || !known.has(member.groupId));
  if (alone.length > 0) {
    const title =
      rows.length > 0
        ? m.swarm_overview_no_group({}, { locale })
        : m.swarm_overview_all_tasks({}, { locale });
    rows.push({ id: "", title, members: alone });
  }
  return rows.filter(row => row.members.length > 0);
}

interface TaskSegmentProps {
  member: TeamMember;
  faded: boolean;
  live: boolean;
  onOpen: (name: string) => void;
}

function TaskSegment({ member, faded, live, onOpen }: TaskSegmentProps) {
  const locale = useLocale();
  const word = workStateWord(member.state, locale, member.stateText);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-disabled={!member.part || undefined}
            aria-label={m.swarm_overview_task_segment(
              { member: member.name, task: member.task, state: word },
              { locale }
            )}
            className={cn(
              "group/segment flex h-6 min-w-0 flex-1 items-center rounded-xs outline-none",
              "transition-opacity duration-base ease-out focus-visible:shadow-focus-ring",
              faded && "opacity-30"
            )}
            data-state={member.state}
            onClick={() => member.part && onOpen(member.name)}
            type="button"
          />
        }
      >
        <span
          className={cn(
            "h-2.5 w-full rounded-xs transition-[height] duration-fast ease-out group-hover/segment:h-3.5",
            WORK_STATE_LOOK[member.state].segment,
            live && member.state === "working" && "animate-pulse motion-reduce:animate-none"
          )}
        />
      </TooltipTrigger>
      <TooltipContent className="max-w-64">
        <span className="flex flex-col gap-0.5">
          <span className="font-medium">{member.task}</span>
          <span className="opacity-75">
            {member.name} · {word}
          </span>
        </span>
      </TooltipContent>
    </Tooltip>
  );
}

interface StateLegendProps {
  run: TeamRun;
  filter: WorkState | null;
  live: boolean;
  onFilter: (next: WorkState | null) => void;
}

/** Counts the segments of each state, and is also the filter. */
function StateLegend({ run, filter, live, onFilter }: StateLegendProps) {
  const locale = useLocale();
  const counts = countWorkStates(run.members);
  return (
    <div
      aria-label={m.swarm_overview_tasks_by_state({}, { locale })}
      className="-mx-1.5 flex flex-wrap items-center gap-x-1 gap-y-0.5"
      role="group"
    >
      {BAR_ORDER.map(state => {
        if (counts[state] === 0) return null;
        const active = filter === state;
        return (
          <button
            aria-pressed={active}
            className={cn(
              "inline-flex h-6 items-center gap-1.5 rounded-sm px-1.5 text-meta tabular-nums outline-none",
              "transition-[opacity,background-color] duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-ring",
              active ? "bg-selected text-fg" : "text-muted-foreground",
              filter !== null && !active && "opacity-50"
            )}
            data-state={state}
            key={state}
            onClick={() => onFilter(active ? null : state)}
            type="button"
          >
            <StateMark live={live} state={state} />
            <span className="font-medium text-fg">{counts[state].toLocaleString(locale)}</span>
            {workStateLegend(state, counts[state], locale)}
          </button>
        );
      })}
    </div>
  );
}

export interface GroupBarsProps {
  run: TeamRun;
  nav: TeamNav;
  filter: WorkState | null;
  onFilter: (next: WorkState | null) => void;
}

/**
 * Every task as one segment, one row for each group. The segments have the same width in all rows,
 * so a long row is a big group.
 */
export function GroupBars({ run, nav, filter, onFilter }: GroupBarsProps) {
  const locale = useLocale();
  const rows = barRows(run, locale);
  const widest = Math.max(1, ...rows.map(row => row.members.length));
  const live = run.state === "open";
  return (
    <div className="flex flex-col gap-3" data-testid="team-group-bars">
      <ul className="m-0 flex list-none flex-col p-0">
        {rows.map(row => (
          <li
            className="grid min-h-8 grid-cols-[7rem_minmax(0,1fr)_auto] items-center gap-3 @min-[34rem]/team-panel:grid-cols-[8rem_minmax(0,1fr)_3.5rem]"
            key={row.id}
          >
            <span className="flex min-w-0 items-center gap-2" title={row.title}>
              <GroupMark groupId={row.groupId} run={run} />
              <span className="truncate text-small-body text-fg">{row.title}</span>
            </span>
            <span
              className="flex gap-1"
              style={{ width: `${(row.members.length / widest) * 100}%` }}
            >
              {row.members.map(member => (
                <TaskSegment
                  faded={filter !== null && member.state !== filter}
                  key={member.name}
                  live={live}
                  member={member}
                  onOpen={nav.openMember}
                />
              ))}
            </span>
            <span className="text-right text-meta whitespace-nowrap text-muted-foreground tabular-nums">
              {m.swarm_overview_count_of_total(
                {
                  count: row.members.filter(member => member.state === "finished").length,
                  total: row.members.length,
                },
                { locale }
              )}
            </span>
          </li>
        ))}
      </ul>
      <StateLegend filter={filter} live={live} onFilter={onFilter} run={run} />
    </div>
  );
}
