import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { useReducedMotionConfig } from "motion/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { DownloadHero } from "@/components/download/download-hero";
import { downloadFaq } from "@/components/download/content";
import { DownloadFaq } from "@/components/download/download-faq";
import { AllDownloads, FirstRun, FromTheTerminal } from "@/components/download/sections";
import { ASSET } from "@/components/landing/assets";
import {
  comparedValue,
  comparisonDate,
  COMPARE_COLUMNS,
  comparisonRows,
  COMPARE_SOURCES,
  featuresFor,
  installSteps,
} from "@/components/landing/content";
import { FeatureTabs } from "@/components/landing/feature-tabs";
import { landingFaq } from "@/components/landing/landing-faq-data";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
import { LocaleProvider } from "@compozy/i18n/react";
import { SiteMotionProvider } from "@/components/site/motion-provider";
import { InstallCommand } from "@/components/site/primitives";
import {
  Automations,
  Community,
  Comparison,
  Computers,
  FinalCta,
  Hero,
  Install,
  LandingFaq,
  Orchestrate,
  SessionLabels,
  Supervise,
  UseCases,
} from "@/components/landing";
import { DESKTOP_TARGETS, type DesktopRelease } from "@/lib/release/desktop-downloads";
import { siteConfig } from "@/lib/site-config";
import {
  HOMEBREW_INSTALL_COMMAND,
  NPM_INSTALL_COMMAND,
  VERIFIED_INSTALLER_COMMAND,
} from "@/lib/release/install-commands";

const COMPARE_CHECKED_ON = comparisonDate("en");
const COMPARE_ROWS = comparisonRows("en");
const INSTALL_STEPS = installSteps("en");
vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...props
  }: { href: string; children: ReactNode } & Omit<
    AnchorHTMLAttributes<HTMLAnchorElement>,
    "href"
  >) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

vi.mock("@/components/site/github-stars-api", () => ({
  loadGithubStars: async () => null,
}));

const copyPath = resolve(process.env.COMPOZY_SITE_ROOT ?? process.cwd(), "../../COPY.md");

