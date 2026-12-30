import type { Locale } from "@compozy/i18n";
import { buildImageObject } from "./schema-builders";
import {
  ORGANIZATION_ID,
  SOFTWARE_ID,
  canonicalSiteUrl,
  entityId,
  idRef,
  personId,
  resolveSchemaUrl,
  toIsoDate,
  webpageId,
  websiteId,
} from "./schema-ids";
import type {
  SchemaAuthorInput,
  SchemaContributorInput,
  SchemaDefinedTermInput,
  SchemaHowToStepInput,
  SchemaImageInput,
} from "./schema-types";
import type { JsonLdNode } from "./serialize";

export function buildPersonNode(author: SchemaAuthorInput): JsonLdNode {
  const node: JsonLdNode = {
    "@type": "Person",
    "@id": personId(author.handle ?? author.name),
    name: author.name,
  };
  if (author.url) node.url = resolveSchemaUrl(author.url);
  if (author.role) node.jobTitle = author.role;
  if (author.bio) node.description = author.bio;
  if (author.avatar) node.image = resolveSchemaUrl(author.avatar);
  if (author.sameAs && author.sameAs.length > 0) node.sameAs = [...author.sameAs];
  return node;
}

export function buildBlogPostingNode({
  locale,
  url,
  title,
  description,
  image,
  datePublished,
  dateModified,
  authorId,
  articleSection,
  keywords,
  readingMinutes,
  wordCount,
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly title: string;
  readonly description?: string;
  readonly image?: SchemaImageInput | string;
  readonly datePublished: string;
  readonly dateModified?: string;
  readonly authorId?: string;
  readonly articleSection?: string;
  readonly keywords?: readonly string[];
  readonly readingMinutes?: number;
  readonly wordCount?: number;
}): JsonLdNode {
  const published = toIsoDate(datePublished);
  const modified = toIsoDate(dateModified) ?? published;
  const node: JsonLdNode = {
    "@type": "BlogPosting",
    "@id": entityId(url, "article"),
    headline: title,
    name: title,
    url,
    inLanguage: locale,
    mainEntityOfPage: idRef(webpageId(url)),
    isPartOf: idRef(entityId(canonicalSiteUrl("/blog/", locale), "blog")),
    publisher: idRef(ORGANIZATION_ID),
  };
  if (published) node.datePublished = published;
  if (modified) node.dateModified = modified;
  if (description) node.description = description;
  if (image) node.image = buildImageObject(image);
  if (authorId) node.author = idRef(authorId);
  if (articleSection) node.articleSection = articleSection;
  if (keywords && keywords.length > 0) node.keywords = keywords.join(", ");
  if (readingMinutes && readingMinutes > 0) node.timeRequired = `PT${Math.round(readingMinutes)}M`;
  if (wordCount && wordCount > 0) node.wordCount = Math.round(wordCount);
  return node;
}

export function buildTechArticleNode({
  locale,
  url,
  title,
  description,
  image,
  articleSection,
  datePublished,
  dateModified,
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly title: string;
  readonly description?: string;
  readonly image?: SchemaImageInput | string;
  readonly articleSection?: string;
  readonly datePublished?: string;
  readonly dateModified?: string;
}): JsonLdNode {
  const node: JsonLdNode = {
    "@type": "TechArticle",
    "@id": entityId(url, "article"),
    headline: title,
    name: title,
    url,
    inLanguage: locale,
    mainEntityOfPage: idRef(webpageId(url)),
    isPartOf: idRef(websiteId(locale)),
    about: idRef(SOFTWARE_ID),
    author: idRef(ORGANIZATION_ID),
    publisher: idRef(ORGANIZATION_ID),
  };
  if (description) node.description = description;
  if (articleSection) node.articleSection = articleSection;
  if (image) node.image = buildImageObject(image);
  const published = toIsoDate(datePublished);
  if (published) node.datePublished = published;
  const modified = toIsoDate(dateModified);
  if (modified) node.dateModified = modified;
  return node;
}

export function buildSoftwareSourceCodeNode({
  locale,
  id,
  name,
  description,
  url,
  version,
  codeRepository,
  license,
  datePublished,
  dateModified,
  author = idRef(ORGANIZATION_ID),
  contributors,
  targetProductId = SOFTWARE_ID,
}: {
  readonly locale: Locale;
  readonly id: string;
  readonly name: string;
  readonly description?: string;
  readonly url: string;
  readonly version?: string;
  readonly codeRepository?: string;
  readonly license?: string;
  readonly datePublished?: string;
  readonly dateModified?: string;
  readonly author?: string | { "@id": string };
  readonly contributors?: readonly SchemaContributorInput[];
  readonly targetProductId?: string;
}): JsonLdNode {
  const node: JsonLdNode = {
    "@type": "SoftwareSourceCode",
    "@id": id,
    name,
    url,
    inLanguage: locale,
    author: typeof author === "string" ? { "@type": "Organization", name: author } : author,
    targetProduct: idRef(targetProductId),
  };
  if (description) node.description = description;
  if (version) node.version = version;
  if (codeRepository) node.codeRepository = resolveSchemaUrl(codeRepository);
  if (license) node.license = license;
  const published = toIsoDate(datePublished);
  if (published) node.datePublished = published;
  const modified = toIsoDate(dateModified);
  if (modified) node.dateModified = modified;
  if (contributors && contributors.length > 0) {
    node.contributor = contributors.map(contributor => ({
      "@type": "Person",
      name: contributor.name,
      ...(contributor.url ? { url: resolveSchemaUrl(contributor.url) } : {}),
    }));
  }
  return node;
}

export function buildHowToNode({
  locale,
  url,
  name,
  description,
  steps,
  tools,
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly name: string;
  readonly description?: string;
  readonly steps: readonly SchemaHowToStepInput[];
  readonly tools?: readonly string[];
}): JsonLdNode | null {
  if (steps.length === 0) return null;
  const node: JsonLdNode = {
    "@type": "HowTo",
    "@id": entityId(url, "howto"),
    name,
    inLanguage: locale,
    step: steps.map((step, index) => {
      const entry: JsonLdNode = {
        "@type": "HowToStep",
        position: index + 1,
        name: step.name,
        text: step.text,
      };
      if (step.url) entry.url = resolveSchemaUrl(step.url);
      return entry;
    }),
  };
  if (description) node.description = description;
  if (tools && tools.length > 0) {
    node.tool = tools.map(tool => ({ "@type": "HowToTool", name: tool }));
  }
  return node;
}

export function buildDefinedTermSetNode({
  locale,
  url,
  name,
  description,
  terms,
}: {
  readonly locale: Locale;
  readonly url: string;
  readonly name: string;
  readonly description?: string;
  readonly terms: readonly SchemaDefinedTermInput[];
}): JsonLdNode {
  const termSetId = entityId(url, "glossary");
  const node: JsonLdNode = {
    "@type": "DefinedTermSet",
    "@id": termSetId,
    name,
    url,
    inLanguage: locale,
    hasDefinedTerm: terms.map(term => {
      const termUrl = `${url}#${term.id}`;
      const entry: JsonLdNode = {
        "@type": "DefinedTerm",
        "@id": termUrl,
        name: term.name,
        description: term.description,
        url: termUrl,
        inDefinedTermSet: idRef(termSetId),
      };
      if (term.alternateName && term.alternateName.length > 0) {
        entry.alternateName = [...term.alternateName];
      }
      return entry;
    }),
  };
  if (description) node.description = description;
  return node;
}
