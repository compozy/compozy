import { setLocalePreference, type LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import { CommandSelect, CommandSelectShell, CommandSelectTrigger, LocaleFlag } from "@compozy/ui";
import { Monitor } from "@compozy/ui/icons";
import { useState } from "react";

import { SettingRow } from "@/systems/settings/components/setting-row";

import { OsLanguageComboboxList } from "../../components/os-language-combobox-list";
import { languageTriggerLabel } from "../../lib/language-options";

export function LanguageSetting() {
  const locale = useLocale();
  const preference = useLocalePreference();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [highlighted, setHighlighted] = useState<string>(preference);
  const label = m.shell_language_label({}, { locale });
  const currentLabel = languageTriggerLabel(preference, locale);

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
    <SettingRow
      label={label}
      help={m.shell_language_help({}, { locale })}
      data-testid="os-appearance-language-row"
      control={
        <CommandSelect open={open} onOpenChange={handleOpenChange}>
          <CommandSelectTrigger
            aria-label={label}
            className="w-56 max-w-full"
            data-testid="os-appearance-language"
            selected
          >
            <span
              data-slot="language-value"
              lang={preference === "system" ? locale : preference}
              className="flex min-w-0 flex-1 items-center gap-2.5 text-start text-small-body text-fg"
            >
              {preference === "system" ? (
                <span
                  aria-hidden="true"
                  className="inline-grid h-[14px] w-[19px] shrink-0 place-items-center text-subtle"
                >
                  <Monitor className="size-3.5" />
                </span>
              ) : (
                <LocaleFlag locale={preference} size="sm" />
              )}
              <span className="truncate">{currentLabel}</span>
            </span>
          </CommandSelectTrigger>
          <CommandSelectShell
            align="end"
            className="w-64 max-w-[calc(100vw-2rem)] p-0"
            aria-label={label}
            inputPlaceholder={m.shell_language_search({}, { locale })}
            inputProps={{ value: search, onValueChange: setSearch }}
            commandProps={{ label, value: highlighted, onValueChange: setHighlighted }}
          >
            <OsLanguageComboboxList
              locale={locale}
              preference={preference}
              onSelect={handleSelect}
              showHelp={false}
            />
          </CommandSelectShell>
        </CommandSelect>
      }
    />
  );
}
