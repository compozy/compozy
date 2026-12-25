import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";

import { Button, Pill } from "@compozy/ui";
import { ImageIcon } from "@compozy/ui/icons";

import { statusTone } from "@/lib/status-tone";
import { cn } from "@/lib/utils";

import { cmdPaletteIconRegistry } from "../lib/cmd-palette-icons";
import {
  visibleGridSections,
  visibleGridTiles,
  virtualGridRows,
  type PaletteGridTile,
} from "../lib/cmd-palette-grid";
import type { CmdPaletteViewAction, CmdPaletteViewGrid } from "../lib/cmd-palette-types";
import { OsPaletteGridSkeleton } from "./os-palette-skeletons";
import { focusActivePaletteFrame, keepEnterKey } from "./os-command-palette-focus";
import { PALETTE_VIEW_VIRTUAL_THRESHOLD } from "./os-palette-virtual-rows-constants";
import { usePaletteGridCursor } from "../hooks/use-palette-grid-cursor";
import { usePaletteGridVirtualizer } from "../hooks/use-palette-grid-virtualizer";

const GRID_VIEWPORT_CLASS =
  "max-h-72 overflow-y-auto p-3 outline-none focus-visible:shadow-focus-ring";

export function PaletteGridView({
  columns = 3,
  empty,
  filterLocally = false,
  grid,
  label,
  loading = false,
  onAction,
  onSelectionChange,
  query = "",
}: {
  columns?: number;
  empty?: { title: string; hint?: string } | null;
  filterLocally?: boolean;
  grid: CmdPaletteViewGrid;
  /** The name of the grid for a screen reader: the title of the view. */
  label: string;
  loading?: boolean;
  onAction: (action: CmdPaletteViewAction) => void;
  onSelectionChange?: (tileId: string) => void;
  query?: string;
}) {
  const locale = useLocale();
  const [failedImages, setFailedImages] = useState<ReadonlySet<string>>(() => new Set());
  const viewportRef = useRef<HTMLDivElement | null>(null);
  const tiles = visibleGridTiles(grid, query, filterLocally);
  const { gridId, selected, setSelected } = usePaletteGridCursor(query, tiles.length);
  const safeColumns = Math.max(1, Math.min(columns, 6));
  const virtualized = tiles.length > PALETTE_VIEW_VIRTUAL_THRESHOLD;
  const selectedId = tiles[selected]?.id ?? "";

  useLayoutEffect(() => {
    if (tiles.length === 0 || virtualized || selectedId === "") return;
    viewportRef.current
      ?.querySelector(`[data-testid="palette-grid-tile-${selectedId}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [selectedId, tiles.length, virtualized]);

  if (tiles.length === 0) {
    if (loading) {
      return (
        <OsPaletteGridSkeleton columns={safeColumns} label={m.shell_loading_view({}, { locale })} />
      );
    }
    return (
      <div
        className="px-3 py-8 text-center text-pretty wrap-anywhere"
        data-testid="palette-grid-empty"
      >
        <p className="text-card-title text-fg">
          {empty?.title ?? m.shell_no_items_yet({}, { locale })}
        </p>
        {empty?.hint ? (
          <p className="mt-1 text-small-body text-muted-foreground">{empty.hint}</p>
        ) : null}
      </div>
    );
  }

  const select = (index: number) => {
    setSelected(index);
    const tile = tiles[index];
    if (tile) onSelectionChange?.(tile.id);
  };
  const activate = (tile: PaletteGridTile | undefined) => {
    const action = primaryAction(tile);
    if (action) onAction(action);
  };
  const keyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    let next = selected;
    switch (event.key) {
      case "ArrowRight":
        next = Math.min(selected + 1, tiles.length - 1);
        break;
      case "ArrowLeft":
        next = Math.max(selected - 1, 0);
        break;
      case "ArrowDown":
        next = Math.min(selected + safeColumns, tiles.length - 1);
        break;
      case "ArrowUp":
        if (selected < safeColumns) {
          // ↓ came here from the field, so ↑ on the first row goes back to it.
          event.preventDefault();
          focusActivePaletteFrame(
            event.currentTarget.closest<HTMLElement>("[data-slot='command']")
          );
          return;
        }
        next = selected - safeColumns;
        break;
      case "Enter":
        activate(tiles[selected]);
        break;
      default:
        return;
    }
    event.preventDefault();
    select(next);
  };

  if (virtualized) {
    return (
      <VirtualGrid
        columns={safeColumns}
        failedImages={failedImages}
        grid={grid}
        gridId={gridId}
        label={label}
        query={query}
        filterLocally={filterLocally}
        selected={selected}
        viewportRef={viewportRef}
        onAction={onAction}
        onActivate={activate}
        onImageError={tileID => setFailedImages(current => new Set([...current, tileID]))}
        onKeyDown={keyDown}
        onSelect={index => {
          select(index);
        }}
      />
    );
  }

  const sections = visibleGridSections(grid.sections, query, filterLocally);
  return (
    <GridViewport
      activeCellId={`${gridId}-${selected}`}
      label={label}
      ref={viewportRef}
      onKeyDown={keyDown}
    >
      {sections.map(section => (
        <section key={section.key} className="mb-4 last:mb-0">
          {section.title ? (
            <h3 className="eyebrow mb-2 text-muted-foreground">{section.title}</h3>
          ) : null}
          <div
            className="grid gap-2"
            // A filter can leave a section without a tile, and a row needs a cell.
            role={section.tiles.length > 0 ? "row" : undefined}
            style={{ gridTemplateColumns: `repeat(${safeColumns}, minmax(0, 1fr))` }}
          >
            {section.tiles.map(({ tile, index }) => (
              <GridTileButton
                key={tile.id}
                failed={failedImages.has(tile.id)}
                id={`${gridId}-${index}`}
                selected={selected === index}
                tile={tile}
                onAction={onAction}
                onClick={() => {
                  select(index);
                  activate(tile);
                }}
                onImageError={() => setFailedImages(current => new Set([...current, tile.id]))}
              />
            ))}
          </div>
        </section>
      ))}
    </GridViewport>
  );
}

function VirtualGrid({
  columns,
  failedImages,
  filterLocally,
  grid,
  gridId,
  label,
  query,
  selected,
  viewportRef,
  onAction,
  onActivate,
  onImageError,
  onKeyDown,
  onSelect,
}: {
  columns: number;
  failedImages: ReadonlySet<string>;
  filterLocally: boolean;
  grid: CmdPaletteViewGrid;
  gridId: string;
  label: string;
  query: string;
  selected: number;
  viewportRef: RefObject<HTMLDivElement | null>;
  onAction: (action: CmdPaletteViewAction) => void;
  onActivate: (tile: PaletteGridTile | undefined) => void;
  onImageError: (tileID: string) => void;
  onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => void;
  onSelect: (index: number) => void;
}) {
  const tiles = visibleGridTiles(grid, query, filterLocally);
  const rows = virtualGridRows(grid.sections, columns, tiles);
  const { virtualizer, items, totalSize } = usePaletteGridVirtualizer(rows, viewportRef);
  const selectedRow = rows.findIndex(row => row.tiles.some(entry => entry.index === selected));
  useLayoutEffect(() => {
    if (selectedRow >= 0) virtualizer.scrollToIndex(selectedRow, { align: "auto" });
  }, [selectedRow, virtualizer]);
  return (
    <GridViewport
      // Only a mounted cell has an id to point at: a scroll can unmount the selected one.
      activeCellId={
        items.some(item => item.index === selectedRow) ? `${gridId}-${selected}` : undefined
      }
      label={label}
      ref={viewportRef}
      virtualized
      onKeyDown={onKeyDown}
    >
      <div className="relative w-full" style={{ height: totalSize }}>
        {items.map(item => {
          const row = rows[item.index];
          if (!row) return null;
          return (
            <section
              key={row.key}
              ref={virtualizer.measureElement}
              className="absolute top-0 left-0 w-full pb-2"
              data-index={item.index}
              data-row-key={row.key}
              style={{ transform: `translateY(${item.start}px)` }}
            >
              {row.title ? (
                <h3 className="eyebrow mb-2 text-muted-foreground">{row.title}</h3>
              ) : null}
              <div
                className="grid gap-2"
                role="row"
                style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}
              >
                {row.tiles.map(({ tile, index }) => (
                  <GridTileButton
                    key={tile.id}
                    failed={failedImages.has(tile.id)}
                    id={`${gridId}-${index}`}
                    selected={selected === index}
                    tile={tile}
                    onAction={onAction}
                    onClick={() => {
                      onSelect(index);
                      onActivate(tile);
                    }}
                    onImageError={() => onImageError(tile.id)}
                  />
                ))}
              </div>
            </section>
          );
        })}
      </div>
    </GridViewport>
  );
}

function GridViewport({
  activeCellId,
  children,
  label,
  ref,
  virtualized = false,
  onKeyDown,
}: {
  /** The selected cell. The grid keeps the focus, so this is how a reader says the tile. */
  activeCellId: string | undefined;
  children: React.ReactNode;
  label: string;
  ref: RefObject<HTMLDivElement | null>;
  virtualized?: boolean;
  onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => void;
}) {
  return (
    <div
      ref={ref}
      aria-activedescendant={activeCellId}
      aria-label={label}
      className={GRID_VIEWPORT_CLASS}
      data-testid="palette-grid-view"
      {...(virtualized ? { "data-virtualized": "true" } : {})}
      role="grid"
      tabIndex={0}
      onKeyDown={onKeyDown}
    >
      {children}
    </div>
  );
}

function GridTileButton({
  failed,
  id,
  onAction,
  selected,
  tile,
  onClick,
  onImageError,
}: {
  failed: boolean;
  id: string;
  onAction: (action: CmdPaletteViewAction) => void;
  selected: boolean;
  tile: PaletteGridTile;
  onClick: () => void;
  onImageError: () => void;
}) {
  const extras = secondaryActions(tile);
  return (
    <div
      aria-selected={selected}
      className={cn(
        "min-w-0 rounded-lg p-2",
        selected ? "bg-selected shadow-focus-inset" : "bg-card shadow-card hover:bg-hover"
      )}
      data-action-count={tile.actions?.length ?? 0}
      data-testid={`palette-grid-tile-${tile.id}`}
      id={id}
      role="gridcell"
    >
      <button
        type="button"
        className="w-full text-start outline-none"
        tabIndex={-1}
        onClick={onClick}
      >
        <TileImage failed={failed} tile={tile} onError={onImageError} />
        <div className="mt-2 flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-card-title text-fg">{tile.title}</span>
          {tile.badge ? (
            <Pill form="plain" size="xs" tone={statusTone(tile.badge.tone)}>
              <Pill.Dot />
              {tile.badge.label}
            </Pill>
          ) : null}
        </div>
      </button>
      {extras.length > 0 ? (
        <div className="mt-2 flex flex-wrap gap-1">
          {extras.map(action => (
            <Button
              key={action.title}
              type="button"
              size="xs"
              variant="secondary"
              onClick={() => onAction(action)}
              // The grid opens the selected tile with ⏎.
              onKeyDown={keepEnterKey}
            >
              {action.title}
            </Button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function primaryAction(tile: PaletteGridTile | undefined): CmdPaletteViewAction | undefined {
  return tile?.actions?.find(action => action.primary) ?? tile?.actions?.[0];
}

function secondaryActions(tile: PaletteGridTile): readonly CmdPaletteViewAction[] {
  const actions = tile.actions ?? [];
  const primary = primaryAction(tile);
  return actions.filter(action => action !== primary);
}

function TileImage({
  failed,
  tile,
  onError,
}: {
  failed: boolean;
  tile: PaletteGridTile;
  onError: () => void;
}) {
  if (!failed && tile.image.url) {
    return (
      <img
        alt=""
        className="aspect-video w-full rounded-md bg-sunken object-cover"
        src={tile.image.url}
        onError={onError}
      />
    );
  }
  const token = tile.image.token;
  const TokenIcon = token ? cmdPaletteIconRegistry[token] : undefined;
  return (
    <div className="grid aspect-video w-full place-items-center rounded-md bg-sunken text-subtle">
      {tile.image.emoji && !failed ? (
        <span aria-hidden="true" className="text-heading">
          {tile.image.emoji}
        </span>
      ) : TokenIcon && !failed ? (
        <TokenIcon aria-hidden="true" className="size-5" data-icon-token={token} />
      ) : (
        <ImageIcon aria-hidden="true" className="size-5" />
      )}
    </div>
  );
}
