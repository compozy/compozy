/**
 * Picks how the places look. The choice covers every computer. The owner of the preference gives
 * the value and stores the change. The previews load with the menu, not with the map.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { Check, ChevronDown, Palette } from "@compozy/ui/icons";
import { lazy, Suspense, useRef, useState, type ComponentType, type KeyboardEvent } from "react";

import {
  Button,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  Skeleton,
  cn,
} from "@compozy/ui";

import type { PlaceStyleId } from "../contract";

const STYLE_IDS: readonly PlaceStyleId[] = ["offices", "city", "islands"];

const THUMBNAILS: Readonly<Record<PlaceStyleId, ComponentType>> = {
  offices: lazy(() =>
    import("../offices/thumbnail").then(module => ({ default: module.OfficesThumbnail }))
  ),
  city: lazy(() => import("../city/thumbnail").then(module => ({ default: module.CityThumbnail }))),
  islands: lazy(() =>
    import("../islands/thumbnail").then(module => ({ default: module.IslandThumbnail }))
  ),
};

const STEP: Readonly<Record<string, number>> = {
  ArrowRight: 1,
  ArrowDown: 1,
  ArrowLeft: -1,
  ArrowUp: -1,
};

function styleWords(id: PlaceStyleId, locale: Locale): { name: string; about: string } {
  switch (id) {
    case "offices":
      return {
        name: m.fleet_style_offices({}, { locale }),
        about: m.fleet_style_offices_about({}, { locale }),
      };
    case "city":
      return {
        name: m.fleet_style_city({}, { locale }),
        about: m.fleet_style_city_about({}, { locale }),
      };
    case "islands":
      return {
        name: m.fleet_style_islands({}, { locale }),
        about: m.fleet_style_islands_about({}, { locale }),
      };
  }
}

export interface StylePickerProps {
  value: PlaceStyleId;
  onChange: (id: PlaceStyleId) => void;
  /** For a narrow window. The accessible name still has the style. */
  iconOnly?: boolean;
}

export function StylePicker({ value, onChange, iconOnly = false }: StylePickerProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const { name } = styleWords(value, locale);
  return (
    <Popover onOpenChange={setOpen} open={open}>
      <PopoverTrigger
        render={
          <Button
            aria-label={m.fleet_style_current({ style: name }, { locale })}
            data-testid="fleet-style-picker"
            size={iconOnly ? "icon-sm" : "sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Palette aria-hidden="true" />
        {iconOnly ? null : (
          <>
            {name}
            <ChevronDown aria-hidden="true" />
          </>
        )}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(33rem,calc(100vw-1.5rem))] p-3" sideOffset={6}>
        <PopoverTitle className="sr-only">{m.fleet_style({}, { locale })}</PopoverTitle>
        <StyleCards
          onChange={onChange}
          onPick={id => {
            onChange(id);
            setOpen(false);
          }}
          value={value}
        />
      </PopoverContent>
    </Popover>
  );
}

interface StyleCardsProps {
  value: PlaceStyleId;
  /** An arrow key changes the style and keeps the menu open, as in a native radio group. */
  onChange: (id: PlaceStyleId) => void;
  onPick: (id: PlaceStyleId) => void;
}

function StyleCards({ value, onChange, onPick }: StyleCardsProps) {
  const locale = useLocale();
  const cards = useRef(new Map<PlaceStyleId, HTMLButtonElement>());
  const onKeyDown = (event: KeyboardEvent) => {
    const step = STEP[event.key];
    if (!step || event.altKey || event.ctrlKey || event.metaKey) return;
    event.preventDefault();
    const index = STYLE_IDS.indexOf(value) + step + STYLE_IDS.length;
    const next = STYLE_IDS[index % STYLE_IDS.length]!;
    onChange(next);
    cards.current.get(next)?.focus();
  };
  return (
    <div
      aria-label={m.fleet_style({}, { locale })}
      className="grid grid-cols-1 gap-2 min-[30rem]:grid-cols-3"
      onKeyDown={onKeyDown}
      role="radiogroup"
    >
      {STYLE_IDS.map(id => {
        const { name, about } = styleWords(id, locale);
        const Thumbnail = THUMBNAILS[id];
        const checked = id === value;
        return (
          <button
            aria-checked={checked}
            className={cn(
              "flex min-w-0 items-center gap-2 rounded-lg p-1.5 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring min-[30rem]:flex-col min-[30rem]:items-stretch",
              checked && "bg-selected hover:bg-selected"
            )}
            data-testid={`fleet-style-${id}`}
            key={id}
            onClick={() => onPick(id)}
            ref={node => {
              if (node) cards.current.set(id, node);
              else cards.current.delete(id);
            }}
            role="radio"
            tabIndex={checked ? 0 : -1}
            type="button"
          >
            <span
              aria-hidden="true"
              className="relative block aspect-[16/10] w-24 shrink-0 overflow-hidden rounded-md bg-canvas min-[30rem]:w-full"
            >
              <Suspense fallback={<Skeleton className="size-full" />}>
                <Thumbnail />
              </Suspense>
            </span>
            <span className="flex min-w-0 flex-1 items-start gap-1.5 px-1 min-[30rem]:pb-1">
              <span className="min-w-0 flex-1">
                <span className="block text-body font-medium text-fg">{name}</span>
                <span className="block text-eyebrow text-pretty text-muted-foreground">
                  {about}
                </span>
              </span>
              {checked ? <Check aria-hidden="true" className="mt-0.5 size-4 text-fg" /> : null}
            </span>
          </button>
        );
      })}
    </div>
  );
}
