"use client";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_computers";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/**
 * Landing section "Your agents, on all your computers" (`remote-computers-09-computers-section`,
 * ADR-014 §2, `_uiux.md` U11). Rebuilds the three approved showcase tabs (Computers, Run on, Phone
 * access) with `@compozy/ui` primitives and site tokens.
 */
import { Tabs, TabsContent, TabsList, TabsTrigger, cn } from "@compozy/ui";
import { Globe, Route, ServerIcon, ShieldCheck, Smartphone, Terminal } from "@compozy/ui/icons";
import { useState } from "react";

import { ASSET } from "@/components/landing/assets";
import type { ShowcaseTab } from "@/components/landing/computers-data";
import { RunOnShot } from "@/components/landing/computers-run-on-shot";
import { ComputersListShot, PhoneShot } from "@/components/landing/computers-shots";
import { HREF } from "@/components/landing/content";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import {
  H2,
  LandingEyebrow,
  Muted,
  Plate,
  ProductWindow,
  TextLink,
  type Icon,
} from "@/components/site/primitives";

const showcaseTabs = (
  locale: Locale
): ReadonlyArray<{
  readonly id: ShowcaseTab;
  readonly label: string;
  readonly icon: Icon;
}> => [
  { id: "computers", label: m.site_computers_computers({}, { locale }), icon: ServerIcon },
  { id: "run-on", label: m.site_computers_run_on({}, { locale }), icon: Route },
  { id: "phone", label: m.site_computers_phone({}, { locale }), icon: Smartphone },
];

const highlights = (
  locale: Locale
): ReadonlyArray<{
  readonly icon: Icon;
  readonly title: string;
  readonly body: string;
}> => [
  {
    icon: Terminal,
    title: m.site_computers_automatic({}, { locale }),
    body: m.site_computers_checksum({}, { locale }),
  },
  {
    icon: Globe,
    title: m.site_computers_choose({}, { locale }),
    body: m.site_computers_lan({}, { locale }),
  },
  {
    icon: ShieldCheck,
    title: m.site_computers_private({}, { locale }),
    body: m.site_computers_private_body({}, { locale }),
  },
];

export function Computers({ initialTab = "computers" }: { initialTab?: ShowcaseTab }) {
  const locale = useSiteLocale();
  const [active, setActive] = useState<ShowcaseTab>(initialTab);

  return (
    <section
      id="computers"
      className={cn(
        "relative scroll-mt-16 overflow-x-clip border-t bg-[#070707] py-16 md:py-24",
        HAIRLINE
      )}
    >
      <Plate
        src={ASSET.plateOrder}
        sizes="(min-width: 1024px) 48vw, 100vw"
        className="top-0 right-[-8%] h-[280px] w-[48%] opacity-30 [mask-image:linear-gradient(90deg,transparent,black_55%),linear-gradient(180deg,black_35%,transparent)] [mask-composite:intersect]"
      />

      <div className={cn(CONTAINER, "relative")}>
        <Tabs
          value={active}
          onValueChange={value => setActive(value as ShowcaseTab)}
          className="gap-0"
        >
          <div className="grid items-end gap-5 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,0.9fr)] lg:gap-10">
            <div>
              <LandingEyebrow icon={ServerIcon} className="mb-3.5">
                {m.site_computers_remote({}, { locale })}
              </LandingEyebrow>
              <H2 size="sm">{m.site_computers_headline({}, { locale })}</H2>
            </div>

            <div className="flex flex-col gap-4 lg:items-end">
              <Muted className="max-w-[520px] text-[15.5px]/[1.5] lg:text-right">
                {m.site_computers_lead({}, { locale })}
              </Muted>
              <TabsList className="h-auto w-fit flex-wrap gap-1 rounded-[14px] border border-site-light-120 bg-[#111111] p-1 group-data-horizontal/tabs:h-auto">
                {showcaseTabs(locale).map(tab => {
                  const isSelected = tab.id === active;
                  return (
                    <TabsTrigger
                      key={tab.id}
                      value={tab.id}
                      className={cn(
                        "h-9 gap-2 rounded-[10px] px-3.5 text-[13.5px] after:hidden",
                        isSelected && "bg-site-light-100 text-fg"
                      )}
                    >
                      <span className="inline-flex items-center gap-1.5">
                        <tab.icon
                          className={cn("size-3.5 shrink-0", isSelected && "text-brand-strong")}
                          aria-hidden
                        />
                        {tab.label}
                      </span>
                    </TabsTrigger>
                  );
                })}
              </TabsList>
            </div>
          </div>

          <ProductWindow className="mt-6" aspect="min-h-[540px] lg:h-[550px]">
            <TabsContent value="computers" className="h-full">
              <ComputersListShot />
            </TabsContent>
            <TabsContent value="run-on" className="h-full">
              <RunOnShot />
            </TabsContent>
            <TabsContent value="phone" className="h-full">
              <PhoneShot />
            </TabsContent>
          </ProductWindow>
        </Tabs>

        <ul className="m-0 mt-10 grid list-none gap-8 p-0 md:grid-cols-3">
          {highlights(locale).map(item => (
            <li key={item.title} className="space-y-2">
              <item.icon className="size-5 text-brand-strong" aria-hidden />
              <p className="m-0 text-[16.5px] font-medium text-fg">{item.title}</p>
              <Muted className="text-[14.5px]/[1.55]">{item.body}</Muted>
            </li>
          ))}
        </ul>

        <div
          className={cn(
            "mt-10 flex flex-wrap items-center justify-between gap-6 border-t pt-7",
            HAIRLINE
          )}
        >
          <Muted className="max-w-[540px] text-[15px]">
            {m.site_computers_plans({}, { locale })}
          </Muted>
          <div className="flex flex-wrap items-center gap-7">
            <TextLink href={HREF.computers}>{m.site_computers_docs({}, { locale })}</TextLink>
            <TextLink href={HREF.pricing}>{m.site_computers_pricing({}, { locale })}</TextLink>
          </div>
        </div>
      </div>
    </section>
  );
}
