import type { Locale } from "@compozy/i18n";
import * as siteMessages from "@compozy/i18n/messages/site";
import * as pricingMessages from "@compozy/i18n/messages/site_pricing";
import * as seoMessages from "@compozy/i18n/messages/site_seo";
import { absoluteUrl, siteConfig } from "@/lib/site-config";
import {
  COMPOZY_APPLICATION_CATEGORY,
  COMPOZY_LICENSE_URL,
  COMPOZY_OPERATING_SYSTEMS,
  COMPOZY_ORIGIN,
  OG_IMAGE_HEIGHT,
  OG_IMAGE_WIDTH,
  ORGANIZATION_ID,
  ORGANIZATION_LEGAL_NAME,
  ORGANIZATION_LOGO_ID,
  ORGANIZATION_LOGO_PATH,
  ORGANIZATION_LOGO_SIZE,
  ORGANIZATION_SAME_AS,
  ORGANIZATION_SUPPORT_EMAIL,
  PRO_ANNUAL_PRICE_USD,
  PRO_MONTHLY_PRICE_USD,
  PRO_UPGRADE_ANNUAL_URL,
  PRO_UPGRADE_MONTHLY_URL,
  SOFTWARE_ID,
  breadcrumbId,
  canonicalSiteUrl,
  defaultSiteImageUrl,
  entityId,
  idRef,
  resolveSchemaUrl,
  toIsoDate,
  webpageId,
  websiteId,
} from "./schema-ids";
import type {
  BreadcrumbItem,
  SchemaFaqItem,
  SchemaImageInput,
  SchemaListItemInput,
} from "./schema-types";
import type { JsonLdNode } from "./serialize";

const ORGANIZATION_LANGUAGES = ["en", "pt-BR"] as const;

export function buildImageObject(image: SchemaImageInput | string): JsonLdNode {
  if (typeof image === "string") {
    return { "@type": "ImageObject", url: resolveSchemaUrl(image) };
  }
  const node: JsonLdNode = { "@type": "ImageObject", url: resolveSchemaUrl(image.url) };
  if (image.width) node.width = image.width;
  if (image.height) node.height = image.height;
  if (image.alt) node.caption = image.alt;
  return node;
}

export function buildOrganizationNode(locale: Locale): JsonLdNode {
  const logoUrl = absoluteUrl(ORGANIZATION_LOGO_PATH);
  return {
    "@type": "Organization",
    "@id": ORGANIZATION_ID,
    name: siteConfig.name,
    legalName: ORGANIZATION_LEGAL_NAME,
    url: COMPOZY_ORIGIN,
    description: seoMessages.site_seo_org_description({}, { locale }),
    logo: {
      "@type": "ImageObject",
      "@id": ORGANIZATION_LOGO_ID,
      url: logoUrl,
      contentUrl: logoUrl,
      width: ORGANIZATION_LOGO_SIZE,
      height: ORGANIZATION_LOGO_SIZE,
      caption: siteConfig.name,
    },
    image: idRef(ORGANIZATION_LOGO_ID),
    sameAs: [...ORGANIZATION_SAME_AS],
    email: ORGANIZATION_SUPPORT_EMAIL,
    contactPoint: [
      {
        "@type": "ContactPoint",
        email: ORGANIZATION_SUPPORT_EMAIL,
        contactType: "customer support",
        availableLanguage: [...ORGANIZATION_LANGUAGES],
      },
    ],
  };
}

/** Site identity without retired SearchAction (retired by Google Nov 2024; no HTML search page). */
export function buildWebSiteNode(locale: Locale): JsonLdNode {
  return {
    "@type": "WebSite",
    "@id": websiteId(locale),
    url: canonicalSiteUrl("/", locale),
    name: siteConfig.name,
    description: siteMessages.site_description({}, { locale }),
    inLanguage: locale,
    publisher: idRef(ORGANIZATION_ID),
  };
}

/** Truthful Free ($0 MIT) and Compozy Pro ($9.99/mo, $79.99/yr) offers backed by `/pricing/`. */
export function buildCompozyOffers(locale: Locale): readonly JsonLdNode[] {
  return [
    {
      "@type": "Offer",
      name: seoMessages.site_seo_offer_free_name({}, { locale }),
      description: pricingMessages.site_pricing_free_summary({}, { locale }),
      price: "0",
      priceCurrency: "USD",
      availability: "https://schema.org/InStock",
      url: canonicalSiteUrl("/download/", locale),
    },
    {
      "@type": "Offer",
      name: seoMessages.site_seo_offer_pro_monthly_name({}, { locale }),
      description: seoMessages.site_seo_offer_pro_monthly_description({}, { locale }),
      price: PRO_MONTHLY_PRICE_USD,
      priceCurrency: "USD",
      availability: "https://schema.org/InStock",
      url: PRO_UPGRADE_MONTHLY_URL,
      priceSpecification: {
        "@type": "UnitPriceSpecification",
        price: PRO_MONTHLY_PRICE_USD,
        priceCurrency: "USD",
        billingDuration: 1,
        unitCode: "MON",
      },
    },
    {
      "@type": "Offer",
      name: seoMessages.site_seo_offer_pro_annual_name({}, { locale }),
      description: seoMessages.site_seo_offer_pro_annual_description({}, { locale }),
      price: PRO_ANNUAL_PRICE_USD,
      priceCurrency: "USD",
      availability: "https://schema.org/InStock",
      url: PRO_UPGRADE_ANNUAL_URL,
      priceSpecification: {
        "@type": "UnitPriceSpecification",
        price: PRO_ANNUAL_PRICE_USD,
        priceCurrency: "USD",
        billingDuration: 1,
        unitCode: "ANN",
      },
    },
  ];
}

