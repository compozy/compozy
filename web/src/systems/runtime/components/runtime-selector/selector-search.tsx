import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Plus, RefreshCw, Search, X } from "@compozy/ui/icons";
import type { ComponentProps, KeyboardEventHandler, ReactNode, RefObject } from "react";

import { cn } from "@compozy/ui";

interface SelectorSearchProps {
  exactEntry: boolean;
  allowCustomProvider: boolean;
  searchRef: RefObject<HTMLInputElement | null>;
  exactInputId: string;
  listId: string;
  activeDescendant: string | undefined;
  query: string;
  onQueryChange: (query: string) => void;
  onKeyDown: KeyboardEventHandler<HTMLInputElement>;
  onCancelExactEntry: () => void;
  onRefreshCatalog?: () => void;
  refreshing: boolean;
  /** Model list issues mark, placed before the trailing refresh/return control. */
  catalogIssues?: ReactNode;
}

export function SelectorSearch({
  exactEntry,
  allowCustomProvider,
  searchRef,
  exactInputId,
  listId,
  activeDescendant,
  query,
  onQueryChange,
  onKeyDown,
  onCancelExactEntry,
  onRefreshCatalog,
  refreshing,
  catalogIssues,
}: SelectorSearchProps) {
  const locale = useLocale();

  const fieldProps: ComponentProps<"input"> = exactEntry
    ? {
        id: exactInputId,
        placeholder: allowCustomProvider ? "provider/model" : "composer-2.5",
      }
    : {
        role: "combobox",
        "aria-label": m.web_core_search_models_and_providers({}, { locale }),
        "aria-expanded": true,
        "aria-controls": listId,
        "aria-autocomplete": "list",
        "aria-activedescendant": activeDescendant,
        "aria-keyshortcuts": "Alt+F",
        placeholder: m.web_core_search_models_providers({}, { locale }),
      };

  return (
    <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line-soft px-3">
      {exactEntry ? (
        <>
          <Plus aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <label htmlFor={exactInputId} className="shrink-0 text-badge font-medium text-fg">
            {allowCustomProvider
              ? m.web_core_use_this_exact_provider_name({}, { locale })
              : m.web_core_use_this_exact_model_name({}, { locale })}
          </label>
        </>
      ) : (
        <Search aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      )}
      <input
        ref={searchRef}
        {...fieldProps}
        type="text"
        value={query}
        onChange={event => onQueryChange(event.target.value)}
        onKeyDown={onKeyDown}
        autoComplete="off"
        spellCheck={false}
        data-testid="runtime-selector-search"
        className="min-w-0 flex-1 bg-transparent text-small-body text-fg outline-none placeholder:text-subtle"
      />
      {catalogIssues}
      {exactEntry ? (
        <button
          type="button"
          aria-label={m.web_core_return_to_model_search({}, { locale })}
          onClick={onCancelExactEntry}
          className="grid size-6 shrink-0 place-items-center rounded-sm text-subtle outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:bg-surface-2 focus-visible:shadow-focus-ring"
        >
          <X aria-hidden="true" className="size-3.5" />
        </button>
      ) : onRefreshCatalog ? (
        <button
          type="button"
          aria-label={m.web_core_refresh_model_catalog({}, { locale })}
          title={m.web_core_refresh_catalog({}, { locale })}
          data-testid="runtime-selector-refresh"
          disabled={refreshing}
          onClick={() => onRefreshCatalog()}
          className="grid size-6 shrink-0 place-items-center rounded-sm text-subtle outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:bg-surface-2 focus-visible:shadow-focus-ring disabled:cursor-not-allowed"
        >
          <RefreshCw
            aria-hidden="true"
            className={cn("size-3.5", refreshing && "app-motion-safe:animate-spin")}
          />
        </button>
      ) : null}
    </div>
  );
}
