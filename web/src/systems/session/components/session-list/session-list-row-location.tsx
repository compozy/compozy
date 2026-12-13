import { Folder } from "@compozy/ui/icons";
import { Icon, cn } from "@compozy/ui";

import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import type { SessionRowLocation } from "../../lib/session-row-location";
import { SESSION_ROW_LOCATION_FRAME } from "./session-list-row-frame";

/** A folder segment: it takes only the room left over, eliding to nothing before its neighbour. */
const FOLDER_SEGMENT = "min-w-0 flex-[0_1_auto] truncate";
const SEPARATOR = "px-1 text-faint";

/**
 * The row's location line above its runtime: project folder › project › session
 * folder. The project keeps its room longest, in a strict order: the project and its session
 * folder never shrink as a group (capped at the line), so the project folder gives up all its
 * room first; inside the group the project never shrinks (capped at the line), so the session
 * folder gives up all its room next; the project truncates only once both are gone. Each
 * separator lives inside the segment that gives way, so an elided segment leaves no stray `›`.
 * The target's accessible name and tooltip carry the full path, so the line itself stays out of
 * the a11y tree.
 */
export function SessionRowLocationLine({
  location,
  sessionId,
  compact,
}: {
  compact: boolean;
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
      <Icon as={Folder} className="shrink-0" />
      <span
        className={cn(
          "flex min-w-0 flex-auto overflow-hidden",
          compact && "@max-[224px]/row:hidden"
        )}
        data-slot="session-row-location-path"
      >
        {workspaceFolder ? (
          <span className={FOLDER_SEGMENT} data-segment="workspace-folder">
            {workspaceFolder}
            <span className={SEPARATOR}>›</span>
          </span>
        ) : null}
        <span className="flex max-w-full min-w-0 shrink-0 overflow-hidden">
          {project ? (
            <WorkspaceBadge
              identity={project}
              className="max-w-full shrink-0 text-eyebrow text-inherit"
              data-testid={`session-row-project-${sessionId}`}
              data-segment="project"
            />
          ) : null}
          {sessionFolder ? (
            <span className={FOLDER_SEGMENT} data-segment="session-folder">
              {project ? <span className={SEPARATOR}>›</span> : null}
              {sessionFolder}
            </span>
          ) : null}
        </span>
      </span>
    </span>
  );
}