/** The Hero Lock block of COPY.md §2: headline, subhead and category label. */
function heroLock() {
  const copy = readFileSync(copyPath, "utf8");
  const section = copy.slice(copy.indexOf("### Hero Lock"), copy.indexOf("### Primary Promise"));
  const quoted = section
    .split("\n")
    .filter(line => line.startsWith("> ") && line.length > 2)
    .map(line => line.slice(2).trim());
  const category = section.match(/with `([^`]+)` as a small category label/)?.[1];
  if (quoted.length !== 2 || !category) throw new Error("COPY.md §2 Hero Lock is not parseable");
  return { headline: quoted[0]!.replace(/^\*\*|\*\*$/g, ""), subhead: quoted[1]!, category };
}

afterEach(() => cleanup());

/** The href of a call to action, found as a link by its accessible name. */
function ctaHref(name: string) {
  return screen.getByRole("link", { name }).getAttribute("href");
}

describe("Hero", () => {
  it("links the translated hero to Portuguese routes and preserves the installer", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <Hero locale="pt-BR" />
      </LocaleProvider>
    );
    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "O centro de controle autônomo dos seus agentes.",
      })
    ).toBeDefined();
    expect(ctaHref("Baixar o CompozyOS")).toBe("/pt-BR/download");
    expect(
      screen.getByRole("link", { name: /Abrir a documentação do runtime/ }).getAttribute("href")
    ).toBe("/pt-BR/docs");
    expect(screen.getByText(VERIFIED_INSTALLER_COMMAND)).toBeDefined();
  });
  it("ships the COPY.md Hero Lock verbatim with the download and docs actions", () => {
    const lock = heroLock();
    render(<Hero />);

    expect(screen.getByRole("heading", { level: 1, name: lock.headline })).toBeDefined();
    expect(screen.getByText(lock.subhead)).toBeDefined();
    expect(screen.getByText(lock.category)).toBeDefined();
    expect(ctaHref("Download CompozyOS")).toBe("/download");
    expect(screen.getByRole("link", { name: /Open the runtime docs/ }).getAttribute("href")).toBe(
      "/docs"
    );
    expect(screen.getByText(VERIFIED_INSTALLER_COMMAND)).toBeDefined();
  });
});

/** An inline style that hides an element: what the server serves before motion takes over. */
const HIDDEN_STYLE = /opacity:\s*0(?![.\d])|scale\(0\)/;

/** The server HTML of `node`, parsed into a detached container. */
function served(node: ReactNode) {
  const container = document.createElement("div");
  container.innerHTML = renderToString(node);
  return container;
}

/** The nearest element, from `node` up, whose inline style hides it. */
function hiddenAncestor(node: Element) {
  for (let el: Element | null = node; el; el = el.parentElement) {
    if (HIDDEN_STYLE.test(el.getAttribute("style") ?? "")) return el;
  }
  return null;
}

/** The visible (aria-hidden) copy a `Typed` line draws next to its screen-reader text. */
function typedText(container: Element, text: string) {
  const reader = within(container as HTMLElement).getByText(text, { selector: ".sr-only" });
  return reader.nextElementSibling?.textContent;
}

function MotionPreference() {
  return <span>{useReducedMotionConfig() ? "reduced" : "standard"}</span>;
}

describe("Served motion", () => {
  it("applies the visitor's motion preference to UI controls after hydration", async () => {
    const page = (
      <SiteMotionProvider>
        <MotionPreference />
      </SiteMotionProvider>
    );
    const container = served(page);
    expect(container.textContent).toBe("standard");

    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const match = vi.spyOn(window, "matchMedia").mockReturnValue({ ...media, matches: true });
    const onRecoverableError = vi.fn();
    try {
      const root = await act(async () => hydrateRoot(container, page, { onRecoverableError }));
      const preference = container.textContent;
      act(() => root.unmount());
      expect(onRecoverableError).not.toHaveBeenCalled();
      expect(preference).toBe("reduced");
    } finally {
      match.mockRestore();
    }
  });

  it("serves the hero visible: only decorative, textless frames start hidden", () => {
    const hero = served(<Hero />);
    const hidden = Array.from(hero.querySelectorAll("[style]")).filter(el =>
      HIDDEN_STYLE.test(el.getAttribute("style") ?? "")
    );
    for (const el of hidden) {
      expect(el.getAttribute("aria-hidden")).toBe("true");
      expect(el.textContent).toBe("");
    }
  });

  describe("hero clip", () => {
    const STEP_MS = 5600;
    const shown = () => {
      const [frame] = screen.getAllByRole("img");
      return frame?.getAttribute("alt");
    };
    const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

    beforeEach(() => {
      vi.useFakeTimers();
    });

    afterEach(async () => {
      try {
        // Motion retains the original requestAnimationFrame. Let jsdom release its frame interval
        // on the same clock that created it before the next test hydrates a real frame.
        cleanup();
        await vi.runOnlyPendingTimersAsync();
      } finally {
        vi.useRealTimers();
      }
    });

    it("keeps the Pix decision visible and translates its description when the language changes", async () => {
      const product = (locale: "en" | "pt-BR") => (
        <LocaleProvider locale={locale}>
          <Hero locale={locale} />
        </LocaleProvider>
      );
      const { rerender } = render(product("en"));
      await wait(STEP_MS);
      const prompt = () => screen.getByRole("img", { name: /Pix/ });
      expect(prompt().getAttribute("src")).toBe(ASSET.clarify);
      const english = prompt().getAttribute("alt");
      rerender(product("pt-BR"));
      expect(prompt().getAttribute("src")).toBe(ASSET.clarify);
      expect(prompt().getAttribute("alt")).not.toBe(english);
    });

    it("stands still while the reader pauses it", async () => {
      render(<Hero />);
      const first = shown();
      await wait(STEP_MS);
      const second = shown();
      expect(second).not.toBe(first);

      fireEvent.click(screen.getByRole("button", { name: "Pause the product screens" }));
      await wait(STEP_MS * 3);
      expect(shown()).toBe(second);

      fireEvent.click(screen.getByRole("button", { name: "Play the product screens" }));
      await wait(STEP_MS);
      expect(shown()).not.toBe(second);
    });

    it("has no control when the visitor prefers reduced motion, because nothing moves", async () => {
      const media = window.matchMedia("(prefers-reduced-motion: reduce)");
      const match = vi.spyOn(window, "matchMedia").mockReturnValue({ ...media, matches: true });
      try {
        render(<Hero />);
        const still = shown();
        await wait(STEP_MS * 2);
        expect(shown()).toBe(still);
        expect(screen.queryByRole("button", { name: /the product screens$/ })).toBeNull();
      } finally {
        match.mockRestore();
      }
    });
  });

  it("serves every comparison check and typed line in its final state", () => {
    const checks = within(served(<Comparison />)).getAllByLabelText("Yes");
    expect(checks.length).toBeGreaterThan(0);
    expect(checks.map(hiddenAncestor)).toEqual(checks.map(() => null));

    const command = INSTALL_STEPS[0]!.command;
    expect(typedText(served(<Install />), command)).toBe(command);
    const briefing = "A briefing waiting for you every weekday at 08:30.";
    expect(typedText(served(<Automations />), briefing)).toBe(briefing);
  });

  it("hydrates without a mismatch and replays only what starts out of view", async () => {
    const command = INSTALL_STEPS[0]!.command;
    const errors = vi.spyOn(console, "error").mockImplementation(() => undefined);
    const hydrate = async (onScreen: boolean) => {
      const page = (
        <SiteMotionProvider>
          <Install />
        </SiteMotionProvider>
      );
      const container = served(page);
      document.body.append(container);
      const rect = vi
        .spyOn(Element.prototype, "getBoundingClientRect")
        .mockReturnValue(DOMRect.fromRect({ y: onScreen ? 100 : 5000, height: 20 }));
      const root = await act(async () => hydrateRoot(container, page));
      try {
        // Motion values reach the DOM on the next animation frame.
        await act(() => new Promise(resolve => requestAnimationFrame(() => resolve(undefined))));
        return typedText(container, command);
      } finally {
        act(() => root.unmount());
        rect.mockRestore();
        container.remove();
      }
    };

    // On screen at hydration: stays as served. Below the fold: clears out of sight to type later.
    try {
      expect(await hydrate(true)).toBe(command);
      expect(await hydrate(false)).toBe("");
      expect(errors).not.toHaveBeenCalled();
    } finally {
      errors.mockRestore();
    }
  });
});

describe("Comparison", () => {
  it("names the comparison set as compression, never as a ranking (COPY.md §10)", () => {
    render(<Comparison />);
    const table = screen.getByRole("table");
    const headers = within(table)
      .getAllByRole("columnheader")
      .map(header => header.textContent?.trim());

    expect(headers).toEqual(["Piece", "CompozyOS", ...COMPARE_COLUMNS]);
    expect(headers).toContain("DIY stack");
    expect(screen.getByText(/each prove demand for part of the system/)).toBeDefined();

    const text = document.body.textContent ?? "";
    expect(text).not.toMatch(/\b(best|better than|beats|the only|#1|number one)\b/i);
    expect(text).not.toMatch(/Source:|\.resources\//);
  });

  it("states each documented verdict, with the date and the docs it was checked against", () => {
    render(<Comparison />);
    const table = screen.getByRole("table");
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(COMPARE_ROWS.length);
    rows.forEach((row, index) => {
      const expected = COMPARE_ROWS[index]!;
      const cells = within(row).getAllByRole("cell");
      expect(within(row).getByRole("rowheader").textContent?.trim()).toBe(expected.label);
      if (expected.compozy === "check") {
        expect(cells[0]?.querySelector("[aria-label]")?.getAttribute("aria-label")).toBe("Yes");
      } else {
        expect(cells[0]?.textContent?.trim()).toBe(expected.compozy);
      }
      const competitorValues = cells.slice(1).map(cell => cell.textContent?.trim());
      expect(competitorValues).toEqual(
        COMPARE_COLUMNS.map(column => comparedValue(expected, column))
      );
    });

    const text = document.body.textContent ?? "";
    expect(text).not.toMatch(/to verify|<date>/);
    expect(text).toContain("Runs on your computers. Open source (MIT).");
    expect(text).toContain("Free + Pro");
    expect(text).not.toContain("Local-first and MIT");
    expect(text).toContain(COMPARE_CHECKED_ON);
    for (const [name, href] of Object.entries(COMPARE_SOURCES)) {
      expect(screen.getByRole("link", { name }).getAttribute("href")).toBe(href);
    }
    expect(
      screen.getByRole("link", { name: /Compare the operating models/ }).getAttribute("href")
    ).toBe("/compare");
    const firstCheckRow = rows[0]!;
    expect(within(firstCheckRow).getAllByRole("cell")[0]?.textContent).toContain("Yes");
  });
});

describe("LandingFaq and SSR crawlability", () => {
  it.each(["en", "pt-BR"] as const)(
    "serves every %s homepage FAQ answer, provider count, and link in the HTML",
    locale => {
      const container = served(
        <LocaleProvider locale={locale}>
          <LandingFaq locale={locale} />
        </LocaleProvider>
      );
      expect(container.textContent).toContain(BUILTIN_PROVIDER_COUNT.toLocaleString(locale));
      for (const item of landingFaq(locale)) {
        const entry = container.querySelector<HTMLElement>(`#landing-faq-${item.id}`);
        if (!entry) throw new Error(`The page has no #landing-faq-${item.id}`);
        for (const text of [item.question, ...item.answer]) {
          expect(entry.textContent).toContain(text);
        }
        if (item.link) {
          expect(within(entry).getByText(item.link.label).closest("a")?.getAttribute("href")).toBe(
            locale === "en" ? item.link.href : `/${locale}${item.link.href}`
          );
        }
      }
    }
  );

  it("serves all FeatureTabs descriptions and Install commands in initial SSR HTML", () => {
    const tabsHtml = served(<FeatureTabs />).textContent ?? "";
    for (const feature of featuresFor("en")) {
      expect(tabsHtml).toContain(feature.title);
      expect(tabsHtml).toContain(feature.body);
    }

    const installHtml = served(<Install />).textContent ?? "";
    expect(installHtml).toContain(VERIFIED_INSTALLER_COMMAND);
    expect(installHtml).toContain(HOMEBREW_INSTALL_COMMAND);
    expect(installHtml).toContain(NPM_INSTALL_COMMAND);
  });

  it("links landing sections to their owning docs and changelog hubs", () => {
    const { rerender } = render(<UseCases />);
    expect(screen.getByRole("link", { name: /Explore use cases/ }).getAttribute("href")).toBe(
      "/docs/use-cases"
    );

    rerender(<Community releases={12} />);
    expect(screen.getByRole("link", { name: /releases/ }).getAttribute("href")).toBe("/changelog");

    rerender(<Supervise />);
    expect(screen.getByRole("link", { name: /Read the Sessions docs/ }).getAttribute("href")).toBe(
      "/docs/sessions"
    );

    rerender(<Orchestrate />);
    expect(screen.getByRole("link", { name: /Read the Worktrees docs/ }).getAttribute("href")).toBe(
      "/docs/worktrees"
    );

    rerender(<Automations />);
    expect(
      screen.getByRole("link", { name: /Read the Automations docs/ }).getAttribute("href")
    ).toBe("/docs/automation");
  });
});

