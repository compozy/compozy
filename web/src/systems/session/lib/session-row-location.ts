import { createContext } from "react";

import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

import type { SessionPayload } from "../types";

/**
 * Where a pinned session lives (#2136): workspace folder › project › session folder. A segment
 * that does not apply is absent, never empty.
 */
export interface SessionRowLocation {
  workspaceFolder?: string;
  project?: WorkspaceBadgeIdentity;
  sessionFolder?: string;
}

export type SessionRowLocationOf = (session: SessionPayload) => SessionRowLocation | undefined;

/**
 * Resolves a row's location line. Provided only by the Pinned section and, while ungrouped, the
 * Pinned and Always-on shelves (BR-3): anywhere else a row already sits under its project and folder.
 */
export const SessionListLocationContext = createContext<SessionRowLocationOf | undefined>(
  undefined
);

/**
 * The segments a row shows. The project shows only where the list reads every project (the
 * single-project list implies it), and the project folder only beside its project; no segment
 * means no line.
 */
export function sessionRowLocation(input: {
  project: WorkspaceBadgeIdentity | undefined;
  workspaceFolder: string | undefined;
  sessionFolder: string | undefined;
}): SessionRowLocation | undefined {
  const project = input.project;
  const workspaceFolder = project ? input.workspaceFolder || undefined : undefined;
  const sessionFolder = input.sessionFolder || undefined;
  if (!project && !sessionFolder) return undefined;
  return {
    ...(workspaceFolder ? { workspaceFolder } : {}),
    ...(project ? { project } : {}),
    ...(sessionFolder ? { sessionFolder } : {}),
  };
}

/** The full path, for the row tooltip and the accessible name: "Clients › compozy › Releases". */
export function sessionRowLocationText(location: SessionRowLocation): string {
  return [location.workspaceFolder, location.project?.name, location.sessionFolder]
    .filter(Boolean)
    .join(" › ");
}
