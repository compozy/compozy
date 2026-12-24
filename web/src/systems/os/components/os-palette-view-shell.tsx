import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import { Command, CommandInput, CommandItem, CommandList } from "@compozy/ui";

import { cn } from "@/lib/utils";

import { useOsPaletteViewFrame } from "../hooks/use-os-palette-view-frame";
import {
  paletteHeadClass,
  paletteInputRailClass,
  paletteItemClass,
  paletteViewListClass,
} from "../lib/palette-view-inset";
import type { PaletteViewContent, PaletteViewDefinition } from "../lib/palette-view-registry";
import type { PaletteBreadcrumb } from "../lib/palette-view-stack";
import { OsPaletteBreadcrumb } from "./os-palette-breadcrumb";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteVirtualRows } from "./os-palette-virtual-rows";
import { PALETTE_VIEW_VIRTUAL_THRESHOLD } from "./os-palette-virtual-rows-constants";
import { OsPaletteWideView } from "./os-palette-wide-view";

export interface OsPaletteViewShellProps {
  definition: PaletteViewDefinition;
  breadcrumb: PaletteBreadcrumb;
  content: PaletteViewContent;
  query: string;
  onQueryChange: (query: string) => void;
  /** Leaves this level for the one below it. */
  onPop: () => void;
  loading?: boolean;
}

/**
 * Everything a palette view does not have to build: the query field, the
 * keyboard contract, the selection, the empty state and the footer.
 *
 * Each level mounts its own `Command` root, which is what keeps results from
 * bleeding across levels (Business Rule 32) — the root palette's entries are
 * not filtered out of this list, they were never registered in it. Filtering
 * happens in the view instead of in cmdk, so what the operator sees is exactly
 * what the selection logic below reasons about.
 */
export function OsPaletteViewShell({
  definition,
  breadcrumb,
  content,
  query,
  onQueryChange,
  onPop,
  loading = false,
}: OsPaletteViewShellProps) {
  const locale = useLocale();
  const { frameRef, inputRef, selected, setSelected } = useOsPaletteViewFrame(content, query);

  const onInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Backspace" || query !== "") return;
    event.preventDefault();
    if (content.onEmptyQueryBackspace()) return;
    onPop();
  };
  const onSelectionChange = (value: string) => {
    setSelected(value);
    content.onSelectionChange?.(value);
  };
  const listClass = cn(paletteViewListClass, content.aside && "@max-lg/palette:max-h-[28dvh]");
  const list =
    content.rows.length > PALETTE_VIEW_VIRTUAL_THRESHOLD ? (
      <OsPaletteVirtualRows className={listClass} note={content.note} rows={content.rows} />
    ) : (
      <CommandList className={listClass}>
        {content.rows.length === 0
          ? content.empty
          : content.rows.map(row => (
              <CommandItem
                key={row.value}
                value={row.value}
                forceMount
                data-testid={row.testId}
                disabled={row.disabled}
                onSelect={row.onSelect}
                className={paletteItemClass(row.twoLine)}
              >
                {row.node}
              </CommandItem>
            ))}
        {content.note}
      </CommandList>
    );

  if (definition.wide) {
    return (
      <OsPaletteWideView
        backLabel={
          breadcrumb.visible.length > 1
            ? m.shell_back({}, { locale })
            : m.shell_back_to_commands({}, { locale })
        }
        content={content}
        definition={definition}
        frameRef={frameRef}
        inputRef={inputRef}
        loading={loading}
        query={query}
        selected={selected}
        onInputKeyDown={onInputKeyDown}
        onPop={onPop}
        onQueryChange={onQueryChange}
        onSelectionChange={onSelectionChange}
      />
    );
  }

  return (
    <div ref={frameRef} className="contents">
      <Command
        aria-busy={loading}
        data-testid="os-command-palette"
        data-palette-view={definition.id}
        data-palette-kind={content.kind ?? "list"}
        {...(loading ? { "data-palette-loading": "true" } : {})}
        shouldFilter={false}
        value={selected}
        onValueChange={onSelectionChange}
        className={cn("@container/palette h-auto min-w-0", paletteInputRailClass)}
      >
        <div className={paletteHeadClass}>
          <OsPaletteBreadcrumb breadcrumb={breadcrumb} />
          <CommandInput
            variant="quiet"
            ref={inputRef}
            autoFocus
            value={query}
            onValueChange={onQueryChange}
            onKeyDown={onInputKeyDown}
            placeholder={definition.placeholder}
          />
        </div>
        {content.header}
        {content.body === undefined ? (
          <div
            className={cn(
              "flex min-h-0",
              content.aside &&
                "flex-col divide-y divide-line @lg/palette:flex-row @lg/palette:divide-x @lg/palette:divide-y-0"
            )}
          >
            <div className={cn("min-w-0 flex-auto", content.aside && "@lg/palette:flex-1")}>
              {list}
            </div>
            {content.aside ? (
              <div className="min-w-0 max-h-[32dvh] overflow-y-auto overscroll-contain @lg/palette:max-h-[46dvh] @lg/palette:w-64 @lg/palette:shrink-0">
                {content.aside}
              </div>
            ) : null}
          </div>
        ) : (
          <div
            className={cn(paletteViewListClass, "overflow-auto wrap-anywhere")}
            data-palette-view-body
          >
            {content.body}
          </div>
        )}
        <OsPaletteFooter
          enterHint={definition.enterHint}
          backHint={content.backHint}
          hasFilters={content.header !== null}
        />
      </Command>
    </div>
  );
}
