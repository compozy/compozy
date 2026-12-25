import type { KeyboardEvent, MouseEvent, ReactNode, RefObject } from "react";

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
import {
  paletteViewHasTargets,
  type PaletteViewContent,
  type PaletteViewDefinition,
  type PaletteViewRow,
} from "../lib/palette-view-registry";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteResultCount } from "./os-palette-result-count";
import { PALETTE_VIEW_VIRTUAL_THRESHOLD } from "./os-palette-virtual-rows-constants";

export interface OsPaletteWideViewProps {
  definition: PaletteViewDefinition;
  /** `aside` goes in the second column. A narrow frame has the results only. */
  content: PaletteViewContent;
  query: string;
  selected: string;
  backLabel: string;
  /** What ⌫ does now. Absent while the field has something to delete. */
  backHint?: string;
  /** What ⏎ does on these rows, when it is not what the view does. */
  enterHint?: string;
  /** What → does at the end of the text. */
  nextHint?: string;
  /** The control at the end of the field. */
  fieldEnd?: ReactNode;
  /** The filters of the search, in the head under the field. */
  filters?: ReactNode;
  /** ⇥ goes from the field to a filter. */
  hasFilters: boolean;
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

/** The field keeps the focus: the operator goes on with the same text. */
function keepFocus(event: MouseEvent) {
  event.preventDefault();
}

function WideRow({ row, long }: { row: PaletteViewRow; long: boolean }) {
  const oneLine = row.oneLine === true || row.group === undefined;
  return (
    <CommandItem
      className={oneLine ? paletteActionRowClass : paletteResultRowClass}
      data-testid={row.testId}
      disabled={row.disabled}
      forceMount
      onMouseDown={oneLine ? keepFocus : undefined}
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
 * The results, with what the selected one says beside them. Without a result, the message takes the
 * whole width. Rows on their way keep the columns, so nothing moves when they come.
 */
function WideBody({ content }: { content: PaletteViewContent }) {
  const { aside, awaitingRows, empty, header, note, notice, rows } = content;
  const results =
    rows.length === 0 ? (
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">{empty}</div>
    ) : (
      <CommandList className={paletteFrameListClass}>
        <WideRows rows={rows} />
        {note}
      </CommandList>
    );
  if (rows.length === 0 && awaitingRows !== true) {
    return (
      <>
        {header}
        {results}
        {notice}
      </>
    );
  }
  return (
    <div className="flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col @4xl/palette:w-104 @4xl/palette:flex-none">
        {header}
        {results}
        {notice}
      </div>
      <div className="hidden min-w-0 flex-1 border-s border-line bg-canvas @4xl/palette:block">
        {aside}
      </div>
    </div>
  );
}

/**
 * A palette view with a frame of one size: nothing moves while the operator types. The head has the
 * way back, the field and its filters, and only the results scroll.
 */
export function OsPaletteWideView({
  definition,
  content,
  query,
  selected,
  backLabel,
  backHint,
  enterHint,
  nextHint,
  fieldEnd,
  filters,
  hasFilters,
  frameRef,
  inputRef,
  onInputKeyDown,
  onQueryChange,
  onSelectionChange,
  onPop,
}: OsPaletteWideViewProps) {
  const hasTargets = paletteViewHasTargets(content);
  return (
    <div ref={frameRef} className="contents">
      <Command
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
            {fieldEnd}
          </div>
          {filters}
        </div>
        <WideBody content={content} />
        <OsPaletteResultCount
          count={content.resultCount ?? null}
          truncated={content.resultsTruncated}
        />
        <OsPaletteFooter
          backHint={backHint}
          canMove={hasTargets}
          className={paletteFrameFooterClass}
          enterHint={hasTargets ? (enterHint ?? definition.enterHint) : undefined}
          hasFilters={hasFilters}
          nextHint={nextHint}
        />
      </Command>
    </div>
  );
}
