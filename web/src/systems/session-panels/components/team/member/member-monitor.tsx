import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import {
  Button,
  Disclosure,
  RunMonitor,
  type RunMonitorState,
  type RunMonitorStep,
  type TraceCall,
} from "@compozy/ui";
import { createElement } from "react";

import { getToolIcon } from "@/systems/session/lib/tool-labels";
import type { SessionPayload } from "@/systems/session/types";

import { useSessionTrace } from "../../../hooks/use-session-trace";
import { runWaits } from "../../../lib/team-run/member-facts";
import { spansOf } from "../../../lib/team-run/run-facts";
import { workLength } from "../../../lib/team-run/team-moment";
import { doingText, waitText } from "../../../lib/team-run/team-sentence";
import { traceCalls } from "../../../lib/team-run/trace-calls";
import type {
  TeamAttention,
  TeamMember,
  TeamNav,
  TeamRun,
  WorkState,
} from "../../../lib/team-run/types";
import { isOver, workStateWord } from "../../../lib/team-run/work-state";
import { PanelActionButton } from "../../blocks/panel-action-button";

/** Steps in the bar. Each older step is in "What it did". */
const STEP_LIMIT = 60;

const MONITOR_STATE: Record<WorkState, RunMonitorState> = {
  needs_you: "attention",
  failed: "failed",
  working: "work",
  waiting: "wait",
  idle: "idle",
  ready: "idle",
  finished: "done",
  closed: "idle",
};

function stepOf(call: TraceCall, now: number): RunMonitorStep {
  return {
    id: call.id,
    label: call.label,
    length: Math.max(0, (call.end ?? (call.state === "running" ? now : call.start)) - call.start),
    state: call.state === "running" ? "open" : call.state === "failed" ? "failed" : "done",
  };
}

function monitorLine(member: TeamMember, locale: Locale): string {
  if (member.state === "closed") {
    return member.headline || m.swarm_team_closed_line({}, { locale });
  }
  if (member.state === "needs_you" && !member.headline) {
    return m.swarm_team_needs_answer({}, { locale });
  }
  return doingText(member, locale);
}

function elapsedOf(run: TeamRun, member: TeamMember, now: number): number | undefined {
  if (isOver(member)) {
    const worked = workLength(spansOf(run.team?.run ?? run.overview?.run, member.name), now);
    return worked > 0 ? worked : undefined;
  }
  return member.since === undefined || member.state === "ready" ? undefined : now - member.since;
}

interface StopFooterProps {
  member: TeamMember;
  stopped: TeamAttention | undefined;
  steps: number;
  nav: TeamNav;
}

/** The recovery of a stop. The program sends only the actions that can work for its cause. */
function StopFooter({ member, stopped, steps, nav }: StopFooterProps) {
  const locale = useLocale();
  const cause = member.cause ?? stopped?.cause;
  const { sessionId } = member;
  const { openSession } = nav;
  return (
    <>
      {cause?.code === "sign_in" && sessionId && openSession ? (
        <Button onClick={() => openSession(sessionId)} size="sm" type="button" variant="primary">
          {overview.swarm_overview_open_session({}, { locale })}
        </Button>
      ) : null}
      {stopped?.actions.map(action => (
        <PanelActionButton action={action} key={action.id} size="sm" />
      ))}
      {steps > 0 ? (
        <span className="ml-auto text-meta text-muted-foreground tabular-nums">
          {steps === 1
            ? m.swarm_team_steps_one({}, { locale })
            : m.swarm_team_steps({ count: steps.toLocaleString(locale) }, { locale })}
        </span>
      ) : null}
      {cause?.detail ? (
        <Disclosure className="w-full" label={overview.swarm_overview_details({}, { locale })}>
          <p className="m-0 text-meta wrap-anywhere whitespace-pre-wrap text-muted-foreground">
            {cause.detail}
          </p>
        </Disclosure>
      ) : null}
    </>
  );
}

export interface MemberMonitorProps {
  run: TeamRun;
  member: TeamMember;
  stopped: TeamAttention | undefined;
  nav: TeamNav;
  now: number;
  /** The calls of the last turn. Empty without a trace. */
  calls?: readonly TraceCall[];
}

const NO_CALLS: readonly TraceCall[] = [];

/** What the member does now, or how it ended, with the steps of its last turn. */
export function MemberMonitor({
  run,
  member,
  stopped,
  nav,
  now,
  calls = NO_CALLS,
}: MemberMonitorProps) {
  const locale = useLocale();
  const wait = member.state === "waiting" ? waitText(member, runWaits(run), locale) : undefined;
  const tool = member.state === "working" ? calls.at(-1)?.tool : undefined;
  return (
    <RunMonitor
      elapsed={elapsedOf(run, member, now)}
      footer={
        member.state === "failed" ? (
          <StopFooter member={member} nav={nav} steps={calls.length} stopped={stopped} />
        ) : undefined
      }
      icon={tool ? createElement(getToolIcon(tool)) : undefined}
      line={monitorLine(member, locale)}
      state={MONITOR_STATE[member.state]}
      stateLabel={wait ?? workStateWord(member.state, locale)}
      steps={calls.slice(-STEP_LIMIT).map(call => stepOf(call, now))}
      title={m.swarm_team_does_now({ member: member.name }, { locale })}
    />
  );
}

/** The same card with the last turn of the session. */
export function LiveMemberMonitor({
  session,
  ...props
}: Omit<MemberMonitorProps, "calls"> & { session: SessionPayload }) {
  const locale = useLocale();
  const { trace } = useSessionTrace(session);
  const turn = trace?.turns.at(-1);
  return <MemberMonitor {...props} calls={turn ? traceCalls(turn, locale) : undefined} />;
}
