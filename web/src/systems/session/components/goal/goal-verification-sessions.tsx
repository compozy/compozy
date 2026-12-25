import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Link } from "@tanstack/react-router";

import { Button, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { useGoalVerificationSessions } from "../../hooks/use-goal-verification-sessions";

const stateLabels: Record<string, typeof m.session_inspector_audit_starting> = {
  starting: m.session_inspector_audit_starting,
  active: m.session_inspector_audit_active,
  stopping: m.session_inspector_audit_stopping,
  stopped: m.session_inspector_audit_stopped,
};

function VerificationSessionList({ sessionId }: { sessionId: string }) {
  const locale = useLocale();

  const query = useGoalVerificationSessions(sessionId);
  return (
    <span className="flex flex-col gap-1">
      {query.isPending ? (
        <SkeletonRegion
          label={m.session_inspector_loading_verification_sessions({}, { locale })}
          className="flex flex-col gap-1"
        >
          <SkeletonText className="w-44 max-w-full" />
          <SkeletonText className="w-36 max-w-full" />
        </SkeletonRegion>
      ) : null}
      {query.isError ? (
        <Button variant="ghost" size="xs" onClick={() => void query.refetch()}>
          {m.session_inspector_retry_verification_sessions({}, { locale })}
        </Button>
      ) : null}
      {query.isSuccess && query.sessions.length === 0 ? (
        <span>{m.session_inspector_no_verification_sessions_recorded({}, { locale })}</span>
      ) : null}
      {query.sessions.map(session => (
        <Link
          key={session.id}
          to="/session/$id"
          params={{ id: session.id }}
          className="rounded-xs wrap-anywhere text-info underline-offset-2 hover:underline focus-visible:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
        >
          {session.name || session.id} ·{" "}
          {stateLabels[session.state]?.({}, { locale }) ?? session.state}
        </Link>
      ))}
      {query.hasNextPage ? (
        <Button
          variant="ghost"
          size="xs"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {m.session_inspector_load_more_verification_sessions({}, { locale })}
        </Button>
      ) : null}
    </span>
  );
}

export function GoalVerificationSessions({ sessionId }: { sessionId: string }) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  return (
    <span className="flex flex-col gap-1">
      <Button
        variant="ghost"
        size="xs"
        aria-expanded={open}
        onClick={() => setOpen(value => !value)}
      >
        {m.session_inspector_verification_sessions({}, { locale })}
      </Button>
      {open ? <VerificationSessionList sessionId={sessionId} /> : null}
    </span>
  );
}
