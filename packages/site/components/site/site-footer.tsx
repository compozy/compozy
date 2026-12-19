"use client";

import * as messages from "@compozy/i18n/messages/site";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** The one-line marketing footer from the landing draft. */
import { Logo, cn } from "@compozy/ui";
import Link from "@/components/site/site-link";

import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import { siteConfig } from "@/lib/site-config";
import { legalNav, marketingNav } from "@/lib/site-nav";

const LINK = cn(
  "rounded-[4px] text-[14px] text-muted-foreground transition-colors hover:text-fg",
  FOCUS
);

export function SiteFooter() {
  const locale = useSiteLocale();
  return (
    <footer className={cn("border-t", HAIRLINE)}>
      <div
        className={cn(
          CONTAINER,
          "flex flex-col gap-6 py-9 lg:flex-row lg:items-center lg:justify-between"
        )}
      >
        <Link
          href="/"
          aria-label={messages.site_home({}, { locale })}
          className={cn("flex self-start rounded-[8px] lg:self-auto", FOCUS)}
        >
          <Logo variant="logo" decorative className="h-[22px]" />
        </Link>
        <nav
          aria-label={messages.site_footer({}, { locale })}
          className="flex flex-wrap items-center gap-x-6 gap-y-3"
        >
          {marketingNav(locale).map(link => (
            <Link key={link.href} href={link.href} className={LINK}>
              {link.label}
            </Link>
          ))}
          <a href={siteConfig.githubUrl} target="_blank" rel="noopener noreferrer" className={LINK}>
            GitHub
          </a>
          <span aria-hidden className="hidden h-3.5 w-px bg-site-light-150 sm:inline-block" />
          {legalNav(locale).map(link => (
            <Link key={link.href} href={link.href} className={LINK}>
              {link.label}
            </Link>
          ))}
        </nav>
        <p className="m-0 shrink-0 text-[14px] text-muted-foreground">
          {messages.site_tagline({}, { locale })}
        </p>
      </div>
    </footer>
  );
}
