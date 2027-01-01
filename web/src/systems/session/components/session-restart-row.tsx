import type { AgentEventPayload } from "@compozy/client-core";
import { restartRecord } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { use, useEffect, useRef } from "react";

import { Button, Marker, Spinner, useRelativeTick } from "@compozy/ui";

import { contractHomePath, useUserHomeDir } from "@/systems/workspace";

import { useContinueInterrupted } from "../hooks/use-continue-interrupted";
import { restartLineView, restartReasonSentence } from "../lib/session-restart-line";
import {
  SessionRuntimeRenderContext,
  type SessionRuntimeRenderContextValue,
} from "../lib/session-runtime-render-context-value";
import { SessionNoticeRow } from "./session-notice-row";

/**
 * What a restart did to one turn (`_uiux.md` U2): a quiet line, or a notice with the reason and
 * Continue while the daemon permits it.
 */
export function SessionRestartRow({ events }: { events: readonly AgentEventPayload[] }) {
  const locale = useLocale();
  const session = use(SessionRuntimeRenderContext);
  const record = restartRecord(events);
  const nowMs = useRelativeTick(record?.turnId ?? "");
  const rowRef = useRef<HTMLDivElement>(null);
  const continued = useRef(false);
  const view = record
    ? restartLineView({ record, restart: session?.sessionRestart, nowMs, locale })
    : null;
  const interruptionId = view?.kind === "notice" ? view.interruptionId : null;
  const hasAction = interruptionId !== null;

  // The button goes away after it works. The row then keeps the place of a keyboard user.
  useEffect(() => {
    if (hasAction || !continued.current) return;
    continued.current = false;
    if (document.activeElement === document.body) rowRef.current?.focus({ preventScroll: true });
  }, [hasAction]);

  if (!view) return null;
  return (
    <div
      className="min-w-0 rounded-lg outline-none"
      data-testid="session-restart"
      ref={rowRef}
      tabIndex={-1}
    >
      {view.kind === "line" ? (
        <Marker icon={<RefreshCw />} role="status" tone="neutral">
          {view.text}
        </Marker>
      ) : (
        <SessionNoticeRow
          icon={<TriangleAlert className="text-attn" />}
          reason={<RestartReason folder={view.missingFolder} reason={view.reason} />}
          title={view.title}
        >
          {session && interruptionId !== null ? (
            <ContinueButton
              interruptionId={interruptionId}
              onContinue={() => {
                continued.current = true;
              }}
              session={session}
            />
          ) : null}
        </SessionNoticeRow>
      )}
    </div>
  );
}

/** The reason in words, with the path of a missing folder in the form that the operator reads. */
function RestartReason({ reason, folder }: { reason: string | undefined; folder?: string }) {
  const locale = useLocale();
  const homeDir = useUserHomeDir({ enabled: Boolean(folder) });
  return restartReasonSentence(reason, locale, folder && contractHomePath(folder, homeDir));
}

function ContinueButton({
  interruptionId,
  session,
  onContinue,
}: {
  interruptionId: string;
  session: SessionRuntimeRenderContextValue;
  onContinue: () => void;
}) {
  const locale = useLocale();
  const { continueTurn, isContinuing } = useContinueInterrupted({
    sessionId: session.sessionId,
    workspaceId: session.workspaceId,
    profile: session.sessionProfileName,
  });
  return (
    <Button
      disabled={isContinuing}
      // The focus stays on the button while the request runs.
      focusableWhenDisabled
      onClick={() => {
        onContinue();
        continueTurn(interruptionId);
      }}
      size="sm"
      type="button"
      variant="primary"
    >
      {isContinuing ? (
        <>
          <Spinner aria-hidden="true" />
          {m.transcript_restart_continuing_action({}, { locale })}
        </>
      ) : (
        m.transcript_restart_continue({}, { locale })
      )}
    </Button>
  );
}
