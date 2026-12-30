import type { Locale } from "@compozy/i18n";
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { pricingFaq } from "@/components/pricing/pricing-data";
import {
  ORGANIZATION_ID,
  SOFTWARE_ID,
  canonicalSiteUrl,
  toIsoDate,
  websiteId,
} from "@/lib/seo/schema-ids";
import type { JsonLdGraphDocument, JsonLdNode } from "@/lib/seo/serialize";
import {
  ArticleJsonLd,
  BlogCategoryJsonLd,
  BlogIndexJsonLd,
  BlogPostJsonLd,
  BreadcrumbListJsonLd,
  ChangelogIndexJsonLd,
  ChangelogReleaseJsonLd,
  ComparePageJsonLd,
  DocsPageJsonLd,
  DownloadPageJsonLd,
  GlossaryPageJsonLd,
  HomePageJsonLd,
  IntegrationDetailJsonLd,
  IntegrationsHubJsonLd,
  JsonLdGraph,
  LegalPageJsonLd,
  MarketplaceCategoryJsonLd,
  MarketplaceEntryJsonLd,
  MarketplaceIndexJsonLd,
  PricingPageJsonLd,
  SiteIdentityJsonLd,
  TechArticleJsonLd,
  WebSiteJsonLd,
} from "../structured-data";

function renderJsonLd(element: ReactElement): JsonLdNode {
  const markup = renderToStaticMarkup(element);
  const document = new DOMParser().parseFromString(markup, "text/html");
  const script = document.querySelector('script[type="application/ld+json"]');
  expect(script, "expected a JSON-LD script element").not.toBeNull();
  return JSON.parse(script!.textContent!) as JsonLdNode;
}

function renderGraph(element: ReactElement): JsonLdGraphDocument {
  const data = renderJsonLd(element);
  expect(data["@context"]).toBe("https://schema.org");
  expect(Array.isArray(data["@graph"])).toBe(true);
  return data as unknown as JsonLdGraphDocument;
}

function nodeByType(graph: JsonLdGraphDocument, type: string): JsonLdNode {
  const found = graph["@graph"].find(node => node["@type"] === type);
  expect(found, `missing @type "${type}" in @graph`).toBeDefined();
  return found!;
}

function assertNoFabricatedSignals(node: unknown): void {
  const serialized = JSON.stringify(node);
  expect(serialized).not.toContain("AggregateRating");
  expect(serialized).not.toContain("aggregateRating");
  expect(serialized).not.toContain("SearchAction");
  expect(serialized).not.toContain("potentialAction");
  expect(serialized).not.toContain("shippingDetails");
  expect(serialized).not.toContain("hasMerchantReturnPolicy");
  expect(serialized).not.toContain("priceValidUntil");
  expect(serialized).not.toContain("twitter.com");
  expect(serialized).not.toContain("x.com");
  expect(serialized).not.toContain("discord.gg");
}

function assertLocalRefsResolve(
  graph: JsonLdGraphDocument,
  locale: Locale,
  extraExternalIds: readonly string[] = []
): void {
  const knownIds = new Set<string>([
    ORGANIZATION_ID,
    SOFTWARE_ID,
    websiteId(locale),
    `${canonicalSiteUrl("/blog/", locale)}#blog`,
    ...extraExternalIds,
  ]);
  const collectIds = (value: unknown): void => {
    if (!value || typeof value !== "object") return;
    if (Array.isArray(value)) {
      for (const item of value) collectIds(item);
      return;
    }
    const record = value as Record<string, unknown>;
    const keys = Object.keys(record);
    if (keys.length > 1 && typeof record["@id"] === "string") {
      knownIds.add(record["@id"]);
    }
    for (const child of Object.values(record)) collectIds(child);
  };
  collectIds(graph["@graph"]);
  const visit = (value: unknown): void => {
    if (!value || typeof value !== "object") return;
    if (Array.isArray(value)) {
      for (const item of value) visit(item);
      return;
    }
    const record = value as Record<string, unknown>;
    const keys = Object.keys(record);
    if (keys.length === 1 && keys[0] === "@id" && typeof record["@id"] === "string") {
      expect(knownIds.has(record["@id"]), `unresolved @id ref ${record["@id"]}`).toBe(true);
      return;
    }
    for (const child of Object.values(record)) visit(child);
  };
  visit(graph["@graph"]);
}

