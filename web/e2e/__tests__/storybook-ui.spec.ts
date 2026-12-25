// Suite: @compozy/ui Storybook browser contracts (shared Storybook dev server)
// Invariant: all pure-Storybook @compozy/ui browser suites share one Storybook dev server while
// preserving fresh per-test Playwright page/context isolation:
//   - overlay primitives (CommandSelect, Popover, Dialog, Tooltip) open visibly at full opacity;
//   - absorbed tool-row status glyph sits next to the state word at rest and stays fixed on hover (#2213).
// Boundary IN: @compozy/ui Storybook dev server and real Chromium layout.
// Boundary OUT: daemon/API behavior and web app wiring, owned by web component and daemon-backed E2E suites.
import { expect, test, type Page } from "@playwright/test";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  uiPackageRoot,
  waitForStorybook,
  type StorybookServer,
} from "../fixtures/storybook-server";

const STORYBOOK_PORT = 6207;
const GLYPH_STORY_ID = "components-custom-toolcallrow--absorbed-failure-with-actions";

test.setTimeout(180_000);

interface GlyphMetrics {
  /** Distance between the state word's right edge and the glyph's left edge. */
  wordToGlyphGap: number;
  glyphLeft: number;
  glyphTop: number;
  actionsOpacity: string;
  chevronOpacity: string;
}

function requireStorybook(server: StorybookServer | null): StorybookServer {
  if (!server) throw new Error("@compozy/ui Storybook server did not start in beforeAll.");
  return server;
}

async function expectOverlayVisible(
  page: Page,
  baseURL: string,
  storyId: string,
  openOverlay: (storyPage: Page) => Promise<void>,
  selector: string
): Promise<void> {
  await page.goto(storyURL(baseURL, storyId), {
    waitUntil: "domcontentloaded",
  });
  await expect(page.locator("#storybook-root")).toBeVisible();

  await openOverlay(page);

  const overlay = page.locator(selector);
  await expect(overlay).toBeVisible();
  await expect.poll(() => overlay.evaluate(element => getComputedStyle(element).opacity)).toBe("1");
}

async function measureGlyph(page: Page): Promise<GlyphMetrics> {
  return page.evaluate(() => {
    const row = document.querySelector<HTMLElement>('[data-slot="tool-call-row"]');
    const status = row?.querySelector<HTMLElement>('[data-slot="tool-call-row-status"]');
    const stat = row?.querySelector<HTMLElement>('[data-slot="tool-call-row-stat"]');
    const actions = row?.querySelector<HTMLElement>('[data-slot="tool-call-row-actions"]');
    const chevron = row?.querySelector<HTMLElement>('[data-slot="tool-call-row-chevron"]');
    if (!row || !status || !stat) throw new Error("tool row / status glyph / stat missing");
    const glyphBox = status.getBoundingClientRect();
    const statBox = stat.getBoundingClientRect();
    return {
      wordToGlyphGap: glyphBox.left - statBox.right,
      glyphLeft: glyphBox.left,
      glyphTop: glyphBox.top,
      actionsOpacity: actions ? getComputedStyle(actions).opacity : "missing",
      chevronOpacity: chevron ? getComputedStyle(chevron).opacity : "missing",
    };
  });
}

test.describe("@compozy/ui Storybook", () => {
  let storybook: StorybookServer | null = null;

  test.beforeAll(async () => {
    storybook = spawnStorybook(STORYBOOK_PORT, uiPackageRoot);
    await waitForStorybook(storybook);
  });

  test.afterAll(async () => {
    if (!storybook) return;
    const server = storybook;
    storybook = null;
    await stopStorybook(server);
  });

  test("packages/ui Storybook overlays open visibly", async ({ page }) => {
    const server = requireStorybook(storybook);

    await expectOverlayVisible(
      page,
      server.baseURL,
      "components-custom-commandselect--single-select",
      async storyPage => {
        await storyPage.getByRole("button", { name: /select model/i }).click();
      },
      "[data-slot='command-select-shell']"
    );

    await expectOverlayVisible(
      page,
      server.baseURL,
      "components-ui-popover--default",
      async storyPage => {
        await storyPage.getByRole("button", { name: /open popover/i }).click();
      },
      "[data-slot='popover-content']"
    );

    await expectOverlayVisible(
      page,
      server.baseURL,
      "components-ui-dialog--default",
      async storyPage => {
        await storyPage.getByRole("button", { name: /rename task/i }).click();
      },
      "[data-slot='dialog-content']"
    );

    await expectOverlayVisible(
      page,
      server.baseURL,
      "components-ui-tooltip--default",
      async storyPage => {
        await storyPage.getByRole("button", { name: /hover me/i }).hover();
      },
      "[data-slot='tooltip-content']"
    );
  });

  test.describe("tool-call-row status glyph slot (#2213)", () => {
    test("rests the × next to the state word and keeps it fixed on hover", async ({ page }) => {
      const server = requireStorybook(storybook);

      await page.goto(storyURL(server.baseURL, GLYPH_STORY_ID), { waitUntil: "networkidle" });
      await expect(page.locator('[data-slot="tool-call-row-status"]')).toBeVisible();

      const rest = await measureGlyph(page);
      // The parent flex gap is 6px (gap-1.5); allow sub-pixel rounding. Before the
      // fix this was ~50px because the hidden copy + chevron preceded the glyph.
      expect(rest.wordToGlyphGap).toBeLessThanOrEqual(12);
      expect(rest.wordToGlyphGap).toBeGreaterThanOrEqual(0);
      // The copy control starts hidden (opacity 0) while the expand chevron stays visible at rest.
      expect(rest.actionsOpacity).toBe("0");
      expect(rest.chevronOpacity).toBe("1");

      // Hover the row to reveal copy; the status glyph must not move.
      await page.locator('[data-slot="tool-call-row"]').hover();
      await expect
        .poll(async () => (await measureGlyph(page)).actionsOpacity, { timeout: 5_000 })
        .not.toBe("0");
      const hovered = await measureGlyph(page);
      expect(hovered.glyphLeft).toBeCloseTo(rest.glyphLeft, 1);
      expect(hovered.glyphTop).toBeCloseTo(rest.glyphTop, 1);
    });
  });
});
