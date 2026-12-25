import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { sitePath } from "@/lib/site-locale";
import { absoluteUrl, canonicalPath, siteConfig } from "@/lib/site-config";

interface JsonLdScriptProps {
  data: Record<string, unknown>;
}

const jsonLdScriptEscapePattern = /[<>&\u2028\u2029]/g;
const WEBSITE_JSON_LD_DATA: Record<string, unknown> = {
  "@context": "https://schema.org",
  "@type": "WebSite",
  name: siteConfig.name,
  description: siteConfig.description,
  url: siteConfig.url,
  inLanguage: "en",
  publisher: {
    "@type": "Organization",
    name: siteConfig.name,
    url: siteConfig.url,
  },
};

function escapeJsonLdScriptCharacter(character: string): string {
  switch (character) {
    case "<":
      return "\\u003c";
    case ">":
      return "\\u003e";
    case "&":
      return "\\u0026";
    case "\u2028":
      return "\\u2028";
    case "\u2029":
      return "\\u2029";
    default:
      return character;
  }
}

function serializeJsonLd(data: Record<string, unknown>): string {
  return JSON.stringify(data).replace(jsonLdScriptEscapePattern, escapeJsonLdScriptCharacter);
}

function JsonLdScript({ data }: JsonLdScriptProps) {
  return <script type="application/ld+json">{serializeJsonLd(data)}</script>;
}

export interface BreadcrumbItem {
  name: string;
  path: string;
}

export function BreadcrumbListJsonLd({ items }: { items: BreadcrumbItem[] }) {
  if (items.length === 0) return null;
  const data = {
    "@context": "https://schema.org",
    "@type": "BreadcrumbList",
    itemListElement: items.map((item, index) => ({
      "@type": "ListItem",
      position: index + 1,
      name: item.name,
      item: absoluteUrl(item.path),
    })),
  };
  return <JsonLdScript data={data} />;
}

export interface TechArticleJsonLdProps {
  locale?: Locale;
  title: string;
  description?: string;
  path: string;
  imageUrl?: string;
}

export function TechArticleJsonLd({
  locale = "en",
  title,
  description,
  path,
  imageUrl,
}: TechArticleJsonLdProps) {
  const data: Record<string, unknown> = {
    "@context": "https://schema.org",
    "@type": "TechArticle",
    headline: title,
    name: title,
    url: absoluteUrl(canonicalPath(path)),
    inLanguage: locale,
    isPartOf: {
      "@type": "WebSite",
      name: siteConfig.name,
      url: siteConfig.url,
    },
    publisher: {
      "@type": "Organization",
      name: siteConfig.name,
      url: siteConfig.url,
    },
  };
  if (description) data.description = description;
  if (imageUrl) data.image = imageUrl.startsWith("http") ? imageUrl : absoluteUrl(imageUrl);
  return <JsonLdScript data={data} />;
}

export interface ArticleJsonLdProps {
  locale?: Locale;
  title: string;
  description?: string;
  path: string;
  imageUrl?: string;
  datePublished: string;
  dateModified?: string;
  authorName?: string;
  authorUrl?: string;
  keywords?: readonly string[];
}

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
  const url = absoluteUrl(canonicalPath(path));
  const data: Record<string, unknown> = {
    "@context": "https://schema.org",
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
    publisher: {
      "@type": "Organization",
      name: siteConfig.name,
      url: siteConfig.url,
    },
  };
  if (description) data.description = description;
  if (imageUrl) data.image = imageUrl.startsWith("http") ? imageUrl : absoluteUrl(imageUrl);
  if (authorName) {
    data.author = {
      "@type": "Person",
      name: authorName,
      ...(authorUrl ? { url: authorUrl } : {}),
    };
  }
  if (keywords && keywords.length > 0) data.keywords = keywords.join(", ");
  return <JsonLdScript data={data} />;
}

export function WebSiteJsonLd({ locale = "en" }: { locale?: Locale } = {}) {
  return (
    <JsonLdScript
      data={{
        ...WEBSITE_JSON_LD_DATA,
        inLanguage: locale,
        description: m.site_description({}, { locale }),
        url: locale === "en" ? siteConfig.url : absoluteUrl(sitePath("/", locale)),
      }}
    />
  );
}
