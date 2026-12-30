import * as m from "@compozy/i18n/messages/site_legal";
import type { Locale } from "@compozy/i18n";
import { cn } from "@compozy/ui";
import Link from "@/components/site/site-link";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

import { DOCS_PROSE } from "@/components/docs/docs-classes";
import { DocsH2, DocsInlineCode, DocsLink, DocsTable } from "@/components/docs/docs-prose";
import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import { H1 } from "@/components/site/primitives";
import { abuseReport } from "./abuse-content";
import { LEGAL_DOC_IDS, legalDocuments, type LegalDocId } from "./legal-content";
import { LegalDesktopToc, LegalMobileToc } from "./legal-toc";

const MARKDOWN_COMPONENTS: Components = {
  a: ({ node: _node, ...props }) => <DocsLink {...props} />,
  table: ({ node: _node, ...props }) => <DocsTable {...props} />,
  code: ({ node: _node, ...props }) => <DocsInlineCode {...props} />,
};

const DOCUMENT_IDS = [...LEGAL_DOC_IDS, "abuse"] as const;

export function LegalPage({
  docId,
  locale = "en",
  mobileTocDefaultOpen = false,
}: {
  docId: LegalDocId | "abuse";
  locale?: Locale;
  mobileTocDefaultOpen?: boolean;
}) {
  const documents = { ...legalDocuments(locale), abuse: abuseReport(locale) };
  const doc = documents[docId];
  const tocItems = doc.sections.map(section => ({ id: section.id, title: section.title }));

  return (
    <div className="pt-28 pb-24 md:pt-36">
      <div
        className={cn(
          CONTAINER,
          "grid gap-x-16 xl:grid-cols-[minmax(0,760px)_240px] xl:justify-between"
        )}
      >
        <article className="min-w-0">
          <header className={cn("border-b pb-8", HAIRLINE)}>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <nav
                aria-label={m.site_legal_crumb({}, { locale })}
                className="text-[13.5px] text-muted-foreground"
              >
                <ol className="m-0 flex list-none flex-wrap items-center gap-2 p-0">
                  <li>
                    <Link
                      href="/"
                      className={cn("rounded-[4px] transition-colors hover:text-fg", FOCUS)}
                    >
                      {m.site_legal_home({}, { locale })}
                    </Link>
                  </li>
                  <li aria-hidden className="text-subtle">
                    /
                  </li>
                  <li>
                    <span>{m.site_legal_legal({}, { locale })}</span>
                  </li>
                  <li aria-hidden className="text-subtle">
                    /
                  </li>
                  <li aria-current="page" className="text-fg">
                    {doc.title}
                  </li>
                </ol>
              </nav>

              <nav
                aria-label={m.site_legal_navigation({}, { locale })}
                className="flex flex-wrap items-center gap-1"
              >
                {DOCUMENT_IDS.map(tabId => {
                  const item = documents[tabId];
                  const selected = tabId === docId;
                  return (
                    <Link
                      key={tabId}
                      href={item.route}
                      aria-current={selected ? "page" : undefined}
                      className={cn(
                        "rounded-[8px] px-2.5 py-1 text-[13px] transition-colors",
                        selected
                          ? "bg-site-light-100 text-fg"
                          : "text-muted-foreground hover:text-fg",
                        FOCUS
                      )}
                    >
                      {item.navLabel}
                    </Link>
                  );
                })}
              </nav>
            </div>

            <div className="mt-6 [&_h1]:text-[36px]/[1.08] [&_h1]:md:text-[50px]/[1.05]">
              <H1>{doc.title}</H1>
            </div>
            <p className="m-0 mt-4 max-w-[660px] text-[17.5px]/[1.55] text-pretty text-muted-foreground md:text-[18.5px]">
              {doc.summary}
            </p>
            <p className="m-0 mt-5 font-mono text-[12.5px] text-subtle">
              {m.site_legal_updated({}, { locale })} {doc.lastUpdated}
            </p>

            <LegalMobileToc items={tocItems} defaultOpen={mobileTocDefaultOpen} />
          </header>

          <div className={cn("pt-9 [&_h2]:scroll-mt-28 [&_h3]:scroll-mt-28", DOCS_PROSE)}>
            {doc.sections.map(section => (
              <section key={section.id} aria-label={section.title} className="mt-9 first:mt-0">
                <DocsH2 id={section.id} locale={locale}>
                  {section.title}
                </DocsH2>
                <div className={DOCS_PROSE}>
                  <ReactMarkdown remarkPlugins={[remarkGfm]} components={MARKDOWN_COMPONENTS}>
                    {section.body}
                  </ReactMarkdown>
                  {docId === "terms" && section.id === "acceptable-use-and-suspension" ? (
                    <p>
                      <DocsLink href={documents.abuse.route}>
                        {m.site_legal_abuse({}, { locale })}
                      </DocsLink>{" "}
                      {m.site_legal_report_hint({}, { locale })}{" "}
                      <DocsInlineCode>*.compozy.run</DocsInlineCode>
                      {locale === "en" ? " " : ""}
                      {m.site_legal_address({}, { locale })}
                    </p>
                  ) : null}
                </div>
              </section>
            ))}
          </div>
        </article>

        <LegalDesktopToc items={tocItems} />
      </div>
    </div>
  );
}
