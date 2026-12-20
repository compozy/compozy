import { Button, Empty, Spinner } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";
import { hashKey, useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import {
  BrowserWindowApp,
  browserQueries,
  useBrowserTabs,
  type BrowserScope,
} from "@/systems/browser";
import {
  useActiveWorkspace,
  useWindowDataWorkspace,
  useWorkspaces,
  USER_SCOPE_SELECTOR,
  WorkspaceCommandSelect,
} from "@/systems/workspace";

import { useDesktop } from "../../hooks/use-desktop";
import { useOsShell } from "../../hooks/use-os-shell";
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

type TabLocation = Pick<BrowserScope, "computerId" | "profile">;

function cachedTabWorkspace(
  client: QueryClient,
  scope: TabLocation,
  tabId: string,
  workspaces: readonly { id: string }[]
) {
  const matches = workspaces.filter(({ id }) => {
    const candidate = { ...scope, workspaceId: id };
    const detail = client.getQueryState(browserQueries.tab(candidate, tabId).queryKey);
    const list = client.getQueryState(browserQueries.tabs(candidate).queryKey);
    if (list && list.dataUpdatedAt > (detail?.dataUpdatedAt ?? 0)) {
      return (
        list.status === "success" &&
        list.data?.pages.some(page => page.tabs?.some(tab => tab.tab_id === tabId))
      );
    }
    return detail?.status === "success" && detail.data?.tab_id === tabId;
  });
  return matches.length === 1 ? matches[0]?.id : undefined;
}

function BrowserTabProjectPicker({
  windowId,
  scope,
  tabId,
}: {
  windowId: string;
  scope: TabLocation;
  tabId: string;
}) {
  const { manager } = useOsShell();
  const route = useDesktop(state => state.windows[windowId]?.route);
  const client = useQueryClient();
  const all = useWindowDataWorkspace()?.kind === "all";
  const projects = useWorkspaces({ computerId: scope.computerId, enabled: all });
  const options = [...(projects.data ?? []), { id: USER_SCOPE_SELECTOR, name: "User" }];
  const [selected, select] = useState("");
  // Only inspect the chosen list. A detail GET could wake a dormant tab.
  const pages = useBrowserTabs({ ...scope, workspaceId: selected }, Boolean(selected));
  const found = !pages.isError && pages.tabs.some(tab => tab.tab_id === tabId);
  const workspace = selected
    ? found
      ? selected
      : undefined
    : projects.data && cachedTabWorkspace(client, scope, tabId, options);
  const {
    mutate: bind,
    isError: bindError,
    data: bound,
  } = useMutation({
    mutationFn: (workspaceId: string) => {
      if (!route) return Promise.resolve(false);
      return manager.navigateWindow(
        windowId,
        { ...route, search: { ...route.search, workspace: workspaceId } },
        "replace"
      ).completion;
    },
  });
  const attempted = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!all || attempted.current === workspace) return;
    attempted.current = workspace;
    if (workspace) bind(workspace);
  }, [all, bind, workspace]);
  if (!all || projects.isLoading) return <Spinner aria-label="Loading projects" />;
  if (workspace) {
    if (bindError || bound === false) {
      return (
        <Empty
          icon={FolderOpen}
          title="Could not open this tab"
          action={<Button onClick={() => bind(workspace)}>Retry</Button>}
        />
      );
    }
    return <Spinner aria-label="Opening tab" />;
  }
  if (selected && (pages.isPending || pages.hasNextPage) && !pages.isError)
    return <Spinner aria-label="Finding tab" />;
  if (projects.isError) {
    return (
      <Empty
        icon={FolderOpen}
        title="Could not load projects"
        action={<Button onClick={() => void projects.refetch()}>Retry</Button>}
      />
    );
  }
  return (
    <Empty
      icon={FolderOpen}
      title="Choose the project or User for this tab"
      description={
        pages.isError
          ? "Could not load tabs here."
          : selected
            ? "This tab was not found here. Choose another project or User."
            : undefined
      }
      action={
        <div className="flex items-center gap-2">
          <WorkspaceCommandSelect value={selected || null} workspaces={options} onChange={select} />
          {pages.isError && <Button onClick={() => void pages.refetch()}>Retry</Button>}
        </div>
      }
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
