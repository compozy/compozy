import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";
import { Button, FieldError, Spinner } from "@compozy/ui";

import { useCompactSession } from "../hooks/use-compact-session";
import { useInvokeSessionCommand } from "../hooks/use-invoke-session-command";
import {
  canCompactNow,
  canSendCompactionFallback,
  describeCompactionFailure,
  resolveCompactionCommand,
} from "../lib/session-compaction";
import { hasActivePrompt } from "../lib/session-running";
import type { SessionPayload } from "../types";

interface SessionContextCompactViewProps {
  /** A turn is running or the session cannot take a request; the button stays but is inert. */
  disabled: boolean;
  /** The inline sentence for the last refused or failed request. */
  error: string | null;
  label: string;
  onCompact: () => void;
  /** The request is in flight. */
  pending: boolean;
  /** The accepted receipt; a fallback says "Sent (not advertised)". */
  receipt?: string;
}

/** The Compact now button and its inline refusal, as one action row of the context rail. */
function SessionContextCompactView({
  disabled,
  error,
  label,
  onCompact,
  pending,
  receipt,
}: SessionContextCompactViewProps) {
  return (
    <div className="flex flex-col items-start gap-1.5">
      <Button
        aria-busy={pending}
        data-testid="session-context-compact-now"
        disabled={disabled || pending}
        onClick={onCompact}
        size="sm"
        type="button"
        variant="secondary"
      >
        {pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
        {label}
      </Button>
      {receipt ? (
        <span
          className="text-small-body text-muted-foreground"
          data-testid="session-context-compact-receipt"
        >
          {receipt}
        </span>
      ) : null}
      {error ? <FieldError data-testid="session-context-compact-error">{error}</FieldError> : null}
    </div>
  );
}

function SessionContextCompactControl({
  session,
  workspaceId,
}: {
  session: SessionPayload;
  workspaceId: string;
}) {
  const locale = useLocale();

  const running = hasActivePrompt(session);
  const { error, isPending, mutate, reset } = useCompactSession(workspaceId, session.id);

  // A refusal stays readable while the session is busy; once the turn ends it no longer describes anything.
  useEffect(() => {
    if (!running) reset();
  }, [reset, running]);

  return (
    <SessionContextCompactView
      disabled={!canCompactNow(session)}
      error={error ? describeCompactionFailure(error, locale) : null}
      label={m.session_inspector_compact_now({}, { locale })}
      onCompact={() => mutate()}
      pending={isPending}
    />
  );
}

/**
 * The advertised fallback: the agent never announced `compact`/`compress`, so
 * the operator explicitly sends `/compact` as an unadvertised command. The
 * receipt says "Sent (not advertised)" because acceptance is not compaction.
 */
function SessionContextCompactFallback({
  session,
  workspaceId,
}: {
  session: SessionPayload;
  workspaceId: string;
}) {
  const locale = useLocale();

  const invoke = useInvokeSessionCommand(workspaceId, session.id);
  const [receipt, setReceipt] = useState<string>();
  const [error, setError] = useState<string | null>(null);

  return (
    <SessionContextCompactView
      disabled={!canSendCompactionFallback(session)}
      error={error}
      label={m.session_inspector_send_compact_anyway({}, { locale })}
      onCompact={() => {
        setError(null);
        // A new attempt owns the row: the previous receipt described a send
        // that is no longer the last one, so it leaves before the request.
        setReceipt(undefined);
        invoke.mutate(
          {
            name: "compact",
            request: { args: "", allow_unadvertised: true },
          },
          {
            onSuccess: result => {
              setReceipt(
                result.advertised
                  ? m.session_inspector_accepted({}, { locale })
                  : m.session_inspector_sent_not_advertised({}, { locale })
              );
            },
            onError: failure => setError(failure.message),
          }
        );
      }}
      pending={invoke.isPending}
      receipt={receipt}
    />
  );
}

/**
 * Asks the agent to compact its own context. An advertised command goes through
 * the dedicated compaction path; without one the operator may still send the
 * literal, marked as not advertised. Nothing here decides what compaction means.
 */
export function SessionContextCompactAction({ session }: { session: SessionPayload }) {
  const workspaceId = session.workspace_id?.trim();
  if (!workspaceId) return null;
  return resolveCompactionCommand(session.available_commands) === null ? (
    <SessionContextCompactFallback key={session.id} session={session} workspaceId={workspaceId} />
  ) : (
    <SessionContextCompactControl key={session.id} session={session} workspaceId={workspaceId} />
  );
}
