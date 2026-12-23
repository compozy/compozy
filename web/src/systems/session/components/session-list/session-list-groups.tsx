import { useLocale } from "@compozy/i18n/react";
import { emptyForScope } from "@/systems/profiles";

import type { SessionFolderDialogState } from "../../hooks/use-session-list-folder-layout";
import type { WorkspaceFolderPayload } from "../../types";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListGroupSpec } from "../../lib/session-list-groups";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import {
  matchedProjectGroupTree,
  matchedSessionListGroups,
  type SessionListGroupMatches,
} from "../../lib/session-list-group-matches";
import { projectGroupTreeGroups, type ProjectGroupTree } from "../../lib/workspace-folders";
import { useSessionListGroupMatches } from "../../hooks/use-session-list-group-matches";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { SessionListGroupBody, type GroupRowProps } from "./session-list-group-body";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListGroupHeader, type SessionListGroupArrange } from "./session-list-group-header";
import { SessionListProjectFolders } from "./session-list-project-folders";
import { SessionListNoMatch } from "./session-list-search";
import { SessionGroupsSkeleton } from "./session-list-skeleton";

/**
 * One collapsible group: its header (toggle and `+`) and, while open, its
 * body. A group that spans pairs renders its split subgroups through this same
 * section, one level in.
 */
export function SessionListGroupSection({
  group,
  path,
  nested = false,
  arrange,
  readOnly,
  ...props
}: GroupRowProps & {
  group: SessionListGroupSpec;
  path: readonly number[];
  /** A split subgroup: its header and its parent's together name both axes. */
  nested?: boolean;
  /** The header's part in project folders, where they apply. */
  arrange?: SessionListGroupArrange;
  readOnly?: boolean;
}) {
  const { view, testIdPrefix } = props;
  const collapsed = view.collapsedGroupKeys.has(group.key);
  return (
    <section data-collapsed={collapsed ? "true" : undefined} data-group-key={group.key}>
      <SessionListGroupHeader
        group={group}
        collapsed={collapsed}
        onToggle={() => view.toggleGroup(group.key)}
        onNewSession={props.onNewSession}
        testIdPrefix={testIdPrefix}
        arrange={arrange}
        readOnly={readOnly || view.readOnly || group.offline}
      />
      {collapsed ? null : (
        <SessionListBadgeContext
          value={nested || group.kind === "project" ? undefined : view.badgeOf}
        >
          <SessionListGroupBody
            {...props}
            group={group}
            path={path}
            nested={nested}
            renderSubgroup={(subgroup, subPath) => (
              <SessionListGroupSection
                key={subgroup.key}
                {...props}
                group={subgroup}
                path={subPath}
                nested
                readOnly={readOnly}
              />
            )}
          />
        </SessionListBadgeContext>
      )}
    </section>
  );
}

/** What a list hosting project folders hands them: where their dialogs open. */
export interface SessionListProjectFoldersHost {
  onProjectFolderDialog: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
}

function everyGroup({
  groups,
  projectFolders,
}: {
  groups: readonly SessionListGroupSpec[];
  projectFolders?: { tree: ProjectGroupTree };
}): readonly SessionListGroupSpec[] {
  return projectFolders ? projectGroupTreeGroups(projectFolders.tree) : groups;
}

/** The groups, and the project folders around them, that a text leaves in the list. */
function groupsWithMatches(view: SessionListViewModel, matches: SessionListGroupMatches | null) {
  const projectFolders = view.projectFolders && {
    ...view.projectFolders,
    tree: matchedProjectGroupTree(view.projectFolders.tree, matches),
  };
  const groups = matchedSessionListGroups(view.groups, matches);
  return {
    groups,
    projectFolders,
    unmatched: matches !== null && everyGroup({ groups, projectFolders }).length === 0,
  };
}

function UnmatchedGroups({ settled, view }: { settled: boolean; view: SessionListViewModel }) {
  // The counts can still belong to the previous text: they say nothing about this one.
  if (!settled || sessionListHasPriorityRows(view)) return null;
  return <SessionListNoMatch search={view.groupFilters.q ?? ""} shelf={view.shelf} />;
}

/**
 * Group-by groups for one daemon (ADR-004): membership, counts, and the collapsed
 * needs-you or working dot come from server facets, so an off-page group is never
 * missing. Every expanded group reads and pages its own query; a failed group
 * retries in place. Inside a project group rows omit the project badge; inside a
 * profile group they omit the profile tag.
 */
export function SessionListGroups(
  props: GroupRowProps & SessionListProjectFoldersHost & { rankPrefix?: readonly number[] }
) {
  const locale = useLocale();

  const { view, testIdPrefix, rankPrefix = [] } = props;
  const { matches, settled } = useSessionListGroupMatches(everyGroup(view), view);
  if (view.groupsError) {
    return (
      <GroupLoadFailure
        retryTestId={`${testIdPrefix}-groups-retry`}
        onRetry={view.groupsError.retry}
      />
    );
  }
  if (view.groupsLoading) return <SessionGroupsSkeleton />;
  const { groups, projectFolders, unmatched } = groupsWithMatches(view, matches);
  if (unmatched) return <UnmatchedGroups settled={settled} view={view} />;
  if (projectFolders) {
    const { onProjectFolderDialog, rankPrefix: _prefix, ...rows } = props;
    return (
      <SessionListProjectFolders
        computerId={view.computerId}
        projectFolders={projectFolders}
        filtering={props.filtering}
        onFolderDialog={onProjectFolderDialog}
        readOnly={view.readOnly}
        renderGroup={(group, path, arrange) => (
          <SessionListGroupSection
            key={group.key}
            {...rows}
            group={group}
            path={[...rankPrefix, ...path]}
            arrange={arrange}
          />
        )}
        emptyMessage={
          sessionListHasPriorityRows(view)
            ? null
            : `${emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.`
        }
        testIdPrefix={testIdPrefix}
      />
    );
  }
  if (groups.length === 0) {
    if (sessionListHasPriorityRows(view)) return null;
    return (
      <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
        {emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-1">
      {groups.map((group, index) => (
        <SessionListGroupSection
          key={group.key}
          {...props}
          group={group}
          path={[...rankPrefix, index]}
        />
      ))}
    </div>
  );
}
