import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-locale";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { BlogPage } from "@/components/blog/blog-page";
import { categoryLabel } from "@/components/blog/format";
import { BLOG_CATEGORIES, type BlogCategory, postsByCategory } from "@/lib/blog";
import { createPageMetadata } from "@/lib/site-config";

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
  if (!isCategory(category)) return {};
  return {
    ...createPageMetadata({
      locale,
      title: m.site_meta_category({ name: categoryLabel(category, locale) }, { locale }),
      description: m.site_meta_category_summary(
        { name: categoryLabel(category, locale) },
        { locale }
      ),
      path: `/blog/categories/${category}`,
    }),
    robots: { index: postsByCategory(category, locale).length > 0, follow: true },
  };
}

export default async function CategoryArchivePage({ params }: PageProps) {
  const { category, locale: segment } = await params;
  const locale = siteLocale(segment);
  if (!isCategory(category)) notFound();
  return <BlogPage locale={locale} category={category} />;
}
