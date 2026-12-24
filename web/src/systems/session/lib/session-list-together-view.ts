import type { Locale } from "@compozy/i18n";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionListViewModel } from "../hooks/session-list-view-types";
import { renderedAlwaysOnPlacement } from "./session-list-filter";
import { sessionBadgeResolver } from "./session-list-view-helpers";

/**
 * One computer's slice of a Together list: its operate permission, matched projects and lens, its
 * own placement, since a computer that predates `instance_threads` keeps agents inline, and, under
 * All projects, project badges named from that computer's own workspaces: the list's resolver
 * knows only this computer's, so a remote drawer row would show a raw workspace id.
 */
export function togetherSourceView(
  view: SessionListViewModel,
  source: ComputerSessionsSource,
  locale: Locale
): SessionListViewModel {
  return {
    ...view,
    computerId: source.key,
    workspaces: source.workspaces,
    matchedWorkspaceIds: source.matchedWorkspaceIds,
    readOnly: !source.canOperate,
    lens: source.isLocal ? view.lens : { all_profiles: true },
    badgeOf:
      view.badgeOf && !source.isLocal
        ? sessionBadgeResolver(source.workspaces, true, locale)
        : view.badgeOf,
    alwaysOnPlacement: view.alwaysOn
      ? renderedAlwaysOnPlacement(
          view.alwaysOn,
          view.placementParams ?? {},
          source.facets?.instance_threads
        )
      : view.alwaysOnPlacement,
  };
}
