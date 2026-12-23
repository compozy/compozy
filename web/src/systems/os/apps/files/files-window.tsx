import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { SkeletonRegion, SkeletonRows } from "@compozy/ui";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { FilesAppNoProjects, FilesAppWindow } from "@/systems/files";

import { WorkspaceSetupDialogBoundary } from "../../components/desktop-shell-dialogs";
import { useWorkspaceSetupDefaults } from "../../hooks/use-workspace-setup-defaults";
import { FilesAddToChatProvider } from "./files-add-to-chat";
import { useFilesWindowProject } from "./hooks/use-files-window-project";

/** Files app controller: one window per project, keyed by the route's workspace id. */
export function FilesWindow({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const { computerId, workspaceId, binding, rebind } = useFilesWindowProject(windowId);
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
  if (binding) {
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
