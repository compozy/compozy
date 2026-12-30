import { statSync } from "node:fs";
import { join } from "node:path";
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { resetReleaseSearchTexts } from "@/components/changelog/hooks/use-release-search-texts";
import ChangelogPage from "@/app/[locale]/changelog/page";
import ChangelogReleaseError from "@/app/[locale]/changelog/[version]/error";
import ChangelogReleaseNotFound from "@/app/[locale]/changelog/[version]/not-found";
import ChangelogReleasePage, { generateMetadata } from "@/app/[locale]/changelog/[version]/page";
import type { ChangelogRelease } from "@/lib/changelog/types";
import { siteRoot } from "@/lib/content-test-utils";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

const changelogClient = vi.hoisted(() => ({
  loadChangelogReleaseByTag: vi.fn(),
  loadChangelogReleases: vi.fn(),
  loadReleasePullRequests: vi.fn(),
}));

vi.mock("@/lib/changelog/github-client", () => changelogClient);

vi.mock("next/server", () => ({ connection: vi.fn() }));

const releaseSearch = vi.hoisted(() => ({
  loadReleaseSearchTexts: vi.fn(async (): Promise<Record<string, string>> => ({})),
}));

vi.mock("@/components/changelog/release-search-api", () => releaseSearch);

vi.mock("next/navigation", async importOriginal => ({
  ...(await importOriginal<typeof import("next/navigation")>()),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    scroll: _scroll,
    ...props
  }: { href: string; children: ReactNode; scroll?: boolean } & Omit<
    AnchorHTMLAttributes<HTMLAnchorElement>,
    "href"
  >) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

const NO_EVIDENCE = { status: "ready", pullRequests: [], contributors: [], missingNumbers: [] };

function release(version: string, overrides: Partial<ChangelogRelease> = {}): ChangelogRelease {
  return {
    version,
    name: null,
    body: "### Bug Fixes\n\n- Changed the runtime.",
    summary: `${version} summary`,
    publishedAt: "2026-05-01T00:00:00.000Z",
    channel: "beta",
    prerelease: true,
    url: `https://github.com/compozy/compozy/releases/tag/${version}`,
    sourceArchiveUrl: `https://api.github.com/repos/compozy/compozy/tarball/${version}`,
    sourceZipUrl: `https://api.github.com/repos/compozy/compozy/zipball/${version}`,
    assets: [],
    headings: [],
    pullRequestNumbers: [],
    ...overrides,
  };
}

const PUBLISHED_BODY = [
  "## 0.5.0 - 2026-11-03",
  "",
  "### Bug Fixes",
  "",
  "- Keep permission receipts with their tool (#1158)",
  "",
  "### Features",
  "",
  "- Simplify spec-cycle to agents (#1152)",
  "",
  "### Release Notes",
  "",
  "#### Breaking Changes",
  "",
  "##### Spec delivery moves from Loops to agents",
  "Deliver a spec with `spec_conductor`, merged in #1152.",
  "",
  "### Migration",
  "",
  "Nothing under `~/.compozy` needs deleting.",
  "",
  "#### Features",
  "",
  "##### Agents can wait for other sessions",
  "A monitor waits on sessions.",
  "",
  "#### Fixes",
  "",
  "##### Allowed permissions stay with their tool",
  "Receipts no longer drift.",
  "",
  "```bash",
  "compozy update",
  "compozy daemon restart",
  "```",
  "",
  "| Version | Channel |",
  "| ------- | ------- |",
  "| 0.5.0   | stable  |",
  "",
  "#### Highlights",
  "",
  "##### Always-on agents keep watch over your projects",
  "Agents now come in two kinds.",
  "",
  "### Verification",
  "",
  "Every archive is signed.",
].join("\n");

/** Document-order heading levels never jump by more than one (h1 → h2 → h3). */
function expectNoSkippedHeadingLevels() {
  const levels = Array.from(document.querySelectorAll("h1, h2, h3, h4, h5, h6")).map(heading =>
    Number(heading.tagName.slice(1))
  );
  expect(levels.filter((level, index) => index > 0 && level - levels[index - 1]! > 1)).toEqual([]);
}

// The page keeps one request for the notes, so each case starts without it.
afterEach(() => {
  resetReleaseSearchTexts();
});

describe("changelog release page", () => {
  it("keeps every published section, the migration and each pull request link", async () => {
    const current = release("v0.5.0", {
      body: PUBLISHED_BODY,
      prerelease: false,
      channel: "stable",
      pullRequestNumbers: [1158, 1152, 1200],
      assets: [
        {
          name: "compozy_darwin_arm64.tar.gz",
          url: "https://github.com/compozy/compozy/releases/download/v0.5.0/compozy_darwin_arm64.tar.gz",
          size: 2048,
          contentType: "application/gzip",
          downloadCount: 7,
        },
      ],
    });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [current],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce({
      status: "ready",
      pullRequests: [
        {
          number: 1200,
          title: "Mentioned only in the notes",
          url: "https://github.com/compozy/compozy/pull/1200",
          author: null,
        },
      ],
      contributors: [
        {
          login: "octocat",
          url: "https://github.com/octocat",
          avatarUrl: "https://avatars.githubusercontent.com/u/1",
          pullRequestNumbers: [1200],
        },
      ],
      missingNumbers: [],
    });

    render(await ChangelogReleasePage({ params: Promise.resolve({ version: "v0.5.0" }) }));

    const archive = screen.getByRole("img", {
      name: "A grid of agents that keep watch over projects",
    });
    expect(archive.getAttribute("src")).toBe("/images/changelog/s-agents.jpg");

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Always-on agents keep watch over your projects",
      })
    ).toBeDefined();
    for (const group of ["Highlights", "Breaking Changes", "Features", "Fixes", "Verification"]) {
      expect(screen.getByRole("heading", { level: 2, name: group })).toBeDefined();
    }
    expect(
      screen.getByRole("heading", { level: 3, name: "Spec delivery moves from Loops to agents" })
    ).toBeDefined();
    expectNoSkippedHeadingLevels();
    expect(screen.getByRole("link", { name: "Changelog" }).getAttribute("href")).toBe(
      "/changelog#v0.5.0"
    );
    expect(screen.getByText("Migration")).toBeDefined();
    expect(screen.getByText(/needs deleting/)).toBeDefined();
    expect(screen.getByText("Every archive is signed.")).toBeDefined();
    // The two commands stay on two lines, and the table is a table.
    expect(document.querySelector("pre")?.textContent).toBe(
      "compozy update\ncompozy daemon restart\n"
    );
    expect(screen.getByRole("cell", { name: "stable" })).toBeDefined();
    expect(screen.getByRole("link", { name: "octocat" }).getAttribute("href")).toBe(
      "https://github.com/octocat"
    );

    const toggle = screen.getByRole("button", { name: /Every merged change · 2/ });
    const panelId = toggle.getAttribute("aria-controls")!;
    const panel = document.getElementById(panelId)!;
    // Crawlers and non-JS readers receive the complete commit and asset record in initial SSR HTML.
    expect(panel.hidden).toBe(true);
    expect(panel.textContent).toContain("Keep permission receipts with their tool");
    expect(panel.querySelector(`a[href="${current.assets[0]!.url}"]`)).not.toBeNull();

    fireEvent.click(toggle);
    expect(panel.hidden).toBe(false);
    const changes = toggle.parentElement!;
    for (const pr of ["1158", "1152", "1200"]) {
      expect(
        within(changes)
          .getByRole("link", { name: `#${pr}` })
          .getAttribute("href")
      ).toBe(`https://github.com/compozy/compozy/pull/${pr}`);
    }
    expect(within(changes).getByText("Mentioned only in the notes")).toBeDefined();
    fireEvent.click(within(changes).getByText(/^Release files/));
    const download = within(changes).getByRole("link", { name: "compozy_darwin_arm64.tar.gz" });
    expect(download.getAttribute("href")).toBe(current.assets[0]!.url);
    const files = download.closest("details")!;
    expect(files.querySelector("summary")?.textContent).toMatch(/\b3$/);
    expect(within(files).getAllByRole("link")).toHaveLength(3);
    for (const [name, url] of [
      ["Source code (zip)", current.sourceZipUrl],
      ["Source code (tar.gz)", current.sourceArchiveUrl],
    ] as const) {
      expect(within(files).getByRole("link", { name }).getAttribute("href")).toBe(url);
    }
  });

  it("renders an exact release lookup when the cached collection is behind", async () => {
    const current = release("v0.3.0-beta.22");
    const predecessor = release("v0.3.0-beta.21");
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [release("v0.3.0-beta.20")],
    });
    changelogClient.loadChangelogReleaseByTag.mockResolvedValueOnce({
      status: "found",
      release: current,
      releases: [current, predecessor, release("v0.3.0-beta.20")],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce(NO_EVIDENCE);

    render(await ChangelogReleasePage({ params: Promise.resolve({ version: "v0.3.0-beta.22" }) }));

    expect(screen.getByRole("link", { name: "v0.3.0-beta.22" }).getAttribute("aria-current")).toBe(
      "true"
    );
    expect(
      screen.getByRole("link", { name: "Compare with v0.3.0-beta.21" }).getAttribute("href")
    ).toBe("https://github.com/compozy/compozy/compare/v0.3.0-beta.21...v0.3.0-beta.22");
    expect(screen.getByRole("link", { name: "Changelog" }).getAttribute("href")).toBe(
      "/changelog?betas=1#v0.3.0-beta.22"
    );
  });

  it("keeps a genuinely missing exact release on the not-found path", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({ status: "ready", releases: [] });
    changelogClient.loadChangelogReleaseByTag.mockResolvedValueOnce({ status: "missing" });

    await expect(
      ChangelogReleasePage({ params: Promise.resolve({ version: "v0.3.0-beta.99" }) })
    ).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
  });

  it("keeps the stored release page when the release list is unavailable", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "unavailable",
      error: { kind: "github-response", message: "GitHub returned 503", status: 503 },
    });

    // A "missing" answer here would replace the page of an old release with a 404.
    await expect(
      ChangelogReleasePage({ params: Promise.resolve({ version: "v0.3.0-beta.1" }) })
    ).rejects.toThrow("GitHub changelog is unavailable: GitHub returned 503");
  });

  it("does not describe an unavailable changelog lookup as a missing release", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({ status: "ready", releases: [] });
    changelogClient.loadChangelogReleaseByTag.mockResolvedValueOnce({
      status: "unavailable",
      error: { kind: "github-response", message: "GitHub returned 500", status: 500 },
    });

    await expect(
      generateMetadata({ params: Promise.resolve({ version: "v0.3.0-beta.22" }) })
    ).rejects.toThrow("GitHub changelog is unavailable: GitHub returned 500");
  });

  it("publishes version-headline metadata with RSS alternates and noindexes missing releases", async () => {
    const current = release("v0.5.0", {
      body: PUBLISHED_BODY,
      prerelease: false,
      channel: "stable",
    });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [current],
    });

    const found = await generateMetadata({
      params: Promise.resolve({ version: "v0.5.0", locale: "en" }),
    });
    expect(String(found.title)).toContain("v0.5.0:");
    expect(String(found.title).length).toBeLessThanOrEqual(48);
    expect(found.description).toContain("CompozyOS v0.5.0");
    expect(found.alternates?.canonical).toBe("/changelog/v0.5.0");
    expect(found.alternates?.types).toEqual({ "application/rss+xml": "/changelog/feed.xml" });

    changelogClient.loadChangelogReleases.mockResolvedValueOnce({ status: "ready", releases: [] });
    changelogClient.loadChangelogReleaseByTag.mockResolvedValueOnce({ status: "missing" });
    const missing = await generateMetadata({
      params: Promise.resolve({ version: "v0.3.0-beta.99", locale: "pt-BR" }),
    });
    expect(missing.robots).toEqual({ index: false, follow: false });
    expect(missing.alternates).toBeUndefined();
  });

  it("emits ChangelogReleaseJsonLd with TechArticle, SoftwareSourceCode, contributors, and breadcrumbs", async () => {
    const current = release("v0.5.0", {
      body: PUBLISHED_BODY,
      prerelease: false,
      channel: "stable",
      pullRequestNumbers: [1158],
    });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [current],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce({
      status: "ready",
      pullRequests: [],
      contributors: [
        {
          login: "octocat",
          url: "https://github.com/octocat",
          avatarUrl: "https://avatars.githubusercontent.com/u/1",
          pullRequestNumbers: [1158],
        },
      ],
      missingNumbers: [],
    });

    const { container } = render(
      await ChangelogReleasePage({ params: Promise.resolve({ version: "v0.5.0", locale: "en" }) })
    );
    const script = container.querySelector('script[type="application/ld+json"]');
    expect(script?.textContent).toBeTruthy();
    const doc = JSON.parse(script!.textContent!) as {
      "@graph": Array<Record<string, unknown>>;
    };
    const sourceCode = doc["@graph"].find(node => node["@type"] === "SoftwareSourceCode");
    const breadcrumbs = doc["@graph"].find(node => node["@type"] === "BreadcrumbList");
    expect(sourceCode).toMatchObject({ version: "v0.5.0" });
    expect(breadcrumbs?.itemListElement).toHaveLength(3);
  });

  it("compares a release with its semantic predecessor when a backport was published later", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [
        release("v1.4.0", { publishedAt: "2026-08-03T00:00:00Z" }),
        release("v1.5.0", { publishedAt: "2026-08-02T00:00:00Z" }),
        release("v1.3.0", { publishedAt: "2026-08-01T00:00:00Z" }),
      ],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce(NO_EVIDENCE);

    render(await ChangelogReleasePage({ params: Promise.resolve({ version: "v1.5.0" }) }));

    expect(screen.getByRole("link", { name: "Compare with v1.4.0" }).getAttribute("href")).toBe(
      "https://github.com/compozy/compozy/compare/v1.4.0...v1.5.0"
    );
  });

  it("marks upstream English notes with lang=en and exposes prev/next release links in Portuguese", async () => {
    const newer = release("v0.5.1", { prerelease: false, channel: "stable" });
    const current = release("v0.5.0", {
      body: PUBLISHED_BODY,
      prerelease: false,
      channel: "stable",
    });
    const older = release("v0.4.0", { prerelease: false, channel: "stable" });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [newer, current, older],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce(NO_EVIDENCE);

    const { container } = render(
      await ChangelogReleasePage({
        params: Promise.resolve({ version: "v0.5.0", locale: "pt-BR" }),
      })
    );

    expect(container.querySelector("article")).not.toBeNull();
    expect(container.querySelector('[lang="en"]')).not.toBeNull();
    const prevLink = screen.getByRole("link", { name: "Versão anterior: v0.4.0" });
    const nextLink = screen.getByRole("link", { name: "Próxima versão: v0.5.1" });
    expect(prevLink.getAttribute("rel")).toBe("prev");
    expect(nextLink.getAttribute("rel")).toBe("next");
  });

  it("does not compare the oldest release with a newer version published earlier", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [
        release("v1.0.0", { publishedAt: "2026-08-03T00:00:00Z" }),
        release("v1.1.0", { publishedAt: "2026-08-02T00:00:00Z" }),
      ],
    });
    changelogClient.loadReleasePullRequests.mockResolvedValueOnce(NO_EVIDENCE);

    render(await ChangelogReleasePage({ params: Promise.resolve({ version: "v1.0.0" }) }));

    expect(screen.queryByRole("link", { name: /^Compare with/ })).toBeNull();
  });
});

