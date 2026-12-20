import { isLocalePreference, type Locale, type LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";
import {
  cn,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelectGroup,
  CommandSeparator,
  LocaleFlag,
} from "@compozy/ui";
import { Monitor } from "@compozy/ui/icons";
import { useSyncExternalStore } from "react";

import {
  localeLanguageOptions,
  resolveDeviceLocale,
  subscribeDeviceLocale,
  systemLanguageOption,
} from "../lib/language-options";

export interface OsLanguageComboboxListProps {
  locale: Locale;
  preference: LocalePreference;
  onSelect: (value: LocalePreference) => void;
  showHelp?: boolean;
}

/**
 * Flag-equipped option list for the rail and Appearance language comboboxes.
 * Lists explicit display languages with country flags first, followed by the
 * device-following System option with a preview of its resolved flag.
 */
export function OsLanguageComboboxList({
  locale,
  preference,
  onSelect,
  showHelp = true,
}: OsLanguageComboboxListProps) {
  const deviceLocale = useSyncExternalStore(
    subscribeDeviceLocale,
    resolveDeviceLocale,
    resolveDeviceLocale
  );
  const explicitOptions = localeLanguageOptions();
  const systemOption = systemLanguageOption(locale, deviceLocale);

  function choose(value: string) {
    if (isLocalePreference(value)) onSelect(value);
  }

  return (
    <>
      <CommandList className="max-h-none" aria-label={m.shell_language_label({}, { locale })}>
        <CommandEmpty>{m.shell_language_empty({}, { locale })}</CommandEmpty>
        <CommandSelectGroup>
          {explicitOptions.map(option => {
            const isSelected = preference === option.value;
            return (
              <CommandItem
                key={option.value}
                value={option.value}
                keywords={[...option.keywords]}
                lang={option.locale}
                data-checked={isSelected}
                data-testid={`language-option-${option.value}`}
                aria-current={isSelected ? "true" : undefined}
                onSelect={() => choose(option.value)}
                className="gap-2.5"
              >
                {option.locale ? <LocaleFlag locale={option.locale} size="sm" /> : null}
                <span className="min-w-0 truncate">{option.label}</span>
                {option.code ? (
                  <span
                    aria-hidden="true"
                    className={cn(
                      "shrink-0 font-mono text-micro text-subtle",
                      isSelected && "text-fg-2"
                    )}
                  >
                    {option.code}
                  </span>
                ) : null}
              </CommandItem>
            );
          })}
        </CommandSelectGroup>
        <CommandSeparator className="my-1" />
        <CommandSelectGroup>
          <CommandItem
            value="system"
            keywords={[...systemOption.keywords]}
            lang={locale}
            data-checked={preference === "system"}
            data-testid="language-option-system"
            aria-current={preference === "system" ? "true" : undefined}
            onSelect={() => choose("system")}
            className="gap-2.5"
          >
            <span
              aria-hidden="true"
              className="inline-grid h-[14px] w-[19px] shrink-0 place-items-center text-subtle"
            >
              <Monitor className="size-3.5" />
            </span>
            <span className="min-w-0 truncate">{systemOption.label}</span>
            <LocaleFlag
              locale={deviceLocale}
              size="sm"
              className="h-3 w-4 rounded-[2px] opacity-80"
            />
          </CommandItem>
        </CommandSelectGroup>
      </CommandList>
      {showHelp ? (
        <p className="border-t border-line-soft px-2.5 pt-2 pb-1.5 text-micro leading-normal text-subtle">
          {m.shell_language_help({}, { locale })}
        </p>
      ) : null}
    </>
  );
}
