import {
  getSystemLocale,
  localeNames,
  locales,
  type Locale,
  type LocalePreference,
} from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_language";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import { View } from "react-native";

import { LocaleFlag, Sheet } from "@/components/ui";
import { ChoiceRow } from "@/features/sessions/list/choice-row";

import { chooseLanguage } from "./language-device";

interface LanguageOption {
  value: LocalePreference;
  label: string;
  /** The language that "System" gives now. */
  detail?: string;
  flag: Locale;
}

/** The languages of the app. One touch changes every screen, also before the sign-in. */
export function LanguageSheet({ onDone }: { onDone(): void }) {
  const locale = useLocale();
  const preference = useLocalePreference();
  const system = getSystemLocale();
  const title = m.mobile_language_title({}, { locale });
  const options: LanguageOption[] = [
    {
      value: "system",
      label: m.mobile_language_system({}, { locale }),
      detail: localeNames[system],
      flag: system,
    },
    ...locales.map(value => ({ value, label: localeNames[value], flag: value })),
  ];
  return (
    <Sheet title={title}>
      <View className="px-4 pb-1 pt-2" accessibilityRole="radiogroup" accessibilityLabel={title}>
        {options.map(({ value, label, detail, flag }) => (
          <ChoiceRow
            key={value}
            label={label}
            detail={detail}
            leading={<LocaleFlag locale={flag} size="lg" />}
            selected={value === preference}
            onPress={() => {
              if (value !== preference) chooseLanguage(value);
              onDone();
            }}
          />
        ))}
      </View>
    </Sheet>
  );
}
