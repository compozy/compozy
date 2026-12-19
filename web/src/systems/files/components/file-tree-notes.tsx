import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import type { FileTreeBridge } from "../hooks/use-file-tree-bridge";

function folderLabel(path: string, locale = getLocale()): string {
  return path === "" ? m.files_this_folder({}, { locale }) : path;
}

/**
 * Quiet notes under the tree for what the rows themselves cannot carry: capped listings
 * (US-001.EC-3), expanded empty folders (EC-4), folders that failed to list (with Retry), and a
 * git status that timed out (EC-7).
 */
export function FileTreeNotes({ bridge }: { bridge: FileTreeBridge }) {
  const locale = useLocale();

  const statusUnavailable = bridge.root.status === "ready" && bridge.root.statusUnavailable;
  const quiet =
    bridge.truncated.length === 0 && bridge.empty.length === 0 && bridge.failed.length === 0;
  if (quiet && !statusUnavailable) return null;
  return (
    <ul
      className="flex shrink-0 flex-col gap-0.5 border-t border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
      data-testid="files-tree-notes"
    >
      {bridge.truncated.map(path => (
        <li key={`truncated:${path}`}>
          <bdi dir="ltr">{folderLabel(path, locale)}</bdi>
          {m.files_showing_5_000_of_many_entries({}, { locale })}
        </li>
      ))}
      {bridge.empty.map(path => (
        <li key={`empty:${path}`}>
          <bdi dir="ltr">{path}</bdi>
          {m.files_empty_folder({}, { locale })}
        </li>
      ))}
      {bridge.failed.map(failure => (
        <li
          key={`failed:${failure.path}`}
          className="flex items-center gap-1.5 text-destructive"
          data-testid="files-tree-folder-error"
          title={failure.message}
        >
          <span className="min-w-0 truncate">
            <bdi dir="ltr">{failure.path}</bdi>
            {m.files_couldnt_load_this_folder({}, { locale })}
          </span>
          <Button type="button" variant="link" size="xs" onClick={failure.retry}>
            {m.files_retry({}, { locale })}
          </Button>
        </li>
      ))}
      {statusUnavailable ? <li>{m.files_git_status_unavailable({}, { locale })}</li> : null}
    </ul>
  );
}
