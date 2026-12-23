import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { ProfileOwner } from "@/systems/profiles";
import { getSessionDisplayTitle, linkNumber, type SessionPayload } from "@/systems/session";
import { destinationCopy, type DataScope } from "@/systems/workspace";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

/** The shelf a session is on. The active list has no word for itself. */
export type PaletteSessionShelf = "archived" | "later";

/** What a result says about its session besides its title: its state, its shelf and its age. */
export function paletteSessionFacts(session: SessionPayload) {
  const shelf: PaletteSessionShelf | undefined = session.archived_at
    ? "archived"
    : session.later
      ? "later"
      : undefined;
  return {
    badge: session.badge,
    updatedAt: session.updated_at,
    ...(shelf === undefined ? {} : { shelf }),
  };
}

/** `#944` when the query is that number and the session's lead carries it; never a guess. */
function namedPullRequest(session: SessionPayload, query: string): string | undefined {
  const lead = session.linked_work?.lead;
  const number = lead ? linkNumber(lead) : null;
  return number !== null && query.replace(/^#/, "") === String(number) ? `#${number}` : undefined;
}

export interface ProjectPaletteSessionsOptions {
  readonly agentLabelOf: SessionAgentLabelOf;
  /** The scope the sessions were read from. Every project names the project of each row. */
  readonly dataScope: DataScope | null;
  readonly locale: Locale;
  /** Absent outside the aggregate profile lens, where one owner needs no name. */
  readonly ownerOf?: (session: SessionPayload) => ProfileOwner;
  readonly query: string;
  readonly workspaces: ReadonlyArray<{ id: string; name: string }>;
}

export function projectPaletteSessions(
  sessions: readonly SessionPayload[],
  { agentLabelOf, dataScope, locale, ownerOf, query, workspaces }: ProjectPaletteSessionsOptions
): OsPaletteSessionResult[] {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  const projectLabel = (workspaceId: string) => {
    if (dataScope?.kind !== "all") return undefined;
    // Absent or empty is a User session.
    return workspaceId === ""
      ? destinationCopy(locale).user
      : (names.get(workspaceId) ?? workspaceId);
  };
  const rows: OsPaletteSessionResult[] = [];
  for (const session of sessions) {
    const agentName = session.agent_name?.trim() ?? "";
    if (agentName === "") continue;
    const workspaceId = session.workspace_id ?? "";
    rows.push({
      sessionId: session.id,
      title: getSessionDisplayTitle(session, agentLabelOf, locale),
      agentName,
      workspaceId,
      workspaceLabel: projectLabel(workspaceId),
      owner: ownerOf?.(session),
      pullRequestLabel: namedPullRequest(session, query),
      ...paletteSessionFacts(session),
      route: {
        pathname: `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(session.id)}`,
        search: {},
      },
    });
  }
  return rows;
}
