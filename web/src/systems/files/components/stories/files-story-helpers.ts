import { fn } from "storybook/test";

import type { CompozyShellBridge } from "@/systems/os";

import type { FilesRootRef } from "../../adapters/files-api";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";

/** The one root of the explorer stories. */
export const ROOT: FilesRootRef = {
  kind: "session",
  workspaceId: "ws_alpha",
  sessionId: "sess-files",
};

/** The saved tree of the story root: which folders open with it, and Show ignored. */
export function treePrefs(expanded: string[], showIgnored = true) {
  filesTreePrefsStore.trigger.changed({
    key: filesTreeRootKey(ROOT),
    patch: { expanded, showIgnored },
  });
}

/** The desktop shell's targets, so Open in shows as in the desktop app. */
export function withDesktopTargets() {
  const targets = [
    { id: "cursor", label: "Cursor", kind: "editor", supportsLine: true },
    { id: "zed", label: "Zed", kind: "editor", supportsLine: true },
    { id: "default", label: "Default app", kind: "default", supportsLine: false },
    { id: "ghostty", label: "Ghostty", kind: "terminal", supportsLine: false },
    { id: "finder", label: "Finder", kind: "reveal", supportsLine: false },
  ];
  window.compozyShell = {
    platform: "darwin",
    files: {
      openInEditor: fn(),
      openWith: fn(async () => ({ status: "opened" as const })),
      listOpenTargets: async () => targets,
    },
  } as unknown as CompozyShellBridge;
  return () => {
    delete window.compozyShell;
  };
}

/** A row of the tree, which Pierre draws in a shadow root. */
export function treeRow(canvasElement: HTMLElement, path: string): HTMLElement {
  const root = canvasElement.querySelector("file-tree-container")?.shadowRoot;
  const row = root?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`);
  if (!row) throw new Error(`Expected the row ${path}`);
  return row;
}
