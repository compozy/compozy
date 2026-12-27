import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { use, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "@/components/assistant-ui/session-thread-content-rail-constants";
import { computerRegistryKeys } from "@/systems/computers";
import {
  type SessionPayload,
  SessionResumeFailure,
  SessionRuntimeRecoveryNotice,
  SessionStopAttentionNotice,
  hasUnrecoverableRuntime,
} from "@/systems/session";
import { SessionDiagnosticsNotice } from "@/systems/session/components/session-diagnostics-notice";
import { RemoteEntitlementPausedBanner } from "@/systems/session/components/remote-entitlement-paused-banner";
import { RemoteOfflineComposerBanner } from "@/systems/session/components/remote-offline-composer-banner";

import { OsShellContext } from "../../contexts/os-shell-context";
import type { useSessionWindowController } from "./use-session-window-controller";

type SessionWindowControls = ReturnType<typeof useSessionWindowController>["controls"];

/**
 * The one session-level notice above the transcript, on the transcript's inset
 * rail so it aligns with the messages below instead of running edge to edge.
 * Precedence: a recovering runtime, then an unverified stop, then an attach
 * failure, then a runtime that can only be forked. A turn that went quiet is
 * not a session-level notice: the working status line under the transcript
 * says so, and the composer and topbar Stop stay the action.
 *
 * The daemon's own findings about the session (a missing session folder, a
 * missing workspace) sit beside those notices rather than in the chain: they
 * are durable facts about what the session still offers, not a transient state,
 * so they never displace a notice that names an action the operator can take.
 */
type SessionWindowNoticeProps = {
  agentName: string;
  controls: SessionWindowControls;
  isForking: boolean;
  onFork: () => void;
  session: SessionPayload;
  sessionId: string;
};

export function SessionWindowNotice(props: SessionWindowNoticeProps) {
  return (
    <ThreadContentRail
      data-testid="session-window-notice-rail"
      inset={SESSION_THREAD_CONTENT_INSET_DEFAULT}
    >
      <SessionWindowNoticeContent {...props} />
      <SessionDiagnosticsNotice className="mt-3" session={props.session} />
    </ThreadContentRail>
  );
}

function SessionWindowNoticeContent({
  agentName,
  controls,
  isForking,
  onFork,
  session,
  sessionId,
}: SessionWindowNoticeProps) {
  const locale = useLocale();
  const [dismissed, setDismissed] = useState<string>();
  const occurrence = JSON.stringify([sessionId, session.runtime.status, session.updated_at]);
  if (session.runtime.status === "recovering") {
    return (
      <SessionRuntimeRecoveryNotice
        attempt={session.runtime.recovery?.attempt}
        maxAttempts={session.runtime.recovery?.max_attempts}
        reason={session.runtime.recovery?.reason}
      />
    );
  }
  if (controls.stopAttention !== null) {
    return (
      <SessionStopAttentionNotice
        isRetrying={controls.isStopRetrying}
        onRetry={controls.canRetryStop ? () => controls.handleStop() : undefined}
      />
    );
  }
  if (hasUnrecoverableRuntime(session) && occurrence !== dismissed) {
    return (
      <SessionResumeFailure
        agentName={agentName}
        isRetrying={isForking}
        message={m.shell_apps_this_session_cant_continue_start_a_new_session({}, { locale })}
        missingProvider={null}
        onDismiss={() => setDismissed(occurrence)}
        onRetry={onFork}
        retryLabel={m.shell_apps_restart_in_a_new_session({}, { locale })}
        sessionId={sessionId}
        title={m.shell_apps_session_ended({}, { locale })}
      />
    );
  }
  return null;
}

/** Remote offline / Pro-plan pause banner rendered directly below the session composer. */
export function SessionRemoteComposerBanner({
  offlineComputerName,
  entitlementPausedComputerName,
}: {
  offlineComputerName: string | null;
  entitlementPausedComputerName: string | null;
}) {
  const shell = use(OsShellContext);
  const queryClient = useQueryClient();

  if (offlineComputerName) {
    return (
      <RemoteOfflineComposerBanner
        computerName={offlineComputerName}
        onReconnect={() =>
          void queryClient.invalidateQueries({
            queryKey: computerRegistryKeys.all,
          })
        }
      />
    );
  }
  if (!entitlementPausedComputerName) return null;
  return (
    <RemoteEntitlementPausedBanner
      computerName={entitlementPausedComputerName}
      onUpgrade={
        shell
          ? () =>
              void shell.coordinator.userOpen({
                app: "settings",
                route: { pathname: "/settings/account", search: {} },
              })
          : undefined
      }
    />
  );
}
