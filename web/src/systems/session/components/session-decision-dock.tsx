import { use, useState } from "react";

import { Dock } from "@compozy/ui";

import { useSessionClarifications } from "../hooks/use-session-clarifications";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { useSessionDecisionMessages } from "../hooks/use-session-transcript-thread-messages";
import { SessionQuestionsPanelContext } from "../lib/session-questions-panel-context";
import { derivePendingPermissions } from "../lib/pending-permissions";
import { permissionOccurrenceKey } from "../lib/session-pending-interactions";
import { PermissionDock } from "./permission-dock";
import { SessionQuestionnaireDock, useSettledQuestionnaires } from "./session-questionnaire";
import { RelayedApprovalDock } from "./always-on/reports/relayed-approvals";

export interface SessionDecisionDockProps {
  enabled?: boolean;
  sessionId: string;
  workspaceId: string;
}

/**
 * Composer-zone decision host: permission and clarification asks leave the
 * transcript and dock here, one at a time — permissions first, then pending
 * questionnaires — with a mono "1/N" counter when decisions queue up. The
 * transcript keeps only one-line receipts.
 */
export function SessionDecisionDock({
  enabled = true,
  sessionId,
  workspaceId,
}: SessionDecisionDockProps) {
  const decisionMessages = useSessionDecisionMessages();
  // Decisions the daemon already settled behind the transcript's back (expired at a
  // restart) are not asks: the transcript renders their receipt, the dock never docks them.
  const expiredInteractions = useSessionRuntimeRenderContext()?.expiredInteractions;
  const clarifications = useSessionClarifications(workspaceId, sessionId, { enabled });
  // Questionnaires settled here or in the Questions panel hide before the pending read catches up.
  const settledQuestionnaires = useSettledQuestionnaires();
  const questionsPanel = use(SessionQuestionsPanelContext);
  // Locally-resolved ids hide a decided ask before the durable transcript /
  // pending-list catch up, so the next queued decision surfaces immediately.
  const [resolvedIds, setResolvedIds] = useState<ReadonlySet<string>>(() => new Set());
  const markResolved = (id: string) =>
    setResolvedIds(previous => {
      const next = new Set(previous);
      next.add(id);
      return next;
    });

  const pendingPermissions = derivePendingPermissions(decisionMessages).filter(
    permission =>
      !resolvedIds.has(permissionOccurrenceKey(permission)) &&
      !expiredInteractions?.has(permissionOccurrenceKey(permission))
  );
  const pendingClarifications = clarifications.error
    ? []
    : (clarifications.data ?? []).filter(
        clarification => !settledQuestionnaires[clarification.request_id]
      );
  const permission = pendingPermissions[0];
  if (permission) {
    const total = pendingPermissions.length + pendingClarifications.length;
    return (
      <PermissionDock
        enabled={enabled}
        key={permissionOccurrenceKey(permission)}
        permission={permission}
        sessionId={sessionId}
        workspaceId={workspaceId}
        countLabel={total > 1 ? `1/${total}` : null}
        onResolved={() => markResolved(permissionOccurrenceKey(permission))}
      />
    );
  }

  if (clarifications.error) {
    return (
      <Dock role="region" aria-label="Decision status" data-testid="session-decision-dock-error">
        <Dock.Status className="mt-0" role="alert" tone="destructive">
          Couldn’t load pending questions.
        </Dock.Status>
      </Dock>
    );
  }

  const total = pendingClarifications.length;
  if (total === 0) {
    // This session's own asks lead; only then do asks from the sessions it started dock.
    return <RelayedApprovalDock sessionId={sessionId} workspaceId={workspaceId} />;
  }
  const countLabel = total > 1 ? `1/${total}` : null;

  const clarification = pendingClarifications[0];
  if (!clarification) {
    return null;
  }
  return (
    <SessionQuestionnaireDock
      enabled={enabled}
      key={clarification.request_id}
      clarification={clarification}
      sessionId={sessionId}
      workspaceId={workspaceId}
      countLabel={countLabel}
      panelAvailable={questionsPanel}
    />
  );
}
