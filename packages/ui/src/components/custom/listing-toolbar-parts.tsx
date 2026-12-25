import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { LayoutGrid, List, SearchIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { useCollapsibleSearch } from "./hooks/use-collapsible-search";
import { PillGroup } from "./pill-group";
import { SearchInput, type SearchInputProps } from "./search-input";

export type ListingViewMode = "rows" | "cards";
export type ListingToolbarLeadingProps = React.ComponentProps<"div">;
export type ListingToolbarTrailingProps = React.ComponentProps<"div">;
export type ListingToolbarFiltersProps = React.ComponentProps<"div">;
export interface ListingToolbarSearchProps extends SearchInputProps {
  /**
   * The strip is too narrow for a usable field. The search shows as an icon
   * button that opens the field on demand and folds back once the field is
   * empty and loses focus (or Escape is pressed). An active field — focused,
   * or holding a query — never folds, even when the strip narrows under it:
   * a clipped field is worse than none, but a hidden query is worse still.
   * A disabled search folds to a disabled toggle.
   */
  collapsed?: boolean;
}

export interface ListingToolbarViewToggleProps extends Omit<
  React.ComponentProps<"div">,
  "onChange"
> {
  value: ListingViewMode;
  onChange: (next: ListingViewMode) => void;
}

const VIEW_ICON_CLASS =
  "motion-safe:transition-transform motion-safe:duration-fast motion-safe:ease-out app-motion-safe:[button:active_&]:scale-90";

function viewItems(locale: Locale) {
  return [
    {
      value: "rows" as const,
      label: (
        <span className="inline-flex items-center gap-1.5">
          <List aria-hidden="true" className={VIEW_ICON_CLASS} />
          <span className="@max-xl/listing-toolbar:sr-only">
            {m.ui_controls_rows({}, { locale })}
          </span>
        </span>
      ),
      testId: "listing-view-rows",
    },
    {
      value: "cards" as const,
      label: (
        <span className="inline-flex items-center gap-1.5">
          <LayoutGrid aria-hidden="true" className={VIEW_ICON_CLASS} />
          <span className="@max-xl/listing-toolbar:sr-only">
            {m.ui_controls_cards({}, { locale })}
          </span>
        </span>
      ),
      testId: "listing-view-cards",
    },
  ];
}

/**
 * Search and filters on one line. Toolbars sit in a fixed-height window strip,
 * so nothing wraps: in a narrow pane the search gives way down to its floor,
 * then the strip scrolls sideways instead of stacking controls onto each other.
 */
export function ListingToolbarLeading({ className, ...props }: ListingToolbarLeadingProps) {
  return (
    <div
      data-slot="listing-toolbar-leading"
      className={cn("flex flex-1 flex-nowrap items-center gap-2.5", className)}
      {...props}
    />
  );
}

export function ListingToolbarTrailing({ className, ...props }: ListingToolbarTrailingProps) {
  return (
    <div
      data-slot="listing-toolbar-trailing"
      className={cn("ms-auto flex shrink-0 items-center gap-2", className)}
      {...props}
    />
  );
}

export function ListingToolbarSearch({
  kbd = "/",
  containerClassName,
  collapsed = false,
  ref,
  value,
  defaultValue,
  disabled,
  onBlur,
  onChange,
  onFocus,
  onKeyDown,
  ...props
}: ListingToolbarSearchProps) {
  const locale = useLocale();
  const search = useCollapsibleSearch({ collapsed, disabled, value, defaultValue, ref });
  const { showToggle, open, engage, release, close, trackValue, inputRefs, toggleRef } = search;

  if (showToggle) {
    return (
      <Button
        aria-label={
          props["aria-label"] ?? props.placeholder ?? m.ui_controls_search_2({}, { locale })
        }
        data-slot="listing-toolbar-search-toggle"
        disabled={disabled}
        onClick={open}
        ref={toggleRef}
        size="segment"
        type="button"
        variant="quiet"
      >
        <SearchIcon aria-hidden="true" className="size-3 text-subtle" />
      </Button>
    );
  }
  return (
    <SearchInput
      kbd={kbd}
      data-testid="listing-search-input"
      containerClassName={cn(
        "basis-search-input min-w-search-input-floor shrink",
        containerClassName
      )}
      ref={inputRefs}
      {...(value === undefined ? { defaultValue: search.retainedDefault } : { value })}
      disabled={disabled}
      onChange={next => {
        trackValue(next);
        onChange?.(next);
      }}
      onFocus={event => {
        onFocus?.(event);
        engage();
      }}
      onBlur={event => {
        onBlur?.(event);
        release();
      }}
      onKeyDown={event => {
        onKeyDown?.(event);
        if (collapsed && event.key === "Escape" && event.currentTarget.value === "") {
          // Consumed: a host's document-level Escape (e.g. the desktop's
          // focus return) must not pull focus off the toggle.
          event.preventDefault();
          close(true);
        }
      }}
      {...props}
    />
  );
}

export function ListingToolbarFilters({ className, ...props }: ListingToolbarFiltersProps) {
  return (
    <div
      data-slot="listing-toolbar-filters"
      className={cn("flex shrink-0 flex-nowrap items-center", className)}
      {...props}
    />
  );
}

export function ListingToolbarViewToggle({
  value,
  onChange,
  className,
  ...props
}: ListingToolbarViewToggleProps) {
  const locale = useLocale();
  return (
    <div data-slot="listing-toolbar-view" className={cn(className)} {...props}>
      <PillGroup<ListingViewMode>
        aria-label={m.ui_controls_view_mode({}, { locale })}
        data-testid="listing-view-toggle"
        items={viewItems(locale)}
        onChange={onChange}
        size="md"
        value={value}
      />
    </div>
  );
}
