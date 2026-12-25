import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  isImeKey,
  SearchInput,
  Toggle,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type TerminalSearchOptions,
  type TerminalSearchResult,
  type TerminalViewHandle,
} from "@compozy/ui";
import { CaseSensitive, ChevronDown, ChevronUp, Regex, WholeWord, X } from "@compozy/ui/icons";
import { useEffect, useState, type RefObject } from "react";

import { findStepOf } from "@/lib/find-step";

import { useTerminalSearchResults } from "../hooks/use-terminal-search";

type HandleRef = RefObject<TerminalViewHandle | null>;

function countLabel(result: TerminalSearchResult | null, locale: Locale) {
  if (!result) return "";
  if (!result.total) return m.terminal_find_no_matches({}, { locale });
  const total = result.total.toLocaleString(locale) + (result.limited ? "+" : "");
  return result.current === null ? total : `${result.current.toLocaleString(locale)} / ${total}`;
}

export function TerminalSearch({
  handleRef,
  inputRef,
  initialQuery,
  onClose,
}: {
  handleRef: HandleRef;
  inputRef: RefObject<HTMLInputElement | null>;
  initialQuery: string;
  onClose: () => void;
}) {
  const locale = useLocale();
  const [query, setQuery] = useState(initialQuery);
  const [options, setOptions] = useState<TerminalSearchOptions>({});
  const result = useTerminalSearchResults(handleRef, inputRef);
  const invalid = Boolean(query && options.regex && result?.invalidRegex);

  useEffect(() => {
    if (!query) handleRef.current?.clearSearch();
    else handleRef.current?.findNext(query, { ...options, incremental: true });
  }, [handleRef, query, options]);

  function step(previous: boolean) {
    if (!query || invalid) return;
    if (previous) handleRef.current?.findPrevious(query, options);
    else handleRef.current?.findNext(query, options);
  }

  const label = m.terminal_find_in_terminal({}, { locale });
  const modes = [
    ["caseSensitive", CaseSensitive, m.terminal_find_match_case({}, { locale })],
    ["wholeWord", WholeWord, m.terminal_find_whole_word({}, { locale })],
    ["regex", Regex, m.terminal_find_regex({}, { locale })],
  ] as const;
  const actions = [
    [ChevronUp, m.terminal_find_previous({}, { locale }), "previous", !query || invalid],
    [ChevronDown, m.terminal_find_next({}, { locale }), "next", !query || invalid],
    [X, m.terminal_close_search({}, { locale }), "close", false],
  ] as const;

  return (
    <search
      aria-label={label}
      className="absolute inset-x-2 top-2 z-20 ms-auto flex max-w-md flex-wrap items-center gap-0.5 rounded-lg border border-line bg-popover p-1 shadow-pop"
      onKeyDown={event => {
        const delta = findStepOf(event);
        if (delta === null) return;
        event.preventDefault();
        step(delta < 0);
      }}
    >
      <SearchInput
        ref={inputRef}
        aria-label={label}
        aria-keyshortcuts="Meta+F Control+Shift+F"
        aria-invalid={invalid || undefined}
        placeholder={label}
        value={query}
        containerClassName="min-w-24 flex-1"
        onChange={setQuery}
        onKeyDown={event => {
          if (event.key !== "Enter" || isImeKey(event)) return;
          event.preventDefault();
          event.stopPropagation();
          step(event.shiftKey);
        }}
      />
      <span className="me-auto px-1 text-eyebrow text-subtle tabular-nums" role="status">
        {invalid
          ? m.terminal_find_invalid_regex({}, { locale })
          : query && countLabel(result, locale)}
      </span>
      <div className="flex items-center">
        {modes.map(([key, Icon, title]) => (
          <Tooltip key={key}>
            <TooltipTrigger
              render={
                <Toggle
                  aria-label={title}
                  size="sm"
                  pressed={options[key] ?? false}
                  onPressedChange={pressed => {
                    setOptions(current => ({ ...current, [key]: pressed }));
                    inputRef.current?.focus();
                  }}
                />
              }
            >
              <Icon aria-hidden="true" />
            </TooltipTrigger>
            <TooltipContent>{title}</TooltipContent>
          </Tooltip>
        ))}
      </div>
      <div className="flex items-center">
        {actions.map(([Icon, title, action, disabled]) => (
          <Tooltip key={title}>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-sm"
                  aria-label={title}
                  onClick={() => (action === "close" ? onClose() : step(action === "previous"))}
                  disabled={disabled}
                />
              }
            >
              <Icon aria-hidden="true" />
            </TooltipTrigger>
            <TooltipContent>{title}</TooltipContent>
          </Tooltip>
        ))}
      </div>
    </search>
  );
}
