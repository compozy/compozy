import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import type { ArchiveStoppedScope } from "../adapters/session-archive-api";
import { useArchiveStopped } from "./use-archive-stopped";
import type { SessionListViewModel } from "./use-session-list-view";

/**
 * "Archive stopped" for the active list of one profile: one project, or every project under
 * All projects. The archive and Later shelves, the User scope and All profiles have none.
 */
export function useListArchiveStopped(
  view: SessionListViewModel,
  options: { disabled?: boolean; source?: ComputerSessionsSource | null } = {}
) {
  const locale = useLocale();

  const source = options.source;
  const names = source?.profiles?.filter(profile => !profile.archived);
  const profile = source ? (names?.length === 1 ? names[0]!.name : null) : view.scopeLabel;
  const stopped = useArchiveStopped(profile ?? "", source?.key ?? view.computerId);
  const scope = archiveStoppedScope(view, source);
  if (
    options.disabled ||
    (source && !source.canOperate) ||
    profile === null ||
    scope === null ||
    view.shelf !== "active"
  ) {
    return undefined;
  }
  return {
    label:
      scope.kind === "all"
        ? m.session_actions_archive_stopped_in_all_projects({}, { locale })
        : m.session_actions_archive_stopped({}, { locale }),
    running: stopped.running(scope),
    onSelect: () => stopped.archiveStopped(scope),
  };
}

function archiveStoppedScope(
  view: SessionListViewModel,
  source: ComputerSessionsSource | null | undefined
): ArchiveStoppedScope | null {
  if (view.allProjects) return { kind: "all" };
  const matched = source?.matchedWorkspaceIds;
  const workspaceId = source
    ? matched?.length === 1
      ? matched[0]
      : undefined
    : view.focusedWorkspaceId;
  return workspaceId && workspaceId !== USER_SCOPE_SELECTOR
    ? { kind: "project", workspaceId }
    : null;
}
