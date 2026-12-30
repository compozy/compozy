/** The top of every page: where you are, what the page is, and what you can do with it. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_ui";
import { Pill, cn } from "@compozy/ui";
import { ArrowLeft, ArrowRight } from "@compozy/ui/icons";
import { ClaudeLogo, GithubLogo, OpenAILogo } from "@compozy/ui/logos";
import Link from "@/components/site/site-link";
import type { ReactNode } from "react";

import { FOCUS, LINE } from "@/components/docs/docs-classes";
import { LLMCopyButton, type DocPageActionsContext } from "@/components/docs/page-actions";
import { maturityLabel, type MaturityLevel } from "@/lib/doc-maturity";
import { navKey } from "@/lib/docs-navigation";
import { countNavPages, topFolderOf, type DocsPlace } from "@/lib/docs-shell";
import { absoluteUrl } from "@/lib/site-config";

const CRUMB = cn("rounded-[6px] text-muted-foreground transition-colors hover:text-fg", FOCUS);
const ACTION = cn(
  "inline-flex h-8 items-center gap-2 rounded-[10px] border border-site-light-100 px-3 text-[13px] text-fg/80 transition-colors hover:border-site-light-200 hover:text-fg",
  FOCUS
);

function Breadcrumb({ place, locale }: { place: DocsPlace; locale: Locale }) {
  const crumbs: { key: string; label: string; href: string | null }[] = [
    { key: "docs", label: m.docs_ui_home({}, { locale }), href: "/docs" },
  ];
  if (place.section) {
    crumbs.push({ key: place.section.id, label: place.section.label, href: place.section.href });
  }
  for (const node of place.trail) {
    crumbs.push({ key: navKey(node), label: node.name, href: node.url ?? null });
  }
  return (
    <nav aria-label={m.docs_ui_crumb({}, { locale })}>
      <ol className="m-0 flex list-none flex-wrap items-center gap-x-2 gap-y-1 p-0 text-[13.5px]">
        {crumbs.map(crumb => (
          <li key={crumb.key} className="inline-flex items-center gap-2">
            {crumb.href === null ? (
              <span className="text-muted-foreground">{crumb.label}</span>
            ) : (
              <Link href={crumb.href} className={CRUMB}>
                {crumb.label}
              </Link>
            )}
            <span aria-hidden className="text-subtle">
              /
            </span>
          </li>
        ))}
        <li aria-current="page" className="text-fg">
          {place.node.children ? m.docs_ui_overview({}, { locale }) : place.title}
        </li>
      </ol>
    </nav>
  );
}

function PageActions({
  markdownUrl,
  githubUrl,
  locale,
}: DocPageActionsContext & { locale: Locale }) {
  const prompt = encodeURIComponent(
    m.docs_ui_prompt({ url: absoluteUrl(markdownUrl) }, { locale })
  );
  return (
    <div className="flex flex-wrap items-center gap-2">
      <LLMCopyButton markdownUrl={markdownUrl} />
      <a
        href={`https://chatgpt.com/?q=${prompt}`}
        target="_blank"
        rel="noopener noreferrer"
        className={ACTION}
      >
        <OpenAILogo className="size-3.5" /> {m.docs_ui_chatgpt({}, { locale })}
      </a>
      <a
        href={`https://claude.ai/new?q=${prompt}`}
        target="_blank"
        rel="noopener noreferrer"
        className={ACTION}
      >
        <ClaudeLogo className="size-3.5" /> {m.docs_ui_claude({}, { locale })}
      </a>
      <a
        href={githubUrl}
        target="_blank"
        rel="noopener noreferrer"
        aria-label={m.docs_ui_github({}, { locale })}
        className={cn(ACTION, "px-2.5")}
      >
        <GithubLogo className="size-3.5" />
      </a>
    </div>
  );
}

export function DocsMasthead(props: {
  locale?: Locale;
  place: DocsPlace;
  /** Replaces the plain page title, as the CLI template's command in mono does. */
  title?: ReactNode;
  /** What the page is, in a few words: reading time, or a count for generated references. */
  facts?: string;
  maturity?: MaturityLevel;
  actions: DocPageActionsContext;
  /** The collapsed "On this page" shown below `xl`, where the rail is hidden. */
  toc?: ReactNode;
}) {
  const { place, locale = "en" } = props;
  const top = topFolderOf(place);
  const count = top ? countNavPages(top) : 0;
  return (
    <header className={cn("border-b pb-8", LINE)}>
      <Breadcrumb locale={locale} place={place} />
      <h1 className="mt-6 font-display text-[38px]/[1.08] font-normal tracking-[-0.03em] text-balance text-fg md:text-[50px]/[1.05]">
        {props.title ?? place.title}
      </h1>
      {place.description ? (
        <p className="mt-4 max-w-[680px] text-[18px]/[1.55] text-pretty text-muted-foreground md:text-[19px]/[1.55]">
          {place.description}
        </p>
      ) : null}
      <div className="mt-7 flex flex-wrap items-center justify-between gap-x-6 gap-y-4">
        <p className="m-0 flex flex-wrap items-center gap-x-4 gap-y-2 text-[13.5px] text-subtle">
          {props.maturity ? (
            <Pill tone={props.maturity === "alpha" ? "warning" : "success"} size="sm">
              {maturityLabel(props.maturity, locale)}
            </Pill>
          ) : null}
          {props.facts ? <span>{props.facts}</span> : null}
          {top ? (
            <span>
              {count === 1
                ? m.docs_ui_page_one({ name: top.name }, { locale })
                : m.docs_ui_page_count(
                    { count: count.toLocaleString(locale), name: top.name },
                    { locale }
                  )}
            </span>
          ) : null}
        </p>
        <PageActions locale={locale} {...props.actions} />
      </div>
      {props.toc}
    </header>
  );
}

function PagerLink({ place, next, locale }: { place: DocsPlace; next: boolean; locale: Locale }) {
  return (
    <Link
      href={place.url}
      rel={next ? "next" : "prev"}
      className={cn(
        "group flex flex-col gap-2 rounded-[16px] border border-site-light-090 bg-transparent p-5 transition-colors hover:border-site-light-200 hover:bg-site-light-025",
        next ? "items-end text-right sm:col-start-2" : "items-start text-left",
        FOCUS
      )}
    >
      <span className="flex items-center gap-2 text-[13px] text-subtle">
        {next ? null : (
          <ArrowLeft
            className="size-3.5 transition-transform group-hover:-translate-x-0.5"
            aria-hidden
          />
        )}
        {next ? m.docs_ui_next({}, { locale }) : m.docs_ui_prev({}, { locale })}
        {next ? (
          <ArrowRight
            className="size-3.5 transition-transform group-hover:translate-x-0.5"
            aria-hidden
          />
        ) : null}
      </span>
      <span className="text-[16.5px]/[1.3] text-fg">{place.title}</span>
      <span className="text-[13px] text-muted-foreground">
        {topFolderOf(place)?.name ?? place.section?.label ?? m.docs_ui_home({}, { locale })}
      </span>
    </Link>
  );
}

export function DocsPager({
  locale = "en",
  previous,
  next,
}: {
  locale?: Locale;
  previous: DocsPlace | null;
  next: DocsPlace | null;
}) {
  return (
    <nav
      aria-label={m.docs_ui_pager({}, { locale })}
      className={cn("mt-16 grid gap-4 border-t pt-8 sm:grid-cols-2", LINE)}
    >
      {previous ? <PagerLink locale={locale} place={previous} next={false} /> : null}
      {next ? <PagerLink locale={locale} place={next} next /> : null}
    </nav>
  );
}
