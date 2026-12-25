import { setLocalePreference, type LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import {
  cn,
  CommandSelect,
  CommandSelectShell,
  LocaleFlag,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { useState } from "react";

import { languageTooltipText } from "../lib/language-options";
import { OsLanguageComboboxList } from "./os-language-combobox-list";

export function OsLanguageMenu({ side }: { side: "right" | "top" }) {
  const locale = useLocale();
  const preference = useLocalePreference();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [highlighted, setHighlighted] = useState<string>(preference);
  const label = m.shell_language_label({}, { locale });
  const tooltip = languageTooltipText(preference, locale);

  function handleOpenChange(nextOpen: boolean) {
    setOpen(nextOpen);
    setSearch("");
    if (nextOpen) setHighlighted(preference);
  }

  function handleSelect(value: LocalePreference) {
    setLocalePreference(value);
    handleOpenChange(false);
  }

  return (
    <CommandSelect open={open} onOpenChange={handleOpenChange}>
      <Tooltip>
        <PopoverTrigger
          render={
            <TooltipTrigger
              render={
                <button
                  type="button"
                  data-slot="os-rail-language"
                  data-locale={locale}
                  data-preference={preference}
                  aria-label={label}
                  className={cn(
                    "grid size-rail-item shrink-0 place-items-center rounded-lg text-muted-foreground outline-none",
                    "transition-[background-color,color,box-shadow] duration-base ease-spring",
                    "hover:bg-rail-hover hover:text-fg focus-visible:shadow-focus-inset",
                    "data-[popup-open]:bg-rail-selected data-[popup-open]:text-fg"
                  )}
                />
              }
            />
          }
        >
          <LocaleFlag locale={locale} size="md" />
        </PopoverTrigger>
        <TooltipContent side={side} sideOffset={10}>
          {tooltip}
        </TooltipContent>
      </Tooltip>
      <CommandSelectShell
        side={side}
        align="end"
        sideOffset={10}
        className="w-64 max-w-[calc(100vw-2rem)] p-0"
        data-testid="os-rail-language-menu"
        aria-label={label}
        inputPlaceholder={m.shell_language_search({}, { locale })}
        inputProps={{ value: search, onValueChange: setSearch }}
        commandProps={{ label, value: highlighted, onValueChange: setHighlighted }}
      >
        <OsLanguageComboboxList locale={locale} preference={preference} onSelect={handleSelect} />
      </CommandSelectShell>
    </CommandSelect>
  );
}
