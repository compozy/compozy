import { MemberSeenSlot } from "../member-seen-slot";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_team";
import { cn, RunTimelineStrip } from "@compozy/ui";

import { chartSpans } from "../../../lib/team-run/chart-spans";
import { formatTeamDuration } from "../../../lib/team-run/format";
import { memberChartColor } from "../../../lib/team-run/identity";
import { memberIntervals } from "../../../lib/team-run/team-moment";
import type { TeamBranch } from "../../../lib/team-run/team-order";
import { doingText, waitText } from "../../../lib/team-run/team-sentence";
import type { TeamMember, TeamNav, TeamRun, WorkState } from "../../../lib/team-run/types";
import { memberStateWord } from "../../../lib/team-run/work-state";
import { MemberLink } from "../parts/member-link";
import { MemberMark } from "../parts/member-mark";
import { StateBadge, StateMark } from "../parts/state-badge";

/** States whose line is worth a full ink. The others are quiet. */
const LOUD_STATES: ReadonlySet<WorkState> = new Set(["working", "needs_you", "failed"]);

export interface MemberCardProps {
  run: TeamRun;
  member: TeamMember;
  nav: TeamNav;
  now: number;
  /** The card stands for a helper whose parent has no card. */
  showParent?: boolean;
}

/** What the member does now, or who it waits for. */
function CardLine({ run, member }: Pick<MemberCardProps, "run" | "member">) {
  const locale = useLocale();
  const wait = member.state === "waiting" ? waitText(member, run.team?.waits ?? [], locale) : null;
  const doing = doingText(member, locale);
  const title = wait ? `${wait}. ${doing}` : doing;
  return (
    <p
      className={cn(
        "m-0 line-clamp-2 min-h-[2lh] text-small-body wrap-anywhere",
        LOUD_STATES.has(member.state) ? "text-fg" : "text-muted-foreground"
      )}
      title={title}
    >
      {wait ? <span className="font-medium text-fg-2">{wait}. </span> : null}
      {doing}
    </p>
  );
}

/** One active member: who, in which state, what it does now, and when it worked. */
export function MemberCard({ run, member, nav, now, showParent = false }: MemberCardProps) {
  const locale = useLocale();
  const timeline = run.team?.run;
  const edge = run.endedAt ?? now;
  const facts = [
    member.task === doingText(member, locale) ? "" : member.task,
    showParent && member.parent ? m.swarm_team_added_by({ member: member.parent }, { locale }) : "",
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <article
      aria-label={member.name}
      className={cn(
        "relative flex min-w-0 flex-col gap-2.5 rounded-lg bg-card p-3.5 shadow-card",
        member.part && "transition-colors duration-fast ease-out hover:bg-surface-2",
        member.state === "needs_you" && "ring-1 ring-attn/45 ring-inset",
        member.state === "failed" && "ring-1 ring-destructive/45 ring-inset"
      )}
      data-member={member.name}
      data-state={member.state}
    >
      {/* The state goes to its own line when the name needs the full width. */}
      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1.5">
        <span className="flex min-w-0 flex-auto items-center gap-2.5">
          <MemberMark
            className="shrink-0"
            name={member.name}
            provider={member.provider}
            size={28}
          />
          <span className="flex min-w-0 flex-auto text-small-body font-medium text-fg-strong">
            <MemberLink
              className="after:rounded-lg focus-visible:after:shadow-focus-ring"
              member={member}
              onOpen={nav.openMember}
            />
          </span>
        </span>
        {run.state !== "finished" &&
          (member.state === "failed" ||
            member.state === "needs_you" ||
            member.state === "waiting") && <MemberSeenSlot id={member.sessionId} />}
        <StateBadge live={run.state === "open"} state={member.state} text={member.stateText} />
      </div>
      {facts ? (
        <p className="m-0 truncate text-meta text-muted-foreground" title={facts}>
          {facts}
        </p>
      ) : null}
      <CardLine member={member} run={run} />
      <div className="mt-auto flex min-h-4 items-center gap-3">
        {timeline ? (
          <RunTimelineStrip
            className="h-2 flex-1"
            color={memberChartColor(run, member.name)}
            live={run.state === "open"}
            range={{ from: timeline.from, to: Math.max(timeline.from + 1, edge) }}
            spans={chartSpans(memberIntervals(run, timeline, member))}
          />
        ) : null}
        {member.since === undefined ? null : (
          <span className="ml-auto shrink-0 text-meta text-subtle tabular-nums">
            {formatTeamDuration(edge - member.since, locale)}
          </span>
        )}
      </div>
    </article>
  );
}

function HelperRow({ run, member, nav }: Pick<MemberCardProps, "run" | "member" | "nav">) {
  const locale = useLocale();
  const doing = doingText(member, locale);
  return (
    <li
      className={cn(
        "relative flex min-h-10 min-w-0 items-center gap-2 rounded-md px-2 py-1",
        "before:absolute before:top-1/2 before:-left-3 before:h-px before:w-3 before:bg-line-strong",
        member.part && "transition-colors duration-fast ease-out hover:bg-surface-2"
      )}
      data-member={member.name}
    >
      <MemberMark name={member.name} provider={member.provider} size={20} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 text-small-body leading-snug text-fg">
          <MemberLink member={member} onOpen={nav.openMember} />
        </span>
        <span className="truncate text-meta text-muted-foreground" title={doing}>
          {doing}
        </span>
      </span>
      <StateMark
        label={memberStateWord(member.state, locale, member.stateText)}
        live={run.state === "open"}
        state={member.state}
      />
    </li>
  );
}

export interface MemberBranchProps extends Omit<MemberCardProps, "member" | "showParent"> {
  branch: TeamBranch;
}

/** A member with the helpers that it added, on one line under its card. */
export function MemberBranch({ branch, run, nav, now }: MemberBranchProps) {
  const locale = useLocale();
  const { member, helpers } = branch;
  return (
    <div className="flex min-w-0 flex-col">
      <MemberCard member={member} nav={nav} now={now} run={run} showParent />
      {helpers.length > 0 ? (
        <ul
          aria-label={m.swarm_team_helpers({ member: member.name }, { locale })}
          className="m-0 ml-6 flex list-none flex-col border-l border-line-strong pt-1.5 pl-3"
        >
          {helpers.map(helper => (
            <HelperRow key={helper.name} member={helper} nav={nav} run={run} />
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** A member with nothing live to show: finished, closed or not started. */
export function MemberChip({ member, nav }: Pick<MemberCardProps, "member" | "nav">) {
  const locale = useLocale();
  const quiet = member.state === "ready";
  return (
    <span
      className={cn(
        "relative inline-flex min-h-8 max-w-full items-center gap-2 rounded-md px-2 py-1 text-small-body",
        quiet
          ? "text-muted-foreground ring-1 ring-line ring-inset"
          : "bg-card text-fg-2 shadow-card",
        member.part && "transition-colors duration-fast ease-out hover:bg-surface-2"
      )}
      data-member={member.name}
      data-state={member.state}
      title={doingText(member, locale)}
    >
      <MemberMark className={cn(quiet && "opacity-60")} name={member.name} size={18} />
      <MemberLink member={member} onOpen={nav.openMember} />
      <StateMark
        label={memberStateWord(member.state, locale, member.stateText)}
        state={member.state}
      />
    </span>
  );
}
