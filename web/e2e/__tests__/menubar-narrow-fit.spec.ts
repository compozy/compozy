// Suite: OS menubar narrow-viewport fit (#2214)
// Invariant: at 390 px the default bar neither overflows the document nor compresses the
// desktop indicator strip; with long project/worktree names and seven desktops the names
// stack (the worktree line sits below the project line) and truncate, the active indicator
// stays revealed, every trailing control - including the command control, which must stay
// visible with a nonzero box - remains inside the viewport, and the trigger's accessible
// name keeps both full names.
// Boundary IN: Storybook dev server, the OsMenuBar stories, real Chromium layout.
// Boundary OUT: daemon/API behaviour and the app shell routes (owned by os-shell.spec).
import { expect, test, type Page } from "@playwright/test";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  waitForStorybook,
  type StorybookServer,
} from "../fixtures/storybook-server";

const STORYBOOK_PORT = 6109;
const POPULATED_STORY = "systems-os-components-osmenubar--populated";
const LONG_NAMES_STORY = "systems-os-components-osmenubar--narrow-long-names";
const LONG_PROJECT = "customer-support-workflows-platform";
const LONG_WORKTREE = "feature/customer-support-workflows";

// Cold Storybook compilation of the wired OS shell can exceed the default under loaded CI
// runners; the first story load pays that cost.
test.setTimeout(300_000);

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

async function measureBar(page: Page): Promise<BarMetrics> {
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

test.describe("OS menubar narrow fit", () => {
  let storybook: StorybookServer | null = null;

  test.beforeAll(async () => {
    storybook = spawnStorybook(STORYBOOK_PORT);
    await waitForStorybook(storybook);
  });

  test.afterAll(async () => {
    if (storybook) await stopStorybook(storybook);
  });

  test("fits the default bar at 390 px without squeezing the indicator strip", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(storyURL(storybook!.baseURL, POPULATED_STORY), {
      waitUntil: "domcontentloaded",
    });
    await page.waitForSelector('[data-slot="os-menubar"]');
    await page.evaluate(() => document.fonts.ready);

    await expect
      .poll(async () => (await measureBar(page)).indicatorsClientWidth, { timeout: 15_000 })
      .toBeGreaterThan(0);

    const metrics = await measureBar(page);
    expect(metrics.docScrollWidth).toBeLessThanOrEqual(390);
    expect(metrics.rowScrollWidth).toBeLessThanOrEqual(metrics.rowClientWidth + 1);
    // The reported reproduction: the desktop dots keep their full strip instead of being
    // compressed into the bar's own overflow scroller.
    expect(metrics.indicatorsScrollWidth).toBeLessThanOrEqual(metrics.indicatorsClientWidth + 1);
    expect(metrics.activeIndicatorVisible).toBe(true);
    // The command/palette control must actually be rendered with a nonzero box; a missing or
    // display:none control yields commandRight 0 and would otherwise pass the bound check.
    expect(metrics.commandVisible).toBe(true);
    expect(metrics.commandWidth).toBeGreaterThan(0);
    expect(metrics.commandRight).toBeLessThanOrEqual(390);
  });

  test("keeps long stacked names and the active indicator reachable at 390 and 320 px", async ({
    page,
  }) => {
    for (const width of [390, 320]) {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(storyURL(storybook!.baseURL, LONG_NAMES_STORY), {
        waitUntil: "domcontentloaded",
      });
      await page.waitForSelector('[data-slot="os-menubar"]');
      await page.evaluate(() => document.fonts.ready);

      const workspace = page.locator('[data-slot="os-menubar-workspace"]');
      await expect(workspace).toContainText(LONG_PROJECT);
      await expect(workspace).toContainText(LONG_WORKTREE);
      await expect(workspace).toHaveAccessibleName(
        new RegExp(LONG_PROJECT.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
      );
      await expect(workspace).toHaveAccessibleName(
        new RegExp(LONG_WORKTREE.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
      );

      await expect
        .poll(async () => (await measureBar(page)).activeIndicatorVisible, { timeout: 15_000 })
        .toBe(true);

      const metrics = await measureBar(page);
      expect(metrics.docScrollWidth).toBeLessThanOrEqual(width);
      expect(metrics.rowScrollWidth).toBeLessThanOrEqual(metrics.rowClientWidth + 1);
      expect(metrics.activeIndicatorVisible).toBe(true);
      expect(metrics.commandVisible).toBe(true);
      expect(metrics.commandWidth).toBeGreaterThan(0);
      expect(metrics.commandRight).toBeLessThanOrEqual(width);
      // The two names must occupy stacked lines at every narrow width, not collapse into one
      // truncated row whose text/accessible-name assertions would still pass.
      expect(metrics.names.projectHeight).toBeGreaterThan(0);
      expect(metrics.names.worktreeHeight).toBeGreaterThan(0);
      expect(metrics.names.stacked).toBe(true);
    }
  });
});
