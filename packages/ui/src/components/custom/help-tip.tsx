"use client";

import * as React from "react";

import { CircleHelp } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";

export interface HelpTipProps extends Omit<React.ComponentProps<"button">, "children"> {
  /**
   * Accessible name for the icon-only trigger, e.g. `About category path`.
   * Required — an unnamed icon button is invisible to assistive tech.
   */
  label: string;
  /**
   * Explanatory prose only. Anything the runtime will *do* with the current
   * value, any error, and any warning stays visible in the form — a person must
   * never have to hover to learn what will happen when they save.
   */
  children: React.ReactNode;
  side?: React.ComponentProps<typeof TooltipContent>["side"];
}

/**
 * The `(?)` beside a label: explanatory prose on demand instead of a permanent
 * description line under every field.
 *
 * Deliberately a real `<button>` rather than `aria-describedby` on the control:
 * `TooltipContent` mounts conditionally, so a static `aria-describedby` would
 * point at an id that does not exist while the tip is closed; the control's
 * describedby slot is already owned by its error; and a described string is not
 * in the tab order, so removing the visible line would strand keyboard users.
 *
 * Click *opens* in addition to hover and focus — without it the prose is
 * unreachable on touch, and the shell owes a complete mobile path. Dismissal
 * stays with Escape, outside press, and mouse pointer-leave (WCAG 1.4.13); a
 * click-toggle would fight the hover machinery, closing on press and reopening
 * on the pointer that is still inside the trigger.
 *
 * Render it as a *sibling* of the `<label>` (see `FieldHeader`), never a child:
 * nesting a button inside a label folds this trigger's accessible name into the
 * label's own name-from-content computation.
 */
function HelpTip({
  label,
  children,
  side = "top",
  className,
  onClick,
  onPointerDown,
  "aria-describedby": describedBy,
  ...props
}: HelpTipProps) {
  const [open, setOpen] = React.useState(false);
  const tooltipId = React.useId();
  const openedByTouch = React.useRef(false);

  const handleOpenChange: NonNullable<React.ComponentProps<typeof Tooltip>["onOpenChange"]> = (
    next,
    details
  ) => {
    // A touch tap can emit a compatibility mouseleave. Its guidance remains
    // owned by the tap until an outside press, blur, or Escape dismisses it.
    if (!next && openedByTouch.current && details.reason === "trigger-hover") {
      details.cancel();
      return;
    }
    if (!next) openedByTouch.current = false;
    setOpen(next);
  };

  return (
    <Tooltip open={open} onOpenChange={handleOpenChange}>
      <TooltipTrigger
        closeOnClick={false}
        render={
          <button
            aria-label={label}
            aria-describedby={
              open ? [describedBy, tooltipId].filter(Boolean).join(" ") : describedBy
            }
            className={cn(
              // 24px target (WCAG 2.2 SC 2.5.8) around a 14px glyph; the
              // negative block margin keeps it from inflating the label line.
              "relative inline-flex size-6 -my-1 shrink-0 items-center justify-center rounded-full text-subtle",
              "transition-colors duration-fast ease-out hover:bg-rail-hover hover:text-fg motion-reduce:transition-none",
              "focus-visible:text-fg data-popup-open:bg-rail-selected data-popup-open:text-fg",
              "focus-visible:outline-none focus-visible:shadow-focus-ring",
              // The 44px touch target is an overlay, so the label line keeps its
              // height. It grows up, away from the control below the label.
              "max-[760px]:after:absolute max-[760px]:after:-inset-x-2.5 max-[760px]:after:-top-4 max-[760px]:after:-bottom-1",
              className
            )}
            data-slot="help-tip"
            onPointerDown={event => {
              openedByTouch.current = event.pointerType === "touch";
              onPointerDown?.(event);
            }}
            onClick={event => {
              setOpen(true);
              onClick?.(event);
            }}
            type="button"
            {...props}
          />
        }
      >
        <CircleHelp aria-hidden="true" className="size-3.5" />
      </TooltipTrigger>
      <TooltipContent
        role="tooltip"
        id={tooltipId}
        className="pointer-events-auto max-w-[min(--spacing(72),var(--available-width))] items-start px-3 py-2 text-form-label leading-normal font-normal text-pretty"
        side={side}
      >
        {children}
      </TooltipContent>
    </Tooltip>
  );
}

export { HelpTip };