export function buildSoftwareApplicationNode({
  locale,
  description,
  downloadUrl,
  softwareVersion,
  datePublished,
  releaseNotes,
  includeProOffers = true,
  featureList,
}: {
  readonly locale: Locale;
  readonly description?: string;
  readonly downloadUrl?: string;
  readonly softwareVersion?: string;
  readonly datePublished?: string;
  readonly releaseNotes?: string;
  readonly includeProOffers?: boolean;
  readonly featureList?: readonly string[];
}): JsonLdNode {
  const offers = buildCompozyOffers(locale);
  const node: JsonLdNode = {
    "@type": "SoftwareApplication",
    "@id": SOFTWARE_ID,
    name: siteConfig.name,
    description: description ?? siteMessages.site_description({}, { locale }),
    url: canonicalSiteUrl("/", locale),
    inLanguage: locale,
    applicationCategory: COMPOZY_APPLICATION_CATEGORY,
    operatingSystem: COMPOZY_OPERATING_SYSTEMS,
    isAccessibleForFree: true,
    license: COMPOZY_LICENSE_URL,
    codeRepository: siteConfig.repoUrl,
    downloadUrl: downloadUrl
      ? resolveSchemaUrl(downloadUrl)
      : canonicalSiteUrl("/download/", locale),
    image: buildImageObject({
      url: defaultSiteImageUrl(locale),
      width: OG_IMAGE_WIDTH,
      height: OG_IMAGE_HEIGHT,
      alt: siteMessages.site_og({}, { locale }),
    }),
    author: idRef(ORGANIZATION_ID),
    publisher: idRef(ORGANIZATION_ID),
    offers: includeProOffers ? offers : offers[0],
  };
  if (softwareVersion) node.softwareVersion = softwareVersion;
  const published = toIsoDate(datePublished);
  if (published) node.datePublished = published;
  if (releaseNotes) node.releaseNotes = resolveSchemaUrl(releaseNotes);
  if (featureList && featureList.length > 0) node.featureList = [...featureList];
  return node;
}

export function buildWebPageNode({
  locale,
  url,
  name,
  description,
  pageType = "WebPage",
  hasBreadcrumb = false,
  mainEntityId,
  aboutId,
  image,
  datePublished,
  dateModified,
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly name: string;
  readonly description?: string;
  readonly pageType?: "WebPage" | "CollectionPage" | "AboutPage";
  readonly hasBreadcrumb?: boolean;
  readonly mainEntityId?: string;
  readonly aboutId?: string;
  readonly image?: SchemaImageInput | string;
  readonly datePublished?: string;
  readonly dateModified?: string;
}): JsonLdNode {
  const node: JsonLdNode = {
    "@type": pageType,
    "@id": webpageId(url),
    url,
    name,
    inLanguage: locale,
    isPartOf: idRef(websiteId(locale)),
  };
  if (description) node.description = description;
  if (hasBreadcrumb) node.breadcrumb = idRef(breadcrumbId(url));
  if (mainEntityId) node.mainEntity = idRef(mainEntityId);
  if (aboutId) node.about = idRef(aboutId);
  if (image) node.primaryImageOfPage = buildImageObject(image);
  const published = toIsoDate(datePublished);
  if (published) node.datePublished = published;
  const modified = toIsoDate(dateModified);
  if (modified) node.dateModified = modified;
  return node;
}

export function buildBreadcrumbListNode(
  items: readonly BreadcrumbItem[],
  url: string,
  locale: Locale
): JsonLdNode | null {
  if (items.length === 0) return null;
  return {
    "@type": "BreadcrumbList",
    "@id": breadcrumbId(url),
    itemListElement: items.map((item, index) => {
      const entry: JsonLdNode = { "@type": "ListItem", position: index + 1, name: item.name };
      if (item.path) entry.item = canonicalSiteUrl(item.path, locale);
      return entry;
    }),
  };
}

export function buildItemListNode({
  locale,
  url,
  items,
  totalCount,
  name,
  limit,
  fragment = "itemlist",
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly items: readonly SchemaListItemInput[];
  readonly totalCount?: number;
  readonly name?: string;
  readonly limit?: number;
  readonly fragment?: string;
}): JsonLdNode {
  const visible = limit === undefined ? items : items.slice(0, limit);
  const node: JsonLdNode = {
    "@type": "ItemList",
    "@id": entityId(url, fragment),
    numberOfItems: totalCount ?? items.length,
    itemListElement: visible.map((item, index) => {
      const entry: JsonLdNode = {
        "@type": "ListItem",
        position: index + 1,
        name: item.name,
        url: canonicalSiteUrl(item.path, locale),
      };
      if (item.description) entry.description = item.description;
      return entry;
    }),
  };
  if (name) node.name = name;
  return node;
}

/** Semantic FAQPage markup synced to visible page Q&As (targets Schema.org/AI search consumers). */
export function buildFaqPageNode(
  items: readonly SchemaFaqItem[],
  url: string,
  locale: Locale
): JsonLdNode | null {
  if (items.length === 0) return null;
  return {
    "@type": "FAQPage",
    "@id": entityId(url, "faq"),
    url,
    inLanguage: locale,
    isPartOf: idRef(websiteId(locale)),
    mainEntity: items.map(item => ({
      "@type": "Question",
      name: item.question,
      acceptedAnswer: {
        "@type": "Answer",
        text: typeof item.answer === "string" ? item.answer : item.answer.join("\n\n"),
      },
    })),
  };
}