describe("FeatureTabs", () => {
  it("shows the capture of a feature, and states a feature that has no capture as text", () => {
    render(<FeatureTabs />);
    for (const feature of featuresFor("en")) {
      fireEvent.click(screen.getByRole("tab", { name: feature.tab }));
      expect(screen.getByRole("heading", { level: 3, name: feature.title })).toBeDefined();
      const captures = screen.queryAllByRole("img").map(image => image.getAttribute("alt"));
      expect(captures, feature.tab).toEqual(feature.shot ? [feature.alt] : []);
      if (!feature.shot) {
        expect(screen.getByText(feature.alt).closest("[aria-hidden=true]")).toBeNull();
      }
    }
  });
});

describe("Session labels", () => {
  it("starts on Kanban and shows only the captures for the selected example", () => {
    render(<SessionLabels />);

    const captures = () =>
      within(screen.getByRole("tabpanel"))
        .getAllByRole("img")
        .map(image => image.getAttribute("src"));

    expect(screen.getByRole("tab", { selected: true }).textContent).toBe("Kanban");
    expect(screen.getByRole("tabpanel").tabIndex).toBe(-1);
    expect(screen.getByRole("region", { name: "Kanban by priority" }).tabIndex).toBe(0);
    expect(captures()).toEqual([ASSET.labelsBoard]);

    fireEvent.click(screen.getByRole("tab", { name: "List" }));
    expect(screen.getByRole("tabpanel").tabIndex).toBe(0);
    expect(captures()).toEqual([ASSET.labelsList, ASSET.labelsPicker]);

    fireEvent.click(screen.getByRole("tab", { name: "Filter" }));
    expect(captures()).toEqual([ASSET.labelsFilter]);

    fireEvent.click(screen.getByRole("tab", { name: "Kanban" }));
    expect(captures()).toEqual([ASSET.labelsBoard]);
  });

  it("describes the board in the language of the page", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <SessionLabels />
      </LocaleProvider>
    );
    expect(screen.getByRole("img", { name: /^As colunas Urgente e Alta mostram/ })).toBeDefined();
  });
});

