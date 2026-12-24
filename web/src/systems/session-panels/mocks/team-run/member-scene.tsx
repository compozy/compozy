import { useLocale } from "@compozy/i18n/react";

import { MemberMonitor } from "../../components/team/member/member-monitor";
import { MemberScreen } from "../../components/team/member/member-screen";
import { MemberTrace } from "../../components/team/member/member-trace";
import { canReach, memberNeeds, mergedMember } from "../../lib/team-run/member-facts";
import { traceCalls } from "../../lib/team-run/trace-calls";
import type { TeamRun } from "../../lib/team-run/types";
import { QUESTION_ENTRY } from "./ask-entries";
import { FIXTURE_NAV } from "./host";
import { ModelForm } from "./model-form";
import { memberDetail, memberSession } from "./member-details";
import { TEAM_NOW } from "./members";
import { TeamScene, type SceneActions } from "./team-scene";
import { memberTrace } from "./traces";

const ignore = () => undefined;

export interface MemberSceneProps {
  run: TeamRun;
  name: string;
  /** The part and the trace did not arrive yet. */
  loading?: boolean;
  menuOpen?: boolean;
  actions?: SceneActions;
  /** Width of the panel in px. */
  width?: number;
}

/** One member over the Team tab, from fixtures. */
export function MemberScene({
  run,
  name,
  loading = false,
  menuOpen,
  actions,
  width,
}: MemberSceneProps) {
  const locale = useLocale();
  const listed = run.members.find(item => item.name === name);
  if (!listed) return null;
  const now = run.endedAt ?? TEAM_NOW;
  const detail = loading ? undefined : memberDetail(run, listed);
  const member = mergedMember(listed, detail);
  const trace = loading ? undefined : memberTrace(run, name);
  const turn = trace?.turns.at(-1);
  const shared = { run, member, nav: FIXTURE_NAV, now };
  return (
    <TeamScene actions={actions} run={run} tab="members" width={width}>
      <MemberScreen
        {...shared}
        defaultActionsOpen={menuOpen}
        detail={detail}
        from="members"
        modelForm={
          canReach(run, member) && member.role === "member" ? (
            <ModelForm member={member} />
          ) : undefined
        }
        monitor={
          <MemberMonitor
            {...shared}
            calls={turn ? traceCalls(turn, locale) : undefined}
            stopped={memberNeeds(run, member, detail).stopped}
          />
        }
        needs={member.state === "needs_you" && !loading ? [QUESTION_ENTRY] : []}
        onBack={ignore}
        part={{ status: loading ? "loading" : "ready", retry: ignore }}
        session={memberSession(member)}
        trace={
          <MemberTrace
            {...shared}
            view={{
              trace,
              loading,
              unavailable: false,
              hasOlder: false,
              loadingOlder: false,
              loadOlder: ignore,
              refresh: ignore,
            }}
          />
        }
      />
    </TeamScene>
  );
}
