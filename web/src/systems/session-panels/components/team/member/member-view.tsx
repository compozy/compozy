import { useLocale } from "@compozy/i18n/react";

import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { usePanelBoundSession } from "../../../hooks/use-panel-bound-session";
import { useTeamAsks } from "../../../hooks/use-team-asks";
import { useTeamPart } from "../../../hooks/use-team-part";
import { canReach, memberNeeds, mergedMember } from "../../../lib/team-run/member-facts";
import type { TeamMemberProps } from "../../../lib/team-run/types";
import { FormBlock } from "../../blocks/form-block";
import { needEntries } from "../overview/need-entries";
import { LiveMemberMonitor, LiveMemberTrace } from "./member-live";
import { MemberMonitor } from "./member-monitor";
import { MemberScreen } from "./member-screen";
import { MemberTrace, type MemberTraceView } from "./member-trace";

const ignore = () => undefined;

/** A session that this panel cannot read has no turns to show. */
const NO_TRACE: MemberTraceView = {
  trace: undefined,
  loading: false,
  unavailable: true,
  hasOlder: false,
  loadingOlder: false,
  loadOlder: ignore,
  refresh: ignore,
};

/** One member with its part, its requests and the trace of its session. */
export function MemberView({ member: listed, ...props }: TeamMemberProps) {
  const { run, nav, now } = props;
  const locale = useLocale();
  const { workspaceId } = usePanelBlockHost();
  const part = useTeamPart("member", listed.part);
  const member = mergedMember(listed, part.content);
  const sessionId = member.sessionId ?? "";
  const bound = usePanelBoundSession(sessionId, workspaceId);
  const session = bound.kind === "live" ? bound.session : undefined;
  const asks = useTeamAsks(sessionId && canReach(run, member) ? [sessionId] : []);
  const { stopped, others } = memberNeeds(run, member, part.content);
  const shared = { run, member, nav, now };
  const form = part.content?.modelForm;
  return (
    <MemberScreen
      {...props}
      detail={part.content}
      member={{ ...member, provider: member.provider ?? session?.runtime?.effective?.provider }}
      modelForm={
        form ? (
          // Another model starts the form again, so Save cannot return to the old one.
          <FormBlock block={form} key={JSON.stringify([form.id, form.fields?.[0]?.default])} />
        ) : undefined
      }
      monitor={
        session ? (
          <LiveMemberMonitor {...shared} session={session} stopped={stopped} />
        ) : (
          <MemberMonitor {...shared} stopped={stopped} />
        )
      }
      needs={needEntries(run, nav, others, asks, locale)}
      part={part}
      session={session}
      trace={
        session ? (
          <LiveMemberTrace {...shared} session={session} />
        ) : (
          <MemberTrace
            {...shared}
            view={
              bound.kind === "loading"
                ? { ...NO_TRACE, loading: true, unavailable: false }
                : NO_TRACE
            }
          />
        )
      }
    />
  );
}
