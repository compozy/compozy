"use client";
import * as m from "@compozy/i18n/messages/site_pricing";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

import { Eyebrow, Pill, cn } from "@compozy/ui";
import { ArrowRight, Check, ChevronDown, Download, Minus } from "@compozy/ui/icons";

import { ASSET } from "@/components/landing/assets";
import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import {
  H1,
  H2,
  H3,
  InstallCommand,
  LandingEyebrow,
  Lead,
  Muted,
  Plate,
  PrimaryCta,
  SecondaryCta,
  Small,
  TextLink,
} from "@/components/site/primitives";
import Link from "@/components/site/site-link";
import { VERIFIED_INSTALLER_COMMAND } from "@/lib/release/install-commands";
import {
  comparisonGroups,
  freeFeatures,
  pricingFaq,
  proFeatures,
  proUpgradeUrl,
  type BillingInterval,
} from "./pricing-data";

export function BillingSwitch({
  interval,
  onChange,
}: {
  interval: BillingInterval;
  onChange: (next: BillingInterval) => void;
}) {
  const locale = useSiteLocale();
  return (
    <div
      role="group"
      aria-label={m.site_pricing_interval({}, { locale })}
      className="inline-flex items-center gap-1 rounded-[14px] border border-site-light-120 bg-site-dark-400 p-1 backdrop-blur-md"
    >
      <button
        type="button"
        aria-pressed={interval === "year"}
        onClick={() => onChange("year")}
        className={cn(
          "inline-flex h-10 cursor-pointer items-center gap-2 rounded-[10px] px-4 text-[14px] transition-colors",
          FOCUS,
          interval === "year"
            ? "bg-site-light-100 font-medium text-fg"
            : "text-muted-foreground hover:text-fg"
        )}
      >
        <span>{m.site_pricing_year({}, { locale })}</span>
        <Pill form="tint" size="xs" tone="brand">
          {m.site_pricing_save({}, { locale })}
        </Pill>
      </button>
      <button
        type="button"
        aria-pressed={interval === "month"}
        onClick={() => onChange("month")}
        className={cn(
          "inline-flex h-10 cursor-pointer items-center rounded-[10px] px-4 text-[14px] transition-colors",
          FOCUS,
          interval === "month"
            ? "bg-site-light-100 font-medium text-fg"
            : "text-muted-foreground hover:text-fg"
        )}
      >
        {m.site_pricing_month({}, { locale })}
      </button>
    </div>
  );
}

