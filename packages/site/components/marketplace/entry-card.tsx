"use client";
import * as m from "@compozy/i18n/messages/site_marketplace";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** Logo tile and catalog card, on the shipped CatalogCard. */
import { CatalogCard, cn } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";
import Image from "next/image";
import Link from "@/components/site/site-link";
import { useState } from "react";

import { categoryLabel, firstSentence, type MarketplaceCard } from "@/lib/marketplace-cards";

const SIZE = {
  sm: "size-10 rounded-[11px]",
  md: "size-12 rounded-[13px]",
  lg: "size-[72px] rounded-[18px]",
  xl: "size-[88px] rounded-[22px]",
};

const TILE_PX = { sm: 40, md: 48, lg: 72, xl: 88 };
/** The icon renders at two thirds of its tile unless it bleeds. */
const ICON_PX = { sm: 26, md: 32, lg: 48, xl: 58 };

type LogoSize = keyof typeof SIZE;

export function EntryLogo({
  entry,
  size = "md",
  priority = false,
  className,
}: {
  entry: Pick<MarketplaceCard, "name" | "icon"> & Partial<Pick<MarketplaceCard, "bleed" | "light">>;
  size?: LogoSize;
  priority?: boolean;
  className?: string;
}) {
  const [failed, setFailed] = useState<string | null>(null);
  const base = cn(
    "relative grid shrink-0 place-items-center overflow-hidden shadow-[inset_0_0_0_1px_rgba(255,255,255,0.1)]",
    SIZE[size],
    className
  );
  if (!entry.icon || entry.icon === failed) {
    return (
      <span
        aria-hidden
        data-rung="monogram"
        className={cn(
          base,
          "bg-[linear-gradient(135deg,#242424,#141414)] font-display text-[45%] text-fg/80"
        )}
        style={{ fontSize: size === "xl" ? 38 : size === "lg" ? 30 : 20 }}
      >
        {entry.name.slice(0, 1).toUpperCase()}
      </span>
    );
  }
  return (
    <span
      aria-hidden
      data-rung="icon"
      className={cn(base, entry.light ? "bg-white" : "bg-[#1c1c1c]")}
    >
      {/* Positioned in the tile, so both percentages resolve against its square box: a non-square
          icon in normal flow takes its height from its own aspect instead. */}
      <Image
        src={entry.icon}
        alt=""
        width={entry.bleed ? TILE_PX[size] : ICON_PX[size]}
        height={entry.bleed ? TILE_PX[size] : ICON_PX[size]}
        draggable={false}
        loading={priority ? "eager" : "lazy"}
        fetchPriority={priority ? "high" : undefined}
        referrerPolicy="no-referrer"
        onError={() => setFailed(entry.icon)}
        className={cn(
          "absolute object-contain",
          entry.bleed ? "inset-0 size-full" : "inset-[17%] size-[66%]"
        )}
      />
    </span>
  );
}

export function EntryCard({
  entry,
  showCategory = false,
  headingLevel = "h3",
}: {
  entry: MarketplaceCard;
  showCategory?: boolean;
  headingLevel?: "h3" | "h4";
}) {
  const locale = useSiteLocale();
  const Heading = headingLevel;
  const byline = showCategory
    ? categoryLabel(entry.category, locale)
    : entry.author
      ? m.site_marketplace_author({ author: entry.author }, { locale })
      : null;
  return (
    <CatalogCard
      actionable
      className="group/card relative min-h-[148px] gap-3.5 rounded-[16px] border border-site-light-070 bg-site-light-025 p-5 shadow-none transition-[background-color,border-color,transform] duration-300 hover:-translate-y-0.5 hover:border-site-light-150 hover:bg-site-light-050"
    >
      <div className="flex items-center gap-3.5">
        <EntryLogo entry={entry} />
        <div className="min-w-0">
          <Heading className="m-0 truncate text-[16px]/[1.3] font-medium text-fg">
            <Link
              href={entry.href}
              className="cursor-pointer truncate bg-transparent p-0 text-left font-medium text-fg outline-none after:absolute after:inset-0 after:rounded-[16px] focus-visible:after:ring-2 focus-visible:after:ring-brand"
            >
              {entry.name}
            </Link>
          </Heading>
          {byline ? <p className="m-0 truncate text-[13px]/[1.4] text-subtle">{byline}</p> : null}
        </div>
        <ArrowUpRight
          aria-hidden
          className="absolute top-3.5 right-3.5 size-4 text-fg/0 transition-colors duration-300 group-hover/card:text-fg/60"
        />
      </div>
      <p className="m-0 line-clamp-2 text-[14px]/[1.5] text-muted-foreground">
        {firstSentence(entry.description)}
      </p>
    </CatalogCard>
  );
}
