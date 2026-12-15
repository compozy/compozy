// Suite: absorbed tool-row status glyph sits next to the text at rest (#2213)
// Invariant: the hover-reveal copy control and chevron are opacity-0 at rest but
// stay in flow. They must be placed AFTER the status glyph, so they never reserve
// space before it. Measured in real Chromium against the @compozy/ui Storybook:
//   - the gap from the mono state word ("failed") to the × is the normal flex gap
//     (~6px), not the ~50px the hidden copy + chevron used to occupy;
//   - hovering the row fades the controls in without moving the ×.
// Boundary IN: Storybook + real Chromium layout. Boundary OUT: daemon/API and the
// session card wiring (covered by tool-call-card tests / transcript e2e).
import { expect, test, type Page } from "@playwright/test";
import path from "node:path";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  waitForStorybook,
  webPackageRoot,
  type StorybookServer,
} from "../fixtures/storybook-server";

const STORYBOOK_PORT = 6111;
const UI_PACKAGE_ROOT = path.resolve(webPackageRoot, "../packages/ui");
const STORY_ID = "components-custom-toolcallrow--absorbed-failure-with-actions";

// Cold Storybook compilation can exceed the default under a loaded runner.
test.setTimeout(300_000);

interface GlyphMetrics {
  /** Distance between the state word's right edge and the glyph's left edge. */
  wordToGlyphGap: number;
  glyphLeft: number;
  glyphTop: number;
  actionsOpacity: string;
  chevronOpacity: string;
}

async function measure(page: Page): Promise<GlyphMetrics> {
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

test.describe("tool-call-row status glyph slot (#2213)", () => {
  let storybook: StorybookServer | undefined;

  test.beforeAll(async () => {
    storybook = spawnStorybook(STORYBOOK_PORT, UI_PACKAGE_ROOT);
    await waitForStorybook(storybook);
  });

  test.afterAll(async () => {
    if (storybook) await stopStorybook(storybook);
  });

  test("rests the × next to the state word and keeps it fixed on hover", async ({ page }) => {
    await page.goto(storyURL(storybook!.baseURL, STORY_ID), { waitUntil: "networkidle" });
    await expect(page.locator('[data-slot="tool-call-row-status"]')).toBeVisible();

    const rest = await measure(page);
    // The parent flex gap is 6px (gap-1.5); allow sub-pixel rounding. Before the
    // fix this was ~50px because the hidden copy + chevron preceded the glyph.
    expect(rest.wordToGlyphGap).toBeLessThanOrEqual(12);
    expect(rest.wordToGlyphGap).toBeGreaterThanOrEqual(0);
    // Reveal controls start hidden (opacity 0), but remain rendered.
    expect(rest.actionsOpacity).toBe("0");
    expect(rest.chevronOpacity).toBe("0");

    // Hover the row to reveal copy + chevron; the glyph must not move.
    await page.locator('[data-slot="tool-call-row"]').hover();
    await expect
      .poll(async () => (await measure(page)).actionsOpacity, { timeout: 5_000 })
      .not.toBe("0");
    const hovered = await measure(page);
    expect(hovered.glyphLeft).toBeCloseTo(rest.glyphLeft, 1);
    expect(hovered.glyphTop).toBeCloseTo(rest.glyphTop, 1);
  });
});
