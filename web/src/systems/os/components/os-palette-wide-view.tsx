import type { KeyboardEvent, ReactNode, RefObject } from "react";

import {
  Button,
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Icon,
} from "@compozy/ui";
import { ArrowLeft } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import {
  paletteActionRowClass,
  paletteFieldClass,
  paletteFrameFooterClass,
  paletteFrameListClass,
  paletteResultGroupClass,
  paletteResultRowClass,
} from "../lib/palette-view-inset";
import type {
  PaletteViewContent,
  PaletteViewDefinition,
  PaletteViewRow,
} from "../lib/palette-view-registry";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteResultCount } from "./os-palette-result-count";
import { PALETTE_VIEW_VIRTUAL_THRESHOLD } from "./os-palette-virtual-rows-constants";

export interface OsPaletteWideViewProps {
  definition: PaletteViewDefinition;
  content: PaletteViewContent;
  query: string;
  selected: string;
  loading: boolean;
  backLabel: string;
  frameRef: RefObject<HTMLDivElement | null>;
  inputRef: RefObject<HTMLInputElement | null>;
  onInputKeyDown: (event: KeyboardEvent<HTMLInputElement>) => void;
  onQueryChange: (query: string) => void;
  onSelectionChange: (value: string) => void;
  onPop: () => void;
}

interface RowGroup {
  readonly heading: string | undefined;
  readonly rows: PaletteViewRow[];
}

/** Neighbours with one heading make one group. */
function groupRows(rows: readonly PaletteViewRow[]): RowGroup[] {
  const groups: RowGroup[] = [];
  for (const row of rows) {
    const last = groups.at(-1);
    if (last !== undefined && last.heading === row.group) last.rows.push(row);
    else groups.push({ heading: row.group, rows: [row] });
  }
  return groups;
}

/** A long list paints only the rows near the ones on screen. */
const LONG_LIST_ROW_STYLE = { contentVisibility: "auto", containIntrinsicSize: "0 60px" } as const;

function WideRow({ row, long }: { row: PaletteViewRow; long: boolean }) {
  return (
    <CommandItem
      className={row.group === undefined ? paletteActionRowClass : paletteResultRowClass}
      data-testid={row.testId}
      disabled={row.disabled}
      forceMount
      onSelect={row.onSelect}
      style={long ? LONG_LIST_ROW_STYLE : undefined}
      value={row.value}
    >
      {row.node}
    </CommandItem>
  );
}

function WideRows({ rows }: { rows: readonly PaletteViewRow[] }): ReactNode {
  const long = rows.length > PALETTE_VIEW_VIRTUAL_THRESHOLD;
  return groupRows(rows).map(group => {
    const items = group.rows.map(row => <WideRow key={row.value} long={long} row={row} />);
    return group.heading === undefined ? (
      items
    ) : (
      <CommandGroup className={paletteResultGroupClass} heading={group.heading} key={group.heading}>
        {items}
      </CommandGroup>
    );
  });
}

/**
 * A palette view with a frame of one size: nothing moves while the operator types. The head has the
 * way back and the field, and only the results scroll.
 */
export function OsPaletteWideView({
  definition,
  content,
  query,
  selected,
  loading,
  backLabel,
  frameRef,
  inputRef,
  onInputKeyDown,
  onQueryChange,
  onSelectionChange,
  onPop,
}: OsPaletteWideViewProps) {
  return (
    <div ref={frameRef} className="contents">
      <Command
        aria-busy={loading}
        className="@container/palette h-[min(var(--height-modal-md),82dvh)] min-w-0 p-0"
        data-palette-kind={content.kind ?? "list"}
        data-palette-view={definition.id}
        data-testid="os-command-palette"
        shouldFilter={false}
        value={selected}
        onValueChange={onSelectionChange}
      >
        <div className="shrink-0 border-b border-line">
          <div className="flex h-16 items-center gap-1 ps-3 pe-4">
            <Button
              aria-label={backLabel}
              data-testid="os-palette-back"
              onClick={onPop}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <Icon as={ArrowLeft} />
            </Button>
            <div className={cn("min-w-0 flex-1", paletteFieldClass)}>
              <CommandInput
                autoFocus
                onKeyDown={onInputKeyDown}
                onValueChange={onQueryChange}
                placeholder={definition.placeholder}
                ref={inputRef}
                value={query}
                variant="quiet"
              />
            </div>
          </div>
        </div>
        {content.header}
        {content.rows.length === 0 ? (
          <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">{content.empty}</div>
        ) : (
          <CommandList className={paletteFrameListClass}>
            <WideRows rows={content.rows} />
            {content.note}
          </CommandList>
        )}
        {content.notice}
        <OsPaletteResultCount count={content.resultCount ?? null} />
        <OsPaletteFooter
          backHint={query === "" ? content.backHint : undefined}
          className={paletteFrameFooterClass}
          enterHint={definition.enterHint}
          hasFilters={content.header !== null}
        />
      </Command>
    </div>
  );
}
