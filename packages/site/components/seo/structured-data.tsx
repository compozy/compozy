import type { Locale } from "@compozy/i18n";
import * as siteMessages from "@compozy/i18n/messages/site";
import { absoluteUrl, siteConfig } from "@/lib/site-config";
import {
  buildBlogCategoryGraph,
  buildBlogIndexGraph,
  buildBlogPostGraph,
  buildChangelogIndexGraph,
  buildChangelogReleaseGraph,
  buildDocsPageGraph,
} from "@/lib/seo/schema-content-pages";
import {
  buildMarketplaceCategoryGraph,
  buildMarketplaceEntryGraph,
  buildMarketplaceIndexGraph,
} from "@/lib/seo/schema-marketplace-pages";
import {
  buildComparePageGraph,
  buildDownloadPageGraph,
  buildGlossaryPageGraph,
  buildHomePageGraph,
  buildIntegrationDetailGraph,
  buildIntegrationsHubGraph,
  buildLegalPageGraph,
  buildPricingPageGraph,
  buildSiteIdentityGraph,
} from "@/lib/seo/schema-marketing-pages";
import { canonicalSiteUrl, normalizeCanonicalPath, resolveSchemaUrl } from "@/lib/seo/schema-ids";
import type {
  BlogCategorySchemaInput,
  BlogIndexSchemaInput,
  BlogPostSchemaInput,
  BreadcrumbItem,
  ChangelogIndexSchemaInput,
  ChangelogReleaseSchemaInput,
  ComparePageSchemaInput,
  DocsPageSchemaInput,
  DownloadPageSchemaInput,
  GlossaryPageSchemaInput,
  HomePageSchemaInput,
  IntegrationDetailSchemaInput,
  IntegrationsHubSchemaInput,
  LegalPageSchemaInput,
  MarketplaceCategorySchemaInput,
  MarketplaceEntrySchemaInput,
  MarketplaceIndexSchemaInput,
  PricingPageSchemaInput,
  SchemaAuthorInput,
  SchemaContributorInput,
  SchemaDefinedTermInput,
  SchemaFaqItem,
  SchemaHowToStepInput,
  SchemaImageInput,
  SchemaListItemInput,
} from "@/lib/seo/schema-types";
import {
  SCHEMA_CONTEXT,
  serializeJsonLd,
  type JsonLdGraphDocument,
  type JsonLdNode,
} from "@/lib/seo/serialize";

const LEGACY_WEBSITE: JsonLdNode = {
  "@type": "WebSite",
  name: siteConfig.name,
  url: siteConfig.url,
};

const LEGACY_PUBLISHER: JsonLdNode = {
  "@type": "Organization",
  name: siteConfig.name,
  url: siteConfig.url,
};

const LEGACY_CANONICAL_PUBLISHER: JsonLdNode = {
  "@type": "Organization",
  name: siteConfig.name,
  url: canonicalSiteUrl("/", "en"),
};

export type {
  BlogCategorySchemaInput,
  BlogIndexSchemaInput,
  BlogPostSchemaInput,
  BreadcrumbItem,
  ChangelogIndexSchemaInput,
  ChangelogReleaseSchemaInput,
  ComparePageSchemaInput,
  DocsPageSchemaInput,
  DownloadPageSchemaInput,
  GlossaryPageSchemaInput,
  HomePageSchemaInput,
  IntegrationDetailSchemaInput,
  IntegrationsHubSchemaInput,
  JsonLdGraphDocument,
  JsonLdNode,
  LegalPageSchemaInput,
  MarketplaceCategorySchemaInput,
  MarketplaceEntrySchemaInput,
  MarketplaceIndexSchemaInput,
  PricingPageSchemaInput,
  SchemaAuthorInput,
  SchemaContributorInput,
  SchemaDefinedTermInput,
  SchemaFaqItem,
  SchemaHowToStepInput,
  SchemaImageInput,
  SchemaListItemInput,
};

export interface JsonLdGraphProps {
  readonly data: JsonLdGraphDocument | JsonLdNode;
}

