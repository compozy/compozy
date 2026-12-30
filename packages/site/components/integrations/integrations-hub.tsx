import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_integrations";
import { Pill, cn } from "@compozy/ui";
import { Download, Plug } from "@compozy/ui/icons";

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
import { featuredProviderSummaries } from "./integrations-data";
import {
  BUILTIN_PROVIDER_COUNT,
  CUSTOM_PROVIDER_SNIPPET,
  allProviderRows,
} from "./provider-specs";

function IntegrationsHero({ locale }: { locale: Locale }) {
  return (
    <section className={cn("border-b pb-16 md:pb-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <nav
          aria-label={m.site_integrations_breadcrumb_nav({}, { locale })}
          className="mb-8 text-[13.5px] text-muted-foreground"
        >
          <ol className="m-0 flex list-none flex-wrap items-center gap-2 p-0">
            <li>
              <Link href="/" className={cn("transition-colors hover:text-fg", FOCUS)}>
                {m.site_integrations_breadcrumb_home({}, { locale })}
              </Link>
            </li>
            <li aria-hidden className="text-subtle">
              /
            </li>
            <li aria-current="page" className="text-fg">
              {m.site_integrations_breadcrumb_hub({}, { locale })}
            </li>
          </ol>
        </nav>

        <div className="max-w-[820px]">
          <LandingEyebrow icon={Plug}>
            {m.site_integrations_eyebrow({}, { locale })}
          </LandingEyebrow>
          <div className="[&_h1]:md:text-[68px] [&_h1]:md:leading-[1.02]">
            <H1>{m.site_integrations_title({}, { locale })}</H1>
          </div>
          <Lead className="max-w-[700px]">
            {m.site_integrations_lead({ count: String(BUILTIN_PROVIDER_COUNT) }, { locale })}
          </Lead>
          <div className="mt-9 flex flex-wrap gap-3">
            <PrimaryCta icon={Download} href="/download">
              {m.site_integrations_cta_download({}, { locale })}
            </PrimaryCta>
            <SecondaryCta href="/docs/agents/providers">
              {m.site_integrations_cta_docs({}, { locale })}
            </SecondaryCta>
          </div>
        </div>
      </div>
    </section>
  );
}

function FeaturedGuidesSection({ locale }: { locale: Locale }) {
  const featured = featuredProviderSummaries(locale);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="max-w-[720px]">
          <H2 size="sm">{m.site_integrations_guides_heading({}, { locale })}</H2>
          <Muted className="mt-4">{m.site_integrations_guides_lead({}, { locale })}</Muted>
        </div>
        <div className="mt-10 grid gap-5 md:grid-cols-2 lg:grid-cols-3">
          {featured.map(item => (
            <article
              key={item.slug}
              className="flex flex-col justify-between rounded-[20px] border border-site-light-100 bg-[#101010] p-6 md:p-7"
            >
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Pill form="tint" size="xs" tone="brand">
                    {item.providerId}
                  </Pill>
                  <Small className="font-mono text-[12px]">{item.authLabel}</Small>
                </div>
                <H3 className="mt-4 text-[22px] md:text-[24px]">{item.name}</H3>
                <Muted className="mt-3 text-[14.5px]">{item.lead}</Muted>
                <pre className="mt-4 overflow-x-auto rounded-[12px] border border-site-light-080 bg-site-dark-450 px-3.5 py-2.5 font-mono text-[12px] text-fg/85">
                  <code>{item.command}</code>
                </pre>
              </div>
              <div className="mt-6">
                <TextLink href={`/integrations/${item.slug}`}>
                  {m.site_integrations_read_guide({}, { locale })}
                </TextLink>
              </div>
            </article>
          ))}
        </div>
      </div>
    </section>
  );
}

function AllProvidersSection({ locale }: { locale: Locale }) {
  const rows = allProviderRows(locale);
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="max-w-[760px]">
          <H2 size="sm">
            {m.site_integrations_all_heading(
              { count: String(BUILTIN_PROVIDER_COUNT) },
              { locale }
            )}
          </H2>
          <Muted className="mt-4">{m.site_integrations_all_lead({}, { locale })}</Muted>
        </div>
        <ScrollRegion content="table" className="mt-10">
          <table className="w-full min-w-[820px] border-collapse text-left text-[14.5px]">
            <thead>
              <tr className={cn("border-b text-[12.5px] text-muted-foreground", HAIRLINE)}>
                <th scope="col" className="py-3.5 pr-4 font-medium">
                  {m.site_integrations_col_provider({}, { locale })}
                </th>
                <th scope="col" className="px-4 py-3.5 font-medium">
                  {m.site_integrations_col_id({}, { locale })}
                </th>
                <th scope="col" className="px-4 py-3.5 font-medium">
                  {m.site_integrations_col_command({}, { locale })}
                </th>
                <th scope="col" className="px-4 py-3.5 font-medium">
                  {m.site_integrations_col_auth({}, { locale })}
                </th>
                <th scope="col" className="px-4 py-3.5 font-medium">
                  {m.site_integrations_col_model({}, { locale })}
                </th>
                <th scope="col" className="py-3.5 pl-4 font-medium">
                  {m.site_integrations_col_guide({}, { locale })}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map(row => (
                <tr key={row.id} className={cn("border-b align-top", HAIRLINE)}>
                  <th scope="row" className="py-4 pr-4 font-medium text-fg">
                    {row.name}
                  </th>
                  <td className="px-4 py-4 font-mono text-[13px] text-fg/85">
                    <code>{row.id}</code>
                  </td>
                  <td className="px-4 py-4 font-mono text-[12.5px] text-muted-foreground">
                    <code>{row.command}</code>
                  </td>
                  <td className="px-4 py-4 text-muted-foreground">{row.authLabel}</td>
                  <td className="px-4 py-4 font-mono text-[12.5px] text-muted-foreground">
                    {row.defaultModel}
                  </td>
                  <td className="py-4 pl-4 whitespace-nowrap">
                    {row.slug ? (
                      <TextLink href={`/integrations/${row.slug}`} className="text-[14px]">
                        {m.site_integrations_read_guide({}, { locale })}
                      </TextLink>
                    ) : row.usesVault ? (
                      <TextLink href="/docs/configuration/vault" className="text-[14px]">
                        {m.site_integrations_link_vault({}, { locale })}
                      </TextLink>
                    ) : (
                      <TextLink href="/docs/agents/providers" className="text-[14px]">
                        {m.site_integrations_link_reference({}, { locale })}
                      </TextLink>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      </div>
    </section>
  );
}

function CustomProviderSection({ locale }: { locale: Locale }) {
  return (
    <section className="pt-16 md:pt-24">
      <div className={cn(CONTAINER, "grid gap-10 lg:grid-cols-[1.1fr_1fr] lg:items-start")}>
        <div>
          <H2 size="sm">{m.site_integrations_custom_heading({}, { locale })}</H2>
          <Muted className="mt-4 max-w-[600px]">
            {m.site_integrations_custom_body({}, { locale })}
          </Muted>
          <div className="mt-7 flex flex-wrap gap-x-8 gap-y-3">
            <TextLink href="/docs/agents/providers">
              {m.site_integrations_custom_docs({}, { locale })}
            </TextLink>
            <TextLink href="/compare">
              {m.site_integrations_cross_compare({}, { locale })}
            </TextLink>
            <TextLink href="/glossary">
              {m.site_integrations_cross_glossary({}, { locale })}
            </TextLink>
          </div>
        </div>
        <pre className="m-0 overflow-x-auto rounded-[18px] border border-site-light-100 bg-[#101010] p-6 font-mono text-[13.5px]/[1.6] text-fg/90">
          <code>{CUSTOM_PROVIDER_SNIPPET}</code>
        </pre>
      </div>
    </section>
  );
}

export function IntegrationsHub({ locale = "en" }: { locale?: Locale }) {
  return (
    <div className="pt-28 pb-24 md:pt-36">
      <IntegrationsHero locale={locale} />
      <FeaturedGuidesSection locale={locale} />
      <AllProvidersSection locale={locale} />
      <CustomProviderSection locale={locale} />
    </div>
  );
}
