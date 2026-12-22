import { localeNames, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_language";
import { useLocale } from "@compozy/i18n/react";
import { Pressable } from "react-native";

import { LocaleFlag, Text } from "@/components/ui";

const CODE: Record<Locale, string> = { en: "EN", "pt-BR": "PT" };

/** The language control of a screen without settings, such as the welcome screen. */
export function LanguageButton({ onPress }: { onPress(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      className="h-8.5 flex-row items-center gap-1.5 rounded-pill bg-surface-2 px-2.5 active:opacity-70"
      // The pill draws at 34 pt. The slop makes a touch target of 44 pt.
      hitSlop={5}
      accessibilityRole="button"
      accessibilityLabel={m.mobile_language_button({ language: localeNames[locale] }, { locale })}
      onPress={onPress}
    >
      <LocaleFlag locale={locale} />
      <Text variant="badge" maxFontSizeMultiplier={1.4}>
        {CODE[locale]}
      </Text>
    </Pressable>
  );
}