describe("changelog fallbacks", () => {
  it("sends readers to GitHub Releases when a release page cannot load", () => {
    const retry = vi.fn();
    render(<ChangelogReleaseError retry={retry} />);

    expect(
      screen.getByRole("heading", { level: 1, name: "The release notes couldn't be loaded" })
    ).toBeDefined();
    expect(screen.getByRole("link", { name: "GitHub Releases" }).getAttribute("href")).toBe(
      "https://github.com/compozy/compozy/releases"
    );
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("keeps the Portuguese release error and recovery actions in the route language", () => {
    const retry = vi.fn();
    render(
      <LocaleProvider locale="pt-BR">
        <ChangelogReleaseError retry={retry} />
      </LocaleProvider>
    );

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Não foi possível carregar as notas de versão",
      })
    ).toBeDefined();
    expect(screen.getByRole("link", { name: "Versões no GitHub" }).getAttribute("href")).toBe(
      "https://github.com/compozy/compozy/releases"
    );
    expect(screen.getByRole("link", { name: "Todas as versões" }).getAttribute("href")).toBe(
      "/pt-BR/changelog"
    );
    fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("explains a missing version without a second main landmark", () => {
    const { container } = render(<ChangelogReleaseNotFound />);

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "This version is not in the public changelog.",
      })
    ).toBeDefined();
    expect(container.querySelector("main")).toBeNull();
    expect(screen.getByRole("link", { name: "Browse all releases" }).getAttribute("href")).toBe(
      "/changelog"
    );
  });
});

