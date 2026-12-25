"use client";

import type * as React from "react";

import { cn } from "../../lib/utils";
import { Button } from "../button";

export interface TopbarActionProps extends Omit<
  React.ComponentProps<typeof Button>,
  "kbd" | "size" | "title"
> {
  /** The glyph that stands for the action in a narrow window. */
  icon: React.ReactNode;
  /** The visible label, the accessible name, and the hint that a pointer gets on hover. */
  label: string;
  /** What follows the label, for example a menu chevron. It folds with the label. */
  children?: React.ReactNode;
}

/**
 * A labelled action for the `actions` slot of `useTopbarSlot`. In a narrow window it folds to its
 * icon, so the page name keeps its width. Use it when the labels take the width that the name needs,
 * and give each action an icon that is clear alone.
 */
function TopbarAction({ icon, label, children, className, ...props }: TopbarActionProps) {
  return (
    <Button
      className={cn("@max-md/topbar:size-button-icon-sm @max-md/topbar:px-0", className)}
      size="sm"
      title={label}
      {...props}
    >
      {icon}
      <span data-slot="topbar-action-label" className="@max-md/topbar:sr-only">
        {label}
      </span>
      {children == null ? null : (
        <span className="inline-flex items-center @max-md/topbar:hidden">{children}</span>
      )}
    </Button>
  );
}

export { TopbarAction };
