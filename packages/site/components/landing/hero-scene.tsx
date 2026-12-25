"use client";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";

/** The hero's moving parts: the parallax plate, the dust, the lifting copy and the tilted product window. */
import { Button, cn } from "@compozy/ui";
import { Pause, Play } from "@compozy/ui/icons";
import { m as motion, type MotionStyle } from "motion/react";
import type { ReactNode } from "react";

import { ASSET } from "@/components/landing/assets";
import { Dust } from "@/components/landing/fx/dust";
import { STEP_MS, useHeroClip } from "@/components/landing/hooks/use-hero-clip";
import { useHeroMotion } from "@/components/landing/hooks/use-hero-motion";
import { CONTAINER, type Focus } from "@/components/site/layout";
import { Camera, Plate, ProductWindow } from "@/components/site/primitives-client";

const WHOLE_FRAME: Focus = { x: 0, y: 0, w: 1 };
const DRIFT: Focus = { x: 0.012, y: 0.012, w: 0.976 };
const frames = (
  locale: Locale
): ReadonlyArray<{ src: string; alt: string; from: Focus; to: Focus }> => [
  {
    src: ASSET.heroAway,
    alt: m.site_landing_hero_away({}, { locale }),
    from: WHOLE_FRAME,
    to: DRIFT,
  },
  {
    src: ASSET.clarify,
    alt: m.site_landing_hero_choice({}, { locale }),
    from: WHOLE_FRAME,
    to: DRIFT,
  },
  {
    src: ASSET.board,
    alt: m.site_landing_hero_board({}, { locale }),
    from: WHOLE_FRAME,
    to: DRIFT,
  },
];
/** The hero window spans the page up to 1560px. */
const HERO_SIZES = "(min-width: 1560px) 1560px, 100vw";
const localizedFrames = { en: frames("en"), "pt-BR": frames("pt-BR") };

/** Stands in for the recorded hero clip: real frames, filmed in the order the clip will follow. */
function HeroClip() {
  const locale = useSiteLocale();
  const CLIP = localizedFrames[locale];
  const { frame, settled, reduced, paused, togglePaused } = useHeroClip(CLIP.length);
  return (
    <>
      {CLIP.map((item, index) => (
        <Camera
          key={item.src}
          src={item.src}
          alt={item.alt}
          active={index === frame}
          focus={index === frame && settled ? item.to : item.from}
          duration={3.4}
          sizes={HERO_SIZES}
          load={index === 0 ? "priority" : "lazy"}
        />
      ))}
      <div className="absolute inset-x-5 bottom-4 z-10 flex items-center gap-3">
        <div aria-hidden className="flex flex-1 gap-1.5">
          {CLIP.map((item, index) => (
            <span
              key={item.src}
              className="h-[3px] flex-1 overflow-hidden rounded-pill bg-site-light-150"
            >
              {index === frame && !reduced ? <FrameBar key={frame} paused={paused} /> : null}
            </span>
          ))}
        </div>
        {reduced ? null : (
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={
              paused
                ? m.site_landing_hero_play({}, { locale })
                : m.site_landing_hero_pause({}, { locale })
            }
            onClick={togglePaused}
            className="rounded-full bg-site-dark-600 backdrop-blur-md"
          >
            {paused ? <Play aria-hidden /> : <Pause aria-hidden />}
          </Button>
        )}
      </div>
    </>
  );
}

/** How long the current frame has been on screen, or a full bar while the clip is paused. */
function FrameBar({ paused }: { paused: boolean }) {
  if (paused) return <span className="block h-full bg-brand" />;
  return (
    <motion.span
      className="block h-full origin-left bg-brand"
      initial={{ scaleX: 0 }}
      animate={{ scaleX: 1 }}
      transition={{ duration: STEP_MS / 1000, ease: "linear" }}
    />
  );
}

export function HeroScene({ children }: { children: ReactNode }) {
  const { ref, reduced, desktop, flat, plateY, copyY, copyOpacity } = useHeroMotion();
  return (
    <section ref={ref} id="hero" className="relative overflow-x-clip pb-20 md:pb-32">
      <Plate
        src={ASSET.plateHero}
        style={{ y: plateY }}
        load="eager"
        className="inset-x-0 top-0 h-[1120px] w-full [mask-image:linear-gradient(180deg,black_62%,transparent)]"
      />
      {desktop && !reduced ? (
        <Dust
          count={170}
          className="absolute inset-x-0 top-0 h-[1000px] w-full [mask-image:linear-gradient(180deg,black_60%,transparent)]"
        />
      ) : null}
      <motion.div
        style={{ y: copyY, opacity: copyOpacity }}
        className={cn(CONTAINER, "relative z-10 pt-36 text-center md:pt-44")}
      >
        {children}
      </motion.div>
      <div className="relative z-20 mx-auto mt-14 w-full max-w-[1560px] px-4 [perspective:1500px] md:mt-20 md:px-8">
        <ProductWindow
          className="site-hero-tilt"
          style={{ "--hero-flat": flat, transformOrigin: "50% 0%" } as MotionStyle}
        >
          <HeroClip />
        </ProductWindow>
      </div>
    </section>
  );
}
