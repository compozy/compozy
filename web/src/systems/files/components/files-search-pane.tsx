import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import {
  Button,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  Toggle,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { CaseSensitive, ListFilter, Regex, Search, WholeWord } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import type { FileSearchFile, FileSearchMatch, FilesRootRef } from "../adapters/files-api";
import { useFilesSearch } from "../hooks/use-files-search";
import { useFilesSearchInput } from "../hooks/use-files-search-input";
import { useFilesSearchPrefs, type FilesSearchOptions } from "../hooks/use-files-search-prefs";
import type { ViewerFindSeed } from "../lib/file-viewer-target";
import { firstMatchedText } from "../lib/search-excerpt";
import { splitGlobs } from "../lib/search-globs";
import { FilesSearchResults } from "./files-search-results";
import { FilesSearchStatus } from "./files-search-status";

export interface FilesSearchPaneProps {
  root: FilesRootRef;
  /** Bumps when Cmd/Ctrl+Shift+F asks for the query field. */
  focusToken: number;
  onOpenMatch: (path: string, line: number, find: ViewerFindSeed) => void;
}

function OptionToggle({
  label,
  pressed,
  onPressedChange,
  children,
}: {
  label: string;
  pressed: boolean;
  onPressedChange: (next: boolean) => void;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Toggle
            size="sm"
            aria-label={label}
            pressed={pressed}
            onPressedChange={onPressedChange}
            className="h-6 min-w-6 rounded-xxs px-1"
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function findSeed(options: FilesSearchOptions, pattern: string, match: FileSearchMatch) {
  // Find in file is literal; a regex search seeds it with the text the regex matched.
  if (!options.regex) return { query: pattern, matchCase: options.caseSensitive };
  return { query: firstMatchedText(match) || pattern, matchCase: true };
}

/**
 * The explorer's Search pane (`_uiux.md` S12): query with Match case / Whole word / Regex,
 * optional include and exclude globs, a summary, and grouped results. Options and the last
 * ten queries persist per root.
 */
export function FilesSearchPane({ root, focusToken, onOpenMatch }: FilesSearchPaneProps) {
  const locale = useLocale();

  const prefs = useFilesSearchPrefs(root);
  const { options, setOptions } = prefs;
  const search = useFilesSearch(root, options);
  const { inputRef, onChange, onKeyDown } = useFilesSearchInput(focusToken, search, prefs);
  const openMatch = (file: FileSearchFile, match: FileSearchMatch) => {
    const pattern = search.submitted?.pattern ?? search.draft;
    prefs.recordQuery(pattern);
    onOpenMatch(file.path, match.line, findSeed(options, pattern, match));
  };
  const errorId = useId();
  const filtered = splitGlobs(options.include).length > 0 || splitGlobs(options.exclude).length > 0;
  const invalid = search.state.kind === "invalid";

  return (
    <div
      className="@container/search flex min-h-0 min-w-0 flex-1 flex-col"
      data-testid="files-search"
    >
      <div className="flex shrink-0 flex-col gap-1.5 border-b border-line-soft px-2 py-1.25">
        <div className="flex flex-wrap items-center gap-1">
          <InputGroup className="h-control-compact flex-1 @max-[14rem]/search:basis-full">
            <InputGroupAddon>
              <Search aria-hidden className="size-3 text-subtle" />
            </InputGroupAddon>
            <InputGroupInput
              ref={inputRef}
              dir={options.regex ? "ltr" : "auto"}
              aria-label={m.files_search({}, { locale })}
              placeholder={m.files_search({}, { locale })}
              value={search.draft}
              aria-invalid={invalid || undefined}
              aria-describedby={invalid ? errorId : undefined}
              onChange={onChange}
              onKeyDown={onKeyDown}
              data-testid="files-search-input"
            />
          </InputGroup>
          <div className="ms-auto flex items-center gap-0.5">
            <OptionToggle
              label={m.files_match_case({}, { locale })}
              pressed={options.caseSensitive}
              onPressedChange={caseSensitive => setOptions({ caseSensitive })}
            >
              <CaseSensitive aria-hidden className="size-3.5" />
            </OptionToggle>
            <OptionToggle
              label={m.files_match_whole_word({}, { locale })}
              pressed={options.wholeWord}
              onPressedChange={wholeWord => setOptions({ wholeWord })}
            >
              <WholeWord aria-hidden className="size-3.5" />
            </OptionToggle>
            <OptionToggle
              label={m.files_use_regular_expression({}, { locale })}
              pressed={options.regex}
              onPressedChange={regex => setOptions({ regex })}
            >
              <Regex aria-hidden className="size-3.5" />
            </OptionToggle>
          </div>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-sm"
                  aria-label={m.files_toggle_search_details({}, { locale })}
                  aria-description={
                    filtered ? m.files_file_filters_active({}, { locale }) : undefined
                  }
                  aria-expanded={options.showGlobs}
                  className={cn("relative", options.showGlobs && "bg-selected text-fg")}
                  onClick={() => setOptions({ showGlobs: !options.showGlobs })}
                  data-testid="files-search-details"
                />
              }
            >
              <ListFilter aria-hidden className="size-3.5" />
              {filtered ? (
                <span
                  aria-hidden
                  className="absolute top-0.5 end-0.5 size-1.5 rounded-full bg-brand"
                />
              ) : null}
            </TooltipTrigger>
            <TooltipContent>
              {filtered
                ? m.files_file_filters_active({}, { locale })
                : m.files_include_or_exclude_files({}, { locale })}
            </TooltipContent>
          </Tooltip>
        </div>
        {search.state.kind === "invalid" ? (
          <p
            dir="auto"
            id={errorId}
            role="alert"
            className="text-xs break-words text-destructive"
            data-testid="files-search-error"
          >
            {search.state.message}
          </p>
        ) : null}
        {options.showGlobs ? (
          <div className="flex flex-col gap-1.5">
            <InputGroup className="h-control-compact">
              <InputGroupAddon className="w-14 shrink-0 justify-start text-xs">
                {m.files_include({}, { locale })}
              </InputGroupAddon>
              <InputGroupInput
                dir="ltr"
                aria-label={m.files_files_to_include({}, { locale })}
                placeholder="src/**"
                value={options.include}
                onChange={event => setOptions({ include: event.target.value })}
                className="font-mono text-xs"
                data-testid="files-search-include"
              />
            </InputGroup>
            <InputGroup className="h-control-compact">
              <InputGroupAddon className="w-14 shrink-0 justify-start text-xs">
                {m.files_exclude({}, { locale })}
              </InputGroupAddon>
              <InputGroupInput
                dir="ltr"
                aria-label={m.files_files_to_exclude({}, { locale })}
                placeholder="*.test.ts"
                value={options.exclude}
                onChange={event => setOptions({ exclude: event.target.value })}
                className="font-mono text-xs"
                data-testid="files-search-exclude"
              />
            </InputGroup>
          </div>
        ) : null}
      </div>
      <FilesSearchStatus state={search.state} draft={search.draft} options={options} />
      {search.state.kind === "results" && search.state.response.files.length > 0 ? (
        <FilesSearchResults
          key={JSON.stringify(search.submitted)}
          files={search.state.response.files}
          dimmed={search.state.searching}
          onOpenMatch={openMatch}
        />
      ) : null}
    </div>
  );
}
