import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button, Skeleton, SkeletonRegion, SkeletonText } from "@compozy/ui";
import { FileText, Hourglass } from "@compozy/ui/icons";
import { useEffect, useRef, useState, type ReactNode } from "react";

import type { SessionPayload } from "@/systems/session/types";

import type { NeedEntry } from "../../../lib/team-run/needs";
import { canReach, runWaits } from "../../../lib/team-run/member-facts";
import { memberOf } from "../../../lib/team-run/identity";
import type { TeamMemberDetail, TeamPartState } from "../../../lib/team-run/part-types";
import type { TeamMemberProps, TeamNav, TeamRun, TeamText } from "../../../lib/team-run/types";
import { isOver } from "../../../lib/team-run/work-state";
import { NeedsYou } from "../overview/needs-you";
import { RunImages } from "../overview/run-images";
import { LongText } from "../parts/long-text";
import { MemberLink } from "../parts/member-link";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";
import { SideColumn } from "../parts/side-column";
import { MemberHead } from "./member-head";
import { MemberSide } from "./member-side";

function Result({ result }: { result: TeamText }) {
  const locale = useLocale();
  const [complete, setComplete] = useState(false);
  const title = m.swarm_team_result({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-member-result">
      <SectionHead icon={FileText} title={title} />
      <div className="flex flex-col items-start gap-2 rounded-lg bg-card p-4 shadow-card">
        <LongText complete={complete} text={result} />
        {result.truncated && result.part && !complete ? (
          <Button
            className="-ml-2.5"
            onClick={() => setComplete(true)}
            size="sm"
            type="button"
            variant="quiet"
          >
            {m.swarm_team_show_all({}, { locale })}
          </Button>
        ) : null}
      </div>
    </section>
  );
}

/** The members that cannot continue before this one. */
function WaitsForMember({ run, name, nav }: { run: TeamRun; name: string; nav: TeamNav }) {
  const locale = useLocale();
  const names = new Set(runWaits(run).flatMap(wait => (wait.to === name ? [wait.from] : [])));
  if (names.size === 0) return null;
  const title = m.swarm_team_waiting_for({ member: name }, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-member-waits">
      <SectionHead count={names.size} icon={Hourglass} title={title} />
      <ul className="m-0 flex list-none flex-col p-0">
        {[...names].map(from => {
          const member = memberOf(run, from);
          return (
            <li
              className="relative -mx-2 flex min-h-8 items-center gap-2 rounded-md px-2 text-small-body transition-colors duration-fast ease-out hover:bg-surface-2"
              key={from}
            >
              <MemberMark name={from} provider={member?.provider} size={20} />
              <span className="flex min-w-0 shrink-0 font-medium text-fg">
                <MemberLink member={member ?? { name: from }} onOpen={nav.openMember} />
              </span>
              <span className="min-w-0 truncate text-meta text-muted-foreground">
                {member?.headline || member?.task}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** The part of the member loads, or it failed. The rest of the view stays. */
function PartStatus({ part }: { part: Pick<TeamPartState<"member">, "status" | "retry"> }) {
  const locale = useLocale();
  if (part.status === "loading") {
    return (
      <SkeletonRegion
        className="flex flex-col gap-3"
        data-testid="team-member-loading"
        label={m.swarm_team_loading_member({}, { locale })}
      >
        <SkeletonText className="w-2/5 text-body" />
        <Skeleton className="h-16 w-full rounded-lg" />
      </SkeletonRegion>
    );
  }
  if (part.status !== "failed") return null;
  return (
    <div
      className="flex flex-wrap items-center gap-2 text-small-body text-muted-foreground"
      role="alert"
    >
      {m.swarm_team_member_failed({}, { locale })}
      <Button onClick={part.retry} size="sm" type="button" variant="secondary">
        {overview.swarm_overview_try_again({}, { locale })}
      </Button>
    </div>
  );
}

export interface MemberScreenProps extends TeamMemberProps {
  part: Pick<TeamPartState<"member">, "status" | "retry">;
  detail: TeamMemberDetail | undefined;
  /** The session of the member, when this panel can read it. */
  session: SessionPayload | undefined;
  /** What waits for the operator here. A stop of the member is in the monitor. */
  needs: readonly NeedEntry[];
  /** The card of its state. */
  monitor: ReactNode;
  /** The turns and calls. */
  trace: ReactNode;
  /** Changes the model. Absent when the model cannot change now. */
  modelForm?: ReactNode;
  /** For a story: the menu of the actions is open. */
  defaultActionsOpen?: boolean;
}

/** The full story of one member, over the tab that opened it. Back and Escape return to the tab. */
export function MemberScreen({
  run,
  member,
  nav,
  from,
  onBack,
  part,
  detail,
  session,
  needs,
  monitor,
  trace,
  modelForm,
  defaultActionsOpen,
}: MemberScreenProps) {
  const locale = useLocale();
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    back.current?.focus({ preventScroll: true });
  }, []);
  const reachable = canReach(run, member);
  const images = detail?.images ?? [];
  return (
    <div
      className="flex flex-[1_0_auto] flex-col @min-[56rem]/team-panel:grid @min-[56rem]/team-panel:grid-cols-[minmax(0,1fr)_minmax(20rem,34%)]"
      data-testid="team-member"
      onKeyDown={event => {
        if (
          event.key !== "Escape" ||
          event.defaultPrevented ||
          !(event.target instanceof Node && event.currentTarget.contains(event.target))
        ) {
          return;
        }
        event.preventDefault();
        event.stopPropagation();
        onBack();
      }}
      role="presentation"
    >
      <div className="flex min-w-0 flex-col gap-6 px-5 pt-3 pb-6 @min-[56rem]/team-panel:px-8">
        <MemberHead
          backRef={back}
          defaultActionsOpen={defaultActionsOpen}
          backTo={run.tabs.find(tab => tab.id === from)?.title ?? from}
          member={member}
          nav={nav}
          onBack={onBack}
          reachable={reachable}
          session={session}
        />
        {needs.length > 0 ? <NeedsYou entries={needs} /> : null}
        {monitor}
        {isOver(member) && !reachable && run.state !== "finished" ? (
          <p className="-mt-3 m-0 text-meta text-muted-foreground">
            {m.swarm_team_left({}, { locale })}
          </p>
        ) : null}
        <WaitsForMember name={member.name} nav={nav} run={run} />
        {detail?.result ? <Result result={detail.result} /> : null}
        {images.length > 0 ? (
          <RunImages images={images} title={m.swarm_team_images({}, { locale })} />
        ) : null}
        <PartStatus part={part} />
        {trace}
      </div>
      <SideColumn
        className="flex flex-col gap-6 px-5 pb-6 @min-[56rem]/team-panel:px-6 @min-[56rem]/team-panel:pt-5"
        label={m.swarm_team_more_about({ member: member.name }, { locale })}
      >
        <MemberSide
          detail={detail}
          member={member}
          modelForm={modelForm}
          nav={nav}
          session={session}
        />
      </SideColumn>
    </div>
  );
}
