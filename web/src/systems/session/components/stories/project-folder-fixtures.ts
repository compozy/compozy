import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import type { Locale } from "@compozy/i18n";
import { fn } from "storybook/test";

import { projectSessionGroups } from "../../lib/session-list-groups";
import { buildProjectGroupTree, projectGroupTreeGroups } from "../../lib/workspace-folders";
import { workspaceFolderFixture } from "../../mocks/workspace-layout-handlers";

/** All-projects fixtures for the ProjectFolders sidebar story (#1044). */
const PROJECT_FACET = (all: number, working = 0, needsYou = 0) => ({
  all,
  working,
  needs_you: needsYou,
  idle: all - working - needsYou,
  finished: 0,
  terminal_approvals: 0,
  instances_needing_attention: 0,
  board: { needs_you: needsYou, working, waiting: 0, in_review: 0, done: 0 },
});
export function projectFolderView(base: SessionListViewModel | undefined, locale: Locale) {
  const groups = projectSessionGroups(
    {
      by_workspace: [
        { workspace_id: "ws-api", facets: PROJECT_FACET(4, 2) },
        { workspace_id: "ws-web", facets: PROJECT_FACET(3, 1, 1) },
        { workspace_id: "ws-docs", facets: PROJECT_FACET(2) },
        { workspace_id: "ws-site", facets: PROJECT_FACET(1) },
        { workspace_id: "", facets: PROJECT_FACET(2) },
      ],
    },
    {
      workspaces: [
        { id: "ws-api", name: "compozy-api" },
        { id: "ws-web", name: "compozy-web" },
        { id: "ws-docs", name: "docs" },
        { id: "ws-site", name: "marketing-site" },
      ],
      lens: { profile: "default" },
    },
    locale
  );
  const tree = buildProjectGroupTree(groups, PROJECT_LAYOUT);
  return sessionListViewFixture({
    ...base,
    storedGroupBy: "project",
    groupBy: "project",
    groupByOptions: ["none", "project"],
    newFolderUnavailable: null,
    groups: projectGroupTreeGroups(tree),
    collapsedGroupKeys: new Set(groups.map(group => group.key)),
    projectFolders: { layout: PROJECT_LAYOUT, tree },
    totals: { needsYou: 1, working: 3, idle: 8 },
  });
}
const PROJECT_LAYOUT = {
  folders: [
    { ...workspaceFolderFixture("wfold-product", "Product"), position: 0 },
    { ...workspaceFolderFixture("wfold-content", "Content"), position: 1 },
  ],
  placements: [
    { workspace_id: "ws-api", folder_id: "wfold-product", position: 0 },
    { workspace_id: "ws-web", folder_id: "wfold-product", position: 1 },
    { workspace_id: "ws-docs", folder_id: "wfold-content", position: 0 },
  ],
  createFolder: fn(async () => workspaceFolderFixture("wfold-new", "New")),
  renameFolder: fn(async () => undefined),
  deleteFolder: fn(async () => undefined),
  moveFolder: fn(),
  reorderFolders: fn(),
  moveWorkspace: fn(),
  reorderWorkspaces: fn(),
};
