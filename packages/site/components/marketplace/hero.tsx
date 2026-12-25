"use client";
import * as m from "@compozy/i18n/messages/site_marketplace";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** Search is the first thing to do here: the page opens on it, among logos people already know. */
import { cn } from "@compozy/ui";
import { Search } from "@compozy/ui/icons";
import { m as motion, useScroll } from "motion/react";

import { ASSET } from "@/components/landing/assets";
import { EntryLogo } from "@/components/marketplace/entry-card";
import { useReducedMotionSafe } from "@/components/site/hooks/use-reduced-motion-safe";
import { useScrollTransform } from "@/components/site/hooks/use-scroll-transform";
import { CONTAINER } from "@/components/site/layout";
import { Entrance, Marquee } from "@/components/site/motion";
import { H1, LandingEyebrow, Lead, Plate } from "@/components/site/primitives";
import { fieldTiles, type Tile } from "@/components/marketplace/hero-field";
import type { MarketplaceCard } from "@/lib/marketplace-cards";

/** Half of the centered column, plus air: the logos live only in the gutters beside it. */
const COLUMN_HALF = "calc(50% + 380px)";

function FloatingLogo({ tile, index }: { tile: Tile; index: number }) {
  const [left, top, depth, size] = tile.slot;
  const reduced = useReducedMotionSafe();
  const { scrollY } = useScroll();
  const y = useScrollTransform(scrollY, [0, 700], reduced ? [0, 0] : [0, -170 * depth]);
  return (
    <div className="absolute" style={{ left: `${left}%`, top, transform: `translateX(-${left}%)` }}>
      <motion.div style={{ y, opacity: 0.45 + depth * 0.55 }}>
        {/* The entrance is CSS, so the served HTML shows the logos before hydration. */}
        <Entrance delay={0.15 + index * 0.05} y={24} blur={0} scale={0.7}>
          <motion.div
            animate={{ y: reduced ? 0 : [0, -9, 0] }}
            transition={
              reduced
                ? { duration: 0 }
                : {
                    duration: 6 + (index % 4),
                    delay: index * 0.2,
                    repeat: Infinity,
                    ease: "easeInOut",
                  }
            }
          >
            <EntryLogo
              entry={tile.entry}
              size={size}
              className="shadow-[inset_0_0_0_1px_rgba(255,255,255,0.12),0_24px_50px_-14px_rgba(0,0,0,0.9)]"
            />
          </motion.div>
        </Entrance>
      </motion.div>
    </div>
  );
}

export function MarketplaceHero({
  entries,
  categoryCount,
  query,
  onQuery,
}: {
  entries: readonly MarketplaceCard[];
  categoryCount: number;
  query: string;
  onQuery: (value: string) => void;
}) {
  const locale = useSiteLocale();
  const { left, right } = fieldTiles(entries);
  return (
    <section className="relative overflow-hidden pt-[150px] pb-20 md:min-h-[720px] md:pt-[190px]">
      <Plate
        src={ASSET.plateWatch}
        load="eager"
        className="inset-x-0 top-[420px] bottom-0 h-[calc(100%-420px)] w-full opacity-75 [mask-image:linear-gradient(180deg,transparent,black_26%,black_56%,transparent_100%)]"
        imageClassName="object-[50%_40%]"
      />
      <div
        aria-hidden
        className="absolute inset-x-0 top-0 mx-auto hidden h-full max-w-[1760px] xl:block"
      >
        <div className="absolute inset-y-0 left-6" style={{ right: COLUMN_HALF }}>
          {left.map((tile, index) => (
            <FloatingLogo key={tile.entry.id} tile={tile} index={index} />
          ))}
        </div>
        <div className="absolute inset-y-0 right-6" style={{ left: COLUMN_HALF }}>
          {right.map((tile, index) => (
            <FloatingLogo key={tile.entry.id} tile={tile} index={left.length + index} />
          ))}
        </div>
      </div>
      <div className={cn(CONTAINER, "relative z-10 flex flex-col items-center text-center")}>
        <LandingEyebrow>Marketplace</LandingEyebrow>
        <div className="max-w-[820px]">
          <H1>{m.site_marketplace_install({}, { locale })}</H1>
        </div>
        <Lead className="max-w-[620px]">{m.site_marketplace_intro({}, { locale })}</Lead>
        <label className="mt-10 flex h-[60px] w-full max-w-[620px] items-center gap-3.5 rounded-[18px] border border-site-light-150 bg-[#121212]/80 pr-5 pl-5 shadow-[0_30px_80px_-30px_rgba(31,135,252,0.55)] backdrop-blur-xl transition-[border-color] focus-within:border-site-light-350">
          <Search aria-hidden className="size-[18px] shrink-0 text-subtle" />
          <span className="sr-only">{m.site_marketplace_search({}, { locale })}</span>
          <input
            value={query}
            onChange={event => onQuery(event.target.value)}
            placeholder={m.site_marketplace_search_count(
              { count: entries.length.toLocaleString(locale) },
              { locale }
            )}
            className="h-full min-w-0 flex-1 bg-transparent text-[17px] text-fg outline-none placeholder:text-subtle"
          />
        </label>
        <p className="mt-5 mb-0 text-[14px] text-subtle">
          {m.site_marketplace_catalog_count(
            {
              total: entries.length.toLocaleString(locale),
              count: categoryCount.toLocaleString(locale),
            },
            { locale }
          )}
        </p>
      </div>
      <Marquee seconds={46} className="relative z-10 mt-12 xl:hidden">
        {[...left, ...right].map(tile => (
          <EntryLogo key={tile.entry.id} entry={tile.entry} size="lg" />
        ))}
      </Marquee>
    </section>
  );
}
