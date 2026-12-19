import { getLocale, type Locale } from "@compozy/i18n";

export function agentDateTimeFormatter(options: Intl.DateTimeFormatOptions) {
  const cache: Partial<Record<Locale, Intl.DateTimeFormat>> = {};
  return () => {
    const locale = getLocale();
    return (cache[locale] ??= new Intl.DateTimeFormat(locale, options));
  };
}
