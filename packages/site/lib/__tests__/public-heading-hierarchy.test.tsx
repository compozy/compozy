import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { cleanup, render, screen } from "@testing-library/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LocaleProvider } from "@compozy/i18n/react";
import ErrorPage from "@/app/[locale]/error";
import AbusePage from "@/app/[locale]/(home)/abuse/page";
import DownloadPageRoute from "@/app/[locale]/(home)/download/page";
import HomePage from "@/app/[locale]/(home)/page";
import PricingPage from "@/app/[locale]/(home)/pricing/page";
import NotFound from "@/app/[locale]/not-found";
import BlogIndexPage from "@/app/[locale]/blog/page";
import BlogPostPage from "@/app/[locale]/blog/[slug]/page";
import CategoryArchivePage from "@/app/[locale]/blog/categories/[category]/page";
import ChangelogPage from "@/app/[locale]/changelog/page";
import PrivacyPage from "@/app/[locale]/legal/privacy/page";
import RefundsPage from "@/app/[locale]/legal/refunds/page";
import TermsPage from "@/app/[locale]/legal/terms/page";
import MarketplacePage from "@/app/[locale]/marketplace/page";
import MarketplaceEntryPage from "@/app/[locale]/marketplace/[entryId]/page";
import BundledExtensionPage from "@/app/[locale]/marketplace/bundled/[name]/page";
import MarketplaceCategoryPage from "@/app/[locale]/marketplace/categories/[category]/page";
import { BLOG_CATEGORIES, allPosts, postsByCategory } from "@/lib/blog";
import { contentRoot } from "@/lib/content-test-utils";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { findEntry } from "@/lib/marketplace-catalog";
import { localizedBundle } from "@/lib/marketplace-locales";
import { marketplacePlugins, pluginDisplayName } from "@/lib/marketplace-plugins";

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
}));

vi.mock("next/server", () => ({
  connection: vi.fn(),
}));

vi.mock("@/components/site/github-stars-api", () => ({
  loadGithubStars: async () => null,
}));

vi.mock("@/lib/changelog/github-client", () => ({
  loadChangelogReleases: async () => ({ status: "ready", releases: [] }),
}));

vi.mock("@/lib/release/release-count", () => ({
  countPublishedReleases: async () => 78,
}));

vi.mock("@/components/marketplace/assets/app-marketplace.jpg", () => ({
  default: { src: "/images/app-marketplace.jpg", width: 1600, height: 1000 },
}));

vi.mock("@/lib/source", () => {
  const source = {
    getPage: (slugs: string[]) => ({ url: `/docs/${slugs.join("/")}` }),
  };
  return { docsSource: source, portugueseSource: source };
});

afterEach(() => cleanup());

function expectSingleH1(name: string | RegExp): void {
  const headings = screen.getAllByRole("heading", { level: 1 });
  expect(headings.map(heading => heading.textContent?.trim())).toHaveLength(1);
  expect(screen.getByRole("heading", { level: 1, name })).toBeDefined();
}

/** Document-order heading levels must never jump by more than one (h1 → h2 → h3). */
function expectNoSkippedHeadingLevels(): void {
  const levels = Array.from(document.querySelectorAll("h1, h2, h3, h4, h5, h6")).map(heading =>
    Number(heading.tagName.slice(1))
  );
  const jumps = levels.filter((level, index) => index > 0 && level - levels[index - 1]! > 1);
  expect(jumps).toEqual([]);
}

