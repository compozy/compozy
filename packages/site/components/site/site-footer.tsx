"use client";

import { localeNames, locales, type Locale } from "@compozy/i18n";
import * as messages from "@compozy/i18n/messages/site";
import { Logo, cn } from "@compozy/ui";
import { usePathname } from "next/navigation";
import { useId } from "react";

import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import { isDocumentHref, isExternalHref } from "@/components/site/links";
import Link from "@/components/site/site-link";
import { sitePath } from "@/lib/site-locale";
import { footerSections, localizedRouteHref, type SiteNavLink } from "@/lib/site-nav";

const LINK = cn(
  "inline-flex items-center rounded-[4px] py-1.5 text-[14px] text-muted-foreground transition-colors hover:text-fg",
  FOCUS
);

function FooterLink({ link, locale }: { link: SiteNavLink; locale: Locale }) {
  if (isExternalHref(link.href)) {
    return (
      <a href={link.href} target="_blank" rel="noopener noreferrer" className={LINK}>
        {link.label}
      </a>
    );
  }
  if (isDocumentHref(link.href)) {
    return (
      <a href={sitePath(link.href, locale)} className={LINK}>
        {link.label}
      </a>
    );
  }
  return (
    <Link href={link.href} className={LINK}>
      {link.label}
    </Link>
  );
}

export function SiteFooter({ locale: explicitLocale }: { locale?: Locale }) {
  const routeLocale = useSiteLocale();
  const locale = explicitLocale ?? routeLocale;
  const pathname = usePathname();
  const navId = useId();
  const sections = footerSections(locale);

  return (
    <footer className={cn("border-t", HAIRLINE)}>
      <div className={cn(CONTAINER, "py-12 md:py-16")}>
        <nav
          aria-label={messages.site_footer({}, { locale })}
          className="grid grid-cols-2 gap-x-8 gap-y-10 sm:grid-cols-4"
        >
          {sections.map(section => {
            const headingId = `${navId}-${section.id}`;
            return (
              <div key={section.id}>
                <p id={headingId} className="m-0 mb-3 font-mono text-[12.5px] text-subtle">
                  {section.label}
                </p>
                <ul
                  aria-labelledby={headingId}
                  className="m-0 flex list-none flex-col gap-0.5 p-0"
                >
                  {section.links.map(link => (
                    <li key={link.href}>
                      <FooterLink link={link} locale={locale} />
                    </li>
                  ))}
                </ul>
              </div>
            );
          })}
        </nav>

        <div
          className={cn(
            "mt-12 flex flex-col gap-4 border-t pt-8 sm:flex-row sm:items-center sm:justify-between",
            HAIRLINE
          )}
        >
          <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:gap-6">
            <Link
              href="/"
              aria-label={messages.site_home({}, { locale })}
              className={cn("flex self-start rounded-[8px] py-1 sm:self-auto", FOCUS)}
            >
              <Logo variant="logo" decorative className="h-[22px]" />
            </Link>
            <p className="m-0 text-[14px] text-muted-foreground">
              {messages.site_tagline({}, { locale })}
            </p>
          </div>

          <nav
            aria-label={messages.site_language_nav({}, { locale })}
            className="flex flex-wrap items-center gap-x-4 gap-y-1"
          >
            {locales.map(option => {
              const active = option === locale;
              return (
                <a
                  key={option}
                  href={localizedRouteHref(pathname, option)}
                  hrefLang={option}
                  lang={option}
                  aria-current={active ? "page" : undefined}
                  className={cn(LINK, active && "text-fg")}
                >
                  {localeNames[option]}
                </a>
              );
            })}
          </nav>
        </div>
      </div>
    </footer>
  );
}
