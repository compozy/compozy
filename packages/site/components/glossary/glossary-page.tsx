import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_glossary";
import { cn } from "@compozy/ui";
import { Download, LibraryBig } from "@compozy/ui/icons";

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
import { glossaryCategories } from "./glossary-data";

export function GlossaryPageContent({ locale = "en" }: { locale?: Locale }) {
  const categories = glossaryCategories(locale);

  return (
    <div className="pt-28 pb-24 md:pt-36">
      <section className={cn("border-b pb-16 md:pb-20", HAIRLINE)}>
        <div className={CONTAINER}>
          <nav
            aria-label={m.site_glossary_breadcrumb_nav({}, { locale })}
            className="mb-8 text-[13.5px] text-muted-foreground"
          >
            <ol className="m-0 flex list-none flex-wrap items-center gap-2 p-0">
              <li>
                <Link href="/" className={cn("transition-colors hover:text-fg", FOCUS)}>
                  {m.site_glossary_breadcrumb_home({}, { locale })}
                </Link>
              </li>
              <li aria-hidden className="text-subtle">
                /
              </li>
              <li aria-current="page" className="text-fg">
                {m.site_glossary_breadcrumb_page({}, { locale })}
              </li>
            </ol>
          </nav>

          <div className="max-w-[820px]">
            <LandingEyebrow icon={LibraryBig}>
              {m.site_glossary_eyebrow({}, { locale })}
            </LandingEyebrow>
            <div className="[&_h1]:md:text-[68px] [&_h1]:md:leading-[1.02]">
              <H1>{m.site_glossary_title({}, { locale })}</H1>
            </div>
            <Lead className="max-w-[700px]">{m.site_glossary_lead({}, { locale })}</Lead>
          </div>

          <nav
            aria-label={m.site_glossary_jump_nav({}, { locale })}
            className="mt-10 flex flex-wrap gap-2.5"
          >
            {categories.map(category => (
              <a
                key={category.id}
                href={`#${category.id}`}
                className={cn(
                  "rounded-pill border border-site-light-120 bg-site-light-030 px-4 py-2 text-[14px] text-fg/85 transition-colors hover:border-site-light-250 hover:text-fg",
                  FOCUS
                )}
              >
                {category.heading}
              </a>
            ))}
          </nav>
        </div>
      </section>

      {categories.map(category => (
        <section
          key={category.id}
          id={category.id}
          className={cn("scroll-mt-28 border-b py-16 md:py-24", HAIRLINE)}
        >
          <div className={CONTAINER}>
            <div className="max-w-[740px]">
              <H2 size="sm">{category.heading}</H2>
              <Muted className="mt-3.5">{category.summary}</Muted>
            </div>
            <div className="mt-10 grid gap-5 lg:grid-cols-2">
              {category.entries.map(entry => (
                <article
                  key={entry.id}
                  id={entry.id}
                  className="flex scroll-mt-28 flex-col justify-between rounded-[20px] border border-site-light-100 bg-[#101010] p-6 md:p-7"
                >
                  <div>
                    <H3 className="text-[22px] md:text-[24px]">{entry.term}</H3>
                    <p className="m-0 mt-3.5 text-[15.5px]/[1.6] text-fg/90">{entry.definition}</p>
                    <div className={cn("mt-5 border-t pt-4", HAIRLINE)}>
                      <Small className="font-mono text-[12px] text-brand-strong">
                        {m.site_glossary_distinction_label({}, { locale })}
                      </Small>
                      <Muted className="mt-1.5 text-[14.5px]">{entry.distinction}</Muted>
                    </div>
                  </div>
                  <div className="mt-6">
                    <TextLink href={entry.docHref}>
                      {m.site_glossary_read_docs({}, { locale })}
                    </TextLink>
                  </div>
                </article>
              ))}
            </div>
          </div>
        </section>
      ))}

      <section className="pt-16 md:pt-24">
        <div className={CONTAINER}>
          <div className="rounded-[24px] border border-site-light-100 bg-[#101010] p-8 md:p-12">
            <div className="max-w-[700px]">
              <H2 size="sm">{m.site_glossary_cta_heading({}, { locale })}</H2>
              <Muted className="mt-4">{m.site_glossary_cta_body({}, { locale })}</Muted>
              <div className="mt-8 flex flex-wrap gap-3">
                <PrimaryCta icon={Download} href="/download">
                  {m.site_glossary_cta_download({}, { locale })}
                </PrimaryCta>
                <SecondaryCta href="/integrations">
                  {m.site_glossary_cta_integrations({}, { locale })}
                </SecondaryCta>
              </div>
              <div className="mt-6">
                <TextLink href="/compare">{m.site_glossary_cta_compare({}, { locale })}</TextLink>
              </div>
            </div>
          </div>
        </div>
      </section>
    </div>
  );
}
