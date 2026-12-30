import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_integrations";
import { Pill, cn } from "@compozy/ui";
import { Download, Plug } from "@compozy/ui/icons";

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
import { providerGuide, providerGuideSummary, type ProviderGuide } from "./integrations-data";
import { BUILTIN_PROVIDER_COUNT, type IntegrationSlug } from "./provider-specs";

function ProviderHero({ guide, locale }: { guide: ProviderGuide; locale: Locale }) {
  const specs = [
    {
      id: "provider-id",
      heading: m.site_integrations_detail_spec_id({}, { locale }),
      value: guide.providerId,
    },
    {
      id: "harness",
      heading: m.site_integrations_detail_spec_harness({}, { locale }),
      value: guide.harness,
    },
    {
      id: "auth",
      heading: m.site_integrations_detail_spec_auth({}, { locale }),
      value: guide.authLabel,
    },
    {
      id: "model",
      heading: m.site_integrations_detail_spec_model({}, { locale }),
      value: guide.defaultModel,
    },
  ];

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
            <li>
              <Link href="/integrations" className={cn("transition-colors hover:text-fg", FOCUS)}>
                {m.site_integrations_breadcrumb_hub({}, { locale })}
              </Link>
            </li>
            <li aria-hidden className="text-subtle">
              /
            </li>
            <li aria-current="page" className="text-fg">
              {guide.name}
            </li>
          </ol>
        </nav>

        <div className="max-w-[820px]">
          <LandingEyebrow icon={Plug}>
            {m.site_integrations_detail_eyebrow({}, { locale })}
          </LandingEyebrow>
          <div className="[&_h1]:md:text-[66px] [&_h1]:md:leading-[1.03]">
            <H1>{m.site_integrations_detail_title({ name: guide.name }, { locale })}</H1>
          </div>
          <Lead className="max-w-[700px]">{guide.lead}</Lead>
          <div className="mt-9 flex flex-wrap gap-3">
            <PrimaryCta icon={Download} href="/download">
              {m.site_integrations_cta_download({}, { locale })}
            </PrimaryCta>
            <SecondaryCta href="/docs/agents/providers">
              {m.site_integrations_cta_docs({}, { locale })}
            </SecondaryCta>
          </div>
        </div>

        <dl className="m-0 mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {specs.map(spec => (
            <div
              key={spec.id}
              className="rounded-[16px] border border-site-light-100 bg-[#101010] p-5"
            >
              <dt className="font-mono text-[12px] text-muted-foreground">{spec.heading}</dt>
              <dd className="m-0 mt-2 font-mono text-[14px] text-fg">{spec.value}</dd>
            </div>
          ))}
        </dl>

        <div className="mt-4 rounded-[16px] border border-site-light-100 bg-[#101010] p-5">
          <Small className="font-mono text-[12px] text-muted-foreground">
            {m.site_integrations_detail_spec_command({}, { locale })}
          </Small>
          <pre className="m-0 mt-2 overflow-x-auto font-mono text-[13.5px] text-brand-strong">
            <code>{guide.command}</code>
          </pre>
        </div>
      </div>
    </section>
  );
}

function ProviderHighlightsSection({ guide, locale }: { guide: ProviderGuide; locale: Locale }) {
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <H2 size="sm">{m.site_integrations_detail_adds_heading({ name: guide.name }, { locale })}</H2>
        <div className="mt-10 grid gap-5 md:grid-cols-2">
          {guide.highlights.map(item => (
            <article
              key={item.id}
              className="rounded-[20px] border border-site-light-100 bg-[#101010] p-6 md:p-7"
            >
              <H3 className="text-[22px] md:text-[24px]">{item.heading}</H3>
              <Muted className="mt-3 text-[15px]">{item.body}</Muted>
            </article>
          ))}
        </div>
      </div>
    </section>
  );
}

