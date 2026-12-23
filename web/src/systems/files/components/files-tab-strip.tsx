import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  FileTypeIcon,
  MenuTreeItems,
  TabStrip,
  TabStripTab,
} from "@compozy/ui";

import type { FilesRootRef } from "../adapters/files-api";
import { useMissingFiles } from "../hooks/use-missing-files";
import { tabFolders, type FilesTab } from "../lib/files-place";

export interface FilesTabStripProps {
  root: FilesRootRef;
  tabs: readonly FilesTab[];
  /** The path of the file on screen. */
  active: string | null;
  /** The id of the element that shows the active file. */
  panelId: string;
  onSelect: (path: string) => void;
  /** Turns the preview tab into one that stays. */
  onKeep: (path: string) => void;
  onClose: (paths: readonly string[]) => void;
}

/**
 * The open files in one row over the viewer. The preview tab is in italics. The row has the size
 * and the hairline of every other band of the explorer, so it meets the bands over the tree.
 */
export function FilesTabStrip({
  root,
  tabs,
  active,
  panelId,
  onSelect,
  onKeep,
  onClose,
}: FilesTabStripProps) {
  const locale = useLocale();

  const paths = tabs.map(tab => tab.path);
  const missing = useMissingFiles(root, paths);
  const folders = tabFolders(paths);
  return (
    <div
      dir="ltr"
      className="box-content flex h-9 shrink-0 items-center border-b border-line-soft px-2"
      data-testid="files-tabs"
    >
      <TabStrip
        label={m.files_open_files({}, { locale })}
        stops={paths.map(value => ({ value }))}
        activeStop={active ?? undefined}
        panelId={panelId}
      >
        {tabs.map(({ path, kept }) => {
          const title = path.slice(path.lastIndexOf("/") + 1);
          const folder = folders.get(path);
          const gone = missing.has(path);
          const label = [
            title,
            folder,
            kept ? null : m.files_preview_tab({}, { locale }),
            gone ? m.files_file_not_found({}, { locale }) : null,
          ];
          return (
            <ContextMenu key={path}>
              <ContextMenuTrigger
                render={
                  <TabStripTab
                    value={path}
                    title={title}
                    label={label.filter(Boolean).join(", ")}
                    detail={folder}
                    icon={<FileTypeIcon path={path} />}
                    preview={!kept}
                    missing={gone}
                    active={path === active}
                    tooltip={
                      <>
                        <p className="wrap-anywhere">{path}</p>
                        {gone ? (
                          <p className="text-micro text-muted-foreground">
                            {m.files_file_not_found({}, { locale })}
                          </p>
                        ) : null}
                      </>
                    }
                    data-testid="files-tab"
                    data-path={path}
                    onSelect={() => onSelect(path)}
                    onClose={() => onClose([path])}
                    closeLabel={m.files_close_label({ label: title }, { locale })}
                    onDoubleClick={() => onKeep(path)}
                    onKeyDown={(event: KeyboardEvent<HTMLElement>) => {
                      if (event.key === "Enter" && path === active) onKeep(path);
                    }}
                  />
                }
              />
              <ContextMenuContent>
                <MenuTreeItems
                  host="context"
                  nodes={[
                    {
                      kind: "item",
                      id: "close",
                      label: m.files_close_tab({}, { locale }),
                      onSelect: () => onClose([path]),
                    },
                    {
                      kind: "item",
                      id: "close-others",
                      label: m.files_close_other_tabs({}, { locale }),
                      onSelect: () => onClose(paths.filter(other => other !== path)),
                    },
                    {
                      kind: "item",
                      id: "close-all",
                      label: m.files_close_all_tabs({}, { locale }),
                      onSelect: () => onClose(paths),
                    },
                  ]}
                />
              </ContextMenuContent>
            </ContextMenu>
          );
        })}
      </TabStrip>
    </div>
  );
}
