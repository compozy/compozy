import { useId, type ReactNode } from "react";

import { tabStripTabId } from "@compozy/ui";

import type { FilesRootRef } from "../adapters/files-api";
import { useViewerFocus } from "../hooks/use-viewer-focus";
import { useViewerScroll } from "../hooks/use-viewer-scroll";
import type { FileViewerTarget } from "../lib/file-viewer-target";
import type { FilesTab } from "../lib/files-place";
import { FilesTabStrip } from "./files-tab-strip";

/** The file tabs of a surface that keeps them. */
export interface FilesViewerTabs {
  tabs: readonly FilesTab[];
  /** The scroll offset that the current target starts from. */
  restoreTop: number | undefined;
  onSelect: (path: string) => void;
  onKeep: (path: string) => void;
  /** Opens a file in a tab that stays. */
  onOpenInNewTab: (path: string) => void;
  onClose: (paths: readonly string[]) => void;
  onScrolled: (nonce: number, top: number) => void;
}

/** The explorer's right side: the tab strip when two or more files are open, then the viewer. */
export function FilesViewerPanel({
  root,
  target,
  tabs,
  children,
}: {
  root: FilesRootRef;
  target: FileViewerTarget | null;
  tabs?: FilesViewerTabs;
  /** The viewer for `target`. Only this one is mounted, whatever the number of tabs. */
  children: ReactNode;
}) {
  const strip = tabs !== undefined && tabs.tabs.length > 1;
  const active = target?.kind === "file" ? target.path : null;
  const panelId = useId();
  const { frame: panel, focusProps } = useViewerFocus(`${target?.nonce ?? ""}:${strip}`);
  const { frame, onScrollCapture } = useViewerScroll({
    nonce: target?.kind === "file" ? target.nonce : null,
    restoreTop: tabs?.restoreTop,
    onScrolled: tabs?.onScrolled,
  });
  return (
    <div
      ref={panel}
      tabIndex={-1}
      className="flex h-full min-h-0 flex-col outline-none"
      data-testid="file-viewer"
      {...focusProps}
    >
      {strip ? (
        <FilesTabStrip
          root={root}
          tabs={tabs.tabs}
          active={active}
          panelId={panelId}
          onSelect={tabs.onSelect}
          onKeep={tabs.onKeep}
          onClose={tabs.onClose}
        />
      ) : null}
      <div
        ref={frame}
        className="flex min-h-0 flex-1 flex-col"
        onScrollCapture={onScrollCapture}
        // A folder or a path outside the root belongs to no tab.
        {...(strip && active !== null
          ? {
              id: panelId,
              role: "tabpanel",
              "aria-labelledby": tabStripTabId(panelId, active),
            }
          : {})}
      >
        {children}
      </div>
    </div>
  );
}
