import { setLocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  Icon,
} from "@compozy/ui";
import { Languages } from "@compozy/ui/icons";

import { languageOptions } from "../lib/language-options";
import { OsRailButton } from "./os-dock";

export function OsLanguageMenu({ side }: { side: "right" | "top" }) {
  const locale = useLocale();
  const preference = useLocalePreference();
  const label = m.shell_language_label({}, { locale });
  const options = languageOptions(locale);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        data-slot="os-rail-language"
        render={
          <OsRailButton label={label} tipSide={side}>
            <Icon as={Languages} className="size-4" />
          </OsRailButton>
        }
      />
      <DropdownMenuContent side={side} align="end" sideOffset={10} aria-label={label}>
        <DropdownMenuRadioGroup
          value={preference}
          onValueChange={value => {
            const choice = options.find(option => option.value === value);
            if (choice) setLocalePreference(choice.value);
          }}
        >
          {options.map(({ value, label }) => (
            <DropdownMenuRadioItem
              key={value}
              value={value}
              lang={value === "system" ? locale : value}
              closeOnClick
            >
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
