import { locales, setLocalePreference, type LocalePreference } from "@compozy/i18n";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import Languages from "lucide-react-native/icons/languages";

import { Icon, LocaleFlag } from "@/components/ui";

import { GallerySwitch } from "./gallery-switch";

const MODES: readonly LocalePreference[] = ["system", ...locales];

/** Gallery control: each tap moves to the next language (System, and then every language). */
export function LanguageSwitch() {
  const locale = useLocale();
  const preference = useLocalePreference();
  const next = MODES[(MODES.indexOf(preference) + 1) % MODES.length] ?? "system";
  return (
    <GallerySwitch
      slot={1}
      label={`Gallery language: ${preference}`}
      onPress={() => setLocalePreference(next)}
    >
      {preference === "system" ? (
        <Icon icon={Languages} size={13} color="muted-foreground" />
      ) : (
        <LocaleFlag locale={locale} />
      )}
    </GallerySwitch>
  );
}
