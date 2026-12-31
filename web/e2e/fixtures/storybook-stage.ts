import { expect, test, type Page, type TestInfo } from "@playwright/test";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  waitForStorybook,
  type StorybookServer,
} from "./storybook-server";

/** The first load of a cold dev server transforms the full module graph of the story. */
const COLD_STORY_TIMEOUT_MS = 180_000;

/** Each language and theme that a product story is captured in. */
export const STORY_VIEWS = (["en", "pt-BR"] as const).flatMap(locale =>
  (["dark", "light"] as const).map(theme => ({ locale, theme }))
);
export type StoryView = (typeof STORY_VIEWS)[number];

/**
 * Gives the tests of the current `describe` one Web Storybook server on `port`. With `warmUp`, the
 * server renders that story before the first test, so no test pays for the cold load.
 */
export function serveWebStorybook(
  port: number,
  warmUp?: { story: string; ready: string }
): () => StorybookServer {
  let storybook: StorybookServer | null = null;

  test.beforeAll(async ({ browser }) => {
    test.setTimeout(COLD_STORY_TIMEOUT_MS);
    storybook = spawnStorybook(port);
    await waitForStorybook(storybook);
    if (!warmUp) return;
    const page = await browser.newPage();
    try {
      await page.goto(storyURL(storybook.baseURL, warmUp.story), {
        timeout: COLD_STORY_TIMEOUT_MS,
        waitUntil: "domcontentloaded",
      });
      await page.locator(warmUp.ready).first().waitFor({ timeout: COLD_STORY_TIMEOUT_MS });
    } finally {
      await page.close();
    }
  });

  test.afterAll(async () => {
    if (!storybook) return;
    const server = storybook;
    storybook = null;
    await stopStorybook(server);
  });

  return () => {
    if (!storybook) throw new Error("Web Storybook server did not start in beforeAll.");
    return storybook;
  };
}

/**
 * Stories in one language and theme. A story is loaded once: `resize` then changes the width in the
 * loaded story. Captures are named `language-<surface>-<view>-<locale>-<theme>.png`.
 */
export async function openStoryStage(
  page: Page,
  testInfo: TestInfo,
  server: StorybookServer,
  { surface, view: { locale, theme } }: { surface: string; view: StoryView }
) {
  await page.addInitScript(value => {
    window.localStorage.setItem("compozy.locale", value);
  }, locale);
  return {
    openStory: async (id: string) => {
      await page.goto(`${storyURL(server.baseURL, id)}&globals=theme:${theme}`, {
        waitUntil: "domcontentloaded",
      });
    },
    /** Media queries and resize observers have run when this returns. */
    resize: async (width: number, height: number) => {
      await page.setViewportSize({ width, height });
      await page.evaluate(
        () =>
          new Promise<void>(resolve => {
            requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
          })
      );
    },
    capture: async (view: string) => {
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await page.evaluate(() => document.fonts.ready);
      // CI uploads every `language-*.png` of this lane.
      await page.screenshot({
        animations: "disabled",
        path: testInfo.outputPath(`language-${surface}-${view}-${locale}-${theme}.png`),
      });
    },
  };
}

interface NameStackMetrics {
  projectHeight: number;
  worktreeHeight: number;
  // True only when both name boxes have a nonzero height and the worktree line begins at or
  // below the project line's bottom edge. A single collapsed/truncated row fails this.
  stacked: boolean;
}

interface BarMetrics {
  docScrollWidth: number;
  rowClientWidth: number;
  rowScrollWidth: number;
  indicatorsClientWidth: number;
  indicatorsScrollWidth: number;
  activeIndicatorVisible: boolean;
  commandRight: number;
  commandWidth: number;
  commandVisible: boolean;
  names: NameStackMetrics;
}

/** The boxes of the menu bar that decide whether it fits its viewport. */
export async function measureMenubar(page: Page): Promise<BarMetrics> {
  return page.evaluate(() => {
    const doc = document.documentElement;
    const row = document.querySelector<HTMLElement>('[data-slot="os-menubar-safe-area"]')
      ?.firstElementChild as HTMLElement | null;
    const indicators = document.querySelector<HTMLElement>('[data-slot="desktop-indicators"]');
    const active = indicators?.querySelector<HTMLElement>('[aria-current="page"]');
    const command = document.querySelector<HTMLElement>('[data-slot="os-menubar-command"]');
    const worktreeName = document.querySelector<HTMLElement>('[data-slot="os-menubar-worktree"]');
    // The project name is the first sibling inside the shared flex stack that also holds the
    // worktree line; deriving it from the worktree node avoids assumptions about trigger wrappers.
    const projectName =
      worktreeName?.parentElement?.firstElementChild instanceof HTMLElement
        ? (worktreeName.parentElement.firstElementChild as HTMLElement)
        : null;
    const strip = indicators?.getBoundingClientRect();
    const activeBox = active?.getBoundingClientRect();
    const activeIndicatorVisible =
      strip !== undefined &&
      activeBox !== undefined &&
      activeBox.left >= strip.left - 1 &&
      activeBox.right <= strip.right + 1;
    const commandBox = command?.getBoundingClientRect();
    const projectBox = projectName?.getBoundingClientRect();
    const worktreeBox = worktreeName?.getBoundingClientRect();
    const commandWidth = commandBox ? Math.round(commandBox.width) : 0;
    const commandVisible =
      command !== null &&
      commandBox !== undefined &&
      commandBox.width > 0 &&
      commandBox.height > 0 &&
      getComputedStyle(command).display !== "none" &&
      getComputedStyle(command).visibility !== "hidden";
    const projectHeight = projectBox ? Math.round(projectBox.height) : 0;
    const worktreeHeight = worktreeBox ? Math.round(worktreeBox.height) : 0;
    const namesStacked =
      projectBox !== undefined &&
      worktreeBox !== undefined &&
      projectBox.height > 0 &&
      worktreeBox.height > 0 &&
      worktreeBox.top >= projectBox.bottom - 1;
    return {
      docScrollWidth: doc.scrollWidth,
      rowClientWidth: row?.clientWidth ?? 0,
      rowScrollWidth: row?.scrollWidth ?? 0,
      indicatorsClientWidth: indicators?.clientWidth ?? 0,
      indicatorsScrollWidth: indicators?.scrollWidth ?? 0,
      activeIndicatorVisible,
      commandRight: commandBox ? Math.round(commandBox.right) : 0,
      commandWidth,
      commandVisible,
      names: { projectHeight, worktreeHeight, stacked: namesStacked },
    };
  });
}
