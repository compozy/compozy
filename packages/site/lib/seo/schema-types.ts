import type { Locale } from "@compozy/i18n";

export interface BreadcrumbItem {
  readonly name: string;
  readonly path?: string;
}

export interface SchemaImageInput {
  readonly url: string;
  readonly width?: number;
  readonly height?: number;
  readonly alt?: string;
}

export interface SchemaFaqItem {
  readonly question: string;
  readonly answer: string | readonly string[];
}

export interface SchemaListItemInput {
  readonly name: string;
  readonly path: string;
  readonly description?: string;
}

export interface SchemaAuthorInput {
  readonly handle?: string;
  readonly name: string;
  readonly url?: string;
  readonly role?: string;
  readonly bio?: string;
  readonly avatar?: string;
  readonly sameAs?: readonly string[];
}

export interface SchemaContributorInput {
  readonly name: string;
  readonly url?: string;
}

export interface SchemaHowToStepInput {
  readonly name: string;
  readonly text: string;
  readonly url?: string;
}

export interface SchemaDefinedTermInput {
  readonly id: string;
  readonly name: string;
  readonly description: string;
  readonly alternateName?: readonly string[];
}

export interface HomePageSchemaInput {
  readonly locale?: Locale;
  readonly softwareVersion?: string;
  readonly faqItems?: readonly SchemaFaqItem[];
}

export interface DownloadPageSchemaInput {
  readonly locale?: Locale;
  readonly releaseVersion?: string;
  readonly datePublished?: string;
  readonly releaseUrl?: string;
  readonly faqItems?: readonly SchemaFaqItem[];
}

export interface PricingPageSchemaInput {
  readonly locale?: Locale;
  readonly faqItems: readonly SchemaFaqItem[];
}

export interface DocsPageSchemaInput {
  readonly locale?: Locale;
  readonly path: string;
  readonly title: string;
  readonly description?: string;
  readonly imageUrl?: string;
  readonly breadcrumbs: readonly BreadcrumbItem[];
  readonly isHome?: boolean;
  readonly articleSection?: string;
  readonly dateModified?: string;
}

export interface BlogIndexSchemaInput {
  readonly locale?: Locale;
  readonly title?: string;
  readonly description?: string;
  readonly posts: readonly SchemaListItemInput[];
}

export interface BlogCategorySchemaInput {
  readonly locale?: Locale;
  readonly categorySlug: string;
  readonly categoryLabel: string;
  readonly title: string;
  readonly description?: string;
  readonly posts: readonly SchemaListItemInput[];
}

export interface BlogPostSchemaInput {
  readonly locale?: Locale;
  readonly path: string;
  readonly title: string;
  readonly description?: string;
  readonly image?: SchemaImageInput | string;
  readonly datePublished: string;
  readonly dateModified?: string;
  readonly author?: SchemaAuthorInput;
  readonly category?: { readonly slug: string; readonly label: string };
  readonly keywords?: readonly string[];
  readonly readingMinutes?: number;
  readonly wordCount?: number;
}

export interface ChangelogIndexSchemaInput {
  readonly locale?: Locale;
  readonly title?: string;
  readonly description?: string;
  readonly releases: readonly SchemaListItemInput[];
  readonly totalCount?: number;
}

export interface ChangelogReleaseSchemaInput {
  readonly locale?: Locale;
  readonly version: string;
  readonly title: string;
  readonly description?: string;
  readonly datePublished: string;
  readonly releaseUrl?: string;
  readonly image?: SchemaImageInput | string;
  readonly contributors?: readonly SchemaContributorInput[];
}

export interface MarketplaceIndexSchemaInput {
  readonly locale?: Locale;
  readonly title?: string;
  readonly description?: string;
  readonly items: readonly SchemaListItemInput[];
  readonly totalCount: number;
}

export interface MarketplaceCategorySchemaInput {
  readonly locale?: Locale;
  readonly categorySlug: string;
  readonly categoryLabel: string;
  readonly title: string;
  readonly description?: string;
  readonly items: readonly SchemaListItemInput[];
  readonly totalCount?: number;
}

export interface MarketplaceEntrySchemaInput {
  readonly locale?: Locale;
  readonly kind: "bundled" | "extension" | "plugin";
  readonly path: string;
  readonly name: string;
  readonly description?: string;
  readonly version?: string;
  readonly author?: string;
  readonly category?: { readonly slug: string; readonly label: string };
  readonly repositoryUrl?: string;
  readonly homepageUrl?: string;
  readonly license?: string;
  readonly imageUrl?: string;
  readonly datePublished?: string;
  readonly dateModified?: string;
}

export interface LegalPageSchemaInput {
  readonly locale?: Locale;
  readonly path: string;
  readonly title: string;
  readonly description?: string;
  readonly dateModified?: string;
}

export interface GlossaryPageSchemaInput {
  readonly locale?: Locale;
  readonly path?: string;
  readonly title: string;
  readonly description?: string;
  readonly terms: readonly SchemaDefinedTermInput[];
}

export interface IntegrationsHubSchemaInput {
  readonly locale?: Locale;
  readonly path?: string;
  readonly title: string;
  readonly description?: string;
  readonly integrations: readonly SchemaListItemInput[];
}

export interface IntegrationDetailSchemaInput {
  readonly locale?: Locale;
  readonly path: string;
  readonly providerName: string;
  readonly title: string;
  readonly description?: string;
  readonly setupSteps?: readonly SchemaHowToStepInput[];
  readonly faqItems?: readonly SchemaFaqItem[];
}

export interface ComparePageSchemaInput {
  readonly locale?: Locale;
  readonly path?: string;
  readonly title: string;
  readonly description?: string;
  readonly faqItems?: readonly SchemaFaqItem[];
}
