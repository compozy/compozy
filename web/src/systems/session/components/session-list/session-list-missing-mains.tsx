import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Play } from "@compozy/ui/icons";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Button } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  GLOBAL_SCOPE,
  AgentMark,
  agentAvatarAppearance,
  agentInstanceHeldWithoutMain,
  agentPauseCopy,
  agentScopeLabel,
  useAgentInstanceActions,
  useAgentInstances,
  type AgentInstancePayload,
} from "@/systems/agent";

import { invalidateWorkspaceSessionCatalog } from "../../lib/session-query-invalidation";
import type { SessionListTarget } from "../../types";
import { LazyHeldAgentRow } from "../agent-move/agent-move-on-demand";

function instanceMatchesScope(
  instance: AgentInstancePayload,
  focusedWorkspaceId: string | null,
  allProjects: boolean
): boolean {
  if (allProjects || focusedWorkspaceId === null) return true;
  if (focusedWorkspaceId === GLOBAL_SCOPE) return instance.workspace_id === "";
  return instance.workspace_id === focusedWorkspaceId;
}

/**
 * Conditional scoped recovery strip (`US-001` AC-1.8, `_uiux.md` S1):
 * renders only when one or more active/paused non-archived always-on instances in the active
 * scope have `main_session_id == null`, offering one-click `Start main session` (`ensureMain`).
 * A copy that a move holds cannot start one, so it shows its move and **Restore here** instead.
 */
export function SessionListMissingMains({
  focusedWorkspaceId,
  allProjects = false,
  computerId,
  readOnly = false,
  enabled = true,
  heldOnly = false,
  onSelectSession,
}: {
  focusedWorkspaceId: string | null;
  allProjects?: boolean;
  computerId?: ComputerId;
  readOnly?: boolean;
  enabled?: boolean;
  /** Only the agents that a move holds: the list of several computers starts no main session. */
  heldOnly?: boolean;
  onSelectSession: (session: SessionListTarget) => void;
}) {
  const locale = useLocale();

  const remote = isRemoteComputerId(computerId);
  const instances = useAgentInstances(remote ? computerId : undefined, enabled);
  const actions = useAgentInstanceActions(remote ? computerId : undefined);
  const queryClient = useQueryClient();
  const [recoveringId, setRecoveringId] = useState<string | null>(null);

  if (!enabled) return null;

  const missing = instances.filter(
    instance =>
      (instance.state === "active" || instance.state === "paused") &&
      !instance.main_session_id &&
      (!heldOnly || agentInstanceHeldWithoutMain(instance)) &&
      instanceMatchesScope(instance, focusedWorkspaceId, allProjects)
  );
  if (missing.length === 0) return null;

  return (
    <div className="flex flex-col gap-1 px-2 pb-1.5" data-testid="missing-main-recovery">
      {missing.map(instance => {
        const busy = recoveringId === instance.id;
        return (
          <div
            className="flex items-center gap-2.5 rounded-md border border-line bg-card px-2.5 py-2"
            data-testid={`missing-main-recovery-${instance.id}`}
            key={instance.id}
          >
            <AgentMark
              appearance={agentAvatarAppearance(instance.resolved_appearance, instance.agent_name)}
              label={instance.label}
              provider={instance.provider}
              quietIdle
              size={24}
              state="paused"
              surfaceClassName="ring-card"
            />
            {agentInstanceHeldWithoutMain(instance) ? (
              <LazyHeldAgentRow
                computerId={remote ? computerId : undefined}
                fallback={
                  <div className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate text-small-body font-medium text-fg">
                      {instance.label}
                    </span>
                    <span className="text-eyebrow text-subtle">
                      {agentPauseCopy(instance, locale)}
                    </span>
                  </div>
                }
                instance={instance}
                onOpenSession={onSelectSession}
                readOnly={readOnly}
              />
            ) : (
              <>
                <div className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-small-body font-medium text-fg">
                    {instance.label}
                  </span>
                  <span className="truncate text-eyebrow text-subtle">
                    {agentScopeLabel(instance.scope, locale)}{" "}
                    {m.session_sidebar_no_main_session({}, { locale })}
                  </span>
                </div>
                <Button
                  data-testid={`missing-main-start-${instance.id}`}
                  disabled={readOnly || busy}
                  onClick={() => {
                    setRecoveringId(instance.id);
                    void actions
                      .ensureMain(instance)
                      .then(async updated => {
                        await invalidateWorkspaceSessionCatalog(
                          queryClient,
                          updated.workspace_id,
                          remote ? computerId : undefined
                        );
                        if (updated.main_session_id) {
                          onSelectSession({
                            id: updated.main_session_id,
                            agent_name: updated.agent_name,
                            workspace_id: updated.workspace_id,
                            ...(remote ? { computerId } : {}),
                          });
                        }
                      })
                      .catch(() => undefined)
                      .finally(() =>
                        setRecoveringId(current => (current === instance.id ? null : current))
                      );
                  }}
                  size="xs"
                  type="button"
                  variant="secondary"
                >
                  <Play aria-hidden="true" className="size-3" />
                  {m.session_sidebar_start_main_session({}, { locale })}
                </Button>
              </>
            )}
          </div>
        );
      })}
    </div>
  );
}
