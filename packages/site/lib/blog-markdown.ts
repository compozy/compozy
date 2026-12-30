import { existsSync, readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Locale } from "@compozy/i18n";
import * as llm from "@compozy/i18n/messages/site_llm";
import * as meta from "@compozy/i18n/messages/site_meta";
import { authorByHandle, type Post } from "@/lib/blog";
import { localizeMarkdownLinks } from "@/lib/markdown-links";
import { expandMdxComponents } from "@/lib/mdx-llm-expand";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";

const SITE_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const FRONTMATTER_PATTERN = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/;
const POSTS_PREFIX_PATTERN = /^posts\//;
const VALID_BLOG_SLUG = /^[a-z0-9-]+$/;

function readBlogPostSource(slug: string, locale: Locale): string | null {
  if (!VALID_BLOG_SLUG.test(slug)) return null;
  const folder = locale === "pt-BR" ? "posts-pt-BR" : "posts";
  const filePath = resolve(SITE_ROOT, "content/blog", folder, `${slug}.mdx`);
  if (!existsSync(filePath)) return null;
  const raw = readFileSync(filePath, "utf8");
  return raw.replace(FRONTMATTER_PATTERN, "").trim();
}

/**
 * Formats a Velite blog post as clean standalone Markdown for `/llms.mdx/blog/[slug]/`, stripping
 * YAML frontmatter, expanding custom `<Callout>` blocks, and localizing internal public-route links.
 */
export function getBlogPostMarkdown(post: Post, locale: Locale = "en"): string | null {
  const slug = post.slug.replace(POSTS_PREFIX_PATTERN, "");
  const rawBody = readBlogPostSource(slug, locale);
  if (rawBody === null) return null;

  const author = authorByHandle(post.author, locale);
  const canonicalUrl = absoluteUrl(sitePath(canonicalPath(post.permalink), locale));
  const category =
    post.category === "engineering" ? meta.site_meta_engineering({}, { locale }) : "Runtime";
  const publishedDate = post.date.slice(0, 10);
  const updatedDate = post.updated?.slice(0, 10);

  const headerLines = [
    `# ${post.title}`,
    `URL: ${canonicalUrl}`,
    `${llm.site_llm_blog_meta_author({}, { locale })}: ${author?.name ?? post.author}`,
    `${llm.site_llm_blog_meta_category({}, { locale })}: ${category}`,
    meta.site_meta_published({ date: publishedDate }, { locale }),
  ];
  if (updatedDate && updatedDate !== publishedDate) {
    headerLines.push(`${llm.site_llm_blog_meta_updated({}, { locale })}: ${updatedDate}`);
  }

  const body = localizeMarkdownLinks(expandMdxComponents(rawBody, { locale }), locale);
  return [...headerLines, "", post.description, "", body].join("\n");
}
