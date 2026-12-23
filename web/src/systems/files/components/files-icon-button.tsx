import type { ComponentProps, ReactNode } from "react";

import { Button, Kbd, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { cn } from "@/lib/utils";

export interface FilesIconButtonProps extends Omit<
  ComponentProps<typeof Button>,
  "aria-label" | "aria-pressed" | "children" | "kbd" | "size" | "variant"
> {
  /** The accessible name and the tooltip text. */
  label: string;
  /** The chord that runs the same action, shown in the tooltip. */
  shortcut?: string;
  /** A toggle that is on, or a menu whose options change the view. Leave it out on an action. */
  active?: boolean;
  /** One glyph without a size class: the button sets its size. */
  children: ReactNode;
}

/**
 * The one icon button of the Files bands: the same box, glyph and tooltip in each band. The active
 * state is the glyph in brand ink without a plate, so it never reads as hover.
 *
 * It also works as the `render` element of a menu trigger. A button that opens a menu or a section
 * says so with `aria-expanded`, thus only a plain toggle gets `aria-pressed`.
 */
export function FilesIconButton({
  label,
  shortcut,
  active,
  className,
  children,
  ...props
}: FilesIconButtonProps) {
  const toggles = props["aria-expanded"] === undefined && props["aria-haspopup"] === undefined;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            {...props}
            variant="quiet"
            size="icon-xs"
            aria-label={label}
            aria-pressed={toggles ? active : undefined}
            className={cn(
              "[&_svg:not([class*='size-'])]:size-3.5",
              // An open section is an active toggle, so it has no plate. An open menu keeps it.
              "[&:not([aria-haspopup])]:aria-expanded:bg-transparent",
              active && "text-brand-strong hover:text-brand-strong aria-expanded:text-brand-strong",
              className
            )}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} {shortcut ? <Kbd>{shortcut}</Kbd> : null}
      </TooltipContent>
    </Tooltip>
  );
}
