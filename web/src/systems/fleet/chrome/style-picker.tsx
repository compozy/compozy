/** Picks how the places look. The choice is a control of this view and covers every computer. */
import { Check, ChevronDown, Palette } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Popover, PopoverContent, PopoverTitle, PopoverTrigger, cn } from "@compozy/ui";

import type { PlaceStyleId } from "../contract";
import { PLACE_STYLE_IDS, placeStyle } from "../styles";

export interface StylePickerProps {
  value: PlaceStyleId;
  onChange: (id: PlaceStyleId) => void;
  defaultOpen?: boolean;
  iconOnly?: boolean;
}

export function StylePicker({ value, onChange, defaultOpen, iconOnly }: StylePickerProps) {
  const [open, setOpen] = useState(defaultOpen ?? false);
  const current = placeStyle(value);
  return (
    <Popover onOpenChange={setOpen} open={open}>
      <PopoverTrigger
        render={
          <Button
            aria-label={`Place style: ${current.name}`}
            size={iconOnly ? "icon-sm" : "sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Palette aria-hidden="true" />
        {iconOnly ? null : (
          <>
            {current.name}
            <ChevronDown aria-hidden="true" />
          </>
        )}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(33rem,calc(100vw-1.5rem))] p-3" sideOffset={6}>
        <PopoverTitle className="sr-only">Place style</PopoverTitle>
        <div
          aria-label="Place style"
          className="grid grid-cols-1 gap-2 min-[30rem]:grid-cols-3"
          role="radiogroup"
        >
          {PLACE_STYLE_IDS.map(id => {
            const style = placeStyle(id);
            const checked = id === value;
            return (
              <button
                aria-checked={checked}
                className={cn(
                  "flex min-w-0 items-center gap-2 rounded-lg p-1.5 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring min-[30rem]:flex-col min-[30rem]:items-stretch",
                  checked && "bg-selected hover:bg-selected"
                )}
                key={id}
                onClick={() => {
                  onChange(id);
                  setOpen(false);
                }}
                role="radio"
                type="button"
              >
                <span className="relative block aspect-[16/10] w-24 shrink-0 overflow-hidden rounded-md bg-canvas min-[30rem]:w-full">
                  <style.Thumbnail />
                </span>
                <span className="flex min-w-0 flex-1 items-start gap-1.5 px-1 min-[30rem]:pb-1">
                  <span className="min-w-0 flex-1">
                    <span className="block text-body font-medium text-fg">{style.name}</span>
                    <span className="block text-eyebrow text-pretty text-muted-foreground">
                      {style.description}
                    </span>
                  </span>
                  {checked ? <Check aria-hidden="true" className="mt-0.5 size-4 text-fg" /> : null}
                </span>
              </button>
            );
          })}
        </div>
      </PopoverContent>
    </Popover>
  );
}
