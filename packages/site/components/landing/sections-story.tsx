import * as m from "@compozy/i18n/messages/site_landing_examples";
import type { Locale } from "@compozy/i18n";
/** The problem (a pile of terminals) and the answer (agents that check in on their own). */
import { cn } from "@compozy/ui";

import { ASSET } from "@/components/landing/assets";
import { HREF } from "@/components/landing/content";
import { Pinned } from "@/components/landing/pinned";
import {
  beatsFor,
  FALLBACK_WINDOW,
  PANES,
  pileLine,
  beatSizes,
} from "@/components/landing/story-data";
import { AlwaysOnStage, Faces, ProblemStage } from "@/components/landing/story-stages";
import { TerminalPane } from "@/components/landing/terminal-pane";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { Reveal, ScrollWords } from "@/components/site/motion";
import {
  Camera,
  H2,
  LandingEyebrow,
  Lead,
  Muted,
  PrimaryCta,
  ProductWindow,
  Shot,
  Small,
} from "@/components/site/primitives";

function ProblemFallback({ locale = "en" }: { locale?: Locale }) {
  return (
    <div className={cn(CONTAINER, "mt-14 pb-24")}>
      <div className="grid gap-3 sm:grid-cols-2">
        {PANES.map(pane => (
          <TerminalPane key={pane.id} pane={pane} />
        ))}
      </div>
      <Shot
        src={ASSET.boardCrop}
        alt={m.site_landing_examples_single_board({}, { locale })}
        className="mt-5"
      />
      <p className="m-0 mt-10 font-display text-[30px]/[1.15] tracking-[-0.02em] text-fg">
        {pileLine(locale)}
      </p>
    </div>
  );
}

export function Problem({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="problem" className={cn("relative border-t", HAIRLINE)}>
      <div className={cn(CONTAINER, "pt-24 md:pt-44")}>
        <Reveal>
          <LandingEyebrow>{m.site_landing_examples_problem({}, { locale })}</LandingEyebrow>
        </Reveal>
        <H2 size="lg" className="max-w-[1100px]">
          <ScrollWords text={m.site_landing_examples_bottleneck({}, { locale })} />
        </H2>
        <Reveal>
          <Lead className="max-w-[780px]">{m.site_landing_examples_many({}, { locale })}</Lead>
        </Reveal>
      </div>
      <Pinned stage={<ProblemStage />} fallback={<ProblemFallback locale={locale} />} />
    </section>
  );
}

function AlwaysOnFallback({ locale = "en" }: { locale?: Locale }) {
  return (
    <div className={cn(CONTAINER, "mt-14 space-y-10")}>
      {beatsFor(locale).map(beat => (
        <div key={beat.label}>
          <h3 className="m-0 flex items-center gap-2.5 text-[18px] font-normal text-fg">
            <beat.icon className="size-[18px] text-brand-strong" aria-hidden />
            {beat.label}
          </h3>
          <Muted className="mt-2 mb-5">{beat.body}</Muted>
          <ProductWindow>
            <Camera
              src={beat.src}
              alt={beat.alt}
              focus={beat.focus}
              sizes={beatSizes(FALLBACK_WINDOW, beat.focus)}
            />
          </ProductWindow>
        </div>
      ))}
    </div>
  );
}

export function AlwaysOn({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="always-on" className={cn("relative border-t bg-[#070707]", HAIRLINE)}>
      <div
        className={cn(CONTAINER, "grid gap-10 pt-24 md:pt-44 lg:grid-cols-[1.15fr_1fr] lg:gap-20")}
      >
        <div>
          <Reveal>
            <LandingEyebrow>{m.site_landing_examples_always({}, { locale })}</LandingEyebrow>
          </Reveal>
          <H2 size="lg">
            <ScrollWords text={m.site_landing_examples_autonomous({}, { locale })} />
          </H2>
        </div>
        <Reveal className="lg:pt-14">
          <Lead className="mt-0">{m.site_landing_examples_autonomous_body({}, { locale })}</Lead>
          <div className="mt-8">
            <Faces />
          </div>
        </Reveal>
      </div>
      <div className={cn(CONTAINER, "mt-14 md:mt-20")}>
        <Reveal>
          <Shot src={ASSET.agents} alt={m.site_landing_examples_agents_alt({}, { locale })} />
        </Reveal>
      </div>
      <Pinned stage={<AlwaysOnStage />} fallback={<AlwaysOnFallback locale={locale} />} />
      <div className={cn(CONTAINER, "pt-16 pb-24 md:pb-40")}>
        <div
          className={cn(
            "flex flex-wrap items-center justify-between gap-8 border-t pt-10",
            HAIRLINE
          )}
        >
          <div className="max-w-[560px] space-y-2">
            <Muted>{m.site_landing_examples_notes({}, { locale })}</Muted>
            <Muted>{m.site_landing_examples_watchers({}, { locale })}</Muted>
          </div>
          <div className="flex flex-col items-start gap-3 md:items-end">
            <PrimaryCta href={HREF.alwaysOn}>
              {m.site_landing_examples_create_agent({}, { locale })}
            </PrimaryCta>
            <Small>{m.site_landing_examples_requirements({}, { locale })}</Small>
          </div>
        </div>
      </div>
    </section>
  );
}
