import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  MenuTreeItems,
  TabStrip,
  TabStripTab,
} from "@compozy/ui";
import { File } from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import { useMissingFiles } from "../hooks/use-missing-files";
import { tabFolders, type FilesTab } from "../lib/files-place";

export interface FilesTabStripProps {
  root: FilesRootRef;
  tabs: readonly FilesTab[];
  /** The path of the file on screen. */
  active: string | null;
  onSelect: (path: string) => void;
  /** Turns the preview tab into one that stays. */
  onKeep: (path: string) => void;
  onClose: (paths: readonly string[]) => void;
}

/**
 * The open files in one row over the viewer. The preview tab is in italics. The row and the viewer
 * header (37 px) are together as high as the two bands over the tree (75 px), so the one line under
 * each side meets the other at the splitter. The row draws no line of its own.
 */
export function FilesTabStrip({
  root,
  tabs,
  active,
  onSelect,
  onKeep,
  onClose,
}: FilesTabStripProps) {
  const locale = useLocale();

  const paths = tabs.map(tab => tab.path);
  const missing = useMissingFiles(root, paths);
  const folders = tabFolders(paths);
  return (
    <div dir="ltr" className="flex h-9.5 shrink-0 items-center px-2" data-testid="files-tabs">
      <TabStrip
        label={m.files_open_files({}, { locale })}
        stops={paths.map(value => ({ value }))}
        activeStop={active ?? undefined}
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
                    icon={<File aria-hidden className="size-3.5" />}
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
