import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";
/** Everything else that comes built in: feature tabs over one window, then the smaller details. */
import { cn } from "@compozy/ui";

import { ASSET } from "@/components/landing/assets";
import { DetailsRail } from "@/components/landing/details-rail";
import { FeatureTabs } from "@/components/landing/feature-tabs";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { Reveal, ScrollWords } from "@/components/site/motion";
import { H2, LandingEyebrow, Plate } from "@/components/site/primitives";

export function BuiltIn({ locale = "en" }: { locale?: Locale }) {
  return (
    <section
      id="features"
      className={cn("relative overflow-x-clip border-t bg-[#070707] py-24 md:py-44", HAIRLINE)}
    >
      <Plate
        src={ASSET.plateTerrain}
        className="inset-x-0 top-[420px] h-[900px] w-full opacity-80 [mask-image:linear-gradient(180deg,transparent,black_30%,black_70%,transparent)]"
      />
      <div className={cn(CONTAINER, "relative")}>
        <div className="text-center">
          <Reveal>
            <LandingEyebrow>{m.site_landing_built_in({}, { locale })}</LandingEyebrow>
          </Reveal>
          <H2 size="lg">
            <ScrollWords text={m.site_landing_comes_with({}, { locale })} />
          </H2>
        </div>
        <FeatureTabs />
      </div>
      <DetailsRail />
    </section>
  );
}
