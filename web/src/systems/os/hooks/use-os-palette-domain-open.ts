import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef } from "react";

import { notifyUser } from "@/lib/user-feedback";
import { ownerDataScope, useActiveWorkspace } from "@/systems/workspace";

import { useDesktop } from "./use-desktop";
import { useOpenTarget } from "./use-open-target";
import { useFocusedWorktreeScopeId } from "./use-worktree-scope";
import { useOsShell } from "./use-os-shell";
import { resolveAppForPath } from "../lib/app-registry";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import { applyPaletteWorktreeSelection } from "../lib/os-palette-worktree-selection";
import type { OsPaletteDomainRow } from "../lib/os-palette-domain-search";
import type { RoutingCoordinator } from "../lib/routing-coordinator";
import type { OsAppId } from "../lib/os-types";

/**
 * Apps whose rows open through `openTarget` (in place under All projects,
 * bound to the row's scope); the other kinds keep the switch-project path
 * until their slice migrates them.
 */
const OPEN_IN_PLACE_APPS: ReadonlySet<OsAppId> = new Set<OsAppId>(["loops"]);

/**
 * Apps whose project rows open in place only under All projects. Their rows
 * without a project (user-layer agents) keep opening unbound, and project
 * mode keeps the switch-project path.
 */
const ALL_PROJECTS_IN_PLACE_APPS: ReadonlySet<OsAppId> = new Set<OsAppId>(["agents", "terminal"]);

interface PendingDomainOpen {
  readonly row: OsPaletteDomainRow;
  readonly workspaceId: string;
}

function domainOpenError(row: OsPaletteDomainRow, locale: Locale = getLocale()): void {
  notifyUser({
    message: m.shell_commands_couldnt_open_try_again({ label: row.label }, { locale }),
    tone: "error",
  });
}

function openDomainRoute(
  coordinator: RoutingCoordinator,
  row: OsPaletteDomainRow,
  locale: Locale = getLocale()
): void {
  const instanceKey = resolveAppForPath(row.route.pathname)?.instanceKey;
  void coordinator
    .userOpen({
      app: row.app,
      route: row.route,
      ...(instanceKey ? { instanceKey } : {}),
    })
    .then(windowId => {
      if (windowId === null) domainOpenError(row, locale);
    })
    .catch(() => domainOpenError(row, locale));
}

/**
 * One landing path for concrete palette rows in both the root and pushed views.
 * Foreign workspace rows wait for the workspace window manager to become live;
 * worktree rows use the shell's canonical scope-selection action instead of a
 * dashboard search route.
 */
export function useOsPaletteDomainOpen(onDismiss: () => void): (row: OsPaletteDomainRow) => void {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const {
    activeWorkspaceId,
    dataScope,
    registeredWorkspaces,
    runtimeWorkspaceId,
    setActiveWorkspaceId,
  } = useActiveWorkspace();
  const commandAvailable = useDesktop(windowManagerCommandsAvailable);
  const commandWorkspaceId = useDesktop(state => state.snapshot?.workspaceId.trim() || null);
  const worktreeScopeId = useFocusedWorktreeScopeId();
  const openItem = useOpenTarget();
  const pendingRef = useRef<PendingDomainOpen | null>(null);

  useEffect(() => {
    const pending = pendingRef.current;
    if (pending === null) return;
    if (
      pending.workspaceId !== runtimeWorkspaceId?.trim() ||
      !commandAvailable ||
      pending.workspaceId !== commandWorkspaceId
    ) {
      return;
    }
    pendingRef.current = null;
    openDomainRoute(coordinator, pending.row, getLocale());
  }, [commandAvailable, commandWorkspaceId, coordinator, runtimeWorkspaceId]);

  return (row: OsPaletteDomainRow) => {
    onDismiss();
    if (row.worktreeSelection) {
      try {
        applyPaletteWorktreeSelection({
          activeWorkspaceId,
          entry: {
            workspaceId: row.worktreeSelection.workspaceId,
            worktree: { id: row.worktreeSelection.worktreeId },
          },
          setActiveWorkspaceId,
          worktreeScopeId,
        });
      } catch {
        domainOpenError(row, locale);
      }
      return;
    }

    if (OPEN_IN_PLACE_APPS.has(row.app)) {
      const instanceKey = resolveAppForPath(row.route.pathname)?.instanceKey;
      openItem(
        {
          app: row.app,
          binding: ownerDataScope(row.workspaceId),
          route: row.route,
          ...(instanceKey ? { instanceKey } : {}),
        },
        m.shell_commands_couldnt_open_try_again({ label: row.label }, { locale })
      );
      return;
    }

    const workspaceId = row.workspaceId?.trim();
    if (!workspaceId) {
      openDomainRoute(coordinator, row, locale);
      return;
    }
    if (!registeredWorkspaces.some(workspace => workspace.id === workspaceId)) {
      domainOpenError(row, locale);
      return;
    }
    if (dataScope?.kind === "all" && ALL_PROJECTS_IN_PLACE_APPS.has(row.app)) {
      const instanceKey = resolveAppForPath(row.route.pathname)?.instanceKey;
      openItem(
        {
          app: row.app,
          binding: ownerDataScope(workspaceId),
          route: row.route,
          ...(instanceKey ? { instanceKey } : {}),
        },
        m.shell_commands_couldnt_open_try_again({ label: row.label }, { locale })
      );
      return;
    }
    if (
      workspaceId !== runtimeWorkspaceId?.trim() ||
      !commandAvailable ||
      workspaceId !== commandWorkspaceId
    ) {
      pendingRef.current = { row, workspaceId };
      if (workspaceId !== runtimeWorkspaceId?.trim()) setActiveWorkspaceId(workspaceId);
      return;
    }
    openDomainRoute(coordinator, row, locale);
  };
}
