import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_compare";
import { cn } from "@compozy/ui";
import { Check, Download, Scale } from "@compozy/ui/icons";

import { ScrollRegion } from "@/components/docs/scroll-region";
import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import {
  H1,
  H2,
  H3,
  LandingEyebrow,
  Lead,
  Muted,
  PrimaryCta,
  SecondaryCta,
  Small,
  TextLink,
} from "@/components/site/primitives";
import Link from "@/components/site/site-link";
import {
  BUILTIN_PROVIDER_COUNT,
  COMPARE_COLUMNS,
  COMPARE_SOURCES,
  comparedValue,
  comparisonDate,
  comparisonRows,
  diyStackLayers,
  goodFitPoints,
  operatingModels,
  otherLanePoints,
} from "./compare-data";

function CompareHero({ locale }: { locale: Locale }) {
  return (
    <section className={cn("border-b pb-16 md:pb-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <nav
          aria-label={m.site_compare_breadcrumb_nav({}, { locale })}
          className="mb-8 text-[13.5px] text-muted-foreground"
        >
          <ol className="m-0 flex list-none flex-wrap items-center gap-2 p-0">
            <li>
              <Link href="/" className={cn("transition-colors hover:text-fg", FOCUS)}>
                {m.site_compare_breadcrumb_home({}, { locale })}
              </Link>
            </li>
            <li aria-hidden className="text-subtle">
              /
            </li>
            <li aria-current="page" className="text-fg">
              {m.site_compare_breadcrumb_page({}, { locale })}
            </li>
          </ol>
        </nav>

        <div className="max-w-[840px]">
          <LandingEyebrow icon={Scale}>
            {m.site_compare_eyebrow({}, { locale })}
          </LandingEyebrow>
          <div className="[&_h1]:md:text-[68px] [&_h1]:md:leading-[1.02]">
            <H1>{m.site_compare_title({}, { locale })}</H1>
          </div>
          <Lead className="max-w-[740px]">{m.site_compare_lead({}, { locale })}</Lead>
        </div>
      </div>
    </section>
  );
}

function DiyLayersSection({ locale }: { locale: Locale }) {
  const diyLayers = diyStackLayers(locale);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="max-w-[760px]">
          <H2 size="sm">{m.site_compare_diy_heading({}, { locale })}</H2>
          <Muted className="mt-4">{m.site_compare_diy_lead({}, { locale })}</Muted>
        </div>

        <ScrollRegion content="table" className="mt-10">
          <table className="w-full min-w-[780px] border-collapse text-left text-[15px]">
            <thead>
              <tr className={cn("border-b text-[12.5px] text-muted-foreground", HAIRLINE)}>
                <th scope="col" className="w-[24%] py-3.5 pr-5 font-medium">
                  {m.site_compare_col_layer({}, { locale })}
                </th>
                <th scope="col" className="w-[38%] px-5 py-3.5 font-medium">
                  {m.site_compare_col_diy({}, { locale })}
                </th>
                <th scope="col" className="w-[38%] py-3.5 pl-5 font-medium text-fg">
                  {m.site_compare_col_compozy({}, { locale })}
                </th>
              </tr>
            </thead>
            <tbody>
              {diyLayers.map(item => (
                <tr key={item.id} className={cn("border-b align-top", HAIRLINE)}>
                  <th scope="row" className="py-5 pr-5 font-medium text-fg">
                    <Link
                      href={item.docHref}
                      className={cn(
                        "underline decoration-site-light-250 underline-offset-4 transition-colors hover:decoration-fg",
                        FOCUS
                      )}
                    >
                      {item.layer}
                    </Link>
                  </th>
                  <td className="px-5 py-5 text-muted-foreground">{item.diy}</td>
                  <td className="py-5 pl-5 text-fg/90">{item.compozy}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      </div>
    </section>
  );
}

function ComparisonMatrixSection({ locale }: { locale: Locale }) {
  const rows = comparisonRows(locale);
  const sourceEntries = Object.entries(COMPARE_SOURCES);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="max-w-[760px]">
          <H2 size="sm">{m.site_compare_matrix_heading({}, { locale })}</H2>
          <Muted className="mt-4">{m.site_compare_matrix_lead({}, { locale })}</Muted>
        </div>

        <ScrollRegion content="table" className="mt-10">
          <table className="w-full min-w-[820px] border-collapse text-left text-[15px]">
            <thead>
              <tr className={cn("border-b text-[13px] text-muted-foreground", HAIRLINE)}>
                <th scope="col" className="w-[34%] py-4 pr-5 font-medium">
                  {m.site_compare_matrix_piece({}, { locale })}
                </th>
                <th
                  scope="col"
                  className="rounded-t-[12px] bg-[#2448e6] px-4 py-4 text-center font-medium text-white"
                >
                  CompozyOS
                </th>
                {COMPARE_COLUMNS.map(column => (
                  <th key={column} scope="col" className="px-4 py-4 text-center font-medium">
                    {column === "DIY stack" ? m.site_compare_matrix_stack({}, { locale }) : column}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, index) => (
                <tr key={row.label} className={cn("border-b", HAIRLINE)}>
                  <th scope="row" className="py-4 pr-5 font-normal text-fg">
                    {row.label}
                  </th>
                  <td
                    className={cn(
                      "bg-[#2448e6] px-4 py-4 text-center text-white",
                      index === rows.length - 1 && "rounded-b-[12px]"
                    )}
                  >
                    {row.compozy === "check" ? (
                      <span className="inline-flex items-center justify-center">
                        <Check className="size-4" aria-hidden />
                        <span className="sr-only">{m.site_compare_matrix_yes({}, { locale })}</span>
                      </span>
                    ) : (
                      <span className="font-mono text-[12.5px] font-medium text-white">
                        {row.compozy}
                      </span>
                    )}
                  </td>
                  {COMPARE_COLUMNS.map(column => (
                    <td
                      key={column}
                      className="px-4 py-4 text-center font-mono text-[12.5px] text-muted-foreground"
                    >
                      {comparedValue(row, column)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>

        <Small className="mt-6">
          {m.site_compare_matrix_checked({}, { locale })}{" "}
          {sourceEntries.map(([name, href], index) => (
            <span key={name}>
              <a
                href={href}
                target="_blank"
                rel="noopener noreferrer"
                className={cn(
                  "underline decoration-site-light-250 underline-offset-2 hover:text-fg",
                  FOCUS
                )}
              >
                {name}
              </a>
              {index < sourceEntries.length - 2
                ? ", "
                : index === sourceEntries.length - 2
                  ? m.site_compare_matrix_and({}, { locale })
                  : ""}
            </span>
          ))}{" "}
          {m.site_compare_matrix_on({}, { locale })} {comparisonDate(locale)}.
        </Small>
      </div>
    </section>
  );
}

function OperatingModelsSection({ locale }: { locale: Locale }) {
  const models = operatingModels(locale);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="max-w-[760px]">
          <H2 size="sm">{m.site_compare_models_heading({}, { locale })}</H2>
          <Muted className="mt-4">{m.site_compare_models_lead({}, { locale })}</Muted>
        </div>
        <ScrollRegion content="table" className="mt-10">
          <table className="w-full min-w-[760px] border-collapse text-left text-[15px]">
            <thead>
              <tr className={cn("border-b text-[12.5px] text-muted-foreground", HAIRLINE)}>
                <th scope="col" className="w-[26%] py-3.5 pr-5 font-medium">
                  {m.site_compare_col_model({}, { locale })}
                </th>
                <th scope="col" className="w-[34%] px-5 py-3.5 font-medium">
                  {m.site_compare_col_best_for({}, { locale })}
                </th>
                <th scope="col" className="w-[40%] py-3.5 pl-5 font-medium text-fg">
                  {m.site_compare_col_diff({}, { locale })}
                </th>
              </tr>
            </thead>
            <tbody>
              {models.map(item => (
                <tr key={item.id} className={cn("border-b align-top", HAIRLINE)}>
                  <th scope="row" className="py-5 pr-5 font-medium text-fg">
                    {item.model}
                  </th>
                  <td className="px-5 py-5 text-muted-foreground">{item.bestFor}</td>
                  <td className="py-5 pl-5 text-fg/90">{item.difference}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      </div>
    </section>
  );
}

function FitGuideSection({ locale }: { locale: Locale }) {
  const yesFit = goodFitPoints(locale);
  const otherFit = otherLanePoints(locale);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <H2 size="sm">{m.site_compare_fit_heading({}, { locale })}</H2>
        <div className="mt-10 grid gap-6 lg:grid-cols-2">
          <article className="rounded-[20px] border border-site-light-100 bg-[#101010] p-7">
            <H3 className="text-[22px] md:text-[24px]">
              {m.site_compare_fit_yes_title({}, { locale })}
            </H3>
            <ul className="m-0 mt-5 space-y-3.5 pl-5 text-[15px]/[1.6] text-fg/85">
              {yesFit.map(point => (
                <li key={point.id}>{point.text}</li>
              ))}
            </ul>
          </article>
          <article className="rounded-[20px] border border-site-light-100 bg-[#101010] p-7">
            <H3 className="text-[22px] md:text-[24px]">
              {m.site_compare_fit_no_title({}, { locale })}
            </H3>
            <ul className="m-0 mt-5 space-y-3.5 pl-5 text-[15px]/[1.6] text-muted-foreground">
              {otherFit.map(point => (
                <li key={point.id}>{point.text}</li>
              ))}
            </ul>
          </article>
        </div>
      </div>
    </section>
  );
}

function CompareCtaSection({ locale }: { locale: Locale }) {
  return (
    <section className="pt-16 md:pt-24">
      <div className={CONTAINER}>
        <div className="rounded-[24px] border border-site-light-100 bg-[#101010] p-8 md:p-12">
          <div className="max-w-[700px]">
            <H2 size="sm">{m.site_compare_cta_heading({}, { locale })}</H2>
            <Muted className="mt-4">{m.site_compare_cta_body({}, { locale })}</Muted>
            <div className="mt-8 flex flex-wrap gap-3">
              <PrimaryCta icon={Download} href="/download">
                {m.site_compare_cta_download({}, { locale })}
              </PrimaryCta>
              <SecondaryCta href="/pricing">
                {m.site_compare_cta_pricing({}, { locale })}
              </SecondaryCta>
            </div>
            <div className="mt-7 flex flex-wrap gap-x-8 gap-y-3">
              <TextLink href="/integrations">
                {m.site_compare_cta_integrations(
                  { count: String(BUILTIN_PROVIDER_COUNT) },
                  { locale }
                )}
              </TextLink>
              <TextLink href="/glossary">{m.site_compare_cta_glossary({}, { locale })}</TextLink>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

export function ComparePageContent({ locale = "en" }: { locale?: Locale }) {
  return (
    <div className="pt-28 pb-24 md:pt-36">
      <CompareHero locale={locale} />
      <DiyLayersSection locale={locale} />
      <ComparisonMatrixSection locale={locale} />
      <OperatingModelsSection locale={locale} />
      <FitGuideSection locale={locale} />
      <CompareCtaSection locale={locale} />
    </div>
  );
}
