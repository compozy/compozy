import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Locale } from "@compozy/i18n";
import { cleanup, render, screen } from "@testing-library/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import ComparePage, {
  generateMetadata as generateCompareMetadata,
} from "@/app/[locale]/(home)/compare/page";
import GlossaryPage, {
  generateMetadata as generateGlossaryMetadata,
} from "@/app/[locale]/(home)/glossary/page";
import IntegrationDetailPage, {
  generateMetadata as generateIntegrationDetailMetadata,
  generateStaticParams as generateIntegrationStaticParams,
} from "@/app/[locale]/(home)/integrations/[provider]/page";
import IntegrationsPage, {
  generateMetadata as generateIntegrationsMetadata,
} from "@/app/[locale]/(home)/integrations/page";
import {
  INTEGRATION_SLUGS,
  allProviderRows,
} from "@/components/integrations/provider-specs";
import {
  BUILTIN_PROVIDER_COUNT,
  BUILTIN_PROVIDER_INTEGRATIONS,
} from "@/components/landing/provider-data";
import { contentRoot } from "@/lib/content-test-utils";
import { canonicalPath } from "@/lib/site-config";
import { siteLocales, sitePath } from "@/lib/site-locale";

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...props
  }: {
    href: string;
    children: ReactNode;
  } & Omit<AnchorHTMLAttributes<HTMLAnchorElement>, "href">) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

vi.mock("next/navigation", () => ({
  usePathname: () => "/",
  useSearchParams: () => new URLSearchParams(),
  notFound: () => {
    throw new Error("NEXT_HTTP_ERROR_FALLBACK;404");
  },
}));

afterEach(() => cleanup());

const RETIRED_OR_BANNED_PATTERN =
  /\b(?:task_runs|compozy task|stays_on|AI factory|one workspace|full-feature|wedge)\b/i;

const NEW_USE_CASE_SLUGS = [
  "run-parallel-agents-with-worktrees",
  "run-always-on-agents",
  "multi-machine-remote-agents",
] as const;

function expectSingleH1AndOrderedHeadings(): void {
  const h1s = screen.getAllByRole("heading", { level: 1 });
  expect(h1s).toHaveLength(1);
  expect(h1s[0]?.textContent?.trim().length).toBeGreaterThan(0);

  const levels = Array.from(document.querySelectorAll("h1, h2, h3, h4, h5, h6")).map(heading =>
    Number(heading.tagName.slice(1))
  );
  const jumps = levels.filter((level, index) => index > 0 && level - levels[index - 1]! > 1);
  expect(jumps).toEqual([]);
}

function titleText(title: unknown): string {
  if (typeof title === "string") return title;
  if (title && typeof title === "object" && "absolute" in title) {
    const value = (title as { absolute?: unknown }).absolute;
    return typeof value === "string" ? value : "";
  }
  return "";
}

