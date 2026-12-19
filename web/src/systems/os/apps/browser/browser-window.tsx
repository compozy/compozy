import { Empty } from "@compozy/ui";
import { FolderOpen } from "@compozy/ui/icons";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { BrowserWindowApp } from "@/systems/browser";

import { useBrowserWindowController } from "./hooks/use-browser-window-controller";

export function BrowserWindow({ windowId }: { windowId: string }) {
  const props = useBrowserWindowController(windowId);
  if (!props.workspaceId) {
    return <Empty icon={FolderOpen} title="Choose a project to use Browser" />;
  }
  return (
    <ComputerScopeContext value={props.computerId}>
      <BrowserWindowApp {...props} />
    </ComputerScopeContext>
  );
}
