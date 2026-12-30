import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";
import { cn } from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";

import { landingFaq } from "@/components/landing/landing-faq-data";
import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import { H2, LandingEyebrow, Muted, TextLink } from "@/components/site/primitives";

export function LandingFaq({ locale = "en" }: { locale?: Locale }) {
  const items = landingFaq(locale);
  return (
    <section id="faq" className={cn("scroll-mt-20 border-t bg-[#070707] py-20 md:py-28", HAIRLINE)}>
      <div className={cn(CONTAINER, "grid gap-12 lg:grid-cols-[360px_minmax(0,1fr)] lg:gap-16")}>
        <div>
          <LandingEyebrow>{m.site_landing_faq_eyebrow({}, { locale })}</LandingEyebrow>
          <H2 size="sm">{m.site_landing_faq_title({}, { locale })}</H2>
          <Muted className="mt-4 max-w-[340px]">{m.site_landing_faq_intro({}, { locale })}</Muted>
        </div>

        <div className="divide-y divide-site-light-080 border-y border-site-light-080">
          {items.map(item => (
            // Every answer and link ships in the initial HTML, and the browser keeps one open.
            <details
              key={item.id}
              id={`landing-faq-${item.id}`}
              name="landing-faq"
              className="group/faq py-1"
            >
              <summary
                className={cn(
                  "flex w-full cursor-pointer list-none items-center justify-between gap-6 py-5 text-left text-[17px]/[1.35] font-normal text-fg transition-colors hover:text-fg-strong sm:text-[18.5px] [&::-webkit-details-marker]:hidden",
                  FOCUS
                )}
              >
                <span>{item.question}</span>
                <ChevronDown
                  aria-hidden
                  className="size-4 shrink-0 text-subtle transition-transform duration-200 group-open/faq:rotate-180 group-open/faq:text-fg"
                />
              </summary>
              <div className="space-y-3.5 pr-8 pb-6">
                {item.answer.map(paragraph => (
                  <Muted key={paragraph} className="text-[15.5px]/[1.6]">
                    {paragraph}
                  </Muted>
                ))}
                {item.link ? (
                  <div className="pt-1">
                    <TextLink href={item.link.href} className="text-[14.5px]">
                      {item.link.label}
                    </TextLink>
                  </div>
                ) : null}
              </div>
            </details>
          ))}
        </div>
      </div>
    </section>
  );
}