export function PricingHero({
  interval,
  onIntervalChange,
}: {
  interval: BillingInterval;
  onIntervalChange: (next: BillingInterval) => void;
}) {
  const locale = useSiteLocale();
  const proCheckoutUrl = proUpgradeUrl(interval);

  return (
    <section className="relative overflow-x-clip pb-20 md:pb-28">
      <Plate
        src={ASSET.plateWatch}
        className="inset-x-0 top-0 h-[560px] w-full object-[50%_30%] opacity-65 [mask-image:linear-gradient(180deg,black_45%,transparent)]"
      />
      <div className={cn(CONTAINER, "relative z-10 pt-32 md:pt-40")}>
        <div className="mx-auto max-w-[780px] text-center">
          <LandingEyebrow>{m.site_pricing_plans({}, { locale })}</LandingEyebrow>
          <div className="[&_h1]:md:text-[72px] [&_h1]:md:leading-[1.02]">
            <H1>{m.site_pricing_title({}, { locale })}</H1>
          </div>
          <Lead className="mx-auto max-w-[620px] md:text-[19px]">
            {m.site_pricing_intro({}, { locale })}
          </Lead>
          <div className="mt-9 flex justify-center">
            <BillingSwitch interval={interval} onChange={onIntervalChange} />
          </div>
        </div>

        <h2 className="sr-only">{m.site_pricing_plans({}, { locale })}</h2>

        {/* Two plan columns: Pro stacks first on narrow screens (`_uiux.md` U11), Free left / Pro right on lg+. */}
        <div className="mx-auto mt-12 grid max-w-[980px] gap-6 lg:mt-14 lg:grid-cols-2">
          <article className="order-2 flex flex-col justify-between rounded-[22px] border border-site-light-100 bg-[#101010] p-7 sm:p-9 lg:order-1">
            <div>
              <H3 className="text-[26px] md:text-[30px]">Free</H3>
              <Muted className="mt-2.5 text-[15px]">
                {m.site_pricing_free_summary({}, { locale })}
              </Muted>

              <div className="mt-8 border-t border-site-light-080 pt-7">
                <div className="flex items-baseline gap-2">
                  <span className="font-display text-[44px] leading-none tracking-[-0.03em] text-fg tabular-nums sm:text-[52px]">
                    {m.site_pricing_price_free({}, { locale })}
                  </span>
                  <span className="text-[15px] text-muted-foreground">
                    {m.site_pricing_forever({}, { locale })}
                  </span>
                </div>
                <p className="m-0 mt-2.5 font-mono text-[13px] text-subtle">
                  {m.site_pricing_credit({}, { locale })}
                </p>
              </div>

              <div className="mt-7">
                <SecondaryCta icon={Download} href="/download" className="w-full">
                  {m.site_pricing_download({}, { locale })}
                </SecondaryCta>
              </div>

              <ul className="m-0 mt-8 list-none space-y-3.5 border-t border-site-light-080 p-0 pt-7">
                {freeFeatures(locale).map(feature => (
                  <li
                    key={feature}
                    className="flex items-start gap-3 text-[15px]/[1.45] text-fg/85"
                  >
                    <Check aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                    <span>{feature}</span>
                  </li>
                ))}
              </ul>
            </div>
          </article>

          <article className="relative order-1 flex flex-col justify-between overflow-hidden rounded-[22px] border border-brand-dim bg-[#11141c] p-7 shadow-[0_32px_90px_-36px_rgba(31,135,252,0.45)] sm:p-9 lg:order-2">
            <span
              aria-hidden
              className="pointer-events-none absolute inset-x-0 top-0 h-px bg-[linear-gradient(90deg,transparent,#1f87fc_35%,#1df0d7_65%,transparent)]"
            />
            <div>
              <H3 className="text-[26px] md:text-[30px]">Pro</H3>
              <Muted className="mt-2.5 text-[15px]">
                {m.site_pricing_pro_summary({}, { locale })}
              </Muted>

              <div className="mt-8 border-t border-site-light-100 pt-7">
                {interval === "year" ? (
                  <>
                    <div className="flex flex-wrap items-baseline">
                      <span className="font-display text-[44px] leading-none tracking-[-0.03em] text-fg tabular-nums sm:text-[52px]">
                        {m.site_pricing_price_discount({}, { locale })}
                      </span>
                      <span className="text-[15px] text-muted-foreground">
                        {m.site_pricing_monthly_annual({}, { locale })}
                      </span>
                    </div>
                    <p className="m-0 mt-2.5 font-mono text-[13px] text-brand-strong tabular-nums">
                      {m.site_pricing_price_year({}, { locale })}
                    </p>
                    <p className="m-0 mt-1 text-[13px] text-subtle">
                      {m.site_pricing_or_monthly({}, { locale })}
                    </p>
                  </>
                ) : (
                  <>
                    <div className="flex flex-wrap items-baseline">
                      <span className="font-display text-[44px] leading-none tracking-[-0.03em] text-fg tabular-nums sm:text-[52px]">
                        {m.site_pricing_price_month({}, { locale })}
                      </span>
                      <span className="text-[15px] text-muted-foreground">
                        {m.site_pricing_monthly({}, { locale })}
                      </span>
                    </div>
                    <p className="m-0 mt-2.5 font-mono text-[13px] text-subtle">
                      {m.site_pricing_switch_year({}, { locale })}
                    </p>
                  </>
                )}
              </div>

              <div className="mt-7">
                <PrimaryCta icon={ArrowRight} href={proCheckoutUrl} className="w-full">
                  {m.site_pricing_pro({}, { locale })}
                </PrimaryCta>
              </div>

              <div className="mt-8 border-t border-site-light-100 pt-7">
                <p className="m-0 mb-3.5 text-[13.5px] font-medium text-fg/90">
                  {m.site_pricing_plus({}, { locale })}
                </p>
                <ul className="m-0 list-none space-y-3.5 p-0">
                  {proFeatures(locale).map(feature => (
                    <li
                      key={feature}
                      className="flex items-start gap-3 text-[15px]/[1.45] text-fg/90"
                    >
                      <Check aria-hidden className="mt-0.5 size-4 shrink-0 text-brand-strong" />
                      <span>{feature}</span>
                    </li>
                  ))}
                </ul>
              </div>
            </div>
          </article>
        </div>

        <div className="mx-auto mt-7 max-w-[980px] text-center">
          <Small className="text-[13.5px] text-muted-foreground">
            {m.site_pricing_tax({}, { locale })}
          </Small>
          <Small className="mt-1.5 text-[13px] text-subtle">
            {m.site_pricing_promotion({}, { locale })}
          </Small>
        </div>
      </div>
    </section>
  );
}

