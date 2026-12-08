/**
 * The Sessions window for the handoff screens: `RemoteSessionsWindow` (menubar, dock, window
 * head, the sidebar with the MacBook and devbox sections, the composer) with this session, its
 * transcript, the `npm run dev` processes control, the status line and the row menu.
 */
import type { ReactNode } from "react";

import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import { SessionProcessesComposerControl } from "@/systems/session/components/session-processes-composer-control";
import {
  SessionStatusLine,
  type SessionStatusMove,
} from "@/systems/session/components/session-status-line";
import { singleProcessTrees } from "@/systems/session/lib/session-processes";
import { sessionProcessFixture } from "@/systems/session/mocks/process-fixtures";

import {
  RemoteSessionsWindow,
  type RemoteSessionComposerOverrides,
} from "../remote-computers-shared-sessions/remote-sessions-window";
import { handoffSidebar } from "./handoff-fixtures";
import { HANDOFF_SESSION_PAYLOAD, HandoffSessionMenu } from "./handoff-session-menu";

const DEV_SERVER_TREES = singleProcessTrees([
  sessionProcessFixture({
    command: "npm run dev",
    argv0: "npm",
    cwd: "/Users/pedro/Code/storefront",
    ports: [5173],
  }),
]);

/** The composer's processes control with the session's dev server (`npm run dev`). */
export function HandoffProcessControl({ open = false }: { open?: boolean }) {
  return (
    <SessionProcessesComposerControl
      count={DEV_SERVER_TREES.length}
      defaultOpen={open}
      onStop={() => undefined}
      onStopAll={() => undefined}
      trees={DEV_SERVER_TREES}
    />
  );
}

export interface HandoffWindowProps {
  active: RemoteSessionRowEntry;
  /** The computer of a remote session; `null` for the MacBook. */
  activeComputer?: ComputerFixture | null;
  /** The transcript (`HandoffTranscript`). */
  transcript: ReactNode;
  /** Composer overrides; the dev server control shows unless `processControl` is set. */
  composer?: RemoteSessionComposerOverrides;
  /** A move that has not finished, read in the head's status line. */
  move?: SessionStatusMove | null;
  /** Dialogs, menus and the palette over the whole window. */
  overlay?: ReactNode;
  /** The `…` menu on the active row; `open` pins Move ▸ open. */
  rowMenu?: { open: boolean; onMoveToComputer: () => void } | null;
  sessions?: readonly RemoteSessionRowEntry[];
}

export function HandoffWindow({
  active,
  activeComputer = null,
  transcript,
  composer,
  move = null,
  overlay,
  rowMenu = null,
  sessions,
}: HandoffWindowProps) {
  return (
    <RemoteSessionsWindow
      activeComputer={activeComputer}
      activeSession={active}
      composer={{ processControl: <HandoffProcessControl />, ...composer }}
      hostName={activeComputer ? undefined : "MacBook"}
      initialGroupBy="project"
      overlay={overlay}
      renderRowEnd={
        rowMenu
          ? entry =>
              entry.id === active.id ? (
                <HandoffSessionMenu
                  onMoveToComputer={rowMenu.onMoveToComputer}
                  open={rowMenu.open}
                />
              ) : undefined
          : undefined
      }
      scope="storefront"
      sessions={sessions ?? handoffSidebar(active)}
      topbarStatus={
        move ? (
          <SessionStatusLine move={move} session={HANDOFF_SESSION_PAYLOAD} showState={false} />
        ) : undefined
      }
      transcript={[]}
      transcriptSlot={transcript}
    />
  );
}
