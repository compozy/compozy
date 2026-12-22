/** Stand-ins for the web pages. External sites keep their own light colors in both themes. */
import type { ReactNode } from "react";
import { cn } from "@compozy/ui";

import { StorePage } from "../integrated-browser-shared/checkout";
import type { Page, SiteId } from "./model";
import { SiteIcon } from "./site-icon";

interface Doc {
  brand: string;
  accent: string;
  nav: readonly string[];
  current: number;
  title: string;
  intro: string;
  sections: readonly { title: string; body: string; code?: string; link?: string }[];
}

const DOCS: Record<string, Doc> = {
  stripe: {
    brand: "Stripe Docs",
    accent: "#5b52e0",
    nav: ["Payment Element", "Layout", "Appearance", "Customize fields", "Testing"],
    current: 2,
    title: "Style the Payment Element",
    intro:
      "Match the form to your site. Start from a theme, then set variables for color, spacing and corner radius.",
    sections: [
      {
        title: "Variables",
        body: "Variables change many components at once. Set the base spacing unit before you write rules.",
        code: "const appearance = {\n  theme: 'night',\n  variables: {\n    spacingUnit: '4px',\n    borderRadius: '8px',\n  },\n};",
      },
      {
        title: "Rules",
        body: "Rules select one class of element, for example a label or the selected tab.",
      },
    ],
  },
  contrast: {
    brand: "W3C Web Accessibility Initiative",
    accent: "#1d5f9e",
    nav: ["Contrast (Minimum)", "Contrast (Enhanced)", "Non-text Contrast", "Text Spacing"],
    current: 0,
    title: "Understanding Contrast (Minimum)",
    intro:
      "Text must stand out from its background so that people with low vision can read it without assistive technology.",
    sections: [
      {
        title: "In brief",
        body: "Normal text needs a ratio of at least 4.5:1. Large text needs at least 3:1.",
      },
      {
        title: "Large text",
        body: "Text is large from 18 point, or from 14 point in bold. Placeholder text follows the same rule as other text.",
        link: "Contrast (Enhanced)",
      },
    ],
  },
  radio: {
    brand: "ARIA Authoring Practices Guide",
    accent: "#1d5f9e",
    nav: ["Menu Button", "Meter", "Radio Group", "Slider", "Spinbutton"],
    current: 2,
    title: "Radio Group Pattern",
    intro: "A radio group is a set of options where a person can select only one at a time.",
    sections: [
      {
        title: "Keyboard interaction",
        body: "Tab moves focus into and out of the group. Arrow keys move focus and select the next option.",
      },
      {
        title: "Roles",
        body: "The container has the role radiogroup. Each option has the role radio.",
      },
    ],
  },
};

function DocsPage({ doc, site }: { doc: Doc; site: SiteId }) {
  return (
    <article className="@container/doc min-h-full bg-white text-[15px] leading-relaxed text-[#27303a] selection:bg-[#b9d4fb] selection:text-[#121820]">
      <header className="flex items-center gap-2.5 border-b border-[#e3e6ea] px-6 py-3.5 text-[14px] font-semibold">
        <SiteIcon site={site} />
        {doc.brand}
      </header>
      <div className="mx-auto flex max-w-4xl gap-10 px-6 py-8">
        <nav
          aria-label={doc.brand}
          className="hidden w-44 shrink-0 space-y-2.5 text-[14px] text-[#5c6773] @2xl/doc:block"
        >
          {doc.nav.map((item, index) => (
            <p
              key={item}
              className={cn(index === doc.current && "font-semibold")}
              style={index === doc.current ? { color: doc.accent } : undefined}
            >
              {item}
            </p>
          ))}
        </nav>
        <div className="min-w-0 flex-1 space-y-5">
          <h1 className="text-[26px] leading-tight font-semibold text-balance text-[#121820]">
            {doc.title}
          </h1>
          <p className="text-[#45505c]">{doc.intro}</p>
          {doc.sections.map(section => (
            <section key={section.title} className="space-y-2">
              <h2 className="text-[18px] font-semibold text-[#121820]">{section.title}</h2>
              <p>{section.body}</p>
              {section.link ? (
                <p>
                  See also{" "}
                  <a
                    href="#contrast-enhanced"
                    className="underline underline-offset-2"
                    style={{ color: doc.accent }}
                    onClick={event => event.preventDefault()}
                  >
                    {section.link}
                  </a>
                </p>
              ) : null}
              {section.code ? (
                <pre className="overflow-x-auto rounded-md bg-[#f4f5f8] p-4 font-mono text-[13px] leading-6 text-[#27303a]">
                  {section.code}
                </pre>
              ) : null}
            </section>
          ))}
        </div>
      </div>
    </article>
  );
}

export function BrowserPageContent({ page, overlay }: { page: Page; overlay?: ReactNode }) {
  const doc = DOCS[page.id] ?? DOCS[page.site];
  return (
    <div className="relative min-h-0 flex-1 overflow-auto" data-slot="browser-page">
      {doc ? <DocsPage doc={doc} site={page.site} /> : <StorePage key={page.url} url={page.url} />}
      {overlay}
    </div>
  );
}
