import * as metaMessages from "@compozy/i18n/messages/site_meta";
import * as seoMessages from "@compozy/i18n/messages/site_seo";
import { siteConfig } from "@/lib/site-config";
import { buildBreadcrumbListNode, buildItemListNode, buildWebPageNode } from "./schema-builders";
import {
  buildBlogPostingNode,
  buildPersonNode,
  buildSoftwareSourceCodeNode,
  buildTechArticleNode,
} from "./schema-editorial-builders";
import {
  COMPOZY_LICENSE_URL,
  DEFAULT_CHANGELOG_ITEM_LIMIT,
  OG_IMAGE_HEIGHT,
  OG_IMAGE_WIDTH,
  ORGANIZATION_ID,
  SOFTWARE_ID,
  canonicalSiteUrl,
  entityId,
  idRef,
  personId,
  resolveSchemaUrl,
  sectionLabels,
} from "./schema-ids";
import type {
  BlogCategorySchemaInput,
  BlogIndexSchemaInput,
  BlogPostSchemaInput,
  BreadcrumbItem,
  ChangelogIndexSchemaInput,
  ChangelogReleaseSchemaInput,
  DocsPageSchemaInput,
  SchemaImageInput,
} from "./schema-types";
import { buildGraph, type JsonLdGraphDocument, type JsonLdNode } from "./serialize";

export function buildDocsPageGraph({
  locale = "en",
  path,
  title,
  description,
  imageUrl,
  breadcrumbs,
  isHome = false,
  articleSection,
  dateModified,
}: DocsPageSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const image: SchemaImageInput | undefined = imageUrl
    ? { url: imageUrl, width: OG_IMAGE_WIDTH, height: OG_IMAGE_HEIGHT, alt: title }
    : undefined;
  if (isHome) {
    return buildGraph([
      buildWebPageNode({
        locale,
        url,
        name: title,
        description,
        pageType: "CollectionPage",
        hasBreadcrumb: breadcrumbs.length > 0,
        aboutId: SOFTWARE_ID,
        image,
      }),
      buildBreadcrumbListNode(breadcrumbs, url, locale),
    ]);
  }
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: breadcrumbs.length > 0,
      mainEntityId: entityId(url, "article"),
      aboutId: SOFTWARE_ID,
      image,
      dateModified,
    }),
    buildTechArticleNode({ locale, url, title, description, image, articleSection, dateModified }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildBlogIndexGraph({
  locale = "en",
  title,
  description,
  posts,
}: BlogIndexSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/blog/", locale);
  const labels = sectionLabels(locale);
  const resolvedTitle = title ?? metaMessages.site_meta_blog({}, { locale });
  const resolvedDescription = description ?? metaMessages.site_meta_blog_summary({}, { locale });
  const blogId = entityId(url, "blog");
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.blog, path: "/blog/" },
  ];
  const blogNode: JsonLdNode = {
    "@type": "Blog",
    "@id": blogId,
    name: resolvedTitle,
    description: resolvedDescription,
    url,
    inLanguage: locale,
    publisher: idRef(ORGANIZATION_ID),
  };
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: resolvedTitle,
      description: resolvedDescription,
      pageType: "CollectionPage",
      hasBreadcrumb: true,
      mainEntityId: blogId,
    }),
    blogNode,
    buildItemListNode({ locale, url, items: posts, name: resolvedTitle }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildBlogCategoryGraph({
  locale = "en",
  categorySlug,
  categoryLabel,
  title,
  description,
  posts,
}: BlogCategorySchemaInput): JsonLdGraphDocument {
  const path = `/blog/categories/${encodeURIComponent(categorySlug)}/`;
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.blog, path: "/blog/" },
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
    }),
    buildItemListNode({ locale, url, items: posts, name: title }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildBlogPostGraph({
  locale = "en",
  path,
  title,
  description,
  image,
  datePublished,
  dateModified,
  author,
  category,
  keywords,
  readingMinutes,
  wordCount,
}: BlogPostSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const authorNode = author ? buildPersonNode(author) : null;
  const resolvedAuthorId = author ? personId(author.handle ?? author.name) : undefined;
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.blog, path: "/blog/" },
    ...(category
      ? [{ name: category.label, path: `/blog/categories/${encodeURIComponent(category.slug)}/` }]
      : []),
    { name: title, path },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: entityId(url, "article"),
      image,
      datePublished,
      dateModified: dateModified ?? datePublished,
    }),
    buildBlogPostingNode({
      locale,
      url,
      title,
      description,
      image,
      datePublished,
      dateModified,
      authorId: resolvedAuthorId,
      articleSection: category?.label,
      keywords,
      readingMinutes,
      wordCount,
    }),
    authorNode,
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildChangelogIndexGraph({
  locale = "en",
  title,
  description,
  releases,
  totalCount,
}: ChangelogIndexSchemaInput): JsonLdGraphDocument {
  const url = canonicalSiteUrl("/changelog/", locale);
  const labels = sectionLabels(locale);
  const resolvedTitle = title ?? metaMessages.site_meta_changelog({}, { locale });
  const resolvedDescription =
    description ?? metaMessages.site_meta_changelog_summary({}, { locale });
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.changelog, path: "/changelog/" },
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
      items: releases,
      totalCount: totalCount ?? releases.length,
      name: resolvedTitle,
      limit: DEFAULT_CHANGELOG_ITEM_LIMIT,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}

export function buildChangelogReleaseGraph({
  locale = "en",
  version,
  title,
  description,
  datePublished,
  releaseUrl,
  image,
  contributors,
}: ChangelogReleaseSchemaInput): JsonLdGraphDocument {
  const path = `/changelog/${encodeURIComponent(version)}`;
  const url = canonicalSiteUrl(path, locale);
  const labels = sectionLabels(locale);
  const releaseNodeId = entityId(url, "release");
  const breadcrumbs: BreadcrumbItem[] = [
    { name: labels.home, path: "/" },
    { name: labels.changelog, path: "/changelog/" },
    { name: version, path },
  ];
  return buildGraph([
    buildWebPageNode({
      locale,
      url,
      name: title,
      description,
      hasBreadcrumb: true,
      mainEntityId: entityId(url, "article"),
      aboutId: releaseNodeId,
      image,
      datePublished,
    }),
    buildTechArticleNode({
      locale,
      url,
      title,
      description,
      image,
      articleSection: labels.changelog,
      datePublished,
    }),
    buildSoftwareSourceCodeNode({
      locale,
      id: releaseNodeId,
      name: seoMessages.site_seo_release_name({ version }, { locale }),
      description,
      url: releaseUrl ? resolveSchemaUrl(releaseUrl) : url,
      version,
      codeRepository: siteConfig.repoUrl,
      license: COMPOZY_LICENSE_URL,
      datePublished,
      contributors,
    }),
    buildBreadcrumbListNode(breadcrumbs, url, locale),
  ]);
}
