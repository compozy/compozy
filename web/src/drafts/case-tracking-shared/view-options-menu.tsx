/** The View options button (S10) of the list and of one case. Each screen gives its own choices. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { RotateCcw, Settings2 } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";

export function ChoiceSeparator() {
  return <DropdownMenuSeparator className="my-1.5 bg-line" />;
}

export function RadioChoice<T extends string>({
  label,
  value,
  items,
  onChange,
}: {
  label: string;
  value: T;
  items: readonly { value: T; label: typeof m.cases_group_none }[];
  onChange: (value: T) => void;
}) {
  const locale = useLocale();
  return (
    <DropdownMenuRadioGroup value={value}>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      {items.map(item => (
        // A click on the current choice counts too: it closes the groups that were opened one by one.
        <DropdownMenuRadioItem
          className="text-muted-foreground data-checked:font-medium data-checked:text-fg"
          key={item.value}
          onClick={() => onChange(item.value)}
          value={item.value}
        >
          {item.label({}, { locale })}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  );
}

export function ViewOptionsMenu({
  reset,
  defaultOpen,
  children,
}: {
  /** `null`: every choice is the default one. */
  reset: (() => void) | null;
  defaultOpen: boolean;
  children: ReactNode;
}) {
  const locale = useLocale();
  const label = m.cases_view_options({}, { locale });
  return (
    <DropdownMenu defaultOpen={defaultOpen}>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={label}
            className={reset ? "text-fg-strong" : undefined}
            size="icon-sm"
            title={label}
            type="button"
            variant="quiet"
          />
        }
      >
        <Settings2 aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        {children}
        {reset ? (
          <>
            <ChoiceSeparator />
            <DropdownMenuItem onClick={reset}>
              <RotateCcw aria-hidden="true" />
              {m.cases_reset_view({}, { locale })}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
