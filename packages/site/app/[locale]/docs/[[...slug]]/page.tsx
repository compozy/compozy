import type { Metadata } from "next";
import type { ReactNode } from "react";
import { notFound } from "next/navigation";

import { CliBody } from "@/components/docs/cli-page";
import { DOCS_PROSE, textOf } from "@/components/docs/docs-classes";
import { DocsHome } from "@/components/docs/docs-home";
import { DocsMasthead, DocsPager } from "@/components/docs/docs-masthead";
import { DocsPageFrame, DocsTocDisclosure, type DocsTocItem } from "@/components/docs/docs-toc";
import {
  BreadcrumbListJsonLd,
  TechArticleJsonLd,
  type BreadcrumbItem,
} from "@/components/seo/structured-data";
import { apiOperationCount } from "@/lib/api-reference";
import { cliToc, readCliDoc, type CliDoc } from "@/lib/cli-doc";
import { getDocsPageSource } from "@/lib/get-llm-text";
import { getDocsShell, neighboursOf } from "@/lib/docs-shell";
import { normalizeDocsUrl } from "@/lib/docs-navigation";
import { openapi, portugueseOpenapi } from "@/lib/openapi";
import { isSdkUrl, sdkFacts, sdkResourceForUrl } from "@/lib/sdk-reference";
import { SDK_PROSE } from "@/components/sdk/sdk-classes";
import { createPageMetadata, docsMarkdownPath, docsSourceUrl, siteConfig } from "@/lib/site-config";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { docsFor } from "@/lib/localized-source";
import { siteLocale } from "@/lib/site-route";
import { sitePath } from "@/lib/site-locale";
import { cn } from "@compozy/ui";
import { getMDXComponents } from "@/mdx-components";

interface PageProps {
  params: Promise<{ locale?: string; slug?: string[] }>;
}

const WORDS_PER_MINUTE = 220;

/**
 * Where "Open on GitHub" goes: generated API and SDK resource pages are gitignored build output, so
 * they link to what they are generated from; every other page links to its own MDX file.
 */
function sourceUrlOf(template: DocTemplate, relativePath: string, locale: Locale): string {
  const blob = `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}`;
  if (template.kind === "api") return `${blob}/openapi/compozy.json`;
  if (template.kind === "sdk") return `${blob}/packages/site/scripts/generate-sdk-reference.ts`;
  return docsSourceUrl(relativePath, locale);
}

type DocsPage = NonNullable<ReturnType<ReturnType<typeof docsFor>["getPage"]>>;

/** A guide, its API page and its SDK page have one name: the two references add their section. */
function searchTitle(page: DocsPage, locale: Locale): string {
  const { title } = page.data;
  const [section = "", resource] = page.slugs;
  if (!resource || (section !== "api" && section !== "sdk")) return title;
  const reference = docsFor(locale).getPage([section])?.data.title;
  return reference ? `${title} — ${reference}` : title;
}

/** A generated reference page has a summary of a few words, too short to choose a search result. */
function searchSummary(page: DocsPage, locale: Locale): string | undefined {
  const { title, description } = page.data;
  if (!description) return undefined;
  const summary = description.replace(/\.$/, "");
  const [section, resource] = page.slugs;
  if (section === "api" && resource) return m.site_meta_api_resource({ summary }, { locale });
  if (sdkResourceForUrl(normalizeDocsUrl(page.url))) {
    return m.site_meta_sdk_resource({ summary }, { locale });
  }
  const cli =
    section === "cli"
      ? readCliDoc(page.slugs.join("/"), getDocsPageSource(page), description)
      : null;
  if (!cli) return description;
  return cli.subcommands.length > 0
    ? m.site_meta_cli_group({ summary, command: title }, { locale })
    : m.site_meta_cli_command({ summary, command: title }, { locale });
}

function humanize(segment: string): string {
  const words: string[] = [];
  for (const part of segment.split("-")) {
    if (part.length > 0) {
      words.push(part[0].toUpperCase() + part.slice(1));
    }
  }
  return words.join(" ");
}

