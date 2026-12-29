import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { DeviceSetupDialog } from "@/systems/credentials";

import { useSessionCredentials } from "../hooks/use-session-credentials";
import { SessionCredentialDockView } from "./session-credential-dock-view";

export interface SessionCredentialDockProps {
  workspaceId: string;
  sessionId: string;
  /** False where the view does not follow the session. */
  enabled: boolean;
  /** False in a read-only view, which shows the requests without buttons. */
  canAnswer: boolean;
}

/** The passwords that agents of this session ask for, above the composer. */
export function SessionCredentialDock({
  workspaceId,
  sessionId,
  enabled,
  canAnswer,
}: SessionCredentialDockProps) {
  const computerId = useCurrentComputerId();
  const credentials = useSessionCredentials({ computerId, workspaceId, sessionId }, enabled);
  const [setupOpen, setSetupOpen] = useState(false);
  return (
    <>
      <SessionCredentialDockView
        canAnswer={canAnswer}
        device={credentials.device}
        items={credentials.items}
        offline={credentials.offline}
        onApprove={(item, scope) => void credentials.approve(item, scope)}
        onDeny={item => void credentials.deny(item)}
        onLeave={credentials.leave}
        onSetUp={() => setSetupOpen(true)}
        sessionId={sessionId}
      />
      <DeviceSetupDialog computerId={computerId} onOpenChange={setSetupOpen} open={setupOpen} />
    </>
  );
}