function ProviderSetupSection({ guide, locale }: { guide: ProviderGuide; locale: Locale }) {
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <H2 size="sm">{m.site_integrations_detail_setup_heading({}, { locale })}</H2>
        <div className="mt-10 grid gap-6 lg:grid-cols-3">
          <div className="rounded-[20px] border border-site-light-100 bg-[#101010] p-6">
            <H3 className="text-[19px] md:text-[20px]">
              {m.site_integrations_detail_setup_agent({}, { locale })}
            </H3>
            <pre className="m-0 mt-4 overflow-x-auto rounded-[12px] border border-site-light-080 bg-site-dark-450 p-4 font-mono text-[12.5px]/[1.6] text-fg/90">
              <code>{guide.agentMd}</code>
            </pre>
          </div>
          <div className="rounded-[20px] border border-site-light-100 bg-[#101010] p-6">
            <H3 className="text-[19px] md:text-[20px]">
              {m.site_integrations_detail_setup_config({}, { locale })}
            </H3>
            <pre className="m-0 mt-4 overflow-x-auto rounded-[12px] border border-site-light-080 bg-site-dark-450 p-4 font-mono text-[12.5px]/[1.6] text-fg/90">
              <code>{guide.configToml}</code>
            </pre>
          </div>
          <div className="rounded-[20px] border border-site-light-100 bg-[#101010] p-6">
            <H3 className="text-[19px] md:text-[20px]">
              {m.site_integrations_detail_setup_cli({}, { locale })}
            </H3>
            <pre className="m-0 mt-4 overflow-x-auto rounded-[12px] border border-site-light-080 bg-site-dark-450 p-4 font-mono text-[12.5px]/[1.6] text-fg/90">
              <code>{guide.cliCommands}</code>
            </pre>
          </div>
        </div>
      </div>
    </section>
  );
}

function ProviderNotesSection({ guide, locale }: { guide: ProviderGuide; locale: Locale }) {
  return (
    <section className={cn("border-b py-16 md:py-24", HAIRLINE)}>
      <div className={CONTAINER}>
        <H2 size="sm">{m.site_integrations_detail_notes_heading({}, { locale })}</H2>
        <ul className="m-0 mt-8 max-w-[780px] space-y-4 pl-5 text-[15.5px]/[1.6] text-muted-foreground">
          {guide.notes.map(note => (
            <li key={note.id}>{note.text}</li>
          ))}
        </ul>
        <div className="mt-8 flex flex-wrap gap-x-8 gap-y-3">
          <TextLink href="/docs/agents/providers">
            {m.site_integrations_cta_docs({}, { locale })}
          </TextLink>
          <TextLink href="/compare">
            {m.site_integrations_cross_compare({}, { locale })}
          </TextLink>
          <TextLink href="/glossary">
            {m.site_integrations_cross_glossary({}, { locale })}
          </TextLink>
        </div>
      </div>
    </section>
  );
}

function RelatedProvidersSection({ guide, locale }: { guide: ProviderGuide; locale: Locale }) {
  const related = guide.relatedSlugs.map(item => providerGuideSummary(item, locale));
  return (
    <section className="pt-16 md:pt-24">
      <div className={CONTAINER}>
        <div className="flex flex-wrap items-end justify-between gap-4">
          <H2 size="sm">{m.site_integrations_detail_related_heading({}, { locale })}</H2>
          <TextLink href="/integrations">
            {m.site_integrations_detail_all_link(
              { count: String(BUILTIN_PROVIDER_COUNT) },
              { locale }
            )}
          </TextLink>
        </div>
        <div className="mt-8 grid gap-5 md:grid-cols-3">
          {related.map(item => (
            <article
              key={item.slug}
              className="flex flex-col justify-between rounded-[20px] border border-site-light-100 bg-[#101010] p-6"
            >
              <div>
                <Pill form="tint" size="xs" tone="brand">
                  {item.providerId}
                </Pill>
                <H3 className="mt-4 text-[21px] md:text-[22px]">{item.name}</H3>
                <Muted className="mt-2.5 text-[14.5px]">{item.lead}</Muted>
              </div>
              <div className="mt-5">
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

export function ProviderDetail({
  slug,
  locale = "en",
}: {
  slug: IntegrationSlug;
  locale?: Locale;
}) {
  const guide = providerGuide(slug, locale);
  return (
    <div className="pt-28 pb-24 md:pt-36">
      <ProviderHero guide={guide} locale={locale} />
      <ProviderHighlightsSection guide={guide} locale={locale} />
      <ProviderSetupSection guide={guide} locale={locale} />
      <ProviderNotesSection guide={guide} locale={locale} />
      <RelatedProvidersSection guide={guide} locale={locale} />
    </div>
  );
}