function buildBreadcrumbs(slug: string[], pageTitle: string, locale: Locale): BreadcrumbItem[] {
  const items: BreadcrumbItem[] = [
    { name: m.site_meta_home_crumb({}, { locale }), path: sitePath("/", locale) },
    { name: m.site_meta_docs({}, { locale }), path: sitePath("/docs/", locale) },
  ];
  let cumulative = "/docs";
  for (let i = 0; i < slug.length; i += 1) {
    cumulative += `/${slug[i]}`;
    const isLast = i === slug.length - 1;
    items.push({
      name: isLast
        ? pageTitle
        : locale === "en"
          ? humanize(slug[i])
          : (getDocsShell(locale).byUrl.get(cumulative)?.title ?? humanize(slug[i])),
      path: sitePath(`${cumulative}/`, locale),
    });
  }
  return items;
}

function resolvedDocSlug(pageUrl: string): string[] {
  return pageUrl.split("/").filter(Boolean).slice(1);
}

function readingMinutes(content: string): number {
  const words = content.split(/\s+/).filter(Boolean).length;
  return Math.max(1, Math.round(words / WORDS_PER_MINUTE));
}

function tocIdOf(url: string): string {
  return url.startsWith("#") ? url.slice(1) : (url.split("#")[1] ?? url);
}

/** Which template a page renders through: generated references get their own layouts. */
type DocTemplate =
  | { kind: "cli"; cli: CliDoc }
  | { kind: "api"; endpoints: number }
  | { kind: "sdk" }
  | { kind: "article" };

function templateOf(
  slug: string[],
  url: string,
  content: string,
  description: string
): DocTemplate {
  if (sdkResourceForUrl(url) !== undefined) return { kind: "sdk" };
  // Generated CLI pages are parsed once here, at build, into the command template.
  const cli = slug[0] === "cli" ? readCliDoc(slug.join("/"), content, description) : null;
  if (cli) return { kind: "cli", cli };
  // Generated API resource pages (not the hand-written API overview) use the resource template.
  const endpoints = slug[0] === "api" ? apiOperationCount(content) : 0;
  return endpoints > 0 ? { kind: "api", endpoints } : { kind: "article" };
}

type PageToc = { depth: number; url: string; title: ReactNode }[];

/** API and SDK resource pages have no rail: their endpoint index plays that part, as in the draft. */
function tocOf(template: DocTemplate, pageToc: PageToc, locale: Locale): DocsTocItem[] {
  if (template.kind === "cli") return cliToc(template.cli, locale);
  if (template.kind === "api" || template.kind === "sdk") return [];
  return pageToc.flatMap(item =>
    item.depth === 2 || item.depth === 3
      ? [{ id: tocIdOf(item.url), title: textOf(item.title), depth: item.depth }]
      : []
  );
}

/** The masthead facts the draft shows: endpoints for API pages, method counts for SDK pages, nothing for CLI commands. */
function factsOf(
  template: DocTemplate,
  url: string,
  content: string,
  locale: Locale
): string | undefined {
  if (template.kind === "cli") return undefined;
  if (template.kind === "api")
    return template.endpoints === 1
      ? m.site_meta_endpoints_one({}, { locale })
      : m.site_meta_endpoints({ count: template.endpoints.toLocaleString(locale) }, { locale });
  return sdkFacts(url, locale) ?? m.site_meta_read({ count: readingMinutes(content) }, { locale });
}

/** Layout per template: reference pages run full width and keep their chrome at reading width. */
function layoutOf(template: DocTemplate, url: string) {
  const reference = template.kind === "api" || template.kind === "sdk";
  let bodyClass = cn("pt-9", DOCS_PROSE, isSdkUrl(url) && SDK_PROSE);
  if (template.kind === "api") bodyClass = "pt-0";
  if (template.kind === "sdk") bodyClass = DOCS_PROSE;
  return {
    wide: reference,
    chromeClass: reference ? "max-w-[860px]" : undefined,
    bodyClass,
    // API pages have no "On this page" disclosure: their endpoint index plays that part.
    disclosure: template.kind !== "api",
  };
}

