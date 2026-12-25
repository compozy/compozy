"use client";

import type { ComponentProps, ComponentType, ReactNode } from "react";

import { cn } from "../../lib/utils";
import type { VirtualListController } from "./hooks/use-virtual-list";

export interface VirtualListProps<T> extends Omit<
  ComponentProps<"div">,
  "children" | "onScroll" | "ref"
> {
  /** The controller from `useVirtualList`, which also owns `scrollToKey` and `scrollToEnd`. */
  list: VirtualListController<T>;
  renderItem: (item: T, index: number) => ReactNode;
  /** Use a native list or a component that renders an ordered list. Each row becomes an li. */
  listElement?: "ol" | "ul" | ComponentType<ComponentProps<"ol">>;
  /** Content above the first row inside the scroller, such as a "Load older" button. */
  header?: ReactNode;
}

/**
 * A windowed vertical list: only the rows near the viewport mount, and each row is measured.
 * Pair it with `useVirtualList`, which keeps the view anchored when rows are prepended, follows
 * the end when rows are appended there, and jumps to a row by key.
 */
export function VirtualList<T>({
  list,
  renderItem,
  listElement,
  "aria-label": label,
  header,
  className,
  ...props
}: VirtualListProps<T>) {
  const { virtualizer, items, getKey, scrollRef, handleScroll, totalSize, virtualItems } = list;
  const Container = listElement ?? "div";
  const Row = listElement ? "li" : "div";
  // The controller reads the rows on every render: the virtualizer instance is stable, so a
  // compiled reader of it would keep its first, unmeasured output.
  return (
    <div
      className={cn("min-h-0 overflow-y-auto", className)}
      data-slot="virtual-list"
      aria-label={listElement ? undefined : label}
      onScroll={handleScroll}
      ref={scrollRef}
      {...props}
    >
      {header}
      <Container
        className="relative w-full"
        style={{ height: totalSize }}
        aria-label={listElement ? label : undefined}
      >
        {virtualItems.map(row => {
          const item = items[row.index];
          if (item === undefined) return null;
          return (
            <Row
              className="absolute top-0 left-0 w-full"
              data-index={row.index}
              data-slot="virtual-list-row"
              key={getKey(item)}
              ref={virtualizer.measureElement}
              style={{ transform: `translateY(${row.start}px)` }}
            >
              {renderItem(item, row.index)}
            </Row>
          );
        })}
      </Container>
    </div>
  );
}
