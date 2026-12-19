import { cleanup, render, screen } from "@testing-library/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import ErrorPage from "@/app/[locale]/error";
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
import { BLOG_CATEGORIES, allPosts, postsByCategory } from "@/lib/blog";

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
    expectSingleH1("The site hit a recoverable boundary.");
  });

  it("keeps pricing and legal pages to one primary heading without skipped levels", async () => {
    render(<PricingPage />);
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
});
