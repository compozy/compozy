import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useState } from "react";

import { SkeletonRegion, SkeletonRows } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { closeActiveFilesTab, FilesAppNoProjects, FilesAppWindow } from "@/systems/files";
import { useActiveWorkspace } from "@/systems/workspace";

import { WorkspaceSetupDialogBoundary } from "../../components/desktop-shell-dialogs";
import { useDesktop } from "../../hooks/use-desktop";
import { useOsShell } from "../../hooks/use-os-shell";
import { useWorkspaceSetupDefaults } from "../../hooks/use-workspace-setup-defaults";
import { FILES_APP_PATH, filesAppRoute, matchFilesInstance } from "../../lib/app-catalog";
import { registerWindowCloseHandler } from "../../lib/window-close-handlers";
import { FilesAddToChatProvider } from "./files-add-to-chat";

const BARE_FILES_ROUTE = { pathname: FILES_APP_PATH, search: {} } as const;

/** Files app controller: one window per project, keyed by the route's workspace id. */
export function FilesWindow({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const route = useDesktop(state => state.windows[windowId]?.route ?? BARE_FILES_ROUTE);
  const { coordinator } = useOsShell();
  const computerId: ComputerId = normalizeComputerId(
    typeof route.search.computer === "string" ? route.search.computer : undefined
  );
  const isRemote = isRemoteComputerId(computerId);
  const workspaceId = matchFilesInstance(route.pathname);
  const { pending, rememberedWorkspace, workspaces } = useActiveWorkspace({
    enabled: workspaceId === null && !isRemote,
  });
  const rebind = (next: string) =>
    void coordinator.userRetarget(windowId, {
      app: "files",
      instanceKey: isRemote ? `${computerId}:${next}` : next,
      route: filesAppRoute(next, computerId),
    });
  // A Files window opened without a project (an agent `window_open`, or no projects yet) binds
  // to the active project. The window manager owns the binding, so this effect syncs it there.
  const fallback =
    workspaceId === null && !isRemote
      ? (rememberedWorkspace?.id ?? workspaces[0]?.id ?? null)
      : null;
  const bindFallback = useEffectEvent((next: string) => rebind(next));
  useEffect(() => {
    if (fallback !== null) bindFallback(fallback);
  }, [fallback]);
  // The shell owns Cmd/Ctrl+W, and asks the window first.
  useEffect(() => {
    if (workspaceId === null) return;
    return registerWindowCloseHandler(windowId, () => closeActiveFilesTab(workspaceId, computerId));
  }, [windowId, workspaceId, computerId]);
  if (workspaceId !== null) {
    return (
      <ComputerScopeContext value={computerId}>
        <FilesAddToChatProvider
          computerId={computerId}
          windowId={windowId}
          workspaceId={workspaceId}
        >
          <FilesAppWindow
            key={`${computerId}:${workspaceId}`}
            computerId={computerId}
            workspaceId={workspaceId}
            onSwitchProject={rebind}
          />
        </FilesAddToChatProvider>
      </ComputerScopeContext>
    );
  }
  if (pending || fallback !== null) {
    return (
      <SkeletonRegion
        label={m.shell_apps_loading_files({}, { locale })}
        className="p-3"
        data-testid="files-app-binding"
      >
        <SkeletonRows count={8} />
      </SkeletonRegion>
    );
  }
  return <FilesNoProjectsLocation onProjectAdded={rebind} />;
}

/** No project is registered: offer Add project, and bind the window to the one created (US-002.EC-1). */
function FilesNoProjectsLocation({
  onProjectAdded,
}: {
  onProjectAdded: (workspaceId: string) => void;
}) {
  const [setupOpen, setSetupOpen] = useState(false);
  const setupDefaults = useWorkspaceSetupDefaults(setupOpen);
  return (
    <>
      <FilesAppNoProjects onAddProject={() => setSetupOpen(true)} />
      <WorkspaceSetupDialogBoundary
        defaults={setupDefaults}
        open={setupOpen}
        onOpenChange={setSetupOpen}
        onWorkspaceResolved={onProjectAdded}
      />
    </>
  );
}
