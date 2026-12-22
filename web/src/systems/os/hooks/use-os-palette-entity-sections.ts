import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useAgents } from "@/systems/agent";
import {
  useAutomationJobs,
  useAutomationTimeZone,
  useAutomationTriggers,
} from "@/systems/automation";
import { useBrowserTabs } from "@/systems/browser";
import { useLoops } from "@/systems/loops";
import { useActiveWorkspace, useWorktrees } from "@/systems/workspace";

import {
  agentRoute,
  loopRoute,
  paletteWorkspaceCatalogFilters,
  paletteAutomationViews,
  projectAutomationRows,
  rowSeed,
  section,
  projectWorktreeRows,
  workspaceLabel,
  type OsPaletteDomainSection,
} from "../lib/os-palette-domain-search";
import {
  paletteDomainEnabled,
  type OsPaletteDomainContext,
} from "../lib/os-palette-domain-context";
import { BROWSER_SESSION_SEARCH_KEY } from "../lib/browser-window-identity";
import type { OsPaletteWorkspaceCatalogs } from "./use-os-palette-workspace-catalogs";
import { usePaletteInfiniteCatalog } from "./use-palette-infinite-catalog";

const EMPTY_SECTION = (title: string): OsPaletteDomainSection => ({
  title,
  rows: [],
  total: 0,
  loading: false,
  error: null,
});

export function useOsPaletteEntitySections(
  context: OsPaletteDomainContext,
  catalogs: OsPaletteWorkspaceCatalogs
): readonly OsPaletteDomainSection[] {
  return [
    useWorktreeSection(context, catalogs),
    useAgentSection(context, catalogs),
    useLoopSection(context, catalogs),
    useAutomationSection(context),
    useBrowserSection(context),
  ];
}

/** Worktrees belong to projects: the focused project's, or every project's; none in User. */
function useWorktreeSection(context: OsPaletteDomainContext, catalogs: OsPaletteWorkspaceCatalogs) {
  const locale = useLocale();

  const projectId = context.scope.kind === "project" ? context.scope.workspaceId : null;
  const enabled = context.open && context.targetDomain === "Worktrees" && projectId !== null;
  const worktrees = useWorktrees(projectId, { enabled });
  if (context.signals === null) return EMPTY_SECTION("Worktrees");
  const all = context.scope.kind === "all";
  const rows = projectWorktreeRows(
    all ? catalogs.worktrees : (worktrees.data?.worktrees ?? []),
    workspaceId => workspaceLabel(context.scope, workspaceId, context.workspaceNames, locale)
  );
  return section(
    "Worktrees",
    rows,
    all ? catalogs.worktreeState : worktrees,
    paletteDomainEnabled(context, "Worktrees") && context.scope.kind !== "user",
    context.query,
    context.signals,
    {
      limit: context.domainLimit,
      catalogTotal: all ? catalogs.worktreeTotal : rows.length,
    },
    locale
  );
}

/**
 * Agents: a project's, the user-layer agents (`workspace` omitted) under User,
 * or under All projects the aggregate (User agents plus every project's).
 */
function useAgentSection(context: OsPaletteDomainContext, catalogs: OsPaletteWorkspaceCatalogs) {
  const locale = useLocale();

  const all = context.scope.kind === "all";
  const project = context.scope.kind === "project";
  const userLayerAgents = useAgents(null, {
    enabled: paletteDomainEnabled(context, "Agents") && !project && !all,
  });
  const workspaceAgents = useAgents(context.scopedWorkspace, {
    enabled: paletteDomainEnabled(context, "Agents") && project,
  });
  if (context.signals === null) return EMPTY_SECTION("Agents");
  const rows = all
    ? catalogs.workspaceAgents
    : !project
      ? (userLayerAgents.data ?? []).map(agent => ({ agent, workspaceId: agent.workspace_id }))
      : (workspaceAgents.data ?? []).map(agent => ({
          agent,
          workspaceId: agent.workspace_id ?? context.workspaceId,
        }));
  return section(
    "Agents",
    rows.map(({ agent, workspaceId }) =>
      rowSeed("Agents", {
        key: `agent:${workspaceId ?? "global"}:${agent.name}`,
        label: agent.name,
        detail: agent.provider,
        workspaceLabel: workspaceLabel(
          context.scope,
          agent.origin === "workspace" ? workspaceId : undefined,
          context.workspaceNames,
          locale
        ),
        app: "agents",
        route: agentRoute(agent.name),
        ...(agent.origin === "workspace" && workspaceId ? { workspaceId } : {}),
      })
    ),
    all ? catalogs.workspaceAgentState : project ? workspaceAgents : userLayerAgents,
    paletteDomainEnabled(context, "Agents"),
    context.query,
    context.signals,
    { limit: context.domainLimit, catalogTotal: rows.length },
    locale
  );
}

