import { Folder } from "@compozy/ui/icons";
import { Icon } from "@compozy/ui";

import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  SESSION_ROW_LOCATION_SHRINK,
  type SessionRowLocation,
} from "../../lib/session-row-location";
import { SESSION_ROW_LOCATION_FRAME } from "./session-list-row-frame";

/**
 * A Pinned row's location line above its who-line (#2136): project folder › project › session
 * folder. The project keeps its room longest: the project folder gives way first, the session
 * folder next, and each separator lives inside the segment that gives way, so an elided segment
 * leaves no stray `›`. The target's accessible name and tooltip carry the full path, so the line
 * itself stays out of the a11y tree.
 */
export function SessionRowLocationLine({
  location,
  sessionId,
}: {
  location: SessionRowLocation;
  sessionId: string;
}) {
  const { workspaceFolder, project, sessionFolder } = location;
  return (
    <span
      aria-hidden="true"
      className={SESSION_ROW_LOCATION_FRAME}
      data-testid={`session-row-location-${sessionId}`}
    >
      <Icon as={Folder} size="xs" className="shrink-0 text-faint" />
      {workspaceFolder ? (
        <span
          className="min-w-0 truncate"
          data-segment="workspace-folder"
          style={{ flexShrink: SESSION_ROW_LOCATION_SHRINK.workspaceFolder }}
        >
          {workspaceFolder}
          <span className="text-faint"> ›</span>
        </span>
      ) : null}
      {project ? (
        <WorkspaceBadge
          identity={project}
          data-segment="project"
          style={{ flexShrink: SESSION_ROW_LOCATION_SHRINK.project }}
        />
      ) : null}
      {sessionFolder ? (
        <span
          className="min-w-0 truncate"
          data-segment="session-folder"
          style={{ flexShrink: SESSION_ROW_LOCATION_SHRINK.sessionFolder }}
        >
          {project ? <span className="text-faint">› </span> : null}
          {sessionFolder}
        </span>
      ) : null}
    </span>
  );
}
