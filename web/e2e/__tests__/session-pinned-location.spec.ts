// Suite: Pinned row location line geometry (#2136)
// Invariant: the project segment keeps its room longest, in a strict order: while the project's
// text is cut, neither folder keeps any width, and while the session folder's text is cut, the
// project folder keeps none. Measured in a real browser, because jsdom has no layout.
// Boundary IN: the SessionSidebar/Pinned Storybook story (MSW folder reads), Chromium layout.
// Boundary OUT: segment selection and copy, owned by the SessionList and session-row-location suites.
import { expect, test, type Locator } from "@playwright/test";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  waitForStorybook,
  waitForStoryModule,
  type StorybookServer,
} from "../fixtures/storybook-server";

const STORYBOOK_PORT = 6108;
const STORY_MODULE_PATH =
  "/src/systems/session/components/stories/session-sidebar-pinned.stories.tsx";
const STORY_ID = "systems-session-components-sessionsidebar-pinned--pinned-location";

interface SegmentBox {
  width: number;
  cut: boolean;
}

type LineGeometry = Record<"workspaceFolder" | "project" | "sessionFolder", SegmentBox> & {
  width: number;
};

test.setTimeout(180_000);

/** Narrows the line to `width` px and reads each segment's width and whether its text is cut. */
async function measureAt(line: Locator, width: number): Promise<LineGeometry> {
  return line.evaluate((element, px) => {
    // Isolate segment truncation from the space the parent allocates to activity.
    const style = (element as HTMLElement).style;
    style.flex = "none";
    style.width = String(px) + "px";
    const box = (segment: string, textSelector?: string) => {
      const node = element.querySelector<HTMLElement>(`[data-segment="${segment}"]`)!;
      const text = textSelector ? node.querySelector<HTMLElement>(textSelector)! : node;
      return {
        width: node.getBoundingClientRect().width,
        cut: text.scrollWidth > text.clientWidth + 1,
      };
    };
    return {
      width: element.getBoundingClientRect().width,
      workspaceFolder: box("workspace-folder"),
      project: box("project", ".truncate"),
      sessionFolder: box("session-folder"),
    };
  }, width);
}

test("a pinned row's location line cuts the project folder, then the session folder, then the project", async ({
  page,
}) => {
  let storybook: StorybookServer | null = null;
  try {
    storybook = spawnStorybook(STORYBOOK_PORT);
    await waitForStorybook(storybook);
    await waitForStoryModule(storybook, STORY_MODULE_PATH, "PinnedLocation");

    await page.goto(storyURL(storybook.baseURL, STORY_ID), { waitUntil: "domcontentloaded" });
    const line = page.getByTestId("session-row-location-pin-deep");
    // The folder names arrive from the story's folder reads.
    await expect(line.locator("[data-segment]")).toHaveCount(3, { timeout: 30_000 });

    const seen = { workspaceCut: false, sessionCut: false, projectCut: false };
    for (const width of [640, 560, 480, 420, 360, 300, 240, 200, 160, 120, 90, 60, 40]) {
      const geometry = await measureAt(line, width);
      const context = `at ${width}px: ${JSON.stringify(geometry)}`;
      expect(geometry.width, context).toBeCloseTo(width, 0);
      if (geometry.project.cut) {
        expect(geometry.workspaceFolder.width, context).toBeLessThan(1);
        expect(geometry.sessionFolder.width, context).toBeLessThan(1);
        seen.projectCut = true;
      }
      if (geometry.sessionFolder.cut && geometry.sessionFolder.width >= 1) {
        expect(geometry.workspaceFolder.width, context).toBeLessThan(1);
        seen.sessionCut = true;
      }
      if (geometry.workspaceFolder.cut && geometry.workspaceFolder.width >= 1) {
        expect(geometry.project.cut, context).toBe(false);
        seen.workspaceCut = true;
      }
    }
    // The widths walk through every stage, so each rule above was exercised.
    expect(seen).toEqual({ workspaceCut: true, sessionCut: true, projectCut: true });
  } finally {
    if (storybook) await stopStorybook(storybook);
  }
});
