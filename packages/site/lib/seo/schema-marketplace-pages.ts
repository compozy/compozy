import type { Locale } from "@compozy/i18n";
import * as metaMessages from "@compozy/i18n/messages/site_meta";
import { siteConfig } from "@/lib/site-config";
import {
  buildBreadcrumbListNode,
  buildImageObject,
  buildItemListNode,
  buildWebPageNode,
} from "./schema-builders";
import { buildSoftwareSourceCodeNode } from "./schema-editorial-builders";
import {
  COMPOZY_APPLICATION_CATEGORY,
  COMPOZY_LICENSE_URL,
  DEFAULT_COLLECTION_ITEM_LIMIT,
  ORGANIZATION_ID,
  SOFTWARE_ID,
  canonicalSiteUrl,
  entityId,
  idRef,
  resolveSchemaUrl,
  sectionLabels,
  toIsoDate,
} from "./schema-ids";
import type {
  BreadcrumbItem,
  MarketplaceCategorySchemaInput,
  MarketplaceEntrySchemaInput,
  MarketplaceIndexSchemaInput,
} from "./schema-types";
import { buildGraph, type JsonLdGraphDocument, type JsonLdNode } from "./serialize";

export function buildMarketplaceIndexGraph({
  locale = "en",
  title,
  description,
  items,
  totalCount,
}: MarketplaceIndexSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/marketplace/", locale);
  const labels = sectionLabels(locale);
  const resolvedTitle = title ?? metaMessages.site_meta_marketplace_title({}, { locale });
  const resolvedDescription = description ?? metaMessages.site_meta_marketplace({}, { locale });
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.marketplace, path: "/marketplace/" },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: resolvedTitle,
      description: resolvedDescription,
      pageType: "CollectionPage",
      hasBreadcrumb: true,
      mainEntityId: entityId(url, "itemlist"),
      aboutId: SOFTWARE_ID,
    }),
    buildItemListNode({
      locale,
      url,
      items,
      totalCount,
      name: resolvedTitle,
      limit: DEFAULT_COLLECTION_ITEM_LIMIT,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildMarketplaceCategoryGraph({
  locale = "en",
  categorySlug,
  categoryLabel,
  title,
  description,
  items,
  totalCount,
}: MarketplaceCategorySchemaInput): JsonLdGraphDocument {
  const path = `/marketplace/categories/${encodeURIComponent(categorySlug)}/`;
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.marketplace, path: "/marketplace/" },
    { name: categoryLabel, path },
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
    buildItemListNode({
      locale,
      url,
      items,
      totalCount: totalCount ?? items.length,
      name: title,
      limit: DEFAULT_COLLECTION_ITEM_LIMIT,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

function buildMarketplaceSoftwareNode({
  locale,
  id,
  url,
  name,
  description,
  version,
  author,
  categoryLabel,
  repositoryUrl,
  homepageUrl,
  license,
  imageUrl,
  datePublished,
  dateModified,
}: {
  readonly locale: Locale;
  readonly id: string;
  readonly url: string;
  readonly name: string;
  readonly description?: string;
  readonly version?: string;
  readonly author?: string;
  readonly categoryLabel?: string;
  readonly repositoryUrl?: string;
  readonly homepageUrl?: string;
  readonly license?: string;
  readonly imageUrl?: string;
  readonly datePublished?: string;
  readonly dateModified?: string;
}): JsonLdNode {
  const node: JsonLdNode = {
    "@type": "SoftwareApplication",
    "@id": id,
    name,
    url,
    inLanguage: locale,
    applicationCategory: COMPOZY_APPLICATION_CATEGORY,
    isPartOf: idRef(SOFTWARE_ID),
  };
  if (description) node.description = description;
  if (categoryLabel) node.applicationSubCategory = categoryLabel;
  if (version) node.softwareVersion = version;
  if (author) {
    node.author =
      author === siteConfig.name
        ? idRef(ORGANIZATION_ID)
        : { "@type": "Organization", name: author };
  }
  if (repositoryUrl) node.codeRepository = resolveSchemaUrl(repositoryUrl);
  if (homepageUrl) node.sameAs = resolveSchemaUrl(homepageUrl);
  if (license) node.license = license;
  if (imageUrl) node.image = buildImageObject(imageUrl);
  const published = toIsoDate(datePublished);
  if (published) node.datePublished = published;
  const modified = toIsoDate(dateModified);
  if (modified) node.dateModified = modified;
  return node;
}

export function buildMarketplaceEntryGraph({
  locale = "en",
  kind,
  path,
  name,
  description,
  version,
  author,
  category,
  repositoryUrl,
  homepageUrl,
  license,
  imageUrl,
  datePublished,
  dateModified,
}: MarketplaceEntrySchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const entityNodeId = entityId(url, kind === "bundled" ? "source" : "software");
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.marketplace, path: "/marketplace/" },
    ...(category
      ? [
          {
            name: category.label,
            path: `/marketplace/categories/${encodeURIComponent(category.slug)}/`,
          },
        ]
      : []),
    { name, path },
  ];
  const primaryEntity: JsonLdNode =
    kind === "bundled"
      ? buildSoftwareSourceCodeNode({
          locale,
          id: entityNodeId,
          name,
          description,
          url,
          version,
          codeRepository: repositoryUrl ?? siteConfig.repoUrl,
          license: license ?? COMPOZY_LICENSE_URL,
          datePublished,
          dateModified,
        })
      : buildMarketplaceSoftwareNode({
          locale,
          id: entityNodeId,
          url,
          name,
          description,
          version,
          author,
          categoryLabel: category?.label,
          repositoryUrl,
          homepageUrl,
          license,
          imageUrl,
          datePublished,
          dateModified,
        });
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name,
      description,
      hasBreadcrumb: true,
      mainEntityId: entityNodeId,
      aboutId: SOFTWARE_ID,
      image: imageUrl,
      datePublished,
      dateModified,
    }),
    primaryEntity,
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}
