import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";
import { useEffect, useState } from "react";

import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  FileTypeIcon,
  cn,
} from "@compozy/ui";
import { Folder, Lock } from "@compozy/ui/icons";

import type { FileFindMatch, FilesRootRef } from "../adapters/files-api";
import { useFilesFind, type FilesFindState } from "../hooks/use-files-find";
import { byteRangesToCharRanges, type CharRange } from "../lib/byte-ranges";
import { splitPath } from "../lib/go-to-file-query";
import { HighlightedText } from "./highlighted-text";

export interface GoToFileBoxProps {
  root: FilesRootRef;
  /** Recently opened files for this root, newest first. */
  recent: readonly string[];
  onClose: () => void;
  onOpenFile: (path: string, line?: number) => void;
  onRevealFolder: (path: string) => void;
}

/** One part of a path, with the match ranges that fall in it. */
function pathPart(path: string, ranges: readonly CharRange[], from: number, to: number) {
  const inside: CharRange[] = [];
  for (const [start, end] of ranges) {
    if (end > from && start < to) inside.push([Math.max(start, from) - from, end - from]);
  }
  return { text: path.slice(from, to), ranges: inside };
}

/** The end of a long name that always shows. Long names often differ there alone. */
const NAME_TAIL = 14;

/**
 * The name and the folder, each in two parts. The second part always shows, so a long name or path
 * is cut in the middle.
 */
function pathParts(path: string, ranges: readonly CharRange[]) {
  const { name, directory } = splitPath(path);
  const cut = Math.max(directory.lastIndexOf("/"), 0);
  const nameCut = path.length - (name.length > 2 * NAME_TAIL ? NAME_TAIL : 0);
  return {
    name: pathPart(path, ranges, path.length - name.length, nameCut),
    nameTail: pathPart(path, ranges, nameCut, path.length),
    parents: pathPart(path, ranges, 0, cut),
    folder: pathPart(path, ranges, cut, directory.length),
  };
}

function PathRow({
  path,
  folder,
  sensitive,
  ranges,
  onSelect,
}: {
  path: string;
  folder: boolean;
  sensitive: boolean;
  ranges: readonly CharRange[];
  onSelect: () => void;
}) {
  const locale = useLocale();

  const parts = pathParts(path, ranges);
  return (
    <CommandItem
      value={path}
      onSelect={onSelect}
      title={path}
      data-testid="go-to-file-row"
      data-path={path}
    >
      {folder ? (
        <Folder aria-hidden className="size-4 text-muted-foreground" />
      ) : (
        <FileTypeIcon path={path} />
      )}
      <span dir="ltr" className="flex min-w-0 flex-1 items-baseline gap-2">
        <span className={cn("flex min-w-0 text-fg", parts.folder.text && "max-w-3/5 shrink-0")}>
          <HighlightedText {...parts.name} className="truncate" />
          <HighlightedText {...parts.nameTail} className="shrink-0 whitespace-pre empty:hidden" />
        </span>
        {parts.folder.text ? (
          <span className="flex min-w-0 flex-1 text-xs text-muted-foreground">
            {/* An empty part has no text baseline, so it would lift the folder off the name. */}
            <HighlightedText {...parts.parents} className="truncate empty:hidden" />
            <HighlightedText {...parts.folder} className="max-w-full shrink-0 truncate" />
          </span>
        ) : null}
      </span>
      {sensitive ? (
        <Lock
          aria-label={m.files_sensitive({}, { locale })}
          className="size-3 text-muted-foreground"
        />
      ) : null}
    </CommandItem>
  );
}

function Notice({ children, testId }: { children: React.ReactNode; testId: string }) {
  return (
    <p className="px-3 py-6 text-center text-small-body text-muted-foreground" data-testid={testId}>
      {children}
    </p>
  );
}

function footerText(
  state: FilesFindState,
  line: number | undefined,
  locale: Locale
): string | null {
  const parts: string[] = [];
  if (state.kind === "results") {
    const indexed =
      state.response.indexed_files === 1
        ? m.files_indexed_value_file({ value: (1).toLocaleString(locale) }, { locale })
        : m.files_indexed_value_files(
            { value: state.response.indexed_files.toLocaleString(locale) },
            { locale }
          );
    parts.push(
      state.response.index_truncated
        ? m.files_indexed_some_files_arent_searchable_by_name({ indexed }, { locale })
        : indexed
    );
  }
  if (line !== undefined)
    parts.push(m.files_opens_at_line_value({ value: line.toLocaleString(locale) }, { locale }));
  return parts.length > 0 ? parts.join(" · ") : null;
}