describe("structured data JSON-LD", () => {
  describe("URL canonicalization & ISO date guards", () => {
    it("normalizes directories with trailing slashes and dotted segments without", () => {
      expect(canonicalSiteUrl("/", "en")).toBe("https://compozy.com/");
      expect(canonicalSiteUrl("/", "pt-BR")).toBe("https://compozy.com/pt-BR/");
      expect(canonicalSiteUrl("/pricing", "en")).toBe("https://compozy.com/pricing/");
      expect(canonicalSiteUrl("/pricing", "pt-BR")).toBe("https://compozy.com/pt-BR/pricing/");
      expect(canonicalSiteUrl("/pt-BR/glossary", "pt-BR")).toBe(
        "https://compozy.com/pt-BR/glossary/"
      );
      expect(canonicalSiteUrl("/en/docs/sessions", "en")).toBe(
        "https://compozy.com/docs/sessions/"
      );
      expect(canonicalSiteUrl("/changelog/v0.8.21/", "en")).toBe(
        "https://compozy.com/changelog/v0.8.21"
      );
      expect(canonicalSiteUrl("/changelog/v0.8.21/", "pt-BR")).toBe(
        "https://compozy.com/pt-BR/changelog/v0.8.21"
      );
    });

    it("validates ISO 8601 dates and drops malformed strings", () => {
      expect(toIsoDate("2026-09-11")).toBe("2026-09-11");
      expect(toIsoDate("2026-09-11T00:00:00.000Z")).toBe("2026-09-11T00:00:00.000Z");
      expect(toIsoDate("2026-09-11T12:30:00-03:00")).toBe("2026-09-11T12:30:00-03:00");
      expect(toIsoDate("December 25, 2026")).toBeUndefined();
      expect(toIsoDate("not-a-date")).toBeUndefined();
      expect(toIsoDate(undefined)).toBeUndefined();
    });
  });

  describe("SiteIdentityJsonLd", () => {
    it.each<Locale>(["en", "pt-BR"])(
      "links Organization and WebSite with verified logo, GitHub sameAs, and %s locale",
      locale => {
        const graph = renderGraph(<SiteIdentityJsonLd locale={locale} />);
        const org = nodeByType(graph, "Organization");
        const site = nodeByType(graph, "WebSite");

        expect(org).toMatchObject({
          "@id": ORGANIZATION_ID,
          name: "CompozyOS",
          legalName: "Compozy, LLC",
          url: "https://compozy.com/",
          email: "support@compozy.com",
          sameAs: ["https://github.com/compozy", "https://github.com/compozy/compozy"],
          logo: {
            "@type": "ImageObject",
            url: "https://compozy.com/icon-512.png",
            width: 512,
            height: 512,
          },
        });
        expect(site).toMatchObject({
          "@id": websiteId(locale),
          url: canonicalSiteUrl("/", locale),
          name: "CompozyOS",
          inLanguage: locale,
          publisher: { "@id": ORGANIZATION_ID },
        });
        assertLocalRefsResolve(graph, locale);
        assertNoFabricatedSignals(graph);
      }
    );
  });

  describe("Home, Download, and Pricing graphs", () => {
    it.each<Locale>(["en", "pt-BR"])(
      "renders SoftwareApplication with truthful Free and Pro offers on Home (%s)",
      locale => {
        const graph = renderGraph(<HomePageJsonLd locale={locale} softwareVersion="v0.8.21" />);
        const software = nodeByType(graph, "SoftwareApplication");
        const page = nodeByType(graph, "WebPage");

        expect(page).toMatchObject({
          url: canonicalSiteUrl("/", locale),
          inLanguage: locale,
          isPartOf: { "@id": websiteId(locale) },
          mainEntity: { "@id": SOFTWARE_ID },
        });
        expect(software).toMatchObject({
          "@id": SOFTWARE_ID,
          name: "CompozyOS",
          applicationCategory: "DeveloperApplication",
          operatingSystem: "macOS, Linux, Windows",
          isAccessibleForFree: true,
          softwareVersion: "v0.8.21",
          codeRepository: "https://github.com/compozy/compozy",
          license: "https://github.com/compozy/compozy/blob/main/LICENSE",
          author: { "@id": ORGANIZATION_ID },
          publisher: { "@id": ORGANIZATION_ID },
        });
        expect(software.offers).toHaveLength(3);
        assertLocalRefsResolve(graph, locale);
        assertNoFabricatedSignals(graph);
      }
    );

    it("renders DownloadPageJsonLd with live release metadata and localized breadcrumbs", () => {
      const graph = renderGraph(
        <DownloadPageJsonLd
          locale="pt-BR"
          releaseVersion="v0.8.21"
          datePublished="2026-12-20T15:00:00Z"
          releaseUrl="https://github.com/compozy/compozy/releases/tag/v0.8.21"
        />
      );
      const software = nodeByType(graph, "SoftwareApplication");
      const crumbs = nodeByType(graph, "BreadcrumbList");

      expect(software).toMatchObject({
        softwareVersion: "v0.8.21",
        datePublished: "2026-12-20T15:00:00Z",
        releaseNotes: "https://github.com/compozy/compozy/releases/tag/v0.8.21",
        downloadUrl: "https://github.com/compozy/compozy/releases/tag/v0.8.21",
      });
      expect(crumbs.itemListElement).toEqual([
        { "@type": "ListItem", position: 1, name: "Início", item: "https://compozy.com/pt-BR/" },
        {
          "@type": "ListItem",
          position: 2,
          name: "Baixar",
          item: "https://compozy.com/pt-BR/download/",
        },
      ]);
      assertLocalRefsResolve(graph, "pt-BR");
      assertNoFabricatedSignals(graph);
    });

    it.each<Locale>(["en", "pt-BR"])(
      "renders PricingPageJsonLd synced directly to pricingFaq(%s) and verified USD offers",
      locale => {
        const faqItems = pricingFaq(locale);
        const graph = renderGraph(<PricingPageJsonLd locale={locale} faqItems={faqItems} />);
        const software = nodeByType(graph, "SoftwareApplication");
        const faq = nodeByType(graph, "FAQPage");
        const crumbs = nodeByType(graph, "BreadcrumbList");
        const offers = software.offers as JsonLdNode[];

        expect(crumbs.itemListElement).toEqual([
          {
            "@type": "ListItem",
            position: 1,
            name: locale === "pt-BR" ? "Início" : "Home",
            item: canonicalSiteUrl("/", locale),
          },
          {
            "@type": "ListItem",
            position: 2,
            name: locale === "pt-BR" ? "Preços" : "Pricing",
            item: canonicalSiteUrl("/pricing/", locale),
          },
        ]);

        expect(offers.map(offer => offer.price)).toEqual(["0", "9.99", "79.99"]);
        expect(offers.map(offer => offer.priceCurrency)).toEqual(["USD", "USD", "USD"]);
        expect(offers[1]?.priceSpecification).toMatchObject({
          "@type": "UnitPriceSpecification",
          billingDuration: 1,
          unitCode: "MON",
        });
        expect(offers[2]?.priceSpecification).toMatchObject({
          "@type": "UnitPriceSpecification",
          billingDuration: 1,
          unitCode: "ANN",
        });
        expect(faq.inLanguage).toBe(locale);
        expect(faq.mainEntity).toHaveLength(faqItems.length);
        assertLocalRefsResolve(graph, locale);
        assertNoFabricatedSignals(graph);
      }
    );
  });

  describe("Docs, Blog, and Changelog graphs", () => {
    it("emits CollectionPage on /docs/ hub and TechArticle on docs child pages", () => {
      const homeGraph = renderGraph(
        <DocsPageJsonLd
          locale="en"
          isHome
          path="/docs"
          title="CompozyOS documentation"
          description="Documentation overview."
          breadcrumbs={[
            { name: "Home", path: "/" },
            { name: "Docs", path: "/docs/" },
          ]}
        />
      );
      expect(homeGraph["@graph"].some(node => node["@type"] === "TechArticle")).toBe(false);
      expect(nodeByType(homeGraph, "CollectionPage")).toMatchObject({
        url: "https://compozy.com/docs/",
        about: { "@id": SOFTWARE_ID },
      });

      const childGraph = renderGraph(
        <DocsPageJsonLd
          locale="pt-BR"
          path="/docs/api/sessions"
          title="Sessões — Referência da API"
          description="Endpoints HTTP de sessões."
          articleSection="Referência da API"
          imageUrl="/pt-BR/og/docs/api/sessions/image.png"
          breadcrumbs={[
            { name: "Início", path: "/" },
            { name: "Documentação", path: "/docs/" },
            { name: "Referência da API", path: "/docs/api/" },
            { name: "Sessões", path: "/docs/api/sessions/" },
          ]}
        />
      );
      expect(nodeByType(childGraph, "TechArticle")).toMatchObject({
        headline: "Sessões — Referência da API",
        articleSection: "Referência da API",
        inLanguage: "pt-BR",
        author: { "@id": ORGANIZATION_ID },
        publisher: { "@id": ORGANIZATION_ID },
        about: { "@id": SOFTWARE_ID },
        image: {
          "@type": "ImageObject",
          url: "https://compozy.com/pt-BR/og/docs/api/sessions/image.png",
          width: 1200,
          height: 630,
        },
      });
      assertLocalRefsResolve(childGraph, "pt-BR");
    });

    it("emits BlogPosting with Person author, ImageObject cover, reading time, and category crumb", () => {
      const graph = renderGraph(
        <BlogPostJsonLd
          locale="en"
          path="/blog/recovery"
          title="Recover an interrupted agent"
          description="Inspect and resume interrupted sessions."
          image={{
            url: "/static/blog/recovery.webp",
            width: 1600,
            height: 900,
            alt: "Recovery diagram",
          }}
          datePublished="2026-08-01T00:00:00.000Z"
          dateModified="2026-09-11T00:00:00.000Z"
          author={{
            handle: "pedronauck",
            name: "Pedro Nauck",
            role: "CompozyOS maintainer",
            bio: "Building CompozyOS.",
            url: "https://github.com/pedronauck",
            avatar: "https://github.com/pedronauck.png?size=96",
          }}
          category={{ slug: "runtime", label: "Runtime" }}
          keywords={["sessions", "recovery"]}
          readingMinutes={6}
        />
      );
      const post = nodeByType(graph, "BlogPosting");
      const person = nodeByType(graph, "Person");
      const crumbs = nodeByType(graph, "BreadcrumbList");

      expect(post).toMatchObject({
        url: "https://compozy.com/blog/recovery/",
        articleSection: "Runtime",
        timeRequired: "PT6M",
        keywords: "sessions, recovery",
        author: { "@id": person["@id"] },
        image: {
          "@type": "ImageObject",
          url: "https://compozy.com/static/blog/recovery.webp",
          width: 1600,
          height: 900,
          caption: "Recovery diagram",
        },
      });
      expect(person).toMatchObject({
        name: "Pedro Nauck",
        jobTitle: "CompozyOS maintainer",
        description: "Building CompozyOS.",
        url: "https://github.com/pedronauck",
      });
      expect(crumbs.itemListElement).toHaveLength(4);
      expect((crumbs.itemListElement as JsonLdNode[])[2]).toMatchObject({
        position: 3,
        name: "Runtime",
        item: "https://compozy.com/blog/categories/runtime/",
      });
      assertLocalRefsResolve(graph, "en");
    });

    it("emits Blog index, category archive, Changelog index (capped), and Release detail", () => {
      const blogGraph = renderGraph(
        <BlogIndexJsonLd locale="en" posts={[{ name: "Recovery", path: "/blog/recovery" }]} />
      );
      expect(nodeByType(blogGraph, "Blog")).toMatchObject({
        url: "https://compozy.com/blog/",
        publisher: { "@id": ORGANIZATION_ID },
      });
      assertLocalRefsResolve(blogGraph, "en");

      const categoryGraph = renderGraph(
        <BlogCategoryJsonLd
          locale="pt-BR"
          categorySlug="engineering"
          categoryLabel="Engenharia"
          title="Artigos de Engenharia"
          posts={[{ name: "Briefing", path: "/blog/briefing" }]}
        />
      );
      expect(nodeByType(categoryGraph, "CollectionPage")).toMatchObject({
        url: "https://compozy.com/pt-BR/blog/categories/engineering/",
        inLanguage: "pt-BR",
      });
      assertLocalRefsResolve(categoryGraph, "pt-BR");

      const releases = Array.from({ length: 20 }, (_, index) => ({
        name: `v0.8.${index}`,
        path: `/changelog/v0.8.${index}`,
      }));
      const changelogGraph = renderGraph(
        <ChangelogIndexJsonLd locale="en" releases={releases} totalCount={20} />
      );
      const list = nodeByType(changelogGraph, "ItemList");
      expect(list.numberOfItems).toBe(20);
      expect(list.itemListElement).toHaveLength(12);
      assertLocalRefsResolve(changelogGraph, "en");

      const releaseGraph = renderGraph(
        <ChangelogReleaseJsonLd
          locale="en"
          version="v0.8.21"
          title="v0.8.21 Changelog"
          description="Remote computer improvements."
          datePublished="2026-12-20T15:00:00Z"
          releaseUrl="https://github.com/compozy/compozy/releases/tag/v0.8.21"
          contributors={[{ name: "pedronauck", url: "https://github.com/pedronauck" }]}
        />
      );
      expect(nodeByType(releaseGraph, "WebPage").url).toBe("https://compozy.com/changelog/v0.8.21");
      expect(nodeByType(releaseGraph, "TechArticle").articleSection).toBe("Changelog");
      expect(nodeByType(releaseGraph, "BreadcrumbList").itemListElement).toEqual([
        { "@type": "ListItem", position: 1, name: "Home", item: "https://compozy.com/" },
        {
          "@type": "ListItem",
          position: 2,
          name: "Changelog",
          item: "https://compozy.com/changelog/",
        },
        {
          "@type": "ListItem",
          position: 3,
          name: "v0.8.21",
          item: "https://compozy.com/changelog/v0.8.21",
        },
      ]);
      expect(nodeByType(releaseGraph, "SoftwareSourceCode")).toMatchObject({
        name: "CompozyOS v0.8.21",
        version: "v0.8.21",
        targetProduct: { "@id": SOFTWARE_ID },
        contributor: [
          { "@type": "Person", name: "pedronauck", url: "https://github.com/pedronauck" },
        ],
      });
      assertLocalRefsResolve(releaseGraph, "en");
    });
  });

  describe("Marketplace, Legal, Glossary, Integrations, and Compare graphs", () => {
    it("caps Marketplace index ItemList while keeping truthful totalCount and emits category + entry schemas", () => {
      const items = Array.from({ length: 30 }, (_, index) => ({
        name: `Tool ${index}`,
        path: `/marketplace/tool-${index}`,
      }));
      const indexGraph = renderGraph(
        <MarketplaceIndexJsonLd locale="en" items={items} totalCount={672} />
      );
      const indexList = nodeByType(indexGraph, "ItemList");
      expect(indexList.numberOfItems).toBe(672);
      expect(indexList.itemListElement).toHaveLength(24);
      assertLocalRefsResolve(indexGraph, "en");

      const categoryGraph = renderGraph(
        <MarketplaceCategoryJsonLd
          locale="pt-BR"
          categorySlug="development"
          categoryLabel="Desenvolvimento"
          title="Desenvolvimento — Marketplace"
          items={[{ name: "GitHub", path: "/marketplace/bundled/github" }]}
        />
      );
      expect(nodeByType(categoryGraph, "CollectionPage").url).toBe(
        "https://compozy.com/pt-BR/marketplace/categories/development/"
      );
      assertLocalRefsResolve(categoryGraph, "pt-BR");

      const bundledGraph = renderGraph(
        <MarketplaceEntryJsonLd
          locale="en"
          kind="bundled"
          path="/marketplace/bundled/spec-cycle"
          name="Spec Cycle"
          description="Plan, implement, and review specs."
          version="1.0.0"
        />
      );
      expect(nodeByType(bundledGraph, "SoftwareSourceCode")).toMatchObject({
        name: "Spec Cycle",
        version: "1.0.0",
        author: { "@id": ORGANIZATION_ID },
        targetProduct: { "@id": SOFTWARE_ID },
      });
      assertLocalRefsResolve(bundledGraph, "en");

      const extensionGraph = renderGraph(
        <MarketplaceEntryJsonLd
          locale="en"
          kind="extension"
          path="/marketplace/herdr-bridge"
          name="herdr bridge"
          description="Follow CompozyOS agents and Loops in herdr."
          version="0.3.4"
          author="Alexandre Akira"
          category={{ slug: "development", label: "Development" }}
          repositoryUrl="https://github.com/AlexandreAkao/herdr-bridge-compozy"
          datePublished="2026-09-08T15:26:31Z"
        />
      );
      expect(nodeByType(extensionGraph, "SoftwareApplication")).toMatchObject({
        name: "herdr bridge",
        softwareVersion: "0.3.4",
        applicationSubCategory: "Development",
        codeRepository: "https://github.com/AlexandreAkao/herdr-bridge-compozy",
        datePublished: "2026-09-08T15:26:31Z",
      });
      assertLocalRefsResolve(extensionGraph, "en");

      const customGraph = renderGraph(
        <JsonLdGraph
          data={{
            "@context": "https://schema.org",
            "@graph": [{ "@type": "Thing", name: "CompozyOS" }],
          }}
        />
      );
      expect(nodeByType(customGraph, "Thing")).toMatchObject({ name: "CompozyOS" });

      const pluginGraph = renderGraph(
        <MarketplaceEntryJsonLd
          locale="en"
          kind="plugin"
          path="/marketplace/airtable"
          name="Airtable"
          description="Connect Airtable tables."
          author="Airtable"
          category={{ slug: "data", label: "Data" }}
          homepageUrl="https://airtable.com"
        />
      );
      const pluginNode = nodeByType(pluginGraph, "SoftwareApplication");
      expect(pluginNode).toMatchObject({
        name: "Airtable",
        applicationSubCategory: "Data",
        isPartOf: { "@id": SOFTWARE_ID },
        author: { "@type": "Organization", name: "Airtable" },
      });
      expect(pluginNode.offers).toBeUndefined();
      assertLocalRefsResolve(pluginGraph, "en");
      assertNoFabricatedSignals(pluginGraph);
    });

    it("emits LegalPageJsonLd without dead /legal/ breadcrumb links", () => {
      const graph = renderGraph(
        <LegalPageJsonLd
          locale="en"
          path="/legal/privacy"
          title="Privacy Policy"
          description="What Compozy Cloud stores."
          dateModified="2026-12-25"
        />
      );
      const crumbs = nodeByType(graph, "BreadcrumbList");
      expect(crumbs.itemListElement).toEqual([
        { "@type": "ListItem", position: 1, name: "Home", item: "https://compozy.com/" },
        {
          "@type": "ListItem",
          position: 2,
          name: "Privacy Policy",
          item: "https://compozy.com/legal/privacy/",
        },
      ]);
      expect(JSON.stringify(graph)).not.toContain('https://compozy.com/legal/"');
      assertLocalRefsResolve(graph, "en");
    });

    it("emits Glossary DefinedTermSet, Integrations hub/detail with HowTo, and Compare page", () => {
      const glossaryGraph = renderGraph(
        <GlossaryPageJsonLd
          locale="pt-BR"
          title="Glossário do CompozyOS"
          description="Conceitos do centro de controle."
          terms={[
            {
              id: "acp",
              name: "ACP",
              alternateName: ["Agent Client Protocol"],
              description: "Protocolo padrão entre o CompozyOS e CLIs de agentes.",
            },
          ]}
        />
      );
      expect(nodeByType(glossaryGraph, "DefinedTermSet")).toMatchObject({
        inLanguage: "pt-BR",
        hasDefinedTerm: [
          {
            "@type": "DefinedTerm",
            "@id": "https://compozy.com/pt-BR/glossary/#acp",
            name: "ACP",
            alternateName: ["Agent Client Protocol"],
          },
        ],
      });
      assertLocalRefsResolve(glossaryGraph, "pt-BR");

      const hubGraph = renderGraph(
        <IntegrationsHubJsonLd
          locale="en"
          title="CompozyOS Integrations"
          integrations={[{ name: "Claude Code", path: "/integrations/claude-code" }]}
        />
      );
      expect(nodeByType(hubGraph, "CollectionPage").url).toBe("https://compozy.com/integrations/");
      assertLocalRefsResolve(hubGraph, "en");

      const detailGraph = renderGraph(
        <IntegrationDetailJsonLd
          locale="pt-BR"
          path="/integrations/claude-code"
          providerName="Claude Code"
          title="Claude Code no CompozyOS"
          description="Execute sessões do Claude Code pelo CompozyOS."
          setupSteps={[{ name: "Instale o CompozyOS", text: "Execute o instalador oficial." }]}
        />
      );
      expect(nodeByType(detailGraph, "HowTo")).toMatchObject({
        name: "Como executar Claude Code com o CompozyOS",
        inLanguage: "pt-BR",
      });
      assertLocalRefsResolve(detailGraph, "pt-BR");

      const compareGraph = renderGraph(
        <ComparePageJsonLd
          locale="en"
          title="Compare CompozyOS"
          description="CompozyOS vs the DIY agent stack."
        />
      );
      expect(nodeByType(compareGraph, "WebPage")).toMatchObject({
        url: "https://compozy.com/compare/",
        about: { "@id": SOFTWARE_ID },
      });
      assertLocalRefsResolve(compareGraph, "en");
    });
  });

  describe("legacy standalone exports & XSS safety", () => {
    it.each(["/blog/recovery", "/blog/recovery/"])(
      "uses one canonical article identity and the supplied author profile for %s",
      path => {
        const data = renderJsonLd(
          <ArticleJsonLd
            title="Recover an interrupted agent"
            path={path}
            imageUrl="/static/blog/recovery.webp"
            datePublished="2026-08-01T00:00:00.000Z"
            dateModified="2026-09-11T00:00:00.000Z"
            authorName="Pedro Nauck"
            authorUrl="https://github.com/pedronauck"
          />
        );

        expect(data).toMatchObject({
          "@type": "Article",
          url: "https://compozy.com/blog/recovery/",
          mainEntityOfPage: { "@id": "https://compozy.com/blog/recovery/" },
          image: "https://compozy.com/static/blog/recovery.webp",
          datePublished: "2026-08-01T00:00:00.000Z",
          dateModified: "2026-09-11T00:00:00.000Z",
          author: {
            "@type": "Person",
            name: "Pedro Nauck",
            url: "https://github.com/pedronauck",
          },
        });
      }
    );

    it("preserves pre-localized paths in legacy BreadcrumbListJsonLd and canonicalizes WebSiteJsonLd", () => {
      const crumbs = renderJsonLd(
        <BreadcrumbListJsonLd
          items={[
            { name: "Início", path: "/pt-BR/" },
            { name: "Blog", path: "/pt-BR/blog" },
          ]}
        />
      );
      expect(crumbs.itemListElement).toEqual([
        { "@type": "ListItem", position: 1, name: "Início", item: "https://compozy.com/pt-BR/" },
        { "@type": "ListItem", position: 2, name: "Blog", item: "https://compozy.com/pt-BR/blog/" },
      ]);

      expect(renderJsonLd(<WebSiteJsonLd locale="en" />).url).toBe("https://compozy.com/");
      expect(renderJsonLd(<WebSiteJsonLd locale="pt-BR" />).url).toBe("https://compozy.com/pt-BR/");
    });

    it("escapes script-breaking characters while preserving JSON content", () => {
      const lineSeparator = String.fromCharCode(0x2028);
      const paragraphSeparator = String.fromCharCode(0x2029);
      const title = 'Safe </script><script>alert("x")</script> & title';
      const description = `Line${lineSeparator}separator and paragraph${paragraphSeparator}separator`;
      const markup = renderToStaticMarkup(
        <TechArticleJsonLd description={description} path="/runtime/unsafe-json" title={title} />
      );

      const [, scriptText = ""] =
        markup.match(/<script type="application\/ld\+json">(.*)<\/script>/) ?? [];

      expect(scriptText).not.toBe("");
      expect(scriptText).not.toContain("</script><script>");
      expect(scriptText).not.toContain("<script>alert");
      expect(scriptText).not.toContain("& title");
      expect(scriptText).toContain("\\u003c/script\\u003e\\u003cscript\\u003e");
      expect(scriptText).toContain("\\u0026 title");
      expect(scriptText).toContain("Line\\u2028separator");
      expect(scriptText).toContain("paragraph\\u2029separator");
      expect(JSON.parse(scriptText)).toMatchObject({ description, headline: title });
    });
  });
});