describe("Computers", () => {
  it("renders Computers, Run on, and Phone access tabs with links to docs and pricing", () => {
    render(<Computers />);
    expect(
      screen.getByRole("heading", { level: 2, name: "Your agents, on all your computers." })
    ).toBeDefined();
    expect(screen.getByText("studio")).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: "Run on" }));
    expect(screen.getByText("Live fleet capacity")).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: "Phone access" }));
    expect(screen.getByText("Every session on your computer, in your pocket.")).toBeDefined();

    expect(screen.getByRole("link", { name: /Read the Computers docs/ }).getAttribute("href")).toBe(
      "/docs/computers"
    );
    expect(screen.getByRole("link", { name: /See pricing/ }).getAttribute("href")).toBe("/pricing");
  });
});

describe("Community", () => {
  it("serves the release count in the HTML, so it reads right before the count-up runs", () => {
    const container = document.createElement("div");
    container.innerHTML = renderToString(<Community releases={1234} />);
    const releases = within(container).getByText("releases").closest("p");
    expect(releases?.textContent).toBe("1,234releases");
  });

  it("shows the live release count's absence instead of inventing a number", () => {
    render(<Community releases={null} />);
    const releases = screen.getByText("releases").closest("p");
    expect(releases?.textContent).toContain("—");
    expect(within(releases as HTMLElement).getByLabelText("unavailable")).toBeDefined();
  });
});

