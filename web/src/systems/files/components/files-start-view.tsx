import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button, Eyebrow, FileTypeIcon, Kbd, cn } from "@compozy/ui";
import { FileSearch } from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import { useChangedFiles } from "../hooks/use-changed-files";
import { changeLetter, type ChangeStatus } from "../lib/changed-files";
import { FileViewerSelectState } from "./file-viewer-states";

/** Rows in each list of the start view. */
const START_LIST_LIMIT = 6;

const STATUS_INK: Record<ChangeStatus, string> = {
  added: "text-success",
  modified: "text-warning",
  deleted: "text-destructive",
  renamed: "text-warning",
  untracked: "text-muted-foreground",
  conflicted: "text-destructive",
  type_changed: "text-warning",
};

const STATUS_NAMES: Record<ChangeStatus, (locale: Locale) => string> = {
  added: locale => m.files_status_added({}, { locale }),
  modified: locale => m.files_status_modified({}, { locale }),
  deleted: locale => m.files_status_deleted({}, { locale }),
  renamed: locale => m.files_status_renamed({}, { locale }),
  untracked: locale => m.files_status_untracked({}, { locale }),
  conflicted: locale => m.files_status_conflicted({}, { locale }),
  type_changed: locale => m.files_status_type_changed({}, { locale }),
};

/** The folder of a file. Its last part always shows, so a long path is cut in the middle. */
function FolderPath({ folder }: { folder: string }) {
  const cut = folder.lastIndexOf("/");
  return (
    <span className="flex min-w-0 flex-1 text-xs text-muted-foreground">
      {cut > 0 ? <span className="truncate">{folder.slice(0, cut)}</span> : null}
      <span className="max-w-full shrink-0 truncate">{cut > 0 ? folder.slice(cut) : folder}</span>
    </span>
  );
}

/** The row of the tree: the same height, inset, icon and corner. */
function StartFile({
  path,
  trail,
  onOpen,
}: {
  path: string;
  trail?: ReactNode;
  onOpen: (path: string) => void;
}) {
  const cut = path.lastIndexOf("/");
  return (
    <li>
      <Button
        type="button"
        variant="quiet"
        size="sm"
        dir="ltr"
        title={path}
        data-testid="files-start-file"
        data-path={path}
        className="w-full justify-start gap-1.5 rounded-xs px-1.5 font-normal"
        onClick={() => onOpen(path)}
      >
        <FileTypeIcon path={path} />
        <span className="flex min-w-0 flex-1 items-baseline gap-2">
          <span className="max-w-3/5 shrink-0 truncate text-small-body text-fg">
            {path.slice(cut + 1)}
          </span>
          <FolderPath folder={path.slice(0, Math.max(cut, 0))} />
          {trail}
        </span>
      </Button>
    </li>
  );
}

function StartList({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label} className="flex flex-col gap-1">
      <Eyebrow className="px-1.75 text-muted-foreground">{label}</Eyebrow>
      <ul className="flex flex-col">{children}</ul>
    </section>
  );
}

export interface FilesStartViewProps {
  root: FilesRootRef;
  /** Recently opened files of this root, newest first. */
  recent: readonly string[];
  /** Reads the same listings as the tree. */
  showIgnored: boolean;
  /** "⌘" or "Ctrl+", for the shortcut hint. */
  primaryKey: string;
  onOpenFile: (path: string) => void;
  onGoToFile: () => void;
}

/** The viewer with no file open: the files worth a return, and the way to any other one. */
export function FilesStartView({
  root,
  recent,
  showIgnored,
  primaryKey,
  onOpenFile,
  onGoToFile,
}: FilesStartViewProps) {
  const locale = useLocale();

  const changed = useChangedFiles(root, { showIgnored, limit: START_LIST_LIMIT });
  if (recent.length === 0 && changed.files.length === 0) {
    // Nothing shows until it is known that there is nothing, so no text flashes past.
    return changed.pending ? <div aria-busy className="flex-1" /> : <FileViewerSelectState />;
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-auto" data-testid="files-start">
      <div className="mx-auto flex w-full max-w-lg flex-col gap-6 px-4 py-8">
        <Button
          type="button"
          variant="outline"
          size="sm"
          // The glyph and the label stand on the row's icon and name.
          className="w-full justify-start gap-1.75 px-1.75"
          data-testid="files-start-go-to-file"
          onClick={onGoToFile}
        >
          <FileSearch aria-hidden />
          {m.files_go_to_file({}, { locale })}
          <Kbd className="ms-auto">{primaryKey}P</Kbd>
        </Button>
        {recent.length > 0 ? (
          <StartList label={m.files_recent_files({}, { locale })}>
            {recent.slice(0, START_LIST_LIMIT).map(path => (
              <StartFile key={path} path={path} onOpen={onOpenFile} />
            ))}
          </StartList>
        ) : null}
        {changed.files.length > 0 ? (
          <StartList label={m.files_changed_files({}, { locale })}>
            {changed.files.map(({ path, status }) => (
              <StartFile
                key={path}
                path={path}
                onOpen={onOpenFile}
                trail={
                  <span
                    role="img"
                    aria-label={STATUS_NAMES[status](locale)}
                    title={STATUS_NAMES[status](locale)}
                    className={cn(
                      "w-4 shrink-0 text-center text-xs font-medium",
                      STATUS_INK[status]
                    )}
                  >
                    {changeLetter(status)}
                  </span>
                }
              />
            ))}
          </StartList>
        ) : null}
      </div>
    </div>
  );
}
