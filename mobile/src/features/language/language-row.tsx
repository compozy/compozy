import { localeNames } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_language";
import { useLocale } from "@compozy/i18n/react";
import Languages from "lucide-react-native/icons/languages";

import { LocaleFlag } from "@/components/ui";
import { SettingsRow } from "@/features/settings/settings-row";

/** Settings → Language: the language that the app shows now. It opens the language sheet. */
export function LanguageRow({ onPress, last }: { onPress(): void; last?: boolean }) {
  const locale = useLocale();
  return (
    <SettingsRow
      icon={Languages}
      label={m.mobile_language_title({}, { locale })}
      value={localeNames[locale]}
      valueMark={<LocaleFlag locale={locale} />}
      onPress={onPress}
      last={last}
    />
  );
}
