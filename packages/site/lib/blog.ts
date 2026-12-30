import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { authors, posts, type Author, type Post } from "#site/content";

import type { BlogEntry } from "./blog-index";

export const BLOG_CATEGORIES = ["runtime", "engineering"] as const;
export type BlogCategory = (typeof BLOG_CATEGORIES)[number];
export type BlogCover = { src: string; alt: string; width: number; height: number };

/** Newest first. On the same day the featured post leads, then slugs keep the order stable. */
const sortedPostsCache = posts.toSorted(
  (a, b) =>
    new Date(b.date).getTime() - new Date(a.date).getTime() ||
    Number(b.featured) - Number(a.featured) ||
    a.slug.localeCompare(b.slug)
);

const englishPosts: Post[] = [];
const englishToc = new Map<Post["slug"], Post["toc"]>();
for (const post of sortedPostsCache) {
  if (post.locale !== "en") continue;
  englishPosts.push(post);
  englishToc.set(post.slug, post.toc);
}

function preservePostLinks(items: Post["toc"], base: Post["toc"]): Post["toc"] {
  return items.map((item, index) => {
    const original = base[index];
    if (!original) return item;
    return {
      ...item,
      url: original.url,
      items: preservePostLinks(item.items ?? [], original.items ?? []),
    };
  });
}

const localizedPosts = {
  en: englishPosts,
  "pt-BR": sortedPostsCache.flatMap(post => {
    if (post.locale !== "pt-BR") return [];
    return [{ ...post, toc: preservePostLinks(post.toc, englishToc.get(post.slug) ?? []) }];
  }),
};

export function allPosts(locale: Locale = "en"): Post[] {
  return localizedPosts[locale];
}

export function postBySlug(slug: string, locale: Locale = "en"): Post | undefined {
  const target = slug.startsWith("posts/") ? slug : `posts/${slug}`;
  return allPosts(locale).find(post => post.slug === target);
}

export function postsByCategory(category: BlogCategory, locale: Locale = "en"): Post[] {
  return allPosts(locale).filter(post => post.category === category);
}

export function featuredPost(locale: Locale = "en"): Post | undefined {
  return allPosts(locale).find(post => post.featured) ?? allPosts(locale)[0];
}

export function blogPostCover(
  post: Pick<Post, "cover" | "title"> & { coverAlt?: string; locale?: Locale }
): BlogCover {
  return {
    src: post.cover.src,
    alt: post.coverAlt ?? m.site_meta_cover({ title: post.title }, { locale: post.locale ?? "en" }),
    width: post.cover.width,
    height: post.cover.height,
  };
}

/** The post's issue number: the oldest post is 01, so a number never changes once published. */
export function postNumber(post: Pick<Post, "slug">): string {
  const index = allPosts().findIndex(candidate => candidate.slug === post.slug);
  return String(allPosts().length - index).padStart(2, "0");
}

export function readingMinutes(post: Pick<Post, "metadata">): number {
  return Math.max(1, Math.round(post.metadata.readingTime));
}

export function blogEntry(post: Post): BlogEntry {
  const cover = blogPostCover(post);
  return {
    slug: post.slug.replace(/^posts\//, ""),
    permalink: post.permalink,
    title: post.title,
    description: post.description,
    date: post.date,
    ...(post.updated ? { updated: post.updated } : {}),
    category: post.category,
    tags: post.tags,
    featured: post.featured,
    minutes: readingMinutes(post),
    number: postNumber(post),
    cover: {
      src: cover.src,
      alt: cover.alt,
      width: cover.width,
      height: cover.height,
      blurDataURL: post.cover.blurDataURL,
    },
  };
}

export function blogEntries(locale: Locale = "en"): BlogEntry[] {
  return allPosts(locale).map(blogEntry);
}

export function relatedPosts(post: Post, limit = 3): Post[] {
  const candidates = allPosts(post.locale).filter(candidate => candidate.slug !== post.slug);
  const tagSet = new Set(post.tags);
  const scored = candidates.map(candidate => {
    let score = 0;
    if (candidate.category === post.category) score += 3;
    for (const tag of candidate.tags) {
      if (tagSet.has(tag)) score += 1;
    }
    return { candidate, score };
  });
  return scored
    .toSorted((a, b) => {
      if (b.score !== a.score) return b.score - a.score;
      return new Date(b.candidate.date).getTime() - new Date(a.candidate.date).getTime();
    })
    .slice(0, limit)
    .map(entry => entry.candidate);
}

export function authorByHandle(handle: string, locale: Locale = "en"): Author | undefined {
  return authors.find(author => author.handle === handle && author.locale === locale);
}

export interface PostAuthor {
  name: string;
  role?: string;
  bio?: string;
  url?: string;
  sameAs?: readonly string[];
  avatar?: string;
}

/** The byline: the author's GitHub avatar when a profile is known. */
export function postAuthor(post: Pick<Post, "author"> & { locale?: Locale }): PostAuthor {
  const author = authorByHandle(post.author, post.locale);
  if (!author) return { name: post.author };
  const sameAs = [author.github, author.x, author.website].filter(
    (value): value is string => Boolean(value)
  );
  return {
    name: author.name,
    role: author.role,
    bio: author.bio,
    url: author.github ?? author.website ?? author.x,
    sameAs: sameAs.length > 0 ? sameAs : undefined,
    avatar: author.github ? `${author.github}.png?size=96` : undefined,
  };
}

export type { Author, Post };