export function PricingComparison() {
  const locale = useSiteLocale();
  return (
    <section
      id="comparison"
      className={cn("scroll-mt-20 border-t bg-[#070707] py-14 md:py-20", HAIRLINE)}
    >
      <div className={CONTAINER}>
        <div className="max-w-[680px]">
          <H2 size="sm">{m.site_pricing_compare({}, { locale })}</H2>
          <Lead className="mt-3 text-[16.5px] md:text-[18px]">
            {m.site_pricing_compare_intro({}, { locale })}
          </Lead>
        </div>

        <div className="mt-8 overflow-hidden rounded-[22px] border border-site-light-100 bg-[#0c0c0c] md:mt-10">
          <table className="w-full border-collapse text-left">
            <thead className={cn("hidden border-b bg-[#101010] md:table-header-group", HAIRLINE)}>
              <tr>
                <th
                  scope="col"
                  className="w-[46%] px-7 py-4 font-mono text-[12px] font-normal text-subtle"
                >
                  {m.site_pricing_capability({}, { locale })}
                </th>
                <th scope="col" className="w-[27%] px-7 py-4 text-[14.5px] font-medium text-fg">
                  Free
                </th>
                <th
                  scope="col"
                  className="w-[27%] px-7 py-4 text-[14.5px] font-medium text-brand-strong"
                >
                  Pro
                </th>
              </tr>
            </thead>
            {comparisonGroups(locale).map(group => (
              <tbody
                key={group.id}
                className="divide-y divide-site-light-060 border-t border-site-light-080 first:border-t-0"
              >
                <tr className="border-b-0">
                  <th scope="colgroup" colSpan={3} className="px-5 pt-7 pb-3 text-left sm:px-7">
                    <Eyebrow className="block text-subtle" variant="caps">
                      {group.title}
                    </Eyebrow>
                  </th>
                </tr>
                {group.rows.map(row => (
                  <tr
                    key={row.label}
                    className="grid grid-cols-2 gap-x-4 gap-y-3 px-5 py-4 sm:px-7 md:table-row md:p-0"
                  >
                    <th
                      scope="row"
                      className="col-span-2 min-w-0 text-left font-normal md:px-7 md:py-4 md:align-middle"
                    >
                      <p className="m-0 text-[15px]/[1.4] text-fg">
                        {row.href ? (
                          <Link
                            href={row.href}
                            className={cn(
                              "underline decoration-site-light-250 underline-offset-4 transition-colors hover:decoration-fg",
                              FOCUS
                            )}
                          >
                            {row.label}
                          </Link>
                        ) : (
                          row.label
                        )}
                      </p>
                      {row.detail ? (
                        <p className="m-0 mt-1 text-[13.5px]/[1.45] text-subtle">{row.detail}</p>
                      ) : null}
                    </th>
                    <td className="flex items-center gap-2 text-[14px] md:table-cell md:px-7 md:py-4 md:align-middle">
                      <span className="font-mono text-[11.5px] text-subtle md:sr-only">Free:</span>
                      {row.free === null ? (
                        <span className="inline-flex items-center gap-1.5 text-subtle">
                          <Minus aria-hidden className="size-3.5" />
                          {m.site_pricing_excluded({}, { locale })}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">{row.free}</span>
                      )}
                    </td>
                    <td className="flex items-center gap-2 text-[14px] md:table-cell md:px-7 md:py-4 md:align-middle">
                      <span className="font-mono text-[11.5px] text-brand-strong md:sr-only">
                        Pro:
                      </span>
                      <span
                        className={cn(
                          "inline-flex items-center gap-1.5",
                          row.proEmphasis ? "font-medium text-fg" : "text-fg/85"
                        )}
                      >
                        {row.proEmphasis ? (
                          <Check aria-hidden className="size-3.5 shrink-0 text-brand-strong" />
                        ) : null}
                        {row.pro}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            ))}
          </table>
        </div>
      </div>
    </section>
  );
}

export function PricingFaq({ initialOpenId = null }: { initialOpenId?: string | null }) {
  const locale = useSiteLocale();
  return (
    <section id="faq" className={cn("scroll-mt-20 border-t py-14 md:py-24", HAIRLINE)}>
      <div className={cn(CONTAINER, "grid gap-12 lg:grid-cols-[340px_minmax(0,1fr)] lg:gap-16")}>
        <div>
          <H2 size="sm">{m.site_pricing_faq({}, { locale })}</H2>
          <Muted className="mt-4 max-w-[300px]">{m.site_pricing_questions({}, { locale })}</Muted>
          <p className="m-0 mt-6 text-[14px] text-subtle">
            {m.site_pricing_contact({}, { locale })}{" "}
            <a
              href="mailto:support@compozy.com"
              className="text-fg underline decoration-site-light-250 underline-offset-4 transition-colors hover:decoration-fg"
            >
              support@compozy.com
            </a>
            .
          </p>
        </div>

        <div className="divide-y divide-site-light-080 border-y border-site-light-080">
          {pricingFaq(locale).map(item => (
            // Every answer is in the HTML, and the browser keeps one open at a time.
            <details
              key={item.id}
              id={`faq-${item.id}`}
              name="pricing-faq"
              open={item.id === initialOpenId}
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

export function PricingClosingCta({ interval }: { interval: BillingInterval }) {
  const locale = useSiteLocale();
  const proCheckoutUrl = proUpgradeUrl(interval);
  return (
    <section className={cn("border-t bg-[#070707] py-20 md:py-28", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="flex flex-col justify-between gap-10 lg:flex-row lg:items-end">
          <div className="max-w-[640px]">
            <H2 size="sm">{m.site_pricing_start({}, { locale })}</H2>
            <Lead className="mt-4 text-[17.5px] md:text-[19px]">
              {m.site_pricing_start_body({}, { locale })}
            </Lead>
          </div>
          <div className="flex flex-col items-start gap-3.5 lg:items-end">
            <div className="flex flex-wrap gap-3">
              <PrimaryCta icon={ArrowRight} href={proCheckoutUrl}>
                {m.site_pricing_pro({}, { locale })}
              </PrimaryCta>
              <SecondaryCta icon={Download} href="/download">
                {m.site_pricing_download({}, { locale })}
              </SecondaryCta>
            </div>
            <InstallCommand command={VERIFIED_INSTALLER_COMMAND} />
          </div>
        </div>
      </div>
    </section>
  );
}
