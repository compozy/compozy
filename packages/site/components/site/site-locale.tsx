"use client";

import { localeNames, locales } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { Check } from "@compozy/ui/icons";
import { Languages } from "lucide-react";
import { usePathname } from "next/navigation";
import { useState } from "react";

import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import { localizedRouteHref } from "@/lib/site-nav";

export function SiteLanguageSwitch() {
  const locale = useSiteLocale();
  const pathname = usePathname();
  const [urlSuffix, setUrlSuffix] = useState("");
  const label = m.site_switch({}, { locale });
  return (
    <DropdownMenu
      onOpenChange={open => {
        if (open) {
          setUrlSuffix(`${window.location.search}${window.location.hash}`);
        }
      }}
    >
      <DropdownMenuTrigger
        aria-label={label}
        title={label}
        render={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-10 min-w-10 gap-1 rounded-[10px] px-2.5 text-fg-2 lg:h-9 lg:min-w-0 lg:px-2"
          />
        }
      >
        <Languages aria-hidden />
        <span className="max-[379px]:sr-only">{locale.split("-")[0].toUpperCase()}</span>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" aria-label={label}>
        {locales.map(option => {
          const selected = option === locale;
          return (
            <DropdownMenuItem
              key={option}
              className="cursor-pointer justify-between"
              render={
                <a
                  href={localizedRouteHref(pathname, option, urlSuffix)}
                  hrefLang={option}
                  lang={option}
                  aria-label={localeNames[option]}
                  aria-current={selected ? "page" : undefined}
                />
              }
            >
              <span>{localeNames[option]}</span>
              {selected ? <Check className="size-3.5 text-fg" aria-hidden /> : null}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
