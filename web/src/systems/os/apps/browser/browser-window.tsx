import { Button, Empty, Spinner } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { BrowserWindowApp } from "@/systems/browser";
import { useActiveWorkspace, WorkspaceCommandSelect } from "@/systems/workspace";

import { useBrowserWindowController } from "./hooks/use-browser-window-controller";

export function BrowserWindow({ windowId }: { windowId: string }) {
  const props = useBrowserWindowController(windowId);
  if (!props.workspaceId) {
    return <BrowserProjectPicker />;
  }
  return (
    <ComputerScopeContext value={props.computerId}>
      <BrowserWindowApp {...props} />
    </ComputerScopeContext>
  );
}

function BrowserProjectPicker() {
  const { isLoading, isError, refetch, workspaces, setActiveWorkspaceId } = useActiveWorkspace();
  if (isLoading) return <Spinner aria-label="Loading projects" />;
  return (
    <Empty
      icon={FolderOpen}
      title={isError ? "Could not load projects" : "Choose a project to use Browser"}
      action={
        isError ? (
          <Button onClick={() => void refetch()}>Retry</Button>
        ) : (
          <WorkspaceCommandSelect
            value={null}
            workspaces={workspaces}
            onChange={setActiveWorkspaceId}
          />
        )
      }
    />
  );
}
