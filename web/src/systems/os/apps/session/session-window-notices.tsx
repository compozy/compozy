import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { use, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "@/components/assistant-ui/session-thread-content-rail-constants";
import { computerRegistryKeys } from "@/systems/computers";
import {
  type SessionPayload,
  type SessionQuotaWait,
  SessionQuotaWaitNotice,
  SessionResumeFailure,
  SessionRuntimeRecoveryNotice,
  SessionStopAttentionNotice,
  hasUnrecoverableRuntime,
  useCancelQuotaWait,
} from "@/systems/session";
import { SessionDeriveContext } from "@/systems/session/contexts/session-derive-context-value";
import { sessionComputerOf } from "@/systems/session/lib/session-row-ref";
import { RemoteEntitlementPausedBanner } from "@/systems/session/components/remote-entitlement-paused-banner";
import { RemoteOfflineComposerBanner } from "@/systems/session/components/remote-offline-composer-banner";

import { OsShellContext } from "../../contexts/os-shell-context";
import { useAddReserveModel } from "./hooks/use-add-reserve-model";
import { useSessionQuotaAccounts } from "./hooks/use-session-quota-accounts";
import type { useSessionWindowController } from "./use-session-window-controller";

type SessionWindowControls = ReturnType<typeof useSessionWindowController>["controls"];

/**
 * The one session-level notice above the transcript, on the transcript's inset
 * rail so it aligns with the messages below instead of running edge to edge.
 * Precedence: a recovering runtime, then an unverified stop, then an attach
 * failure, then a runtime that can only be forked, then a wait for provider quota. A turn that went quiet is
 * not a session-level notice: the working status line under the transcript
 * says so, and the composer and topbar Stop stay the action.
 */
type SessionWindowNoticeProps = {
  agentName: string;
  controls: SessionWindowControls;
  isForking: boolean;
  onFork: () => void;
  /** The reader cannot act on this session. */
  readOnly?: boolean;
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
    </ThreadContentRail>
  );
}

function SessionWindowNoticeContent({
  agentName,
  controls,
  isForking,
  onFork,
  readOnly = false,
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
  if (session.quota_wait) {
    return (
      <SessionWindowQuotaWait readOnly={readOnly} session={session} wait={session.quota_wait} />
    );
  }
  return null;
}

/** Only a session that waits for quota reads the usage and holds the actions. */
function SessionWindowQuotaWait({
  readOnly,
  session,
  wait,
}: {
  readOnly: boolean;
  session: SessionPayload;
  wait: SessionQuotaWait;
}) {
  const accounts = useSessionQuotaAccounts(session, wait.provider, sessionComputerOf(session));
  const requestContinue = use(SessionDeriveContext);
  const addReserveModel = useAddReserveModel(session, wait, readOnly);
  const { cancel, isCanceling } = useCancelQuotaWait(session);
  return (
    <SessionQuotaWaitNotice
      accounts={accounts}
      isCanceling={isCanceling}
      onAddReserveModel={addReserveModel}
      onCancel={readOnly ? undefined : cancel}
      onContinueWithAgent={readOnly || !requestContinue ? undefined : () => requestContinue()}
      wait={wait}
    />
  );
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
