import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Empty } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { BrowserWindowApp } from "@/systems/browser";

import { useBrowserWindowController } from "./hooks/use-browser-window-controller";

export function BrowserWindow({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const props = useBrowserWindowController(windowId);
  if (!props.workspaceId) {
    return (
      <Empty
        icon={FolderOpen}
        title={m.shell_apps_choose_a_project_to_use_browser({}, { locale })}
      />
    );
  }
  return (
    <ComputerScopeContext value={props.computerId}>
      <BrowserWindowApp {...props} />
    </ComputerScopeContext>
  );
}