/** Loops: the focused project's or User's (`@user`), or every project's under All projects. */
function useLoopSection(context: OsPaletteDomainContext, catalogs: OsPaletteWorkspaceCatalogs) {
  const locale = useLocale();

  const all = context.scope.kind === "all";
  const workspaceEnabled =
    paletteDomainEnabled(context, "Loops") && Boolean(context.scopedWorkspace);
  const globalEnabled = paletteDomainEnabled(context, "Loops") && all;
  const loops = useLoops(context.scopedWorkspace ?? "", {}, workspaceEnabled);
  usePaletteInfiniteCatalog(loops, workspaceEnabled);
  if (context.signals === null) return EMPTY_SECTION("Loops");
  // A User loop opens in place on the User desktop: it carries no project to switch to.
  const ownerWorkspaceId = context.scope.kind === "project" ? context.scope.workspaceId : null;
  const rows = all
    ? catalogs.loops
    : loops.loops.map(loop => ({ loop, workspaceId: ownerWorkspaceId }));
  return section(
    "Loops",
    rows.map(({ loop, workspaceId }) =>
      rowSeed("Loops", {
        key: `loop:${workspaceId || "@user"}:${loop.name}`,
        label: loop.name,
        detail: loop.contract.goal,
        workspaceLabel: workspaceLabel(context.scope, workspaceId, context.workspaceNames, locale),
        app: "loops",
        // Opens through `openTarget`, bound to its own project (none: User).
        route: loopRoute(loop.name),
        ...(workspaceId ? { workspaceId } : {}),
      })
    ),
    all ? catalogs.loopState : loops,
    workspaceEnabled || globalEnabled,
    context.query,
    context.signals,
    {
      limit: context.domainLimit,
      catalogTotal: all ? catalogs.loopTotal : loops.total,
    },
    locale
  );
}

function useAutomationSection(context: OsPaletteDomainContext) {
  const locale = useLocale();
  const enabled = paletteDomainEnabled(context, "Automations");
  const filters = paletteWorkspaceCatalogFilters(context.scope);
  const jobs = useAutomationJobs(filters, { enabled });
  const triggers = useAutomationTriggers(filters, { enabled });
  const timeZone = useAutomationTimeZone();
  // `context.workspaceNames` is an All projects label index; the sentence names the
  // project in every scope, exactly as the listing does.
  const { registeredWorkspaces } = useActiveWorkspace();
  usePaletteInfiniteCatalog(jobs, enabled);
  usePaletteInfiniteCatalog(triggers, enabled);
  if (context.signals === null) return EMPTY_SECTION("Automations");
  const views = paletteAutomationViews(
    jobs.jobs,
    triggers.triggers,
    {
      timeZone,
      names: context.workspaceNames,
      projects: registeredWorkspaces,
    },
    locale
  );
  const rows = projectAutomationRows(views, context.scope, context.workspaceNames, locale);
  const failed = jobs.isError ? jobs : triggers;
  return section(
    "Automations",
    rows.map(row => rowSeed("Automations", row)),
    {
      isError: jobs.isError || triggers.isError,
      isLoading: jobs.isLoading || triggers.isLoading,
      error: failed.error,
    },
    enabled,
    context.query,
    context.signals,
    { limit: context.domainLimit, catalogTotal: jobs.total + triggers.total },
    locale
  );
}

function useBrowserSection(context: OsPaletteDomainContext) {
  const locale = useLocale();
  const workspaceId = context.browserWorkspaceId ?? context.scopedWorkspace ?? "";
  const enabled = Boolean(workspaceId) && paletteDomainEnabled(context, "Browser");
  const catalog = useBrowserTabs({ workspaceId, profile: context.profile }, enabled);
  usePaletteInfiniteCatalog(catalog, enabled);
  if (!enabled || context.signals === null) return EMPTY_SECTION("Browser");
  const rows = catalog.tabs.map(tab =>
    rowSeed(
      "Browser",
      {
        key: "browser:" + tab.tab_id,
        label: tab.title || m.shell_commands_browser_tab({}, { locale }),
        detail:
          workspaceId === "global" && tab.workspace_id
            ? (context.workspaceNames.get(tab.workspace_id) ?? tab.workspace_id) +
              " · " +
              tab.runtime
            : tab.runtime,
        app: "browser",
        route: {
          pathname: "/browser/" + tab.tab_id,
          search: {
            ...(workspaceId === "global" && tab.workspace_id
              ? { workspace: tab.workspace_id }
              : {}),
            ...(tab.home_session_id ? { [BROWSER_SESSION_SEARCH_KEY]: tab.home_session_id } : {}),
          },
        },
      },
      ["browser", "tab"]
    )
  );
  return section(
    "Browser",
    rows,
    catalog,
    enabled,
    context.query,
    context.signals,
    {
      limit: context.domainLimit,
    },
    locale
  );
}