describe("Install", () => {
  it("offers desktop, verified installer, Homebrew, and npm with Sign in, and omits go install", () => {
    render(<Install />);

    expect(ctaHref("Download CompozyOS")).toBe("/download");
    const steps = screen.getAllByRole("listitem").map(item => item.textContent ?? "");
    expect(steps.findIndex(text => text.includes("compozy install"))).toBe(0);
    expect(steps.findIndex(text => text.includes("compozy account login"))).toBe(1);
    expect(steps.findIndex(text => text.includes("compozy session new"))).toBe(2);

    fireEvent.click(screen.getByRole("tab", { name: "Installer" }));
    expect(screen.getByText(VERIFIED_INSTALLER_COMMAND)).toBeDefined();
    fireEvent.click(screen.getByRole("tab", { name: "Homebrew" }));
    expect(screen.getByText(HOMEBREW_INSTALL_COMMAND)).toBeDefined();
    fireEvent.click(screen.getByRole("tab", { name: "npm" }));
    expect(screen.getByText(NPM_INSTALL_COMMAND)).toBeDefined();
    expect(screen.queryByRole("tab", { name: "Go" })).toBeNull();
  });
});

describe("FinalCta", () => {
  it("links the final actions to the download page and the repository", () => {
    render(<FinalCta />);
    expect(ctaHref("Download CompozyOS")).toBe("/download");
    expect(ctaHref("Star on GitHub")).toBe(siteConfig.repoUrl);
  });
});

