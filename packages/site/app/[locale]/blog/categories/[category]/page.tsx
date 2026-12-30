import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { BlogPage } from "@/components/blog/blog-page";
import { categoryLabel } from "@/components/blog/format";
import { BlogCategoryJsonLd } from "@/components/seo/structured-data";
import { BLOG_CATEGORIES, type BlogCategory, postsByCategory } from "@/lib/blog";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

interface PageProps {
  params: Promise<{ category: string; locale?: string }>;
}

export function generateStaticParams() {
  return BLOG_CATEGORIES.map(category => ({ category }));
}

function isCategory(slug: string): slug is BlogCategory {
  return (BLOG_CATEGORIES as readonly string[]).includes(slug);
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { category, locale: segment } = await params;
  const locale = siteLocale(segment);
  if (!isCategory(category)) notFound();
  const label = categoryLabel(category, locale);
  const hasPosts = postsByCategory(category, locale).length > 0;
  const metadata = createPageMetadata({
    locale,
    title: m.site_meta_category({ name: label }, { locale }),
    description: m.site_meta_category_summary({ name: label }, { locale }),
    path: `/blog/categories/${category}`,
    robots: { index: hasPosts, follow: true },
    ...(hasPosts ? {} : { locales: [] }),
  });
  return {
    ...metadata,
    alternates: {
      ...metadata.alternates,
      types: { "application/rss+xml": sitePath("/blog/feed.xml", locale) },
    },
  };
}

export default async function CategoryArchivePage({ params }: PageProps) {
  const { category, locale: segment } = await params;
  const locale = siteLocale(segment);
  if (!isCategory(category)) notFound();
  const label = categoryLabel(category, locale);
  const posts = postsByCategory(category, locale).map(post => ({
    name: post.title,
    path: post.permalink,
    description: post.description,
  }));
  return (
    <>
      <BlogCategoryJsonLd
        locale={locale}
        categorySlug={category}
        categoryLabel={label}
        title={m.site_meta_category({ name: label }, { locale })}
        description={m.site_meta_category_summary({ name: label }, { locale })}
        posts={posts}
      />
      <BlogPage locale={locale} category={category} />
    </>
  );
}
