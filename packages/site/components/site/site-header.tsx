"use client";

import * as messages from "@compozy/i18n/messages/site";
import { SiteLanguageSwitch } from "@/components/site/site-locale";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** The floating marketing header from the landing draft: it compacts on scroll and draws the reading progress. */
import { Logo, cn } from "@compozy/ui";
import { Star, X } from "@compozy/ui/icons";
import { Menu } from "lucide-react";
import { m } from "motion/react";
import Link from "@/components/site/site-link";
import { useId } from "react";

import { useCompactHeader } from "@/components/site/hooks/use-compact-header";
import { useSiteMenu } from "@/components/site/hooks/use-site-menu";
import { useGithubStarCount } from "@/components/site/hooks/use-github-star-count";
import { BEAM_X, FOCUS } from "@/components/site/layout";
import { siteConfig } from "@/lib/site-config";
import { marketingNav, isCurrentSection } from "@/lib/site-nav";

function StarButton() {
  const locale = useSiteLocale();
  const stars = useGithubStarCount();
  return (
    <a
      href={siteConfig.repoUrl}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        "inline-flex h-10 min-w-10 shrink-0 items-center justify-center gap-1.5 rounded-[11px] border border-site-light-150 bg-site-light-050 px-3 text-[13.5px] text-fg transition-colors hover:bg-site-light-100 sm:min-w-[108px] sm:px-3.5 lg:h-9",
        locale === "pt-BR" ? "lg:min-w-[256px]" : "lg:min-w-[216px]",
        FOCUS
      )}
    >
      {/* On the narrowest phones only the star shows, so the menu button is never clipped. */}
      <Star className="size-3.5" aria-hidden />{" "}
      <span className="max-lg:sr-only">{messages.site_star({}, { locale })}</span>
      {stars === null ? null : (
        <span className="ml-2 hidden border-l border-site-light-150 pl-3 font-mono text-[12.5px] text-muted-foreground tabular-nums sm:inline">
          {stars.toLocaleString(locale)}
        </span>
      )}
    </a>
  );
}

function NavLink({
  href,
  label,
  current,
  onNavigate,
  inBar = false,
  className,
}: {
  href: string;
  label: string;
  current: boolean;
  onNavigate?: () => void;
  /**
   * In the header bar the link stretches to the bar's full height, so an outer focus ring would be
   * cut by the bar's clipping; the ring goes around the label instead.
   */
  inBar?: boolean;
  className?: string;
}) {
  return (
    <Link
      href={href}
      aria-current={current ? "page" : undefined}
      onClick={onNavigate}
      className={cn(
        "relative flex items-center rounded-[6px] text-[14px] transition-colors",
        current ? "text-fg" : "text-fg/70 hover:text-fg",
        inBar ? "group/nav outline-none" : FOCUS,
        className
      )}
    >
      {inBar ? (
        <span className="-mx-1.5 rounded-[6px] px-1.5 py-0.5 group-focus-visible/nav:ring-2 group-focus-visible/nav:ring-brand">
          {label}
        </span>
      ) : (
        label
      )}
      {current ? (
        <span
          aria-hidden
          className={cn("absolute inset-x-0 bottom-0 h-0.5 rounded-full", BEAM_X)}
        />
      ) : null}
    </Link>
  );
}

export function SiteHeader() {
  const locale = useSiteLocale();
  const { compact, progress } = useCompactHeader();
  const { pathname, open, buttonRef, close, toggle } = useSiteMenu();
  const panelId = useId();
  const solid = compact || open;
  return (
    <header className="fixed inset-x-0 top-0 z-50 flex flex-col items-center px-4 pt-3">
      <div
        className={cn(
          "relative flex h-14 w-full items-center justify-between gap-2 sm:gap-3 overflow-hidden rounded-[18px] border pr-2.5 pl-2.5 sm:pl-5 transition-[max-width,background-color,border-color,backdrop-filter] duration-500",
          solid
            ? "max-w-[1060px] border-site-light-120 bg-[#101010]/75 backdrop-blur-2xl"
            : "max-w-[1280px] border-transparent bg-transparent"
        )}
      >
        <Link
          href="/"
          aria-label={messages.site_home({}, { locale })}
          onClick={close}
          className={cn("flex shrink-0 rounded-[8px]", FOCUS)}
        >
          <Logo variant="logo" decorative className="h-[22px]" />
        </Link>
        <nav
          aria-label={messages.site_navigation({}, { locale })}
          className="hidden gap-4 self-stretch lg:flex"
        >
          {marketingNav(locale).map(link => (
            <NavLink
              key={link.href}
              href={link.href}
              label={link.label}
              current={isCurrentSection(pathname, link.href)}
              inBar
            />
          ))}
        </nav>
        <div className="flex shrink-0 items-center gap-2">
          <SiteLanguageSwitch />
          <StarButton />
          <button
            ref={buttonRef}
            type="button"
            aria-label={
              open
                ? messages.site_close_menu({}, { locale })
                : messages.site_open_menu({}, { locale })
            }
            aria-expanded={open}
            aria-controls={panelId}
            onClick={toggle}
            className={cn(
              "inline-flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-[10px] border border-site-light-120 bg-transparent text-fg/80 transition-colors hover:text-fg lg:hidden",
              FOCUS
            )}
          >
            {open ? <X className="size-4" aria-hidden /> : <Menu className="size-4" aria-hidden />}
          </button>
        </div>
        <m.span
          aria-hidden
          style={{ scaleX: progress }}
          className={cn(
            "absolute inset-x-0 bottom-0 h-px origin-left bg-[linear-gradient(90deg,#1f87fc,#1df0d7)] transition-opacity",
            compact ? "opacity-100" : "opacity-0"
          )}
        />
      </div>
      <nav
        id={panelId}
        aria-label={messages.site_menu({}, { locale })}
        hidden={!open}
        className="mt-2 w-full max-w-[1060px] rounded-[18px] border border-site-light-120 bg-[#101010]/95 p-2 backdrop-blur-2xl lg:hidden"
      >
        <ul className="m-0 flex list-none flex-col p-0">
          {marketingNav(locale).map(link => (
            <li key={link.href} className="border-b border-site-light-080 last:border-b-0">
              <NavLink
                href={link.href}
                label={link.label}
                current={isCurrentSection(pathname, link.href)}
                onNavigate={close}
                className="h-12 px-3 text-[15px]"
              />
            </li>
          ))}
        </ul>
      </nav>
    </header>
  );
}
