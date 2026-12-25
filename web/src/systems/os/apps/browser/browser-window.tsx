import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_apps";
import { Button, Empty } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";
import { hashKey } from "@tanstack/react-query";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import {
  BrowserShellContext,
  BrowserWindowApp,
  BrowserWindowSkeleton,
  browserQueries,
  type BrowserScope,
} from "@/systems/browser";
import { useActiveWorkspace, WorkspaceCommandSelect } from "@/systems/workspace";

import {
  useBrowserTabBinding,
  useBrowserTabProjectPicker,
} from "./hooks/use-browser-tab-project-picker";
import { useBrowserWindowController } from "./hooks/use-browser-window-controller";

export function BrowserWindow({ windowId }: { windowId: string }) {
  const { shell, ...props } = useBrowserWindowController(windowId);
  if (props.loadingScope && !props.workspaceId) return <BrowserWindowSkeleton />;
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
      <BrowserShellContext value={shell}>
        <BrowserWindowApp {...props} />
      </BrowserShellContext>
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
  const locale = useLocale();

  const picker = useBrowserTabProjectPicker(scope, tabId);
  const { workspace, selected, options, select, retryProjects, retryTabs } = picker;
  if (picker.loadingProjects)
    return <BrowserWindowSkeleton label={m.shell_apps_loading_projects({}, { locale })} />;
  if (workspace) {
    return <BrowserTabBinding key={workspace} windowId={windowId} workspace={workspace} />;
  }
  if (picker.findingTab)
    return <BrowserWindowSkeleton page label={m.shell_apps_finding_tab({}, { locale })} />;
  if (retryProjects) {
    return (
      <Empty
        icon={FolderOpen}
        title={m.shell_apps_could_not_load_projects({}, { locale })}
        action={<Button onClick={retryProjects}>{m.shell_apps_retry({}, { locale })}</Button>}
      />
    );
  }
  return (
    <Empty
      icon={FolderOpen}
      title={m.shell_apps_choose_the_project_or_user_for_this_tab({}, { locale })}
      description={
        retryTabs
          ? m.shell_apps_could_not_load_tabs_here({}, { locale })
          : selected
            ? m.shell_apps_this_tab_was_not_found_here_choose_another({}, { locale })
            : undefined
      }
      action={
        <div className="flex items-center gap-2">
          <WorkspaceCommandSelect value={selected || null} workspaces={options} onChange={select} />
          {retryTabs && <Button onClick={retryTabs}>{m.shell_apps_retry({}, { locale })}</Button>}
        </div>
      }
    />
  );
}

function BrowserTabBinding({ windowId, workspace }: { windowId: string; workspace: string }) {
  const locale = useLocale();

  const { failed, retry } = useBrowserTabBinding(windowId, workspace);
  if (!failed)
    return <BrowserWindowSkeleton page label={m.shell_apps_opening_tab({}, { locale })} />;
  return (
    <Empty
      icon={FolderOpen}
      title={m.shell_apps_could_not_open_this_tab({}, { locale })}
      action={<Button onClick={retry}>{m.shell_apps_retry({}, { locale })}</Button>}
    />
  );
}

function BrowserProjectPicker() {
  const locale = useLocale();

  const { isLoading, isError, refetch, workspaces, setActiveWorkspaceId } = useActiveWorkspace();
  if (isLoading)
    return <BrowserWindowSkeleton label={m.shell_apps_loading_projects({}, { locale })} />;
  return (
    <Empty
      icon={FolderOpen}
      title={
        isError
          ? m.shell_apps_could_not_load_projects({}, { locale })
          : m.shell_apps_choose_a_project_to_use_browser({}, { locale })
      }
      action={
        isError ? (
          <Button onClick={() => void refetch()}>{m.shell_apps_retry({}, { locale })}</Button>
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