/** The landing's install command and the download page's labelled copy control, by their idle names. */
const COPY_CONTROLS = [
  {
    name: "install command",
    render: () => render(<InstallCommand command="compozy install" />),
    idle: "Copy command",
    copied: "Copied",
    failed: "Copy failed",
  },
  {
    name: "download link",
    render: () =>
      render(
        <DownloadHero
          mode="mobile"
          release={{ status: "fallback", releaseUrl: siteConfig.repoUrl }}
          choice={{ platform: "macos", arch: "arm64" }}
          onPlatform={() => undefined}
          onArch={() => undefined}
        />
      ),
    idle: "Copy the download link",
    copied: "Link copied",
    failed: "Couldn't copy the link",
  },
];

function stubClipboard(writeText: (value: string) => Promise<void>) {
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
}

async function clickCopy(name: string) {
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name }));
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("Copy controls", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it.each(COPY_CONTROLS)("$name shows copy success and then returns to idle", async control => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    stubClipboard(writeText);
    control.render();

    await clickCopy(control.idle);
    expect(writeText).toHaveBeenCalledOnce();
    expect(screen.getByRole("button", { name: control.copied })).toBeDefined();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });
    expect(screen.getByRole("button", { name: control.idle })).toBeDefined();
  });

  it.each(COPY_CONTROLS)(
    "$name shows copy failure instead of swallowing clipboard errors",
    async control => {
      stubClipboard(vi.fn().mockRejectedValue(new Error("blocked")));
      control.render();

      await clickCopy(control.idle);
      expect(screen.getByRole("button", { name: control.failed })).toBeDefined();
    }
  );
});

