import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { loadGithubStars } from "@/components/site/github-stars-api";
import { resetGithubStarCount } from "@/components/site/hooks/use-github-star-count";
import { LocaleProvider } from "@compozy/i18n/react";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { CopyIconButton } from "@compozy/ui";
import SiteLink from "@/components/site/site-link";
import { SiteHeader } from "@/components/site/site-header";
import { siteConfig } from "@/lib/site-config";

const mocks = vi.hoisted(() => ({ pathname: "/" }));

vi.mock("next/navigation", () => ({
  usePathname: () => mocks.pathname,
}));

vi.mock("@/components/site/github-stars-api", () => ({
  loadGithubStars: vi.fn(),
}));

const SECTIONS = [
  ["Docs", "/docs"],
  ["Marketplace", "/marketplace"],
  ["Pricing", "/pricing"],
  ["Blog", "/blog"],
  ["Changelog", "/changelog"],
  ["Download", "/download"],
] as const;

function menuPanel(button: HTMLElement): HTMLElement {
  const panel = document.getElementById(button.getAttribute("aria-controls") ?? "");
  expect(panel?.getAttribute("aria-label")).toBe("Site menu");
  return panel as HTMLElement;
}

describe("SiteHeader", () => {
  beforeEach(() => {
    mocks.pathname = "/";
    resetGithubStarCount();
    vi.mocked(loadGithubStars).mockReset();
    vi.mocked(loadGithubStars).mockResolvedValue(null);
  });

  it("links the logo home and every section to its real route", () => {
    render(<SiteHeader />);

    expect(screen.getByRole("link", { name: "CompozyOS home" }).getAttribute("href")).toBe("/");
    const nav = screen.getByRole("navigation", { name: "Site" });
    for (const [label, href] of SECTIONS) {
      expect(within(nav).getByRole("link", { name: label }).getAttribute("href")).toBe(href);
    }
  });

  it("keeps the active route, accessibility labels and destinations in Portuguese", () => {
    mocks.pathname = "/pt-BR/pricing/";
    render(
      <LocaleProvider locale="pt-BR">
        <SiteHeader />
      </LocaleProvider>
    );
    const nav = screen.getByRole("navigation", { name: "Navegação do site" });
    const link = within(nav).getByRole("link", { name: "Preços" });
    expect(link.getAttribute("href")).toBe("/pt-BR/pricing");
    expect(link.getAttribute("aria-current")).toBe("page");
    expect(screen.getByRole("button", { name: "Mudar idioma" })).toBeDefined();
  });

  it("renders an English URL and shared controls with a Portuguese device preference", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      mocks.pathname = "/pricing/";
      const page = render(
        <LocaleProvider locale="en">
          <SiteHeader />
          <CopyIconButton value="compozy session list" />
        </LocaleProvider>
      );
      expect(screen.getByRole("link", { name: "Pricing" }).getAttribute("aria-current")).toBe(
        "page"
      );
      expect(screen.getByRole("button", { name: "Copy to clipboard" })).toBeDefined();
      expect(getLocalePreference()).toBe("pt-BR");
      page.unmount();
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  // Next defines __NEXT_TRAILING_SLASH for the production site. Vitest loads Next without that flag.
  it.each([
    ["true", "/docs/sessions/?q=codex#flags"],
    [undefined, "/docs/sessions?q=codex#flags"],
  ] as const)(
    "preserves the language, query and fragment with the Next slash flag %s",
    (flag, expected) => {
      vi.stubEnv("__NEXT_TRAILING_SLASH", flag);
      const href = "/docs/sessions/?q=codex#flags";
      const { rerender } = render(
        <LocaleProvider locale="pt-BR">
          <SiteLink href={href}>Sessões</SiteLink>
        </LocaleProvider>
      );
      expect(screen.getByRole("link").getAttribute("href")).toBe("/pt-BR" + expected);
      rerender(
        <LocaleProvider locale="en">
          <SiteLink href={href}>Sessions</SiteLink>
        </LocaleProvider>
      );
      expect(screen.getByRole("link").getAttribute("href")).toBe(expected);
    }
  );

  it("marks only the current section, including on nested routes", () => {
    mocks.pathname = "/blog/introducing-compozyos";
    render(<SiteHeader />);

    const nav = screen.getByRole("navigation", { name: "Site" });
    expect(within(nav).getByRole("link", { name: "Blog" }).getAttribute("aria-current")).toBe(
      "page"
    );
    for (const [label] of SECTIONS.filter(([label]) => label !== "Blog")) {
      expect(
        within(nav).getByRole("link", { name: label }).getAttribute("aria-current")
      ).toBeNull();
    }
  });

  it("shows the live star count once GitHub answers, and only the label when it does not", async () => {
    vi.mocked(loadGithubStars).mockResolvedValue(2860);
    render(<SiteHeader />);

    const star = screen.getByRole("link", { name: /Star on GitHub/ });
    expect(star.getAttribute("href")).toBe(siteConfig.repoUrl);
    expect(star.getAttribute("rel")).toContain("noopener");
    await waitFor(() => expect(star.textContent).toContain("2,860"));
  });

  it("keeps the star button usable without a count when GitHub is unavailable", async () => {
    render(<SiteHeader />);

    await act(async () => {});
    expect(screen.getByRole("link", { name: "Star on GitHub" }).textContent).toBe(
      " Star on GitHub"
    );
  });

  it("asks for the star count again after an answer without one, and keeps a good answer", async () => {
    const unavailable = render(<SiteHeader />);
    await act(async () => {});
    unavailable.unmount();

    vi.mocked(loadGithubStars).mockResolvedValue(2860);
    const recovered = render(<SiteHeader />);
    await waitFor(() =>
      expect(screen.getByRole("link", { name: /Star on GitHub/ }).textContent).toContain("2,860")
    );
    recovered.unmount();

    render(<SiteHeader />);
    await waitFor(() =>
      expect(screen.getByRole("link", { name: /Star on GitHub/ }).textContent).toContain("2,860")
    );
    expect(loadGithubStars).toHaveBeenCalledTimes(2);
  });

  it("opens the small-screen menu and closes it with Escape, returning focus", () => {
    render(<SiteHeader />);

    const button = screen.getByRole("button", { name: "Open menu" });
    const panel = menuPanel(button);
    expect(panel.hidden).toBe(true);

    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(panel.hidden).toBe(false);
    expect(within(panel).getAllByRole("link")).toHaveLength(SECTIONS.length);

    fireEvent.keyDown(document, { key: "Escape" });
    expect(panel.hidden).toBe(true);
    expect(document.activeElement).toBe(button);
  });

  it("closes the menu when a link in it is followed or the route changes", () => {
    const { rerender } = render(<SiteHeader />);
    const panel = menuPanel(screen.getByRole("button", { name: "Open menu" }));

    fireEvent.click(screen.getByRole("button", { name: "Open menu" }));
    fireEvent.click(within(panel).getByRole("link", { name: "Docs" }));
    expect(panel.hidden).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Open menu" }));
    mocks.pathname = "/changelog";
    rerender(<SiteHeader />);
    expect(panel.hidden).toBe(true);
  });

  it("exposes crawlable language links for the current route in the switcher", async () => {
    mocks.pathname = "/pt-BR/pricing/";
    render(
      <LocaleProvider locale="pt-BR">
        <SiteHeader />
      </LocaleProvider>
    );

    fireEvent.click(screen.getByRole("button", { name: "Mudar idioma" }));

    const enItem = await screen.findByRole("menuitem", { name: "English" });
    const ptItem = await screen.findByRole("menuitem", { name: "Português (Brasil)" });

    expect(enItem.tagName).toBe("A");
    expect(enItem.getAttribute("href")).toBe("/pricing/");
    expect(enItem.getAttribute("hreflang")).toBe("en");
    expect(enItem.getAttribute("lang")).toBe("en");
    expect(enItem.getAttribute("aria-current")).toBeNull();

    expect(ptItem.tagName).toBe("A");
    expect(ptItem.getAttribute("href")).toBe("/pt-BR/pricing/");
    expect(ptItem.getAttribute("hreflang")).toBe("pt-BR");
    expect(ptItem.getAttribute("lang")).toBe("pt-BR");
    expect(ptItem.getAttribute("aria-current")).toBe("page");
  });

  it("preserves the current query string and hash fragment when switching languages", async () => {
    const previous = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    window.history.replaceState({}, "", "/docs/cli/agent/?view=all#flags");
    try {
      mocks.pathname = "/docs/cli/agent/";
      render(
        <LocaleProvider locale="en">
          <SiteHeader />
        </LocaleProvider>
      );

      fireEvent.click(screen.getByRole("button", { name: "Change language" }));

      const ptItem = await screen.findByRole("menuitem", { name: "Português (Brasil)" });
      const enItem = await screen.findByRole("menuitem", { name: "English" });

      expect(ptItem.getAttribute("href")).toBe("/pt-BR/docs/cli/agent/?view=all#flags");
      expect(enItem.getAttribute("href")).toBe("/docs/cli/agent/?view=all#flags");
    } finally {
      window.history.replaceState({}, "", previous || "/");
    }
  });
});
