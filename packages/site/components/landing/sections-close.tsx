import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";
/** Closing: the side-by-side comparison, install, and the final call to action. */
import { Tabs, TabsContent, TabsList, TabsTrigger, cn } from "@compozy/ui";
import { Download, Star } from "@compozy/ui/icons";

import {
  comparedValue,
  comparisonDate,
  COMPARE_COLUMNS,
  comparisonRows,
  COMPARE_SOURCES,
  HREF,
  INSTALL_COMMAND,
  installSteps,
  OFFICIAL_INSTALL_METHODS,
} from "@/components/landing/content";
import { ScrollRegion } from "@/components/docs/scroll-region";
import { FinalScene } from "@/components/landing/final-scene";
import { PopCheck } from "@/components/landing/pop-check";
import { Typed } from "@/components/landing/typed";
import { CONTAINER } from "@/components/site/layout";
import { Reveal, ScrollWords } from "@/components/site/motion";
import {
  H2,
  InstallCommand,
  LandingEyebrow,
  Lead,
  Muted,
  PrimaryCta,
  SecondaryCta,
  TextLink,
} from "@/components/site/primitives";
import { siteConfig } from "@/lib/site-config";

export function Comparison({ locale = "en" }: { locale?: Locale }) {
  const rows = comparisonRows(locale);
  return (
    <section id="comparison" className="relative bg-[#f4f4f1] py-24 text-[#0a0a0a] md:py-44">
      <div className={CONTAINER}>
        <div className="max-w-[860px]">
          <p className="m-0 mb-6 inline-flex rounded-pill border border-site-dark-150 px-3.5 py-1.5 font-mono text-[12.5px]">
            {m.site_landing_side({}, { locale })}
          </p>
          <h2 className="m-0 font-display text-[38px]/[1.06] font-normal tracking-[-0.03em] md:text-[80px]/[1]">
            {m.site_landing_compare({}, { locale })}
          </h2>
          <p className="m-0 mt-6 text-[18px]/[1.5] text-site-dark-600 md:text-[21px]/[1.45]">
            {m.site_landing_comparison_body({}, { locale })}
          </p>
        </div>
        <ScrollRegion content="table" className="mt-14 md:mt-20">
          <table className="w-full min-w-[860px] border-collapse text-left text-[16px] leading-[normal]">
            <thead>
              <tr>
                <th scope="col" className="w-[36%] pb-5 font-normal">
                  <span className="sr-only">{m.site_landing_piece({}, { locale })}</span>
                </th>
                <th
                  scope="col"
                  className="rounded-t-[16px] bg-[#2448e6] px-4 py-5 text-center font-medium text-white"
                >
                  CompozyOS
                </th>
                {COMPARE_COLUMNS.map(column => (
                  <th
                    key={column}
                    scope="col"
                    className="px-4 pb-5 text-center font-normal text-site-dark-550"
                  >
                    {column === "DIY stack" ? m.site_landing_stack({}, { locale }) : column}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, index) => (
                <tr
                  key={row.label}
                  className="border-t border-site-dark-100 transition-colors hover:bg-site-dark-030"
                >
                  <th scope="row" className="py-6 pr-6 font-normal text-[#0a0a0a]">
                    {row.label}
                  </th>
                  <td
                    className={cn(
                      "bg-[#2448e6] px-4 text-center text-white",
                      index === rows.length - 1 && "rounded-b-[16px]"
                    )}
                  >
                    {row.compozy === "check" ? (
                      <PopCheck index={index} />
                    ) : (
                      <span className="font-mono text-[13px] font-medium text-white">
                        {row.compozy}
                      </span>
                    )}
                  </td>
                  {COMPARE_COLUMNS.map(column => (
                    <td
                      key={column === "DIY stack" ? m.site_landing_stack({}, { locale }) : column}
                      className="px-4 text-center font-mono text-[12.5px] text-site-dark-600"
                    >
                      {comparedValue(row, column)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
        <p className="m-0 mt-10 max-w-[760px] text-[16px]/[1.5] text-site-dark-700">
          {m.site_landing_why({}, { locale })}
        </p>
        <TextLink href={HREF.compare} className="mt-4 text-[#0a0a0a]">
          {m.site_landing_compare_more({}, { locale })}
        </TextLink>
        <p className="m-0 mt-3 text-[13px] text-site-dark-600">
          {m.site_landing_checked({}, { locale })}{" "}
          {Object.entries(COMPARE_SOURCES).map(([name, href], index, all) => (
            <span key={name}>
              <a
                href={href}
                target="_blank"
                rel="noreferrer"
                className="underline decoration-site-dark-200 underline-offset-2 hover:text-[#0a0a0a]"
              >
                {name}
              </a>
              {index < all.length - 2
                ? ", "
                : index === all.length - 2
                  ? m.site_landing_and({}, { locale })
                  : ""}
            </span>
          ))}{" "}
          {m.site_landing_on({}, { locale })} {comparisonDate(locale)}.
        </p>
      </div>
    </section>
  );
}

const TAB = "h-11 rounded-[12px] px-4 text-[14.5px] after:hidden data-[active]:bg-site-light-100";

export function Install({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="install" className="relative py-24 md:py-44">
      <div className={cn(CONTAINER, "grid gap-14 lg:grid-cols-[1fr_1.15fr] lg:gap-20")}>
        <div>
          <Reveal>
            <LandingEyebrow>{m.site_landing_getting_started({}, { locale })}</LandingEyebrow>
          </Reveal>
          <H2>
            <ScrollWords text={m.site_landing_install({}, { locale })} />
          </H2>
          <Reveal>
            <Lead>{m.site_landing_install_body({}, { locale })}</Lead>
          </Reveal>
        </div>
        <Reveal>
          <div className="overflow-hidden rounded-[22px] border border-site-light-120 bg-[#101010] shadow-[0_0_120px_-40px_rgba(31,135,252,0.6)]">
            <Tabs defaultValue="Desktop" className="gap-0">
              <div className="border-b border-site-light-100 p-2">
                <TabsList className="flex-wrap gap-1 border-b-0 group-data-horizontal/tabs:h-auto">
                  {["Desktop", ...OFFICIAL_INSTALL_METHODS.map(method => method.id)].map(id => (
                    <TabsTrigger key={id} value={id} className={TAB}>
                      {id === "Installer" ? m.site_landing_installer({}, { locale }) : id}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </div>
              <TabsContent
                value="Desktop"
                keepMounted
                className="flex min-h-[132px] flex-wrap items-center gap-6 p-7 data-[hidden]:hidden"
              >
                <PrimaryCta icon={Download} href={HREF.download}>
                  {m.site_landing_download({}, { locale })}
                </PrimaryCta>
                <TextLink href={HREF.download}>
                  {m.site_landing_platforms_link({}, { locale })}
                </TextLink>
              </TabsContent>
              {OFFICIAL_INSTALL_METHODS.map(method => (
                <TabsContent
                  key={method.id}
                  value={method.id}
                  keepMounted
                  className="min-h-[132px] p-7 data-[hidden]:hidden"
                >
                  <InstallCommand command={method.command} className="w-full justify-between" />
                </TabsContent>
              ))}
            </Tabs>
            <ol className="m-0 list-none border-t border-site-light-100 p-0">
              {installSteps(locale).map((step, index) => (
                <li
                  key={step.command}
                  className={cn("flex gap-4 p-7", index > 0 && "border-t border-site-light-100")}
                >
                  <span
                    className={cn(
                      "grid size-8 shrink-0 place-items-center rounded-full font-mono text-[13px]",
                      index === 0 ? "bg-brand text-brand-ink" : "bg-site-light-100 text-fg"
                    )}
                  >
                    {index + 1}
                  </span>
                  <div className="min-w-0">
                    <p className="m-0 text-[17px] text-fg">{step.title}</p>
                    <p className="m-0 mt-2 font-mono text-[15px] break-words text-brand-strong">
                      {index === 0 ? <Typed text={step.command} /> : step.command}
                    </p>
                    {step.note ? <Muted className="mt-1">{step.note}</Muted> : null}
                  </div>
                </li>
              ))}
            </ol>
          </div>
        </Reveal>
      </div>
    </section>
  );
}

export function FinalCta({ locale = "en" }: { locale?: Locale }) {
  return (
    <FinalScene>
      <div className={cn(CONTAINER, "relative")}>
        <div className="max-w-[860px]">
          <H2 size="xl">
            <ScrollWords text={m.site_landing_keep({}, { locale })} />
          </H2>
          <Reveal>
            <Lead className="max-w-[580px] text-fg/80">
              {m.site_landing_keep_body({}, { locale })}
            </Lead>
            <div className="mt-10 flex flex-wrap gap-3">
              <PrimaryCta icon={Download} href={HREF.download}>
                {m.site_landing_download({}, { locale })}
              </PrimaryCta>
              <SecondaryCta icon={Star} href={siteConfig.repoUrl}>
                {m.site_landing_star({}, { locale })}
              </SecondaryCta>
            </div>
            <InstallCommand command={INSTALL_COMMAND} className="mt-4" />
          </Reveal>
        </div>
      </div>
    </FinalScene>
  );
}