/** CLI commands title in mono, as the draft does. */
function mastheadTitle(template: DocTemplate, title: string): ReactNode {
  if (template.kind !== "cli") return null;
  return <span className="docs-count font-mono text-[0.72em]">{title}</span>;
}

export default async function Page(props: PageProps) {
  const params = await props.params;
  const locale = siteLocale(params.locale);
  const docsSource = docsFor(locale);
  const slug = params.slug ?? [];
  const page = docsSource.getPage(slug);
  if (!page) notFound();

  const shell = getDocsShell(locale);
  const url = normalizeDocsUrl(page.url);
  const place = shell.byUrl.get(url);
  const MDX = page.data.body;
  const resolvedSlug = resolvedDocSlug(page.url);
  const breadcrumbs = buildBreadcrumbs(resolvedSlug, page.data.title, locale);
  const ogImagePath = `/og/docs/${resolvedSlug.length ? `${resolvedSlug.join("/")}/` : ""}image.png`;
  const openapiPreload =
    slug[0] === "api"
      ? await (locale === "pt-BR" ? portugueseOpenapi : openapi).preloadOpenAPIPage(page)
      : undefined;
  const seo = (
    <>
      <TechArticleJsonLd
        title={page.data.title}
        description={searchSummary(page, locale)}
        locale={locale}
        path={sitePath(page.url, locale)}
        imageUrl={sitePath(ogImagePath, locale)}
      />
      <BreadcrumbListJsonLd items={breadcrumbs} />
    </>
  );
  if (url === "/docs" || !place) {
    return (
      <>
        {seo}
        <DocsHome shell={shell} locale={locale}>
          <MDX components={getMDXComponents(openapiPreload, locale)} />
        </DocsHome>
      </>
    );
  }

  const content = getDocsPageSource(page);
  const template = templateOf(slug, url, content, page.data.description ?? "");
  const toc = tocOf(template, page.data.toc, locale);
  const layout = layoutOf(template, url);
  const { previous, next } = neighboursOf(shell, url);

  return (
    <>
      {seo}
      <DocsPageFrame toc={toc} wide={layout.wide}>
        <div className={layout.chromeClass}>
          <DocsMasthead
            locale={locale}
            place={place}
            title={mastheadTitle(template, place.title)}
            facts={factsOf(template, url, content, locale)}
            maturity={page.data.maturity}
            actions={{
              markdownUrl: docsMarkdownPath(page.slugs, locale),
              githubUrl: sourceUrlOf(template, page.path, locale),
            }}
            toc={layout.disclosure ? <DocsTocDisclosure toc={toc} /> : null}
          />
        </div>
        {template.kind === "cli" ? (
          <div className="pt-9">
            <CliBody cli={template.cli} locale={locale} />
          </div>
        ) : (
          <div className={layout.bodyClass}>
            <MDX components={getMDXComponents(openapiPreload, locale)} />
          </div>
        )}
        <div className={layout.chromeClass}>
          <DocsPager locale={locale} previous={previous} next={next} />
        </div>
      </DocsPageFrame>
    </>
  );
}

export async function generateStaticParams(
  { params }: { params: { locale: string } } = { params: { locale: "en" } }
) {
  const locale = siteLocale(params.locale);
  const pages = docsFor(locale).generateParams();
  // Cache translated command pages on first request. Keep the English build inventory stable.
  return locale === "en"
    ? pages
    : pages.filter(page => page.slug?.[0] !== "cli" || page.slug.length === 1);
}

export async function generateMetadata(props: PageProps): Promise<Metadata> {
  const params = await props.params;
  const locale = siteLocale(params.locale);
  const page = docsFor(locale).getPage(params.slug ?? []);
  if (!page) notFound();

  const metadata = createPageMetadata({
    title: searchTitle(page, locale),
    description: searchSummary(page, locale),
    path: page.url,
    locale,
  });
  return {
    ...metadata,
    alternates: {
      ...metadata.alternates,
      types: { "text/markdown": docsMarkdownPath(page.slugs, locale) },
    },
  };
}