export function JsonLdGraph({ data }: JsonLdGraphProps) {
  return <script type="application/ld+json">{serializeJsonLd(data)}</script>;
}

export function SiteIdentityJsonLd({ locale = "en" }: { readonly locale?: Locale } = {}) {
  return <JsonLdGraph data={buildSiteIdentityGraph(locale)} />;
}

export function HomePageJsonLd({ locale = "en", ...rest }: HomePageSchemaInput = {}) {
  return <JsonLdGraph data={buildHomePageGraph({ ...rest, locale })} />;
}

export function DownloadPageJsonLd({ locale = "en", ...rest }: DownloadPageSchemaInput = {}) {
  return <JsonLdGraph data={buildDownloadPageGraph({ ...rest, locale })} />;
}

export function PricingPageJsonLd({ locale = "en", ...rest }: PricingPageSchemaInput) {
  return <JsonLdGraph data={buildPricingPageGraph({ ...rest, locale })} />;
}

export function DocsPageJsonLd({ locale = "en", ...rest }: DocsPageSchemaInput) {
  return <JsonLdGraph data={buildDocsPageGraph({ ...rest, locale })} />;
}

export function BlogIndexJsonLd({ locale = "en", ...rest }: BlogIndexSchemaInput) {
  return <JsonLdGraph data={buildBlogIndexGraph({ ...rest, locale })} />;
}

export function BlogCategoryJsonLd({ locale = "en", ...rest }: BlogCategorySchemaInput) {
  return <JsonLdGraph data={buildBlogCategoryGraph({ ...rest, locale })} />;
}

export function BlogPostJsonLd({ locale = "en", ...rest }: BlogPostSchemaInput) {
  return <JsonLdGraph data={buildBlogPostGraph({ ...rest, locale })} />;
}

export function ChangelogIndexJsonLd({ locale = "en", ...rest }: ChangelogIndexSchemaInput) {
  return <JsonLdGraph data={buildChangelogIndexGraph({ ...rest, locale })} />;
}

export function ChangelogReleaseJsonLd({ locale = "en", ...rest }: ChangelogReleaseSchemaInput) {
  return <JsonLdGraph data={buildChangelogReleaseGraph({ ...rest, locale })} />;
}

export function MarketplaceIndexJsonLd({ locale = "en", ...rest }: MarketplaceIndexSchemaInput) {
  return <JsonLdGraph data={buildMarketplaceIndexGraph({ ...rest, locale })} />;
}

export function MarketplaceCategoryJsonLd({
  locale = "en",
  ...rest
}: MarketplaceCategorySchemaInput) {
  return <JsonLdGraph data={buildMarketplaceCategoryGraph({ ...rest, locale })} />;
}

export function MarketplaceEntryJsonLd({ locale = "en", ...rest }: MarketplaceEntrySchemaInput) {
  return <JsonLdGraph data={buildMarketplaceEntryGraph({ ...rest, locale })} />;
}

export function LegalPageJsonLd({ locale = "en", ...rest }: LegalPageSchemaInput) {
  return <JsonLdGraph data={buildLegalPageGraph({ ...rest, locale })} />;
}

export function GlossaryPageJsonLd({ locale = "en", ...rest }: GlossaryPageSchemaInput) {
  return <JsonLdGraph data={buildGlossaryPageGraph({ ...rest, locale })} />;
}

export function IntegrationsHubJsonLd({ locale = "en", ...rest }: IntegrationsHubSchemaInput) {
  return <JsonLdGraph data={buildIntegrationsHubGraph({ ...rest, locale })} />;
}

export function IntegrationDetailJsonLd({ locale = "en", ...rest }: IntegrationDetailSchemaInput) {
  return <JsonLdGraph data={buildIntegrationDetailGraph({ ...rest, locale })} />;
}

export function ComparePageJsonLd({ locale = "en", ...rest }: ComparePageSchemaInput) {
  return <JsonLdGraph data={buildComparePageGraph({ ...rest, locale })} />;
}

