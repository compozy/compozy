import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { lazy, Suspense, ViewTransition } from "react";
import { useAgentInstances } from "@/systems/agent";
import { AlertCircle, History } from "@compozy/ui/icons";

import { Button, Empty, Spinner, VIEW_TRANSITION_CLASS } from "@compozy/ui";

import { loadSessionWindowContent } from "./session-window-module-loader";
import { SessionReadOnlyTranscript } from "./session-read-only-transcript";
import { SessionWindowLoadingFrame } from "./session-window-rail";
import {
  useMarkSeenOnLeave,
  canPromptSession,
  SessionChatRuntimeProvider,
  type SessionPayload,
  SessionPromptRuntimeProvider,
} from "@/systems/session";
import { isSessionUnavailable } from "@/systems/session/adapters/session-api-errors";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

const SessionWindowContent = lazy(() =>
  loadSessionWindowContent().then(module => ({ default: module.SessionWindowContent }))
);

export function SessionWindowView({
  windowId,
  name,
  id,
  workspaceId,
  session,
  focused = false,
  liveTailEnabled,
  isLoading,
  error,
  onRetry,
  retrying = false,
}: {
  windowId: string;
  name: string;
  id: string;
  workspaceId: string;
  session: SessionPayload | undefined;
  focused?: boolean;
  liveTailEnabled: boolean;
  isLoading: boolean;
  error: Error | null;
  /** Reads the session again; offered when the read failed for a reason other than not-found. */
  onRetry?: () => void;
  retrying?: boolean;
}) {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const instances = useAgentInstances(isRemoteComputerId(computerId) ? computerId : undefined);
  const instance = instances.find(row => row.id === session?.instance_id);
  const currentSessionId = instance?.main_session_id;
  const superseded = Boolean(currentSessionId && currentSessionId !== session?.id);
  useMarkSeenOnLeave(instance, Boolean(session) && currentSessionId === session?.id, computerId);
  const sessionWorkspaceId = session?.workspace_id?.trim() ?? "";

  // A row pick keeps the live rail on screen while the picked session loads (#1923).
  if (isLoading) return <SessionWindowLoadingFrame windowId={windowId} sessionId={id} />;
  const placeholder = sessionWindowPlaceholder(
    {
      shown: session !== undefined && sessionWorkspaceId === workspaceId,
      error,
      onRetry,
      retrying,
    },
    locale
  );
  if (placeholder || !session) return placeholder;

  const resolvedAgentName = session.agent_name || name;
  if (superseded && currentSessionId) {
    return (
      <>
        <SessionReadOnlyTranscript
          session={session}
          agentName={resolvedAgentName}
          liveTailEnabled={false}
        />
        <div className="mx-auto flex w-full max-w-3xl items-center gap-3 px-6 pt-2 pb-5">
          <div className="flex min-w-0 flex-1 items-center gap-3 rounded-lg bg-surface-2 px-3 py-2.5 shadow-hairline-inset">
            <History aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 text-small-body text-muted-foreground">
              {m.shell_apps_this_conversation_moved_on_you_can_read_it({}, { locale })}
            </span>
            <a
              className="text-small-body text-fg underline"
              href={
                isRemoteComputerId(computerId)
                  ? `/agents/${encodeURIComponent(resolvedAgentName)}/sessions/${encodeURIComponent(currentSessionId)}?computer=${encodeURIComponent(computerId)}`
                  : `/session/${encodeURIComponent(currentSessionId)}`
              }
            >
              {m.shell_apps_open_the_current_one({}, { locale })}
            </a>
          </div>
        </div>
      </>
    );
  }

  // A User-scope session has no workspace but is live work; only legacy sessions without
  // any scope fall back to the read-only history.
  const runtimeWorkspaceId = session.scope === "user" ? USER_SCOPE_SELECTOR : sessionWorkspaceId;
  if (runtimeWorkspaceId === "") {
    return (
      <SessionReadOnlyTranscript
        session={session}
        agentName={resolvedAgentName}
        liveTailEnabled={false}
      />
    );
  }
  // The keyed boundary replaces the departing session's providers and composer together.
  // Route identity is urgent: the next session or its loading state must replace the old
  // conversation without waiting for an animation. The boundary can still animate an
  // eligible transition; live updates and unrelated tab swaps never snapshot it.
  return (
    <ViewTransition
      key={id}
      default="none"
      enter={VIEW_TRANSITION_CLASS.fade}
      exit={VIEW_TRANSITION_CLASS.fade}
    >
      <Suspense fallback={<SessionWindowLoadingFrame windowId={windowId} sessionId={id} />}>
        <SessionPromptRuntimeProvider canPrompt={canPromptSession(session)} session={session}>
          <SessionChatRuntimeProvider
            session={session}
            sessionId={id}
            workspaceId={runtimeWorkspaceId}
            liveTailEnabled={liveTailEnabled}
          >
            <SessionWindowContent
              focused={focused}
              liveDataEnabled={liveTailEnabled}
              windowId={windowId}
              agentName={resolvedAgentName}
              sessionId={id}
              session={session}
              workspaceId={runtimeWorkspaceId}
            />
          </SessionChatRuntimeProvider>
        </SessionPromptRuntimeProvider>
      </Suspense>
    </ViewTransition>
  );
}

/**
 * What the window shows instead of a loaded session: a retryable notice when the
 * read failed for any reason but not-found, and "Couldn't find this session" only
 * for a session that is not there (or not in this workspace). `null` once the session
 * can be shown.
 */
function sessionWindowPlaceholder(
  {
    shown,
    error,
    onRetry,
    retrying,
  }: {
    shown: boolean;
    error: Error | null;
    onRetry?: () => void;
    retrying: boolean;
  },
  locale: Locale = getLocale()
): React.ReactNode {
  if (shown) return null;
  if (error && !isSessionUnavailable(error)) {
    return (
      <SessionWindowNotice
        title={m.shell_apps_couldnt_load_this_session({}, { locale })}
        detail={error.message}
        action={onRetry ? <SessionWindowRetry onRetry={onRetry} retrying={retrying} /> : undefined}
      />
    );
  }
  return (
    <SessionWindowNotice
      title={m.shell_apps_couldnt_find_this_session({}, { locale })}
      detail={error?.message}
    />
  );
}

function SessionWindowRetry({ onRetry, retrying }: { onRetry: () => void; retrying: boolean }) {
  const locale = useLocale();
  return (
    <Button
      data-testid="session-window-retry"
      disabled={retrying}
      onClick={onRetry}
      size="sm"
      type="button"
      variant="secondary"
    >
      {retrying ? <Spinner aria-hidden="true" className="size-3" /> : null}
      {m.shell_apps_try_again({}, { locale })}
    </Button>
  );
}

/**
 * A session the window cannot show. The headline is always plain copy; a raw
 * error message, when there is one, stays behind Empty's "Details" fold.
 */
export function SessionWindowNotice({
  title,
  detail,
  action,
}: {
  title: string;
  detail?: string | null;
  action?: React.ReactNode;
}) {
  return (
    <Empty
      className="min-h-full"
      icon={AlertCircle}
      role="alert"
      size="compact"
      title={title}
      cause={detail || undefined}
      action={action}
    />
  );
}
