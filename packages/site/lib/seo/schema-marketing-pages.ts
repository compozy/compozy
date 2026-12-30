import type { Locale } from "@compozy/i18n";
import * as siteMessages from "@compozy/i18n/messages/site";
import * as metaMessages from "@compozy/i18n/messages/site_meta";
import * as seoMessages from "@compozy/i18n/messages/site_seo";
import { siteConfig } from "@/lib/site-config";
import {
  buildBreadcrumbListNode,
  buildFaqPageNode,
  buildItemListNode,
  buildOrganizationNode,
  buildSoftwareApplicationNode,
  buildWebPageNode,
  buildWebSiteNode,
} from "./schema-builders";
import { buildDefinedTermSetNode, buildHowToNode } from "./schema-editorial-builders";
import {
  OG_IMAGE_HEIGHT,
  OG_IMAGE_WIDTH,
  SOFTWARE_ID,
  canonicalSiteUrl,
  defaultSiteImageUrl,
  entityId,
  sectionLabels,
} from "./schema-ids";
import type {
  BreadcrumbItem,
  ComparePageSchemaInput,
  DownloadPageSchemaInput,
  GlossaryPageSchemaInput,
  HomePageSchemaInput,
  IntegrationDetailSchemaInput,
  IntegrationsHubSchemaInput,
  LegalPageSchemaInput,
  PricingPageSchemaInput,
} from "./schema-types";
import { buildGraph, type JsonLdGraphDocument } from "./serialize";

export function buildSiteIdentityGraph(locale: Locale = "en"): JsonLdGraphDocument {
  return buildGraph([buildOrganizationNode(locale), buildWebSiteNode(locale)]);
}

export function buildHomePageGraph({
  locale = "en",
  softwareVersion,
  faqItems,
}: HomePageSchemaInput = {}): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/", locale);
  const title = metaMessages.site_meta_home({}, { locale });
  const description = siteMessages.site_description({}, { locale });
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      mainEntityId: SOFTWARE_ID,
      image: {
        url: defaultSiteImageUrl(locale),
        width: OG_IMAGE_WIDTH,
        height: OG_IMAGE_HEIGHT,
        alt: siteMessages.site_og({}, { locale }),
      },
    }),
    buildSoftwareApplicationNode({ locale, description, softwareVersion }),
    faqItems ? buildFaqPageNode(faqItems, url, locale) : null,
  ]);
}

export function buildDownloadPageGraph({
  locale = "en",
  releaseVersion,
  datePublished,
  releaseUrl,
  faqItems,
}: DownloadPageSchemaInput = {}): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/download/", locale);
  const labels = sectionLabels(locale);
  const title = metaMessages.site_meta_download({}, { locale });
  const description = metaMessages.site_meta_download_summary({}, { locale });
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.download, path: "/download/" },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: SOFTWARE_ID,
    }),
    buildSoftwareApplicationNode({
      locale,
      description,
      downloadUrl: releaseUrl ?? url,
      softwareVersion: releaseVersion,
      datePublished,
      releaseNotes: releaseUrl,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
    faqItems ? buildFaqPageNode(faqItems, url, locale) : null,
  ]);
}

export function buildPricingPageGraph({
  locale = "en",
  faqItems,
}: PricingPageSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/pricing/", locale);
  const labels = sectionLabels(locale);
  const title = metaMessages.site_meta_pricing({}, { locale });
  const description = metaMessages.site_meta_pricing_summary({}, { locale });
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.pricing, path: "/pricing/" },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: SOFTWARE_ID,
    }),
    buildSoftwareApplicationNode({ locale, description, includeProOffers: true }),
    buildFaqPageNode(faqItems, url, locale),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildLegalPageGraph({
  locale = "en",
  path,
  title,
  description,
  dateModified,
}: LegalPageSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  // `/legal/` is not a routed page, so keep a 2-step trail with zero 404 breadcrumb targets.
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: title, path },
  ];
  return buildGraph([
    buildWebPageNode({ locale, url, name: title, description, hasBreadcrumb: true, dateModified }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildGlossaryPageGraph({
  locale = "en",
  path = "/glossary/",
  title,
  description,
  terms,
}: GlossaryPageSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.glossary, path },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: entityId(url, "glossary"),
      aboutId: SOFTWARE_ID,
    }),
    buildDefinedTermSetNode({ locale, url, name: title, description, terms }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildIntegrationsHubGraph({
  locale = "en",
  path = "/integrations/",
  title,
  description,
  integrations,
}: IntegrationsHubSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.integrations, path },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      pageType: "CollectionPage",
      hasBreadcrumb: true,
      mainEntityId: entityId(url, "itemlist"),
      aboutId: SOFTWARE_ID,
    }),
    buildItemListNode({ locale, url, items: integrations, name: title }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildIntegrationDetailGraph({
  locale = "en",
  path,
  providerName,
  title,
  description,
  setupSteps,
  faqItems,
}: IntegrationDetailSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.integrations, path: "/integrations/" },
    { name: providerName, path },
  ];
  const howToNode = setupSteps
    ? buildHowToNode({
        locale,
        url,
        name: seoMessages.site_seo_integration_howto_name({ provider: providerName }, { locale }),
        description,
        steps: setupSteps,
        tools: [siteConfig.name, providerName],
      })
    : null;
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: howToNode ? entityId(url, "howto") : SOFTWARE_ID,
      aboutId: SOFTWARE_ID,
    }),
    buildSoftwareApplicationNode({ locale, description, featureList: [providerName] }),
    howToNode,
    faqItems ? buildFaqPageNode(faqItems, url, locale) : null,
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildComparePageGraph({
  locale = "en",
  path = "/compare/",
  title,
  description,
  faqItems,
}: ComparePageSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.compare, path },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      aboutId: SOFTWARE_ID,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
    faqItems ? buildFaqPageNode(faqItems, url, locale) : null,
  ]);
}
