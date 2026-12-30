import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { categoryLabel } from "@/components/blog/format";
import { railSections } from "@/components/blog/heading-slug";
import { MdxContent } from "@/components/blog/mdx-content";
import { PostArticle } from "@/components/blog/post-article";
import { BlogPostJsonLd } from "@/components/seo/structured-data";
import {
  allPosts,
  authorByHandle,
  blogEntry,
  blogPostCover,
  postAuthor,
  postBySlug,
  readingMinutes,
  relatedPosts,
} from "@/lib/blog";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

const POSTS_PREFIX_PATTERN = /^posts\//;

interface PageProps {
  params: Promise<{ slug: string; locale?: string }>;
}

export function generateStaticParams() {
  return allPosts().map(post => ({ slug: post.slug.replace(POSTS_PREFIX_PATTERN, "") }));
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { slug, locale: segment } = await params;
  const locale = siteLocale(segment);
  const post = postBySlug(slug, locale);
  if (!post) notFound();
  const author = authorByHandle(post.author, locale);
  const publicSlug = post.slug.replace(POSTS_PREFIX_PATTERN, "");
  const metadata = createPageMetadata({
    locale,
    title: post.title,
    description: post.description,
    path: post.permalink,
    type: "article",
    keywords: post.tags,
    robots: {
      index: true,
      follow: true,
      googleBot: { index: true, follow: true, "max-image-preview": "large" },
    },
  });
  return {
    ...metadata,
    alternates: {
      ...metadata.alternates,
      types: {
        "application/rss+xml": sitePath("/blog/feed.xml", locale),
        "text/markdown": sitePath(`/llms.mdx/blog/${publicSlug}/`, locale),
      },
    },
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
  };
}

export default async function BlogPostPage({ params }: PageProps) {
  const { slug, locale: segment } = await params;
  const locale = siteLocale(segment);
  const post = postBySlug(slug, locale);
  if (!post) notFound();

  const authorInfo = postAuthor(post);
  const cover = blogPostCover(post);

  return (
    <>
      <BlogPostJsonLd
        locale={locale}
        path={post.permalink}
        title={post.title}
        description={post.description}
        image={{
          url: cover.src,
          width: cover.width,
          height: cover.height,
          alt: cover.alt,
        }}
        datePublished={post.date}
        dateModified={post.updated ?? post.date}
        author={{
          handle: post.author,
          name: authorInfo.name,
          url: authorInfo.url,
          role: authorInfo.role,
          bio: authorInfo.bio,
          avatar: authorInfo.avatar,
          sameAs: authorInfo.sameAs,
        }}
        category={{ slug: post.category, label: categoryLabel(post.category, locale) }}
        keywords={post.tags}
        readingMinutes={readingMinutes(post)}
        wordCount={post.metadata.wordCount}
      />
      <PostArticle
        locale={locale}
        entry={blogEntry(post)}
        author={authorInfo}
        sections={railSections(post.toc, postBySlug(post.slug)?.toc)}
        related={relatedPosts(post).map(blogEntry)}
      >
        <MdxContent locale={locale} code={post.body} />
      </PostArticle>
    </>
  );
}