/** Legacy standalone breadcrumb component kept until Wave 2B migrates existing routes to `@graph` components. */
export function BreadcrumbListJsonLd({
  items,
  locale,
}: {
  readonly items: readonly BreadcrumbItem[];
  readonly locale?: Locale;
}) {
  if (items.length === 0) return null;
  const data: JsonLdNode = {
    "@context": SCHEMA_CONTEXT,
    "@type": "BreadcrumbList",
    itemListElement: items.map((item, index) => {
      const entry: JsonLdNode = {
        "@type": "ListItem",
        position: index + 1,
        name: item.name,
      };
      if (item.path) {
        entry.item = locale
          ? canonicalSiteUrl(item.path, locale)
          : absoluteUrl(normalizeCanonicalPath(item.path));
      }
      return entry;
    }),
  };
  return <JsonLdGraph data={data} />;
}

export interface TechArticleJsonLdProps {
  readonly locale?: Locale;
  readonly title: string;
  readonly description?: string;
  readonly path: string;
  readonly imageUrl?: string;
}

/** Legacy standalone TechArticle component kept until Wave 2B wires `DocsPageJsonLd`. */
export function TechArticleJsonLd({
  locale = "en",
  title,
  description,
  path,
  imageUrl,
}: TechArticleJsonLdProps) {
  const data: JsonLdNode = {
    "@context": SCHEMA_CONTEXT,
    "@type": "TechArticle",
    headline: title,
    name: title,
    url: canonicalSiteUrl(path, locale),
    inLanguage: locale,
    isPartOf: LEGACY_WEBSITE,
    publisher: LEGACY_PUBLISHER,
  };
  if (description) data.description = description;
  if (imageUrl) data.image = resolveSchemaUrl(imageUrl);
  return <JsonLdGraph data={data} />;
}

export interface ArticleJsonLdProps {
  readonly locale?: Locale;
  readonly title: string;
  readonly description?: string;
  readonly path: string;
  readonly imageUrl?: string;
  readonly datePublished: string;
  readonly dateModified?: string;
  readonly authorName?: string;
  readonly authorUrl?: string;
  readonly keywords?: readonly string[];
}

/** Legacy standalone Article component kept until Wave 2B wires `BlogPostJsonLd`. */
export function ArticleJsonLd({
  locale = "en",
  title,
  description,
  path,
  imageUrl,
  datePublished,
  dateModified,
  authorName,
  authorUrl,
  keywords,
}: ArticleJsonLdProps) {
  const url = canonicalSiteUrl(path, locale);
  const data: JsonLdNode = {
    "@context": SCHEMA_CONTEXT,
    "@type": "Article",
    headline: title,
    name: title,
    url,
    inLanguage: locale,
    datePublished,
    dateModified: dateModified ?? datePublished,
    mainEntityOfPage: {
      "@type": "WebPage",
      "@id": url,
    },
    publisher: LEGACY_PUBLISHER,
  };
  if (description) data.description = description;
  if (imageUrl) data.image = resolveSchemaUrl(imageUrl);
  if (authorName) {
    data.author = {
      "@type": "Person",
      name: authorName,
      ...(authorUrl ? { url: authorUrl } : {}),
    };
  }
  if (keywords && keywords.length > 0) data.keywords = keywords.join(", ");
  return <JsonLdGraph data={data} />;
}

/** Legacy standalone WebSite component kept until Wave 2B wires `SiteIdentityJsonLd` + `HomePageJsonLd`. */
export function WebSiteJsonLd({ locale = "en" }: { readonly locale?: Locale } = {}) {
  return (
    <JsonLdGraph
      data={{
        "@context": SCHEMA_CONTEXT,
        "@type": "WebSite",
        name: siteConfig.name,
        description: siteMessages.site_description({}, { locale }),
        url: canonicalSiteUrl("/", locale),
        inLanguage: locale,
        publisher: LEGACY_CANONICAL_PUBLISHER,
      }}
    />
  );
}
