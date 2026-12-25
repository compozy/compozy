import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { sitePath } from "@/lib/site-locale";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { categoryLabel } from "@/components/blog/format";
import { railSections } from "@/components/blog/heading-slug";
import { MdxContent } from "@/components/blog/mdx-content";
import { PostArticle } from "@/components/blog/post-article";
import {
  ArticleJsonLd,
  BreadcrumbListJsonLd,
  type BreadcrumbItem,
} from "@/components/seo/structured-data";
import {
  allPosts,
  authorByHandle,
  blogEntry,
  blogPostCover,
  postAuthor,
  postBySlug,
  relatedPosts,
} from "@/lib/blog";
import { createPageMetadata } from "@/lib/site-config";

interface PageProps {
  params: Promise<{ slug: string; locale?: string }>;
}

export function generateStaticParams() {
  return allPosts().map(post => ({ slug: post.slug.replace(/^posts\//, "") }));
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { slug, locale: segment } = await params;
  const locale = siteLocale(segment);
  const post = postBySlug(slug, locale);
  if (!post) return {};
  const cover = blogPostCover(post);
  const author = authorByHandle(post.author, locale);
  const metadata = createPageMetadata({
    locale,
    title: post.title,
    description: post.description,
    path: post.permalink,
    image: {
      url: cover.src,
      alt: cover.alt,
      width: cover.width,
      height: cover.height,
    },
    keywords: post.tags,
  });
  return {
    ...metadata,
    authors: [{ name: author?.name ?? post.author, url: author?.github }],
    openGraph: {
      ...metadata.openGraph,
      type: "article",
      publishedTime: post.date,
      modifiedTime: post.updated ?? post.date,
      authors: author?.github ? [author.github] : undefined,
      section: categoryLabel(post.category, locale),
      tags: post.tags,
    },
    robots: {
      index: true,
      follow: true,
      googleBot: { index: true, follow: true, "max-image-preview": "large" },
    },
  };
}

export default async function BlogPostPage({ params }: PageProps) {
  const { slug, locale: segment } = await params;
  const locale = siteLocale(segment);
  const post = postBySlug(slug, locale);
  if (!post) notFound();

  const author = authorByHandle(post.author, locale);
  const cover = blogPostCover(post);
  const breadcrumbs: BreadcrumbItem[] = [
    { name: m.site_meta_home_crumb({}, { locale }), path: sitePath("/", locale) },
    { name: "Blog", path: sitePath("/blog/", locale) },
    { name: post.title, path: sitePath(`${post.permalink}/`, locale) },
  ];

  return (
    <>
      <ArticleJsonLd
        title={post.title}
        description={post.description}
        locale={locale}
        path={sitePath(post.permalink, locale)}
        imageUrl={cover.src}
        datePublished={post.date}
        dateModified={post.updated ?? post.date}
        authorName={author?.name ?? post.author}
        authorUrl={author?.github}
        keywords={post.tags}
      />
      <BreadcrumbListJsonLd items={breadcrumbs} />
      <PostArticle
        locale={locale}
        entry={blogEntry(post)}
        author={postAuthor(post)}
        sections={railSections(post.toc, postBySlug(post.slug)?.toc)}
        related={relatedPosts(post).map(blogEntry)}
      >
        <MdxContent locale={locale} code={post.body} />
      </PostArticle>
    </>
  );
}
