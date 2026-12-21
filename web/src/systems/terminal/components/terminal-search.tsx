import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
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
import { useEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";

type HandleRef = RefObject<TerminalViewHandle | null>;

function isFindKey(event: KeyboardEvent) {
  return (
    !event.altKey &&
    event.key.toLowerCase() === "f" &&
    ((event.metaKey && !event.ctrlKey && !event.shiftKey) ||
      (event.ctrlKey && event.shiftKey && !event.metaKey))
  );
}

export function useTerminalSearch(handleRef: HandleRef) {
  const [initialQuery, setInitialQuery] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  function open() {
    if (inputRef.current) {
      inputRef.current.focus();
      inputRef.current.select();
      return;
    }
    const selected = handleRef.current?.getSelection() ?? "";
    setInitialQuery(/[\r\n]/.test(selected) ? "" : selected);
  }
  function close() {
    setInitialQuery(null);
    handleRef.current?.focus();
  }
  function onKeyDownCapture(event: KeyboardEvent) {
    if (event.nativeEvent.isComposing) return;
    if (isFindKey(event)) {
      event.preventDefault();
      event.stopPropagation();
      open();
    } else if (event.key === "Escape" && initialQuery !== null) {
      event.preventDefault();
      event.stopPropagation();
      close();
    }
  }
  return {
    open,
    onKeyDownCapture,
    active: initialQuery !== null,
    bar:
      initialQuery === null ? null : (
        <TerminalSearch
          handleRef={handleRef}
          inputRef={inputRef}
          initialQuery={initialQuery}
          onClose={close}
        />
      ),
  };
}

function validRegex(query: string) {
  try {
    RegExp(query);
    return true;
  } catch {
    return false;
  }
}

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
  const [result, setResult] = useState<TerminalSearchResult | null>(null);
  const invalid = options.regex && !validRegex(query);

  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
    const handle = handleRef.current;
    const unsubscribe = handle?.onSearchResults(setResult);
    return () => {
      unsubscribe?.();
      handle?.clearSearch();
    };
  }, [handleRef, inputRef]);

  useEffect(() => {
    if (!query || invalid) handleRef.current?.clearSearch();
    else handleRef.current?.findNext(query, { ...options, incremental: true });
  }, [handleRef, query, options, invalid]);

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
    [ChevronUp, m.terminal_find_previous({}, { locale }), () => step(true), !query || invalid],
    [ChevronDown, m.terminal_find_next({}, { locale }), () => step(false), !query || invalid],
    [X, m.terminal_close_search({}, { locale }), onClose, false],
  ] as const;

  return (
    <search
      aria-label={label}
      className="absolute inset-x-2 top-2 z-20 ms-auto flex max-w-md flex-wrap items-center gap-0.5 rounded-lg border border-line bg-popover p-1 shadow-pop"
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
          if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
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
        {actions.map(([Icon, title, click, disabled]) => (
          <Tooltip key={title}>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-sm"
                  aria-label={title}
                  onClick={click}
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
