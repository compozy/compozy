import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { FileTypeIcon } from "@compozy/ui";
import { ChevronRight } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import type { FileSearchFile, FileSearchMatch } from "../adapters/files-api";
import { useFilesSearchResults } from "../hooks/use-files-search-results";
import { splitPath } from "../lib/go-to-file-query";
import { searchExcerpt } from "../lib/search-excerpt";
import { HighlightedText } from "./highlighted-text";

function FileRow({
  file,
  collapsed,
  onToggle,
}: {
  file: FileSearchFile;
  collapsed: boolean;
  onToggle: () => void;
}) {
  const { name, directory } = splitPath(file.path);
  return (
    <button
      type="button"
      tabIndex={-1}
      aria-expanded={!collapsed}
      onClick={onToggle}
      data-testid="files-search-file"
      data-path={file.path}
      title={file.path}
      className="flex h-full w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-xs px-1.5 text-start text-xs hover:bg-hover focus-visible:shadow-focus-inset"
    >
      <ChevronRight
        aria-hidden
        className={cn(
          "size-3 shrink-0 text-muted-foreground app-motion-safe:transition-transform app-motion-safe:duration-fast app-motion-safe:ease-out",
          !collapsed && "rotate-90"
        )}
      />
      <FileTypeIcon path={file.path} />
      <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
        <bdi dir="ltr" className="min-w-0 truncate text-small-body font-medium text-fg">
          {name}
        </bdi>
        <bdi dir="ltr" className="min-w-0 flex-1 truncate text-muted-foreground">
          {directory}
        </bdi>
      </span>
      <span
        dir="ltr"
        className="shrink-0 rounded-pill bg-surface-2 px-1.5 text-muted-foreground tabular-nums"
      >
        {file.truncated_matches ? "100+" : file.matches.length}
      </span>
    </button>
  );
}

function MatchRow({
  id,
  match,
  selected,
  onOpen,
}: {
  id: string;
  match: FileSearchMatch;
  selected: boolean;
  onOpen: () => void;
}) {
  const excerpt = searchExcerpt(match);
  return (
    <div
      id={id}
      role="option"
      aria-selected={selected}
      tabIndex={-1}
      onClick={onOpen}
      data-testid="files-search-match"
      data-line={match.line}
      className={cn(
        "flex h-full min-w-0 cursor-pointer items-center gap-1.5 rounded-xs pe-1.5 ps-2 font-mono text-xs text-fg-2 hover:bg-hover",
        selected &&
          "bg-selected text-fg group-focus-visible/results:shadow-focus-inset hover:bg-selected [&_mark]:bg-brand [&_mark]:text-brand-ink"
      )}
    >
      <span
        className={cn(
          "min-w-8 shrink-0 text-end tabular-nums",
          selected ? "font-medium text-brand-strong" : "text-muted-foreground"
        )}
      >
        {match.line}
      </span>
      <span dir="ltr" className="min-w-0 flex-1 truncate whitespace-pre">
        {excerpt.leading ? <span className="text-faint">…</span> : null}
        <HighlightedText text={excerpt.text} ranges={excerpt.ranges} />
        {excerpt.trailing ? <span className="text-faint">…</span> : null}
      </span>
    </div>
  );
}

export interface FilesSearchResultsProps {
  files: readonly FileSearchFile[];
  /** Dimmed while a newer search runs. */
  dimmed: boolean;
  onOpenMatch: (file: FileSearchFile, match: FileSearchMatch) => void;
}

/**
 * The Search pane's virtualized results (`_uiux.md` S12): file header rows that collapse,
 * then one row per matching line. ↑/↓ move between matches and open each one.
 */
export function FilesSearchResults({ files, dimmed, onOpenMatch }: FilesSearchResultsProps) {
  const locale = useLocale();

  const { scrollRef, rows, selected, virtualizer, open, toggle, onKeyDown } = useFilesSearchResults(
    files,
    onOpenMatch
  );
  const id = useId();
  const items = virtualizer.getVirtualItems();
  // Only point at a mounted option. Collapsing a group can remove the selected row.
  const active = items.find(item => {
    const row = rows[item.index];
    return row?.kind === "match" && row.key === selected;
  });
  return (
    <div
      ref={scrollRef}
      role="listbox"
      aria-label={m.files_search_results({}, { locale })}
      aria-activedescendant={active ? `${id}-${active.index}` : undefined}
      aria-busy={dimmed}
      tabIndex={0}
      onKeyDown={onKeyDown}
      data-testid="files-search-results"
      className={cn(
        // The match that has the arrow keys draws the ring; the list draws it only while none has.
        "group/results min-h-0 flex-1 overflow-auto outline-none focus-visible:not-has-aria-selected:shadow-focus-inset",
        dimmed && "opacity-60"
      )}
    >
      <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
        {items.map(item => {
          const row = rows[item.index];
          if (!row) return null;
          return (
            <div
              key={item.key}
              className="absolute inset-x-2 top-0"
              style={{ height: item.size, transform: `translateY(${item.start}px)` }}
            >
              {row.kind === "file" ? (
                <FileRow
                  file={row.file}
                  collapsed={row.collapsed}
                  onToggle={() => toggle(row.file.path)}
                />
              ) : row.kind === "match" ? (
                <MatchRow
                  id={`${id}-${item.index}`}
                  match={row.match}
                  selected={row.key === selected}
                  onOpen={() => open(row)}
                />
              ) : (
                <p className="flex h-full items-center ps-11.5 text-xs text-muted-foreground">
                  {m.files_100_in_this_file({}, { locale })}
                </p>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
