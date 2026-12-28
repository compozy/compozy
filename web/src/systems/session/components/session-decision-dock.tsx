import * as m from "@compozy/i18n/messages/composer";
import { derivePendingPermissions } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { X } from "@compozy/ui/icons";
import { Button, Dock } from "@compozy/ui";

import { useSessionClarifications } from "../hooks/use-session-clarifications";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { useSessionDecisionMessages } from "../hooks/use-session-transcript-thread-messages";
import { useSessionQuestionnaireQueue } from "@/systems/session/hooks/use-session-questionnaire";
import { permissionOccurrenceKey } from "../lib/session-pending-interactions";
import { PermissionDock } from "./permission-dock";
import { SessionQuestionnaireDock } from "@/systems/session/components/session-questionnaire";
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
  const locale = useLocale();

  const [dismissed, setDismissed] = useState<string>();
  const decisionMessages = useSessionDecisionMessages();
  // Decisions the daemon already settled behind the transcript's back (expired at a
  // restart) are not asks: the transcript renders their receipt, the dock never docks them.
  const expiredInteractions = useSessionRuntimeRenderContext()?.expiredInteractions;
  const clarifications = useSessionClarifications(workspaceId, sessionId, { enabled });
  // A failed read offers nothing to answer. A question that closed on an unsent answer still shows.
  const questionnaires = useSessionQuestionnaireQueue(
    sessionId,
    clarifications.error ? [] : (clarifications.data ?? [])
  );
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
  const permission = pendingPermissions[0];
  if (permission) {
    const total = pendingPermissions.length + questionnaires.length;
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

  const total = questionnaires.length;
  const occurrence = JSON.stringify([workspaceId, sessionId, clarifications.errorUpdatedAt]);
  if (clarifications.error && total === 0 && dismissed !== occurrence) {
    return (
      <Dock
        role="region"
        aria-label={m.composer_decision_status({}, { locale })}
        data-testid="session-decision-dock-error"
      >
        <Dock.Status className="mt-0" role="alert" tone="destructive">
          {m.composer_couldnt_load_pending_questions({}, { locale })}
          <Button
            type="button"
            variant="link"
            size="xs"
            disabled={!enabled || clarifications.isFetching}
            onClick={() => void clarifications.refetch()}
          >
            {m.composer_try_again({}, { locale })}
          </Button>
          <Button
            variant="quiet"
            size="icon-xs"
            type="button"
            aria-label={m.composer_dismiss({}, { locale })}
            title={m.composer_dismiss({}, { locale })}
            onClick={() => setDismissed(occurrence)}
          >
            <X aria-hidden />
          </Button>
        </Dock.Status>
      </Dock>
    );
  }

  if (total === 0) {
    // This session's own asks lead; only then do asks from the sessions it started dock.
    return <RelayedApprovalDock sessionId={sessionId} workspaceId={workspaceId} />;
  }
  const countLabel = total > 1 ? `1/${total}` : null;

  const clarification = questionnaires[0];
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
    />
  );
}
