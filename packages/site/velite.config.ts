import { COMPOZY_CODE_THEMES } from "@compozy/ui/lib/code-theme";
import { remarkTranslatedHeadings } from "./lib/translated-headings";
import { defineConfig, s } from "velite";
import rehypePrettyCode, { type Options as RehypePrettyCodeOptions } from "rehype-pretty-code";

const blogCategories = ["runtime", "engineering"] as const;

const prettyCodeOptions: Partial<RehypePrettyCodeOptions> = {
  theme: COMPOZY_CODE_THEMES.dark,
  keepBackground: false,
};

export default defineConfig({
  root: "content/blog",
  output: {
    data: ".velite",
    assets: "public/static/blog",
    base: "/static/blog/",
    name: "[name]-[hash:8].[ext]",
    clean: true,
    format: "esm",
  },
  collections: {
    posts: {
      name: "Post",
      pattern: ["posts/**/*.mdx", "posts-pt-BR/**/*.mdx"],
      schema: s
        .object({
          slug: s.path(),
          title: s.string().max(120),
          description: s.string().max(165),
          date: s.isodate(),
          updated: s.isodate().optional(),
          category: s.enum(blogCategories),
          tags: s.array(s.string()).default([]),
          author: s.string(),
          cover: s.image(),
          coverAlt: s.string().max(160).optional(),
          featured: s.boolean().default(false),
          excerpt: s.excerpt({ length: 240 }),
          metadata: s.metadata(),
          toc: s.toc({ minDepth: 2, maxDepth: 3 }),
          body: s.mdx(),
        })
        .transform(post => ({
          ...post,
          locale: post.slug.startsWith("posts-pt-BR/") ? ("pt-BR" as const) : ("en" as const),
          slug: post.slug.replace(/^posts-pt-BR\//, "posts/"),
          permalink: `/blog/${post.slug.replace(/^posts(?:-pt-BR)?\//, "")}`,
        })),
    },
    authors: {
      name: "Author",
      pattern: ["authors/*.yml", "authors-pt-BR/*.yml"],
      schema: s
        .object({
          file: s.path(),
          handle: s.string(),
          name: s.string(),
          bio: s.string().max(280),
          role: s.string().optional(),
          avatar: s.string(),
          github: s.string().url().optional(),
          x: s.string().url().optional(),
          website: s.string().url().optional(),
        })
        .transform(author => ({
          ...author,
          locale: author.file.startsWith("authors-pt-BR/") ? ("pt-BR" as const) : ("en" as const),
        })),
    },
  },
  mdx: {
    remarkPlugins: [remarkTranslatedHeadings],
    rehypePlugins: [[rehypePrettyCode, prettyCodeOptions]],
  },
});
