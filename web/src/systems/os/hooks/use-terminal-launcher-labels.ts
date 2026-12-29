import { useLocale } from "@compozy/i18n/react";

import { terminalSessionOwner, type SessionTerminal } from "@/systems/terminal";
import { workspaceBadgeIdentity } from "@/systems/workspace";

import type { TerminalLauncherDestination } from "../lib/terminal-launcher-model";
import { terminalLauncherSearchNames } from "../lib/terminal-launcher-terminals";

/** How the launcher names the place of a terminal: its session, its project and its profile. */
export function useTerminalLauncherLabels({
  destinations,
  sessionTitles,
  projectNames,
  withProfile,
}: {
  destinations: readonly TerminalLauncherDestination[];
  sessionTitles: ReadonlyMap<string, string>;
  projectNames: ReadonlyMap<string, string>;
  /** All profiles: the owner tells same-titled terminals apart. */
  withProfile: boolean;
}) {
  const locale = useLocale();
  // One project needs no name on each of its rows: they show their folder.
  const manyProjects = new Set(destinations.map(item => item.workspaceId)).size > 1;
  const projectName = (workspaceId: string) =>
    workspaceBadgeIdentity(workspaceId, projectNames, locale).name;
  /** The title of a session, or its project while the session is not loaded. */
  const sessionTitleOf = (sessionId: string, workspaceId: string) =>
    sessionTitles.get(sessionId) ?? projectName(workspaceId);
  const ownerTitleOf = ({ terminal }: SessionTerminal) => {
    const owner = terminalSessionOwner(terminal);
    return owner ? sessionTitleOf(owner.home_session_id, terminal.workspace_id) : undefined;
  };
  const labeled = ({ terminal }: SessionTerminal, place: string | undefined) =>
    withProfile ? [terminal.profile_name, place].filter(Boolean).join(" · ") : place;
  /** Where a terminal is, below a heading that already names its session. */
  const placeOf = (row: SessionTerminal) =>
    labeled(row, manyProjects ? projectName(row.terminal.workspace_id) : undefined);
  /** Where a terminal is, in a part that mixes sessions. */
  const detailOf = (row: SessionTerminal) => {
    const session = ownerTitleOf(row);
    return session === undefined ? placeOf(row) : labeled(row, session);
  };
  /** What a search reads in a terminal. */
  const searchNames = (row: SessionTerminal) => [
    ...terminalLauncherSearchNames(row.terminal, locale),
    ownerTitleOf(row) ?? "",
    projectName(row.terminal.workspace_id),
    ...(withProfile ? [row.terminal.profile_name] : []),
  ];
  return { sessionTitleOf, placeOf, detailOf, searchNames };
}
