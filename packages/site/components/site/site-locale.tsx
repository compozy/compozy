"use client";

import type { ReactNode } from "react";
import { LanguageContext, useSiteLocale } from "./hooks/use-site-locale";
import { isLocale, localeNames, locales, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
} from "@compozy/ui";
import { Languages } from "lucide-react";
import { sitePath } from "@/lib/site-locale";

export function SiteLocale({ value, children }: { value: Locale; children: ReactNode }) {
  return <LanguageContext value={value}>{children}</LanguageContext>;
}

export function SiteLanguageSwitch() {
  const locale = useSiteLocale();
  const label = m.site_switch({}, { locale });
  function choose(value: unknown) {
    if (!isLocale(value) || locale === value) return;
    const { pathname, search, hash } = window.location;
    window.location.assign(sitePath(pathname + search + hash, value));
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={label}
        title={label}
        render={
          <Button variant="ghost" size="sm" className="h-9 gap-1 rounded-[10px] px-2 text-fg-2" />
        }
      >
        <Languages aria-hidden />
        <span className="max-[379px]:sr-only">{locale.split("-")[0].toUpperCase()}</span>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup value={locale} onValueChange={choose} aria-label={label}>
          {locales.map(option => (
            <DropdownMenuRadioItem key={option} value={option} lang={option}>
              {localeNames[option]}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
