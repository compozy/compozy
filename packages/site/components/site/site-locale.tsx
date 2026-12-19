"use client";

import type { ReactNode } from "react";
import { LanguageContext, useSiteLocale } from "./hooks/use-site-locale";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { Button } from "@compozy/ui";
import { Languages } from "lucide-react";
import { sitePath } from "@/lib/site-locale";

export function SiteLocale({ value, children }: { value: Locale; children: ReactNode }) {
  return <LanguageContext value={value}>{children}</LanguageContext>;
}

export function SiteLanguageSwitch() {
  const locale = useSiteLocale();
  const target = locale === "en" ? "pt-BR" : "en";
  const label = m.site_switch({}, { locale });
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      className="h-9 gap-1 rounded-[10px] px-2 text-fg-2"
      title={label}
      aria-label={label}
      onClick={() => {
        const { pathname, search, hash } = window.location;
        window.location.assign(sitePath(pathname + search + hash, target));
      }}
    >
      <Languages aria-hidden />
      <span lang={target}>{target === "en" ? "EN" : "PT"}</span>
    </Button>
  );
}
