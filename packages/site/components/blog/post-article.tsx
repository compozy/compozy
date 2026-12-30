import * as m from "@compozy/i18n/messages/site_blog";
import type { Locale } from "@compozy/i18n";
/** One post: an editorial opening, a numbered reading column, and a section rail that fills as you read. */
import { cn } from "@compozy/ui";
import { ArrowLeft } from "@compozy/ui/icons";
import Link from "@/components/site/site-link";
import type { ReactNode } from "react";

import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { H2 } from "@/components/site/primitives";
import type { PostAuthor } from "@/lib/blog";
import { formatPostDate, topicLabel, type BlogEntry } from "@/lib/blog-index";

import { AuthorAvatar } from "./author-avatar";
import { PosterCard } from "./cards";
import { CopyLink } from "./copy-link";
import { CoverArt } from "./cover-art";
import { categoryLabel } from "./format";
import { PROSE } from "./prose-rhythm";
import { ReadingLayout, type RailSection } from "./reading-layout";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-[13px] text-subtle">{label}</dt>
      <dd className="m-0 mt-1 text-[15px] text-fg">{children}</dd>
    </div>
  );
}

function AuthorLink({ author, children }: { author: PostAuthor; children: ReactNode }) {
  const className = "flex items-center gap-3";
  return author.url ? (
    <a href={author.url} target="_blank" rel="author noopener noreferrer" className={className}>
      {children}
    </a>
  ) : (
    <div className={className}>{children}</div>
  );
}

export function PostArticle({
  locale = "en",
  entry,
  author,
  sections,
  related,
  children,
}: {
  locale?: Locale;
  entry: BlogEntry;
  author: PostAuthor;
  sections: readonly RailSection[];
  related: readonly BlogEntry[];
  /** The rendered MDX body. */
  children: ReactNode;
}) {
  return (
    <article className={cn(CONTAINER, "pt-[120px] pb-28 md:pt-[136px]")}>
      <nav
        aria-label={m.site_blog_crumb({}, { locale })}
        className="flex items-center gap-2.5 text-[14px] text-muted-foreground"
      >
        <Link
          href="/blog"
          className="inline-flex items-center gap-2 outline-none transition-colors hover:text-fg focus-visible:text-fg"
        >
          <ArrowLeft aria-hidden className="size-4" /> Blog
        </Link>
        <span aria-hidden className="text-subtle">
          /
        </span>
        <Link
          href={`/blog/categories/${entry.category}`}
          className="outline-none transition-colors hover:text-fg focus-visible:text-fg"
        >
          {categoryLabel(entry.category, locale)}
        </Link>
      </nav>
      <header className="mt-10 grid gap-x-16 gap-y-8 lg:grid-cols-[minmax(0,1fr)_300px] lg:items-end">
        <div>
          <p className="m-0 font-mono text-[13.5px] text-subtle">
            {m.site_blog_number({}, { locale })} {entry.number}
          </p>
          <h1 className="m-0 mt-5 font-display text-[40px]/[1.04] font-normal tracking-[-0.03em] text-balance text-fg md:text-[72px]/[1]">
            {entry.title}
          </h1>
        </div>
        <p className="m-0 text-[18px]/[1.55] text-pretty text-muted-foreground lg:pb-2">
          {entry.description}
        </p>
      </header>
      <div
        className={cn(
          "mt-10 flex flex-wrap items-center justify-between gap-6 border-y py-5",
          HAIRLINE
        )}
      >
        <div className="flex flex-wrap items-center gap-x-12 gap-y-4">
          <AuthorLink author={author}>
            <AuthorAvatar author={author} size={40} className="size-10 text-[15px]" />
            <span>
              <span className="block text-[13px] text-subtle">
                {m.site_blog_by({}, { locale })}
              </span>
              <span className="mt-1 block text-[15px] text-fg">{author.name}</span>
            </span>
          </AuthorLink>
          <dl className="m-0 flex flex-wrap items-center gap-x-12 gap-y-4">
            <Fact label={m.site_blog_published({}, { locale })}>
              <time dateTime={entry.date}>{formatPostDate(entry.date, locale)}</time>
            </Fact>
            {entry.updated && entry.updated !== entry.date ? (
              <Fact label={m.site_blog_updated({}, { locale })}>
                <time dateTime={entry.updated}>{formatPostDate(entry.updated, locale)}</time>
              </Fact>
            ) : null}
            <Fact label={m.site_blog_time({}, { locale })}>
              {entry.minutes.toLocaleString(locale)} min
            </Fact>
          </dl>
        </div>
        <CopyLink permalink={entry.permalink} />
      </div>
      <div className="group/post relative mt-10 aspect-[16/9] overflow-hidden rounded-[24px] border border-site-light-090 bg-black md:aspect-[21/8]">
        <CoverArt
          cover={entry.cover}
          alt={entry.cover.alt}
          sizes="(min-width: 1280px) 1200px, 100vw"
          priority
        />
      </div>
      <ReadingLayout sections={sections}>
        <div className={cn("blog-body", PROSE)}>{children}</div>
        <ul className="m-0 mt-16 flex list-none flex-wrap gap-2 p-0">
          {entry.tags.map(tag => (
            <li key={tag}>
              <Link
                href={`/blog/?topic=${encodeURIComponent(tag)}`}
                className="inline-flex min-h-9 items-center rounded-pill border border-site-light-120 px-3.5 py-1 text-[13.5px] text-muted-foreground outline-none transition-colors hover:border-site-light-250 hover:text-fg focus-visible:ring-2 focus-visible:ring-brand"
              >
                {topicLabel(tag, locale)}
              </Link>
            </li>
          ))}
        </ul>
        <div className="mt-10 flex flex-wrap items-start justify-between gap-5 rounded-[20px] border border-site-light-100 bg-site-light-025 p-6">
          <div className="min-w-0 flex-1">
            <AuthorLink author={author}>
              <AuthorAvatar author={author} size={56} className="size-14 text-[20px]" />
              <span>
                <span className="block text-[17px] font-medium text-fg">{author.name}</span>
                {author.role ? (
                  <span className="block text-[14.5px] text-muted-foreground">{author.role}</span>
                ) : null}
              </span>
            </AuthorLink>
            {author.bio ? (
              <p className="m-0 mt-3 max-w-[58ch] text-[14.5px]/[1.55] text-muted-foreground">
                {author.bio}
              </p>
            ) : null}
          </div>
          <CopyLink permalink={entry.permalink} />
        </div>
      </ReadingLayout>
      <section className={cn("mt-24 border-t pt-16", HAIRLINE)}>
        <H2 size="sm">{m.site_blog_more({}, { locale })}</H2>
        <div className="mt-10 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
          {related.map(item => (
            <PosterCard locale={locale} key={item.slug} entry={item} />
          ))}
        </div>
      </section>
    </article>
  );
}
