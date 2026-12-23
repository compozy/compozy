/** The connections of a graph as text: the keyboard route to the canvas, and its alternative. */
import { cn, Eyebrow } from "@compozy/ui";
import type { ComponentProps, ReactNode } from "react";

export function GraphLinkList({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-1">
      <Eyebrow>{title}</Eyebrow>
      {children}
    </section>
  );
}

/** One connection. The caller owns the columns. */
export function GraphLinkRow({
  selected,
  className,
  ...props
}: ComponentProps<"button"> & { selected: boolean }) {
  return (
    <button
      type="button"
      aria-pressed={selected}
      className={cn(
        "min-w-0 rounded-xs text-left outline-none hover:bg-canvas-soft focus-visible:shadow-focus-ring aria-pressed:bg-surface-2",
        className
      )}
      {...props}
    />
  );
}

/** One end of a connection: its face and its name. */
export function GraphLinkEnd({
  face,
  name,
  wrap = false,
}: {
  face: ReactNode;
  name: string;
  wrap?: boolean;
}) {
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      {face}
      <span className={wrap ? "min-w-0 wrap-anywhere" : "truncate"} title={name}>
        {name}
      </span>
    </span>
  );
}