/** The heading levels that an MDX page writes, in order. Fenced code has no headings. */
function writtenLevels(source: string): number[] {
  const text = source
    .replace(/^---\n[\s\S]*?\n---\n/, "")
    .replace(/^[ \t]*(`{3,}|~{3,}).*\n[\s\S]*?^[ \t]*\1[ \t]*$/gm, "");
  return Array.from(text.matchAll(/^(#{1,6})\s+\S/gm), match => match[1]?.length ?? 0);
}

describe("public heading hierarchy", () => {
  it("keeps the landing page to one primary heading", async () => {
    render(await HomePage({ params: Promise.resolve({ locale: "en" }) }));

    // The h1 is the locked hero headline (COPY.md §2 Hero Lock). Section h2 copy is owned by
    // components/landing/__tests__/landing.test.tsx; this suite owns the hierarchy itself,
    // so it stays valid when the landing IA changes.
    expectSingleH1("The autonomous control plane for your agents.");
    expect(screen.getAllByRole("heading", { level: 2 }).length).toBeGreaterThan(0);
    expectNoSkippedHeadingLevels();
  });

  it("keeps blog index and category archive pages to one primary heading", async () => {
    render(await BlogIndexPage({ params: Promise.resolve({ locale: "en" }) }));
    // The approved blog draft titles the front page and every category view "Blog".
    expectSingleH1("Blog");
    cleanup();

    const category =
      BLOG_CATEGORIES.find(candidate => postsByCategory(candidate).length === 0) ??
      BLOG_CATEGORIES[0];
    render(await CategoryArchivePage({ params: Promise.resolve({ category }) }));
    expectSingleH1("Blog");
  });

  it("keeps generated blog article pages to one primary heading", async () => {
    const post = allPosts()[0];
    const slug = post.slug.replace(/^posts\//, "");

    render(await BlogPostPage({ params: Promise.resolve({ slug }) }));

    expectSingleH1(post.title);
  });

  it("keeps changelog and fallback pages to one primary heading", async () => {
    render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));
    expectSingleH1("Changelog");
    cleanup();

    render(<NotFound />);
    expectSingleH1("This page is not here.");
    cleanup();

    render(<ErrorPage error={new Error("render failed")} retry={vi.fn()} />);
    expectSingleH1("This page didn't load.");
  });

  it("keeps pricing and legal pages to one primary heading without skipped levels", async () => {
    render(await PricingPage({ params: Promise.resolve({ locale: "en" }) }));
    expectSingleH1("Free on your computer. Pro across all of them.");
    expectNoSkippedHeadingLevels();
    cleanup();

    render(await TermsPage({ params: Promise.resolve({ locale: "en" }) }));
    expectSingleH1("Terms of Service");
    expectNoSkippedHeadingLevels();
    cleanup();

    render(await PrivacyPage({ params: Promise.resolve({ locale: "en" }) }));
    expectSingleH1("Privacy Policy");
    expectNoSkippedHeadingLevels();
    cleanup();

    render(await RefundsPage({ params: Promise.resolve({ locale: "en" }) }));
    expectSingleH1("Refund Policy");
    expectNoSkippedHeadingLevels();
  });

  it.each(["en", "pt-BR"] as const)(
    "keeps download, abuse, and marketplace pages to one primary heading without skipped levels in %s",
    async locale => {
      render(
        <LocaleProvider locale={locale}>
          {await DownloadPageRoute({ params: Promise.resolve({ locale }) })}
        </LocaleProvider>
      );
      expectSingleH1(locale === "en" ? "Download CompozyOS" : "Baixar o CompozyOS");
      expectNoSkippedHeadingLevels();
      cleanup();

      render(
        <LocaleProvider locale={locale}>
          {await AbusePage({ params: Promise.resolve({ locale }) })}
        </LocaleProvider>
      );
      expectSingleH1(
        locale === "en" ? "Report hosted-route abuse" : "Denunciar abuso em rota hospedada"
      );
      expectNoSkippedHeadingLevels();
      cleanup();

      render(
        <LocaleProvider locale={locale}>
          {await MarketplacePage({ params: Promise.resolve({ locale }) })}
        </LocaleProvider>
      );
      expectSingleH1(
        locale === "en" ? "Install what your agents need" : "Instale o que seus agentes precisam"
      );
      expectNoSkippedHeadingLevels();
      cleanup();

      render(
        <LocaleProvider locale={locale}>
          {await MarketplaceCategoryPage({
            params: Promise.resolve({ locale, category: "development" }),
          })}
        </LocaleProvider>
      );
      expectSingleH1(locale === "en" ? "Development" : "Desenvolvimento");
      expectNoSkippedHeadingLevels();
      cleanup();

      const bundled = bundledExtensions[0];
      if (!bundled) throw new Error("the catalog has no built-in extension to render");
      render(
        <LocaleProvider locale={locale}>
          {await BundledExtensionPage({ params: Promise.resolve({ locale, name: bundled.name }) })}
        </LocaleProvider>
      );
      expectSingleH1(localizedBundle(bundled, locale).displayName);
      expectNoSkippedHeadingLevels();
      cleanup();
    }
  );

  it("keeps marketplace detail pages to one primary heading without skipped levels", async () => {
    const extension = findEntry("github");
    const plugin = marketplacePlugins[0];
    if (!extension || !plugin) throw new Error("the catalog has no entry to render");
    for (const [entryId, name] of [
      [extension.entry_id, extension.name],
      [plugin.id, pluginDisplayName(plugin.plugin)],
    ] as const) {
      render(await MarketplaceEntryPage({ params: Promise.resolve({ entryId }) }));
      expectSingleH1(name);
      expectNoSkippedHeadingLevels();
      cleanup();
    }
  });

  it("starts each docs page below the title that its frame renders, without skipped levels", () => {
    const broken = ["docs", "docs-pt-BR"].flatMap(folder =>
      readdirSync(resolve(contentRoot, folder), { recursive: true, encoding: "utf8" }).flatMap(
        file => {
          if (!file.endsWith(".mdx")) return [];
          const levels = writtenLevels(readFileSync(resolve(contentRoot, folder, file), "utf8"));
          const jumps = levels.some(
            (level, index) => level === 1 || level - (levels[index - 1] ?? 1) > 1
          );
          return jumps ? [`${folder}/${file}`] : [];
        }
      )
    );
    expect(broken).toEqual([]);
  });
});
