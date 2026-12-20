"use client";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";

/** Three supervision details as panels that open in turn; pointing at one takes over from the timer. */
import { cn } from "@compozy/ui";
import { Bookmark, GitPullRequest, Hand } from "@compozy/ui/icons";
import { m as motion } from "motion/react";
import { useEffect, useState } from "react";

import Image from "next/image";

import { ASSET } from "@/components/landing/assets";
import type { Icon } from "@/components/site/primitives";
import { useReducedMotionSafe } from "@/components/site/hooks/use-reduced-motion-safe";

const panelsFor = (
  locale: Locale
): ReadonlyArray<{
  icon: Icon;
  src: string;
  /** The capture's pixel size: it sits at its own aspect, so the box is known before it loads. */
  width: number;
  height: number;
  art: string;
  alt: string;
  text: string;
}> => [
  {
    icon: Hand,
    src: ASSET.cropApproval,
    width: 1240,
    height: 815,
    art: ASSET.ucGate,
    alt: m.site_landing_permission_alt({}, { locale }),
    text: m.site_landing_permission({}, { locale }),
  },
  {
    icon: Bookmark,
    src: ASSET.cropLater,
    width: 1400,
    height: 885,
    art: ASSET.ucBrief,
    alt: m.site_landing_move_alt({}, { locale }),
    text: m.site_landing_move({}, { locale }),
  },
  {
    icon: GitPullRequest,
    src: ASSET.cropReview,
    width: 615,
    height: 515,
    art: ASSET.plateBranch,
    alt: m.site_landing_review_alt({}, { locale }),
    text: m.site_landing_review({}, { locale }),
  },
];
const DETAIL_STEP_MS = 5200;

const panels = { en: panelsFor("en"), "pt-BR": panelsFor("pt-BR") };
export function DetailPanels() {
  const DETAIL_PANELS = panels[useSiteLocale()];
  const reduced = useReducedMotionSafe();
  const [active, setActive] = useState(0);
  const [held, setHeld] = useState(false);
  useEffect(() => {
    if (reduced || held) return;
    const timer = window.setInterval(
      () => setActive(current => (current + 1) % DETAIL_PANELS.length),
      DETAIL_STEP_MS
    );
    return () => window.clearInterval(timer);
  }, [reduced, held, DETAIL_PANELS.length]);
  return (
    <div
      className="flex flex-col gap-4 lg:h-[640px] lg:flex-row"
      onPointerLeave={() => setHeld(false)}
    >
      {DETAIL_PANELS.map((panel, index) => {
        const on = index === active;
        return (
          <button
            key={panel.text}
            type="button"
            aria-pressed={on}
            onPointerEnter={() => {
              setActive(index);
              setHeld(true);
            }}
            onFocus={() => {
              setActive(index);
              setHeld(true);
            }}
            onClick={() => setActive(index)}
            className={cn(
              "group relative h-[520px] min-w-0 cursor-pointer lg:basis-0 overflow-hidden rounded-[26px] border bg-black text-left transition-[flex-grow,border-color] duration-700 ease-[cubic-bezier(0.16,1,0.3,1)] focus-visible:outline-none focus-visible:shadow-focus-ring lg:h-auto",
              on ? "border-site-light-250 lg:grow-[2.7]" : "border-site-light-100 lg:grow"
            )}
          >
            <Image
              src={panel.art}
              alt=""
              aria-hidden
              fill
              sizes="(min-width: 1024px) 50vw, 100vw"
              draggable={false}
              className={cn(
                "object-cover transition-opacity duration-700",
                on ? "opacity-70" : "opacity-40"
              )}
            />
            <div
              aria-hidden
              className="absolute inset-0 bg-[linear-gradient(180deg,rgba(10,10,10,0.1)_40%,rgba(10,10,10,0.94)_84%)]"
            />
            <div className="absolute inset-x-6 top-6 bottom-[150px] flex items-center justify-center">
              <Image
                src={panel.src}
                alt={panel.alt}
                width={panel.width}
                height={panel.height}
                sizes="(min-width: 1024px) 640px, 100vw"
                draggable={false}
                className={cn(
                  "max-h-full max-w-full rounded-[14px] border border-site-light-150 object-contain shadow-[0_30px_80px_-10px_#000] transition-[opacity,transform] duration-700 ease-[cubic-bezier(0.16,1,0.3,1)]",
                  on ? "scale-100 opacity-100" : "scale-[0.92] opacity-30"
                )}
              />
            </div>
            <div className="absolute inset-x-7 bottom-7">
              <panel.icon
                className={cn("size-6 transition-colors", on ? "text-brand-strong" : "text-fg/60")}
                aria-hidden
              />
              <p className="m-0 mt-3 max-w-[520px] font-display text-[21px]/[1.2] tracking-[-0.015em] text-fg md:text-[25px]/[1.18]">
                {panel.text}
              </p>
            </div>
            {on && !held && !reduced ? (
              <motion.span
                key={active}
                aria-hidden
                className="absolute inset-x-0 bottom-0 h-[2px] origin-left bg-[linear-gradient(90deg,#1f87fc,#1df0d7)]"
                initial={{ scaleX: 0 }}
                animate={{ scaleX: 1 }}
                transition={{ duration: DETAIL_STEP_MS / 1000, ease: "linear" }}
              />
            ) : null}
          </button>
        );
      })}
    </div>
  );
}
