import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button, Skeleton, SkeletonRegion, Spinner, TraceWaterfall } from "@compozy/ui";
import { Activity, ListTree } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { SessionPayload } from "@/systems/session/types";

import { useSessionTrace, type SessionTraceView } from "../../../hooks/use-session-trace";
import { memberColor } from "../../../lib/team-run/identity";
import { memberSpans, traceRow } from "../../../lib/team-run/trace-rows";
import type { TeamMember, TeamNav, TeamRun } from "../../../lib/team-run/types";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

export type MemberTraceView = Pick<
  SessionTraceView,
  "trace" | "loading" | "unavailable" | "hasOlder" | "loadingOlder" | "loadOlder" | "refresh"
>;

export interface MemberTraceProps {
  run: TeamRun;
  member: TeamMember;
  nav: TeamNav;
  now: number;
  view: MemberTraceView;
}

function TraceNote({ children }: { children: ReactNode }) {
  return <p className="m-0 py-2 text-small-body text-muted-foreground">{children}</p>;
}

function TraceContent({ run, member, nav, now, view }: MemberTraceProps) {
  const locale = useLocale();
  const { trace } = view;
  if (view.unavailable) {
    return <TraceNote>{m.swarm_team_trace_unavailable({}, { locale })}</TraceNote>;
  }
  if (!trace) {
    return view.loading ? (
      <SkeletonRegion label={m.swarm_team_trace_loading({}, { locale })}>
        <Skeleton className="h-52 w-full rounded-lg" />
      </SkeletonRegion>
    ) : (
      <div className="flex flex-wrap items-center gap-2" role="alert">
        <TraceNote>{m.swarm_team_trace_failed({}, { locale })}</TraceNote>
        <Button onClick={view.refresh} size="sm" type="button" variant="secondary">
          {overview.swarm_overview_try_again({}, { locale })}
        </Button>
      </div>
    );
  }
  if (trace.turns.length === 0) {
    return <TraceNote>{m.swarm_team_trace_empty({}, { locale })}</TraceNote>;
  }
  const row = traceRow(
    {
      member,
      trace,
      spans: memberSpans(run, member.name),
      color: memberColor(run, member.name),
      mark: <MemberMark name={member.name} provider={member.provider} size={16} />,
      now,
    },
    locale
  );
  return (
    <TraceWaterfall
      now={now}
      renderActions={({ turnId }) =>
        turnId ? (
          <Button
            onClick={() => nav.openActivity({ view: "trace", turn: turnId })}
            size="sm"
            type="button"
            variant="secondary"
          >
            <Activity aria-hidden="true" />
            {m.swarm_team_open_in_activity({}, { locale })}
          </Button>
        ) : null
      }
      rows={[row]}
      start={row.turns[0]?.start ?? now}
      title={m.swarm_team_trace_title({}, { locale })}
    />
  );
}

/** Every turn and tool call of the member. The newest ones load first. */
export function MemberTrace(props: MemberTraceProps) {
  const locale = useLocale();
  const { view } = props;
  const title = m.swarm_team_what_it_did({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-member-trace">
      <SectionHead
        aside={
          view.hasOlder ? (
            <Button
              disabled={view.loadingOlder}
              onClick={view.loadOlder}
              size="sm"
              type="button"
              variant="quiet"
            >
              {view.loadingOlder ? <Spinner className="size-3" /> : null}
              {m.swarm_team_earlier_work({}, { locale })}
            </Button>
          ) : undefined
        }
        icon={ListTree}
        title={title}
      />
      <TraceContent {...props} />
    </section>
  );
}

/** The same section with the trace of the session. */
export function LiveMemberTrace({
  session,
  ...props
}: Omit<MemberTraceProps, "view"> & { session: SessionPayload }) {
  const view = useSessionTrace(session);
  return <MemberTrace {...props} view={view} />;
}