describe("changelog index", () => {
  it("uses the same archived image on the timeline and the linked release page", async () => {
    const versions = ["v0.5.5", "v0.5.1", "v0.5.0", "v0.4.0", "v0.3.0-beta.38"];
    const releases = versions.map(version =>
      release(version, version.includes("-beta") ? {} : { channel: "stable", prerelease: false })
    );
    const published = { status: "ready", releases };
    changelogClient.loadChangelogReleases.mockResolvedValueOnce(published);
    window.history.replaceState(null, "", "/changelog?betas=1");
    const list = render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));
    const sources = new Map<string, string>();
    for (const version of versions) {
      const row = document.getElementById(version)!;
      const href = row.querySelector("h2 a")?.getAttribute("href");
      expect(href).toBe(`/changelog/${version}`);
      const image = within(row).getByRole("img");
      const src = image.getAttribute("src")!;
      expect(src).toMatch(/^\/images\/changelog\//);
      expect(statSync(join(siteRoot, "public", src)).size).toBeGreaterThan(0);
      sources.set(version, src);
    }
    list.unmount();
    window.history.replaceState(null, "", "/");
    expect(new Set(sources.values()).size).toBe(versions.length);
    for (const [version, src] of sources) {
      changelogClient.loadChangelogReleases.mockResolvedValueOnce(published);
      changelogClient.loadReleasePullRequests.mockResolvedValueOnce(NO_EVIDENCE);
      const detail = render(await ChangelogReleasePage({ params: Promise.resolve({ version }) }));
      expect(within(detail.container).getByRole("img").getAttribute("src")).toBe(src);
      detail.unmount();
    }
  });

  it("keeps the GitHub destination when release data is unavailable in Portuguese", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "unavailable",
      error: { kind: "network", message: "GitHub could not be reached" },
    });
    render(await ChangelogPage({ params: Promise.resolve({ locale: "pt-BR" }) }));
    expect(screen.getByText("Não foi possível carregar as notas de versão")).toBeDefined();
    expect(screen.getByRole("link", { name: "GitHub Releases" }).getAttribute("href")).toBe(
      "https://github.com/compozy/compozy/releases"
    );
  });
  it("summarises each beta run with the stable release it led to", async () => {
    const stable = (version: string, publishedAt: string) =>
      release(version, { prerelease: false, channel: "stable", publishedAt });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [
        release("v0.6.0-beta.1", { publishedAt: "2026-11-12T00:00:00Z" }),
        stable("v0.5.0", "2026-11-03T00:00:00Z"),
        stable("v0.4.0", "2026-10-24T00:00:00Z"),
        release("v0.3.0-beta.2", { publishedAt: "2026-07-29T00:00:00Z" }),
        release("v0.3.0-beta.1", { publishedAt: "2026-07-28T00:00:00Z" }),
      ],
    });

    const { container } = render(
      await ChangelogPage({ params: Promise.resolve({ locale: "en" }) })
    );

    const indexScript = container.querySelector('script[type="application/ld+json"]');
    expect(indexScript?.textContent).toBeTruthy();
    const indexDoc = JSON.parse(indexScript!.textContent!) as {
      "@graph": Array<Record<string, unknown>>;
    };
    expect(indexDoc["@graph"].some(node => node["@type"] === "CollectionPage")).toBe(true);
    expect(indexDoc["@graph"].some(node => node["@type"] === "ItemList")).toBe(true);
    expect(indexDoc["@graph"].some(node => node["@type"] === "BreadcrumbList")).toBe(true);

    const runs = screen.getAllByRole("region", { name: "Beta releases" });
    expect(runs.map(run => run.querySelector("p.font-medium")?.textContent)).toEqual([
      "1 beta so far toward 0.6",
      "2 betas led to 0.4.0",
    ]);
    expect(within(runs[1]!).getByText(/merged back when CompozyOS went stable/)).toBeDefined();
    expect(document.getElementById("v0.6.0-beta.1")).toBeNull();
    // Each release on the line is a heading, so a screen reader can move from one to the next.
    for (const version of ["v0.5.0", "v0.4.0"]) {
      const row = document.getElementById(version);
      if (!row) throw new Error(`no row for ${version}`);
      expect(within(row).getAllByRole("heading", { level: 2 })).toHaveLength(1);
    }
  });

  it("writes the channel, the loaded pages and the search to the URL", async () => {
    const stable = (minor: number) =>
      release(`v0.${minor}.0`, {
        prerelease: false,
        channel: "stable",
        publishedAt: `2026-${String(minor).padStart(2, "0")}-01T00:00:00Z`,
      });
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: Array.from({ length: 13 }, (_, index) => stable(13 - index)),
    });
    const replaceState = vi.spyOn(window.history, "replaceState");
    const written = () => new URL(String(replaceState.mock.lastCall?.[2])).search;
    render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));

    const betasLink = screen.getByRole("link", { name: "Include betas" });
    expect(betasLink.getAttribute("href")).toBe("/changelog/?betas=1");
    fireEvent.click(betasLink);
    expect(written()).toBe("?betas=1");
    const olderLink = screen.getByRole("link", { name: "Older releases" });
    expect(olderLink.getAttribute("href")).toBe("/changelog/?page=2");
    fireEvent.click(olderLink);
    expect(written()).toBe("?page=2");
    fireEvent.change(screen.getByRole("searchbox", { name: "Search releases" }), {
      target: { value: "0.5" },
    });
    expect(written()).toBe("?q=0.5");
    replaceState.mockRestore();
    window.history.replaceState(null, "", "/");
  });

  describe("search in the complete notes", () => {
    const listed = (version: string, text: string) =>
      release(version, {
        prerelease: false,
        channel: "stable",
        body: `### Features\n\n- ${text}`,
      });
    const openList = async (search: string) => {
      window.history.replaceState(null, "", `/changelog${search}`);
      changelogClient.loadChangelogReleases.mockResolvedValueOnce({
        status: "ready",
        releases: [listed("v0.5.0", "Always-on agents"), listed("v0.4.0", "Terminal")],
      });
      render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));
    };
    const shown = () =>
      Array.from(document.querySelectorAll("li[id^='v']"), item => item.getAttribute("id"));

    afterEach(() => {
      releaseSearch.loadReleaseSearchTexts.mockReset().mockResolvedValue({});
      window.history.replaceState(null, "", "/");
    });

    it("loads the text on the first use of the field, not with the page", async () => {
      await openList("");
      expect(releaseSearch.loadReleaseSearchTexts).not.toHaveBeenCalled();

      fireEvent.focus(screen.getByRole("searchbox", { name: "Search releases" }));
      await waitFor(() => expect(releaseSearch.loadReleaseSearchTexts).toHaveBeenCalledTimes(1));
      expect(shown()).toEqual(["v0.5.0", "v0.4.0"]);
    });

    it("finds a release by its notes, and says that it searches until the text arrives", async () => {
      const text = Promise.withResolvers<Record<string, string>>();
      releaseSearch.loadReleaseSearchTexts.mockReturnValueOnce(text.promise);
      await openList("?q=scrollback");

      expect(screen.getByRole("status").textContent).toBe("Searching the release notes…");
      expect(screen.queryByText("No release mentions “scrollback”")).toBeNull();

      text.resolve({ "v0.4.0": "terminal keeps the scrollback" });
      await waitFor(() => expect(shown()).toEqual(["v0.4.0"]));
      expect(document.getElementById("v0.4.0")?.querySelector("h2 a")?.getAttribute("href")).toBe(
        "/changelog/v0.4.0"
      );
      expect(screen.queryByRole("status")).toBeNull();
    });

    it("says that a search read only the rows when the text does not load", async () => {
      const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
      releaseSearch.loadReleaseSearchTexts.mockRejectedValueOnce(new Error("offline"));
      await openList("?q=terminal");

      await waitFor(() =>
        expect(screen.getByRole("status").textContent).toContain("only the titles")
      );
      expect(shown()).toEqual(["v0.4.0"]);
      warn.mockRestore();
    });
  });

  it("scrolls to a release that the stored page does not have in its first list", async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    window.history.replaceState(null, "", "/changelog?betas=1#v0.6.0-beta.1");
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "ready",
      releases: [release("v0.6.0-beta.1")],
    });

    render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));

    expect(scrollIntoView).toHaveBeenCalledOnce();
    expect(scrollIntoView.mock.contexts[0]).toBe(document.getElementById("v0.6.0-beta.1"));
    Reflect.deleteProperty(Element.prototype, "scrollIntoView");
    window.history.replaceState(null, "", "/");
  });

  it("keeps the stored list on the deployed site when GitHub does not answer", async () => {
    vi.stubEnv("NODE_ENV", "production");
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "unavailable",
      error: { kind: "network", message: "GitHub could not be reached" },
    });

    await expect(
      ChangelogPage({ params: Promise.resolve({ locale: "en" }) }).finally(() => vi.unstubAllEnvs())
    ).rejects.toThrow("GitHub could not be reached");
  });

  it("renders the unavailable state when GitHub release data cannot be loaded", async () => {
    changelogClient.loadChangelogReleases.mockResolvedValueOnce({
      status: "unavailable",
      error: { kind: "network", message: "GitHub could not be reached" },
    });

    render(await ChangelogPage({ params: Promise.resolve({ locale: "en" }) }));

    expect(screen.getByText("The release notes couldn't be loaded")).toBeDefined();
    expect(screen.getByRole("link", { name: "GitHub Releases" }).getAttribute("href")).toBe(
      "https://github.com/compozy/compozy/releases"
    );
  });
});