/**
 * Go to file (`_uiux.md` S11): a quick-open box anchored to the explorer, ranked by the daemon.
 * `name:42` opens at line 42; a folder is revealed and expanded in the tree.
 */
export function GoToFileBox({
  root,
  recent,
  onClose,
  onOpenFile,
  onRevealFolder,
}: GoToFileBoxProps) {
  const locale = useLocale();

  const [input, setInput] = useState("");
  // Closing returns focus where it was, so explorer shortcuts keep working (no focus trap).
  // Read during the first render, before the input's autoFocus moves focus.
  const [previous] = useState(() =>
    typeof document === "undefined" ? null : document.activeElement
  );
  useEffect(
    () => () => {
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    },
    [previous]
  );
  const { query, state } = useFilesFind(root, input);
  const open = (match: Pick<FileFindMatch, "path" | "kind">) => {
    onClose();
    if (match.kind === "directory") onRevealFolder(match.path);
    else onOpenFile(match.path, query.line);
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    event.stopPropagation();
    onClose();
  };
  const footer = footerText(state, query.line, locale);

  return (
    <div className="absolute inset-0 z-30" data-testid="go-to-file">
      <div aria-hidden className="absolute inset-0" onMouseDown={onClose} />
      <Command
        label={m.files_go_to_file_2({}, { locale })}
        shouldFilter={false}
        loop
        onKeyDown={onKeyDown}
        className="absolute inset-x-0 top-2 mx-auto h-auto max-h-[calc(100%-1rem)] w-[min(36rem,calc(100%-1rem))] border border-line shadow-pop"
      >
        <CommandInput
          autoFocus
          variant="quiet"
          aria-label={m.files_go_to_file_2({}, { locale })}
          dir="ltr"
          placeholder={m.files_go_to_file({}, { locale })}
          value={input}
          onValueChange={setInput}
          data-testid="go-to-file-input"
        />
        <CommandList className="min-h-0" aria-busy={state.kind === "results" && state.refreshing}>
          {state.kind === "recent" ? (
            recent.length > 0 ? (
              <CommandGroup heading={m.files_recent({}, { locale })}>
                {recent.map(path => (
                  <PathRow
                    key={path}
                    path={path}
                    folder={false}
                    sensitive={false}
                    ranges={[]}
                    onSelect={() => open({ path, kind: "file" })}
                  />
                ))}
              </CommandGroup>
            ) : (
              <Notice testId="go-to-file-no-recent">
                {m.files_no_recently_opened_files({}, { locale })}
              </Notice>
            )
          ) : null}
          {state.kind === "loading" ? (
            <Notice testId="go-to-file-loading">{m.files_loading_files({}, { locale })}</Notice>
          ) : null}
          {state.kind === "unavailable" ? (
            <Notice testId="go-to-file-unavailable">
              {m.files_this_worktree_is_no_longer_on_disk({}, { locale })}
            </Notice>
          ) : null}
          {state.kind === "error" ? (
            <Notice testId="go-to-file-error">{state.message}</Notice>
          ) : null}
          {state.kind === "results" ? (
            <>
              <CommandEmpty data-testid="go-to-file-empty">
                {m.files_no_files_match({}, { locale })}{" "}
                <code dir="ltr" className="font-mono wrap-anywhere">
                  {query.name}
                </code>
              </CommandEmpty>
              {state.response.results.length > 0 ? (
                <CommandGroup>
                  {state.response.results.map(match => (
                    <PathRow
                      key={match.path}
                      path={match.path}
                      folder={match.kind === "directory"}
                      sensitive={match.sensitive === true}
                      ranges={byteRangesToCharRanges(match.path, match.match_ranges)}
                      onSelect={() => open(match)}
                    />
                  ))}
                </CommandGroup>
              ) : null}
            </>
          ) : null}
        </CommandList>
        {footer ? (
          <p
            className="border-t border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
            data-testid="go-to-file-footer"
          >
            {footer}
          </p>
        ) : null}
      </Command>
    </div>
  );
}
