import { setLocalePreference, type LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";
import { languageOptions } from "../../lib/language-options";

export function LanguageSetting() {
  const locale = useLocale();
  const preference = useLocalePreference();
  const label = m.shell_language_label({}, { locale });
  const options = languageOptions(locale);

  return (
    <SettingRow
      label={label}
      help={m.shell_language_help({}, { locale })}
      data-testid="os-appearance-language-row"
      control={
        <Select<LocalePreference>
          items={options}
          value={preference}
          onValueChange={value => {
            if (value !== null) setLocalePreference(value);
          }}
        >
          <SelectTrigger aria-label={label} data-testid="os-appearance-language">
            <SelectValue lang={preference === "system" ? locale : preference} />
          </SelectTrigger>
          <SelectContent align="end">
            {options.map(({ value, label }) => (
              <SelectItem key={value} value={value} lang={value === "system" ? locale : value}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      }
    />
  );
}
