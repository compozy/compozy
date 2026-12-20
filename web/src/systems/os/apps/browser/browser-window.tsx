import { Button, Empty, Spinner } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";
import { hashKey } from "@tanstack/react-query";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { BrowserWindowApp, browserQueries, type BrowserScope } from "@/systems/browser";
import { useActiveWorkspace, WorkspaceCommandSelect } from "@/systems/workspace";

import {
  useBrowserTabBinding,
  useBrowserTabProjectPicker,
} from "./hooks/use-browser-tab-project-picker";
import { useBrowserWindowController } from "./hooks/use-browser-window-controller";

export function BrowserWindow({ windowId }: { windowId: string }) {
  const props = useBrowserWindowController(windowId);
  if (!props.workspaceId) {
    if (props.mode === "tab" && props.tabId) {
      return (
        <BrowserTabProjectPicker
          key={hashKey(browserQueries.tab(props, props.tabId).queryKey)}
          windowId={windowId}
          tabId={props.tabId}
          scope={{ computerId: props.computerId, profile: props.profile }}
        />
      );
    }
    return <BrowserProjectPicker />;
  }
  return (
    <ComputerScopeContext value={props.computerId}>
      <BrowserWindowApp {...props} />
    </ComputerScopeContext>
  );
}

function BrowserTabProjectPicker({
  windowId,
  scope,
  tabId,
}: {
  windowId: string;
  scope: Pick<BrowserScope, "computerId" | "profile">;
  tabId: string;
}) {
  const picker = useBrowserTabProjectPicker(scope, tabId);
  const { workspace, selected, options, select, retryProjects, retryTabs } = picker;
  if (picker.loadingProjects) return <Spinner aria-label="Loading projects" />;
  if (workspace) {
    return <BrowserTabBinding key={workspace} windowId={windowId} workspace={workspace} />;
  }
  if (picker.findingTab) return <Spinner aria-label="Finding tab" />;
  if (retryProjects) {
    return (
      <Empty
        icon={FolderOpen}
        title="Could not load projects"
        action={<Button onClick={retryProjects}>Retry</Button>}
      />
    );
  }
  return (
    <Empty
      icon={FolderOpen}
      title="Choose the project or User for this tab"
      description={
        retryTabs
          ? "Could not load tabs here."
          : selected
            ? "This tab was not found here. Choose another project or User."
            : undefined
      }
      action={
        <div className="flex items-center gap-2">
          <WorkspaceCommandSelect value={selected || null} workspaces={options} onChange={select} />
          {retryTabs && <Button onClick={retryTabs}>Retry</Button>}
        </div>
      }
    />
  );
}

function BrowserTabBinding({ windowId, workspace }: { windowId: string; workspace: string }) {
  const { failed, retry } = useBrowserTabBinding(windowId, workspace);
  if (!failed) return <Spinner aria-label="Opening tab" />;
  return (
    <Empty
      icon={FolderOpen}
      title="Could not open this tab"
      action={<Button onClick={retry}>Retry</Button>}
    />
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
