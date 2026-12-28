import type { ReactNode } from "react";

import { useProfileReadScopeParams, type ProfileScopeParams } from "@/systems/profiles";

import type { PanelScope } from "../adapters/session-panels-api";
import {
  PanelBlockHostContext,
  type MemberSeenProps,
  type PanelBlockHost,
} from "../contexts/panel-block-context";
import { useHistoryFocus } from "../hooks/use-history-focus";
import { usePanelBlockHost } from "../hooks/use-panel-block-host";
import { MemberSeen } from "./team/member-seen";

const renderMemberSeen = (props: MemberSeenProps) => <MemberSeen {...props} />;

function memberReadScope(
  swarmId: string | undefined,
  ownerProfile: string | undefined,
  params: ProfileScopeParams
): PanelBlockHost["memberReadScope"] {
  const owner = params.all_profiles ? ownerProfile : params.profile;
  if (!swarmId || !owner || (ownerProfile && ownerProfile !== owner)) return undefined;
  return { params, owner };
}

export interface SwarmPanelScopeProps {
  scope: PanelScope;
  swarmId: string | undefined;
  children: ReactNode;
}

/**
 * What only the Swarm panel gives to its content: the profile that a member read must match, and
 * the focus of the history menu. The same lead and backend view can follow a new Swarm, so another
 * Swarm mounts the content again and retires the old selection and timers.
 */
export function SwarmPanelScope({ scope, swarmId, children }: SwarmPanelScopeProps) {
  const host = usePanelBlockHost();
  const params = useProfileReadScopeParams();
  const scopeKey = JSON.stringify([scope.workspaceId, scope.profile, scope.sessionId]);
  const historyFocus = useHistoryFocus(scopeKey);
  return (
    <div
      className="relative isolate h-full min-h-0 min-w-0 overflow-hidden"
      key={JSON.stringify([scopeKey, swarmId])}
      ref={historyFocus}
    >
      <PanelBlockHostContext
        value={{
          ...host,
          memberReadScope: memberReadScope(swarmId, scope.profile, params),
          renderMemberSeen,
        }}
      >
        {children}
      </PanelBlockHostContext>
    </div>
  );
}
