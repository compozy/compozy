import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, Spinner } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
// Deep import: the session barrel reaches this system through the window.
import { useUnarchiveSession } from "@/systems/session/hooks/use-session-actions";

import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { usePanelBoundSession } from "../../../hooks/use-panel-bound-session";
import { isArchivedLead } from "../../../lib/team-run/lead-recovery";

export interface LeadRecoveryProps {
  sessionId: string;
  swarmId: string;
  /** The program offers a stronger action beside this one. */
  secondary?: boolean;
}

/**
 * Brings the archived lead back with the unarchive operation of the Web. The program cannot do it,
 * so the button shows only for a session that is the archived lead of this swarm.
 */
export function LeadRecovery({ sessionId, swarmId, secondary = false }: LeadRecoveryProps) {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const { workspaceId, actionsDisabled } = usePanelBlockHost();
  const bound = usePanelBoundSession(sessionId, workspaceId);
  const unarchive = useUnarchiveSession();
  if (bound.kind !== "live" || !isArchivedLead(bound.session, swarmId)) return null;
  const { id, workspace_id, profile_name } = bound.session;
  return (
    <span className="inline-flex min-w-0 flex-col items-start gap-1">
      <Button
        aria-busy={unarchive.isPending || undefined}
        disabled={unarchive.isPending || actionsDisabled}
        onClick={() => unarchive.mutate({ id, workspace_id, profile_name, computerId })}
        size="sm"
        type="button"
        variant={secondary ? "secondary" : "primary"}
      >
        {unarchive.isPending ? <Spinner aria-hidden="true" className="size-3" /> : null}
        {m.swarm_overview_bring_lead_back({}, { locale })}
      </Button>
      {unarchive.error ? (
        <span className="text-micro leading-snug wrap-anywhere text-destructive" role="alert">
          {unarchive.error.message || m.swarm_overview_bring_lead_back_failed({}, { locale })}
        </span>
      ) : null}
    </span>
  );
}
