import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";

import {
  useSessionProcesses,
  type SessionProcessStopRequest,
} from "../hooks/use-session-processes";
import { reportProcessStop } from "../lib/session-process-feedback";
import {
  processTreeTarget,
  sessionRunningProcesses,
  type SessionProcessTree,
} from "../lib/session-processes";
import type { SessionPayload } from "../types";
import { SessionProcessesComposerControl } from "./session-processes-composer-control";

export interface SessionComposerProcessesProps {
  session: SessionPayload;
}

/**
 * Feeds the composer's processes control. The session's `process_summary`
 * drives the trigger at no cost; the list route is read only while the popover
 * is open. It stays mounted on stopped and archived sessions, whose processes
 * keep running.
 */
export function SessionComposerProcesses({ session }: SessionComposerProcessesProps) {
  const count = sessionRunningProcesses(session);
  if (count === 0) return null;
  return <RunningProcesses key={session.id} session={session} count={count} />;
}

function RunningProcesses({ session, count }: SessionComposerProcessesProps & { count: number }) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const model = useSessionProcesses(
    session.workspace_id ?? "",
    session.id,
    session.profile_name,
    open
  );
  const stop = (request: SessionProcessStopRequest) => {
    // One stop at a time; the popover locks every Stop while one is in flight.
    if (model.stopping !== null) return;
    const listed: readonly SessionProcessTree[] = model.trees;
    model
      .stop(request)
      .then(response => reportProcessStop(response.results, listed, locale))
      .catch(error => {
        console.error("Could not stop processes.", error);
        toast.error(
          error instanceof Error && error.message
            ? error.message
            : m.composer_couldnt_stop_processes({}, { locale })
        );
      });
  };
  return (
    <SessionProcessesComposerControl
      count={count}
      trees={model.trees}
      supported={model.supported}
      loading={model.loading}
      failed={model.failed}
      missing={model.missing}
      onRetry={model.retry}
      stopping={model.stopping}
      onStop={tree => stop({ targets: [processTreeTarget(tree)] })}
      onStopAll={() => stop({ all: true })}
      onOpenChange={setOpen}
    />
  );
}
