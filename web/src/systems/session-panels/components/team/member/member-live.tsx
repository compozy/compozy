import { useLocale } from "@compozy/i18n/react";

import type { SessionPayload } from "@/systems/session/types";

import { useSessionTrace } from "../../../hooks/use-session-trace";
import { traceCalls } from "../../../lib/team-run/trace-calls";
import { MemberMonitor, type MemberMonitorProps } from "./member-monitor";
import { MemberTrace, type MemberTraceProps } from "./member-trace";

/** The card of the state with the last turn of the session. */
export function LiveMemberMonitor({
  session,
  ...props
}: Omit<MemberMonitorProps, "calls"> & { session: SessionPayload }) {
  const locale = useLocale();
  const { trace } = useSessionTrace(session);
  const turn = trace?.turns.at(-1);
  return <MemberMonitor {...props} calls={turn ? traceCalls(turn, locale) : undefined} />;
}

/** The turns and calls from the trace of the session. */
export function LiveMemberTrace({
  session,
  ...props
}: Omit<MemberTraceProps, "view"> & { session: SessionPayload }) {
  const view = useSessionTrace(session);
  return <MemberTrace {...props} view={view} />;
}
