import type { AgentEventPayload } from "@compozy/client-core";
import { restartRecord } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { use, useEffect, useRef } from "react";

import { Button, Marker, Spinner, useRelativeTick } from "@compozy/ui";

import { useContinueInterrupted } from "../hooks/use-continue-interrupted";
import { restartLineView } from "../lib/session-restart-line";
import {
  SessionRuntimeRenderContext,
  type SessionRuntimeRenderContextValue,
} from "../lib/session-runtime-render-context-value";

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
        <section
          aria-label={view.title}
          className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg bg-surface-2 px-4 py-3"
        >
          <div className="flex min-w-0 flex-1 basis-64 items-start gap-2.5">
            <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-attn" />
            <div className="flex min-w-0 flex-col gap-0.5">
              <p className="text-body font-medium text-fg-strong">{view.title}</p>
              <p className="text-small-body text-pretty text-muted-foreground">{view.reason}</p>
            </div>
          </div>
          {session && interruptionId !== null ? (
            <ContinueButton
              interruptionId={interruptionId}
              onContinue={() => {
                continued.current = true;
              }}
              session={session}
            />
          ) : null}
        </section>
      )}
    </div>
  );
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
