import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";

import { Activity, useState } from "react";
import { X } from "@compozy/ui/icons";
import { Button, Dock } from "@compozy/ui";

import { useLiveDecision } from "../hooks/use-live-decision";
import { SessionHeldActions } from "./session-held-actions";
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
export function SessionDecisionDock(props: SessionDecisionDockProps) {
  const live = useLiveDecision(props.sessionId, props.workspaceId, props.enabled ?? true);
  const [editingScope, setEditingScope] = useState<string | null>(null);
  const scope = JSON.stringify([props.workspaceId, props.sessionId]);
  return (
    <>
      {live ? (
        <LiveDecision
          key={scope}
          {...props}
          decision={live}
          interruptedEdit={editingScope === scope}
        />
      ) : null}
      <Activity mode={live ? "hidden" : "visible"}>
        <SessionHeldActions
          {...props}
          enabled={props.enabled ?? true}
          onEditingChange={editing => setEditingScope(editing ? scope : null)}
        >
          <RelayedApprovalDock sessionId={props.sessionId} workspaceId={props.workspaceId} />
        </SessionHeldActions>
      </Activity>
    </>
  );
}

function LiveDecision({
  enabled = true,
  sessionId,
  workspaceId,
  decision,
  interruptedEdit,
}: SessionDecisionDockProps & {
  interruptedEdit: boolean;
  decision: NonNullable<ReturnType<typeof useLiveDecision>>;
}) {
  const locale = useLocale();
  // Hiding the editor can send its next keystroke to the document. Keep the
  // interruption until the user interacts with the permission, even after blur.
  const [guarded, setGuarded] = useState(() => interruptedEdit);
  if (decision.kind === "permission") {
    return (
      <PermissionDock
        enabled={enabled && !guarded}
        onActivate={() => setGuarded(false)}
        key={decision.occurrence}
        permission={decision.permission}
        sessionId={sessionId}
        workspaceId={workspaceId}
        countLabel={decision.countLabel}
        onResolved={decision.onResolved}
      />
    );
  }

  if (decision.kind === "error") {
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
            disabled={decision.retryDisabled}
            onClick={decision.retry}
          >
            {m.composer_try_again({}, { locale })}
          </Button>
          <Button
            variant="quiet"
            size="icon-xs"
            type="button"
            aria-label={m.composer_dismiss({}, { locale })}
            title={m.composer_dismiss({}, { locale })}
            onClick={decision.dismiss}
          >
            <X aria-hidden />
          </Button>
        </Dock.Status>
      </Dock>
    );
  }

  const { clarification, countLabel } = decision;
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
