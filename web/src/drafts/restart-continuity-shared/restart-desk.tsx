/** The desk behind the restart dialog and the waiting states: the Sessions window at work. */
import type { ReactNode } from "react";

import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";

import { RemoteSessionsWindow } from "../remote-computers-shared-sessions/remote-sessions-window";
import { HandoffTranscript } from "../session-machine-handoff-shared/handoff-transcript";
import { COUPON, SESSIONS } from "./fixtures";
import { COUPON_CUT } from "./turns";

export interface RestartDeskProps {
  sessions?: readonly RemoteSessionRowEntry[];
  active?: RemoteSessionRowEntry;
  updateIndicator?: ReactNode;
  notice?: ReactNode;
  overlay?: ReactNode;
  terminalControl?: ReactNode;
  workingLabel?: string | null;
}

export function RestartDesk({
  sessions = SESSIONS,
  active = COUPON,
  updateIndicator,
  notice,
  overlay,
  terminalControl,
  workingLabel = "Claude",
}: RestartDeskProps) {
  return (
    <RemoteSessionsWindow
      activeComputer={null}
      activeSession={active}
      composer={{ placeholder: "Message Claude" }}
      initialGroupBy="none"
      notice={notice}
      overlay={overlay}
      sessions={sessions}
      terminalControl={terminalControl}
      transcript={[]}
      transcriptSlot={<HandoffTranscript turns={COUPON_CUT} workingLabel={workingLabel} />}
      updateIndicator={updateIndicator}
    />
  );
}
