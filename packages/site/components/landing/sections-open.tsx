import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";
/** Hero and the agents CompozyOS runs. */
import { cn } from "@compozy/ui";
import { Download } from "@compozy/ui/icons";

import {
  heroCategory,
  heroHeadline,
  heroSubhead,
  HREF,
  INSTALL_COMMAND,
} from "@/components/landing/content";
import { HeroScene } from "@/components/landing/hero-scene";
import { ProviderMarquees } from "@/components/landing/provider-marquees";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { CountUp, Entrance, Reveal, WordsIn } from "@/components/site/motion";
import {
  H1,
  H2,
  InstallCommand,
  LandingEyebrow,
  Lead,
  Muted,
  PrimaryCta,
  Small,
  TextLink,
} from "@/components/site/primitives";

export function Hero({ locale = "en" }: { locale?: Locale }) {
  return (
    <HeroScene>
      <Entrance y={10}>
        <LandingEyebrow>{heroCategory(locale)}</LandingEyebrow>
      </Entrance>
      <div className="mx-auto max-w-[1080px]">
        <H1>
          <WordsIn text={heroHeadline(locale)} delay={0.1} />
        </H1>
      </div>
      <Entrance delay={0.55} y={16}>
        <Lead className="mx-auto max-w-[720px]">{heroSubhead(locale)}</Lead>
      </Entrance>
      <Entrance delay={0.75} y={16}>
        <div className="mt-10 flex flex-wrap items-center justify-center gap-3">
          <PrimaryCta icon={Download} href={HREF.download}>
            {m.site_landing_download_mac({}, { locale })}
          </PrimaryCta>
          <InstallCommand command={INSTALL_COMMAND} />
        </div>
        <div className="mt-6 flex flex-col items-center gap-3">
          <TextLink href={HREF.docs}>{m.site_landing_runtime_docs({}, { locale })}</TextLink>
          <Small className="text-fg/45">{m.site_landing_platforms({}, { locale })}</Small>
        </div>
      </Entrance>
    </HeroScene>
  );
}

export function Providers({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="providers" className={cn("relative border-t py-24 md:py-40", HAIRLINE)}>
      <div className={cn(CONTAINER, "grid items-end gap-10 lg:grid-cols-[1.25fr_1fr] lg:gap-24")}>
        <Reveal>
          <H2 size="md">{m.site_landing_providers({}, { locale })}</H2>
          <Lead className="max-w-[620px]">{m.site_landing_providers_body({}, { locale })}</Lead>
        </Reveal>
        <Reveal delay={0.15}>
          <p className="m-0 font-display text-[88px] leading-none tracking-[-0.04em] text-fg md:text-[128px]">
            <CountUp value={BUILTIN_PROVIDER_COUNT} />
          </p>
          <p className="m-0 mt-2 font-mono text-[13px] text-muted-foreground">
            {m.site_landing_integrations({}, { locale })}
          </p>
        </Reveal>
      </div>
      <ProviderMarquees />
      <div className={cn(CONTAINER, "mt-12 flex flex-wrap items-center justify-between gap-5")}>
        <Muted>{m.site_landing_subscriptions({}, { locale })}</Muted>
        <TextLink href={HREF.providers}>{m.site_landing_supported({}, { locale })}</TextLink>
      </div>
    </section>
  );
}