describe("DownloadHero", () => {
  const releaseUrl = "https://github.com/compozy/compozy/releases/tag/v9.9.9";
  const dmg =
    "https://github.com/compozy/compozy/releases/download/v9.9.9/CompozyOS-9.9.9-mac-arm64.dmg";
  const ready: DesktopRelease = {
    status: "ready",
    tag: "v9.9.9",
    releaseUrl,
    publishedAt: "2026-11-06T02:25:39Z",
    downloads: [
      { target: DESKTOP_TARGETS[0]!, fileName: "CompozyOS-9.9.9-mac-arm64.dmg", url: dmg, size: 1 },
    ],
    checksums: null,
    signature: null,
    windowsCommand: null,
    commandPackages: [],
  };
  const hero = (release: DesktopRelease, platform: "macos" | "linux" | "windows") =>
    render(
      <DownloadHero
        mode="ready"
        release={release}
        choice={{ platform, arch: "arm64" }}
        onPlatform={() => undefined}
        onArch={() => undefined}
      />
    );

  it("downloads a listed file in this tab", () => {
    hero(ready, "macos");
    const link = screen.getByRole("link", { name: "Download for macOS" });
    expect(link.getAttribute("href")).toBe(dmg);
    expect(link.getAttribute("target")).toBeNull();
  });

  it("serves the All downloads header visible, since it can open in the first viewport", () => {
    const container = served(<AllDownloads release={ready} releaseDate="Nov 6, 2026" />);
    const heading = within(container).getByRole("heading", { name: "All downloads" });
    expect(hiddenAncestor(heading)).toBeNull();
  });

  it("opens the release on GitHub in a new tab when the file is not listed", () => {
    hero(ready, "linux");
    const link = screen.getByRole("link", { name: "Download for Linux" });
    expect(link.getAttribute("href")).toBe(releaseUrl);
    expect(link.getAttribute("target")).toBe("_blank");
  });

  it("offers the Windows command ZIP while the desktop installer is unavailable", () => {
    const zip = `${releaseUrl}/compozy_windows_x86_64.zip`;
    hero(
      {
        ...ready,
        windowsCommand: { fileName: "compozy_windows_x86_64.zip", url: zip, size: 1 },
      },
      "windows"
    );
    expect(screen.getByText("This release has no Windows desktop installer.")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Download for Windows" })).toBeNull();
    expect(screen.getByRole("link", { name: "Get the Windows ZIP" }).getAttribute("href")).toBe(
      zip
    );
  });

  it("keeps Download sections, CLI packages, terminal commands, and FAQs crawlable in SSR HTML", () => {
    const withCli: DesktopRelease = {
      ...ready,
      commandPackages: [
        {
          target: {
            os: "Linux",
            arch: "x64",
            format: "tar.gz",
            pattern: "compozy_linux_x86_64.tar.gz",
          },
          file: {
            fileName: "compozy_linux_x86_64.tar.gz",
            url: `${releaseUrl}/compozy_linux_x86_64.tar.gz`,
            size: 1048576,
          },
        },
      ],
    };
    const downloads = served(<AllDownloads release={withCli} releaseDate="Nov 6, 2026" />);
    expect(downloads.textContent).toContain("compozy_linux_x86_64.tar.gz");
    expect(downloads.querySelector("details")).not.toBeNull();

    const terminal = served(<FromTheTerminal />).textContent ?? "";
    expect(terminal).toContain(VERIFIED_INSTALLER_COMMAND);
    expect(terminal).toContain(HOMEBREW_INSTALL_COMMAND);
    expect(terminal).toContain(NPM_INSTALL_COMMAND);

    render(<FirstRun platform="macos" />);
    expect(screen.getByRole("heading", { level: 2, name: "After you download" })).toBeDefined();
    expect(screen.getAllByRole("heading", { level: 3 })).toHaveLength(3);
    expect(screen.getByRole("link", { name: /Installation guide/ }).getAttribute("href")).toBe(
      "/docs/getting-started/installation"
    );
    expect(screen.getByRole("link", { name: /Quick start/ }).getAttribute("href")).toBe(
      "/docs/getting-started/quick-start"
    );
    expect(screen.getByRole("link", { name: /Compare Free and Pro/ }).getAttribute("href")).toBe(
      "/pricing"
    );
    expect(screen.getByRole("link", { name: /Release history/ }).getAttribute("href")).toBe(
      "/changelog"
    );
    cleanup();

    for (const locale of ["en", "pt-BR"] as const) {
      const faqHtml = served(
        <LocaleProvider locale={locale}>
          <DownloadFaq />
        </LocaleProvider>
      );
      for (const item of downloadFaq(locale)) {
        const entry = faqHtml.querySelector<HTMLElement>(`#download-faq-${item.id}`);
        if (!entry) throw new Error(`The download page has no #download-faq-${item.id}`);
        for (const text of [item.question, ...item.answer]) {
          expect(entry.textContent).toContain(text);
        }
      }
    }
  });
});
