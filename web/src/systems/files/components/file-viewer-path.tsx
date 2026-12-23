import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Folder } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

interface PathFolder {
  name: string;
  path: string;
}

/** Folders shown as breadcrumbs in a wide header; the ones before them sit behind "…". */
const VISIBLE_FOLDERS = 3;

const CRUMB =
  "min-w-0 cursor-pointer truncate rounded-xs px-1 py-0.5 outline-none hover:bg-hover hover:text-fg focus-visible:shadow-focus-inset";

function pathFolders(path: string): PathFolder[] {
  const names = path.split("/").slice(0, -1);
  return names.map((name, index) => ({ name, path: names.slice(0, index + 1).join("/") }));
}

function PathSeparator() {
  return (
    <span aria-hidden className="shrink-0 text-indicator">
      /
    </span>
  );
}

/** Every folder of the path, for the ones the breadcrumbs leave out at this width. */
function FolderMenu({
  folders,
  onRevealFolder,
}: {
  folders: readonly PathFolder[];
  onRevealFolder: (path: string) => void;
}) {
  const locale = useLocale();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            className={cn(
              CRUMB,
              "text-muted-foreground aria-expanded:bg-hover aria-expanded:text-fg"
            )}
            aria-label={m.files_folders_of_this_file({}, { locale })}
            data-testid="file-viewer-path-folders"
          />
        }
      >
        …
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-auto max-w-md">
        {folders.map(folder => (
          <DropdownMenuItem key={folder.path} onClick={() => onRevealFolder(folder.path)}>
            <Folder aria-hidden className="size-3" />
            <bdi dir="ltr" className="min-w-0 truncate">
              {folder.path}
            </bdi>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export interface FileViewerPathProps {
  path: string;
  onCopyPath: () => void;
  /** Reveals a folder in the tree; without it the folders are plain text. */
  onRevealFolder?: (path: string) => void;
}

/**
 * The open file's path as breadcrumbs. A folder reveals itself in the tree and the file name
 * copies the relative path. A narrow header keeps the name and moves every folder behind "…".
 */
export function FileViewerPath({ path, onCopyPath, onRevealFolder }: FileViewerPathProps) {
  const locale = useLocale();
  const folders = pathFolders(path);
  const collapsed = folders.length > VISIBLE_FOLDERS;
  // "…" takes the place of one folder, so a collapsed path is never wider than a full one.
  const visible = collapsed ? folders.slice(1 - VISIBLE_FOLDERS) : folders;
  return (
    <nav
      dir="ltr"
      aria-label={m.files_path({}, { locale })}
      title={path}
      className="-ms-1 min-w-0 text-small-body"
    >
      <ol className="flex min-w-0 items-center">
        {folders.length > 0 && onRevealFolder ? (
          <li className={cn("flex shrink-0 items-center", !collapsed && "@md/head:hidden")}>
            <FolderMenu folders={folders} onRevealFolder={onRevealFolder} />
            <PathSeparator />
          </li>
        ) : null}
        {visible.map(folder => (
          <li
            key={folder.path}
            className="hidden min-w-4 shrink-[3] items-center text-muted-foreground @md/head:flex"
          >
            {onRevealFolder ? (
              <button
                type="button"
                className={CRUMB}
                onClick={() => onRevealFolder(folder.path)}
                data-testid="file-viewer-path-folder"
              >
                {folder.name}
              </button>
            ) : (
              <span className="min-w-0 truncate px-1 py-0.5">{folder.name}</span>
            )}
            <PathSeparator />
          </li>
        ))}
        <li className="flex min-w-0 items-center">
          <Tooltip>
            <TooltipTrigger
              render={
                <button
                  type="button"
                  className={cn(CRUMB, "font-medium text-fg-strong")}
                  aria-description={m.files_copy_relative_path({}, { locale })}
                  onClick={onCopyPath}
                  data-testid="file-viewer-copy-path"
                />
              }
            >
              {path.slice(path.lastIndexOf("/") + 1)}
            </TooltipTrigger>
            <TooltipContent>{m.files_copy_relative_path({}, { locale })}</TooltipContent>
          </Tooltip>
        </li>
      </ol>
    </nav>
  );
}