function parseFrontmatter(source: string): { title: string; description: string; body: string } {
  const match = /^---\n([\s\S]*?)\n---\n([\s\S]*)$/.exec(source);
  if (!match) throw new Error("Missing MDX frontmatter");
  const header = match[1] ?? "";
  const title = /^title:\s*(.+)$/m.exec(header)?.[1]?.replace(/^["']|["']$/g, "") ?? "";
  const description =
    /^description:\s*(.+)$/m.exec(header)?.[1]?.replace(/^["']|["']$/g, "") ?? "";
  return { title, description, body: match[2] ?? "" };
}

function mdxHeadingLevels(body: string): number[] {
  const prose = body.replace(/^[ \t]*(`{3,}|~{3,}).*\n[\s\S]*?^[ \t]*\1[ \t]*$/gm, "");
  return Array.from(prose.matchAll(/^(#{1,6})\s+\S/gm), match => match[1]?.length ?? 0);
}

function mdxLinkTargets(body: string): string[] {
  const prose = body.replace(/^```[^\n]*\n[\s\S]*?^```[ \t]*$/gm, "");
  return Array.from(
    prose.matchAll(/(?:\]\(|href=["'])(\.{0,2}\/[^)"'\s]*|#[^)"'\s]+)/g),
    match => match[1] ?? ""
  ).sort();
}

describe("pSEO hub and spoke pages", () => {
  it("syncs the integrations catalog directly with BUILTIN_PROVIDER_INTEGRATIONS", () => {
    const rows = allProviderRows("en");
    expect(rows).toHaveLength(BUILTIN_PROVIDER_COUNT);
    expect(new Map(rows.map(row => [row.id, row.name]))).toEqual(
      new Map(BUILTIN_PROVIDER_INTEGRATIONS.map(item => [item.id, item.name]))
    );
    expect(generateIntegrationStaticParams()).toEqual(
      INTEGRATION_SLUGS.map(provider => ({ provider }))
    );
  });

  it.each(siteLocales)("renders Integrations hub cleanly in %s", async (locale: Locale) => {
    const metadata = await generateIntegrationsMetadata({
      params: Promise.resolve({ locale }),
    });
    const resolvedTitle = titleText(metadata.title);
    expect(resolvedTitle.length).toBeGreaterThan(20);
    expect(resolvedTitle.length).toBeLessThanOrEqual(60);
    expect(resolvedTitle.match(/CompozyOS/g)?.length ?? 0).toBeLessThanOrEqual(1);
    expect(metadata.description?.length).toBeGreaterThanOrEqual(90);
    expect(metadata.description?.length).toBeLessThanOrEqual(160);
    expect(metadata.alternates?.canonical).toBe(sitePath(canonicalPath("/integrations"), locale));
    expect(metadata.alternates?.languages).toMatchObject({
      en: "/integrations/",
      "x-default": "/integrations/",
    });

    const { container } = render(
      await IntegrationsPage({ params: Promise.resolve({ locale }) })
    );
    expectSingleH1AndOrderedHeadings();
    expect(container.textContent).not.toMatch(RETIRED_OR_BANNED_PATTERN);
    for (const provider of BUILTIN_PROVIDER_INTEGRATIONS) {
      expect(container.textContent).toContain(provider.name);
    }
  });

  it.each(INTEGRATION_SLUGS)(
    "renders integration spoke %s in en and pt-BR without heading or copy defects",
    async slug => {
      const titles: Record<Locale, string> = { en: "", "pt-BR": "" };
      const descriptions: Record<Locale, string> = { en: "", "pt-BR": "" };

      for (const locale of siteLocales) {
        const metadata = await generateIntegrationDetailMetadata({
          params: Promise.resolve({ locale, provider: slug }),
        });
        titles[locale] = titleText(metadata.title);
        descriptions[locale] = metadata.description ?? "";

        expect(titles[locale].length).toBeGreaterThan(20);
        expect(titles[locale].length).toBeLessThanOrEqual(60);
        expect(titles[locale].match(/CompozyOS/g)?.length ?? 0).toBeLessThanOrEqual(1);
        expect(descriptions[locale].length).toBeGreaterThanOrEqual(90);
        expect(descriptions[locale].length).toBeLessThanOrEqual(160);
        expect(metadata.alternates?.canonical).toBe(
          sitePath(canonicalPath(`/integrations/${slug}`), locale)
        );

        const { container } = render(
          await IntegrationDetailPage({
            params: Promise.resolve({ locale, provider: slug }),
          })
        );
        expectSingleH1AndOrderedHeadings();
        expect(container.textContent).not.toMatch(RETIRED_OR_BANNED_PATTERN);
        cleanup();
      }

      expect(titles["pt-BR"]).not.toBe(titles.en);
      expect(descriptions["pt-BR"]).not.toBe(descriptions.en);
    }
  );

  it("returns 404 for unknown integration provider slugs", async () => {
    await expect(
      generateIntegrationDetailMetadata({
        params: Promise.resolve({ locale: "en", provider: "nonexistent-cli" }),
      })
    ).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");

    await expect(
      IntegrationDetailPage({
        params: Promise.resolve({ locale: "en", provider: "nonexistent-cli" }),
      })
    ).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
  });

  it.each(siteLocales)("renders Glossary hub cleanly in %s", async (locale: Locale) => {
    const metadata = await generateGlossaryMetadata({ params: Promise.resolve({ locale }) });
    const resolvedTitle = titleText(metadata.title);
    expect(resolvedTitle.length).toBeGreaterThan(20);
    expect(resolvedTitle.length).toBeLessThanOrEqual(60);
    expect(metadata.description?.length).toBeGreaterThanOrEqual(90);
    expect(metadata.description?.length).toBeLessThanOrEqual(160);
    expect(metadata.alternates?.canonical).toBe(sitePath(canonicalPath("/glossary"), locale));

    const { container } = render(await GlossaryPage({ params: Promise.resolve({ locale }) }));
    expectSingleH1AndOrderedHeadings();
    expect(container.textContent).not.toMatch(RETIRED_OR_BANNED_PATTERN);
    expect(container.querySelector("#agent-client-protocol")).not.toBeNull();
    expect(container.querySelector("#agent-md")).not.toBeNull();
    expect(container.querySelector("#loop")).not.toBeNull();
    expect(container.querySelector("#worktree")).not.toBeNull();
  });

  it.each(siteLocales)("renders Compare hub cleanly in %s", async (locale: Locale) => {
    const metadata = await generateCompareMetadata({ params: Promise.resolve({ locale }) });
    const resolvedTitle = titleText(metadata.title);
    expect(resolvedTitle.length).toBeGreaterThan(20);
    expect(resolvedTitle.length).toBeLessThanOrEqual(60);
    expect(metadata.description?.length).toBeGreaterThanOrEqual(90);
    expect(metadata.description?.length).toBeLessThanOrEqual(160);
    expect(metadata.alternates?.canonical).toBe(sitePath(canonicalPath("/compare"), locale));

    const { container } = render(await ComparePage({ params: Promise.resolve({ locale }) }));
    expectSingleH1AndOrderedHeadings();
    expect(container.textContent).not.toMatch(RETIRED_OR_BANNED_PATTERN);
    expect(container.querySelectorAll("table").length).toBe(3);
  });
});

describe("net-new high-intent docs use-case guides", () => {
  it.each(NEW_USE_CASE_SLUGS)(
    "maintains strict en and pt-BR SEO and heading parity for %s",
    slug => {
      const enRaw = readFileSync(resolve(contentRoot, "docs/use-cases", `${slug}.mdx`), "utf8");
      const ptRaw = readFileSync(
        resolve(contentRoot, "docs-pt-BR/use-cases", `${slug}.mdx`),
        "utf8"
      );
      const en = parseFrontmatter(enRaw);
      const pt = parseFrontmatter(ptRaw);

      for (const parsed of [en, pt]) {
        expect(parsed.title.length).toBeGreaterThan(10);
        expect(parsed.title.length).toBeLessThanOrEqual(48);
        expect(parsed.description.length).toBeGreaterThanOrEqual(90);
        expect(parsed.description.length).toBeLessThanOrEqual(155);
        expect(parsed.description).not.toContain("—");
        expect(parsed.body).not.toMatch(RETIRED_OR_BANNED_PATTERN);
        const levels = mdxHeadingLevels(parsed.body);
        expect(levels.includes(1)).toBe(false);
        expect(levels.some((level, idx) => level - (levels[idx - 1] ?? 1) > 1)).toBe(false);
      }

      expect(pt.title).not.toBe(en.title);
      expect(pt.description).not.toBe(en.description);
      expect(mdxHeadingLevels(pt.body)).toEqual(mdxHeadingLevels(en.body));
      expect(mdxLinkTargets(pt.body)).toEqual(mdxLinkTargets(en.body));
    }
  );
});
