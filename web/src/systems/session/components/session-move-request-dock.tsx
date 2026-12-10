import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveRequestDock } from "../hooks/use-session-move-request-dock";
import { sessionMoveReceiptStatus } from "../lib/session-move-state";
import type { ComputerMoveRequestPayload, SessionPayload } from "../types";
import { SessionMoveRequestCardView } from "./session-move-request-card-view";

export interface SessionMoveRequestDockProps {
  session: SessionPayload;
  computerId: ComputerId;
  agentName: string;
  openInThisWindow?: (session: SessionPayload) => void;
}

/**
 * Docks the agent's open move request above the composer (`_uiux.md` S6). A request that reached
 * a terminal status leaves only its receipt row in the transcript, so the dock closes.
 */
export function SessionMoveRequestDock({ session, ...props }: SessionMoveRequestDockProps) {
  const request = session.computer_move_request;
  if (!request || sessionMoveReceiptStatus(request.status) !== null) return null;
  return (
    <SessionMoveRequestCard
      key={request.request_id}
      request={request}
      session={session}
      {...props}
    />
  );
}

function SessionMoveRequestCard({
  session,
  request,
  computerId,
  agentName,
  openInThisWindow,
}: SessionMoveRequestDockProps & { request: ComputerMoveRequestPayload }) {
  const dock = useSessionMoveRequestDock({ session, request, computerId, openInThisWindow });
  const { dialog } = dock;
  return (
    <SessionMoveRequestCardView
      agentName={agentName}
      canConfirm={dialog.model.canSubmit}
      capture={dialog.capture}
      confirmLabel={dialog.model.primaryLabel}
      continuationPrompt={request.continuation_prompt}
      error={dock.error}
      errorAction={dock.errorAction}
      errorTone={dock.errorTone}
      notes={dialog.model.notes}
      onBack={dock.onBack}
      onCancelPending={dock.onCancelPending}
      onConfirm={dock.onConfirm}
      onDismiss={dock.onDismiss}
      onSelect={dialog.select}
      profile={dialog.profile}
      progressLabel={dialog.progress?.steps.find(step => step.status === "running")?.title ?? null}
      reason={request.reason}
      releaseHold={dialog.model.releaseHold}
      releaseStale={dialog.releaseStale}
      selectedId={dialog.selectedId}
      source={dialog.source}
      sourceName={dialog.source.name}
      status={dock.status}
      targetLoading={dialog.targetLoading}
      targets={dialog.targets}
      writers={dialog.writers}
      writersNotice={dialog.writersNotice}
    />
  );
}
