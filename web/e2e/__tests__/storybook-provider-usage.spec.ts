// Suite: Usage browser contracts (Web Storybook dev server)
// Invariant: Usage fits its popover and its window from 320 px to 2560 px in each language and
// theme, and keeps a capture of each for the review; the menu bar item keeps its mark, percent and
// warning at 390 px and 320 px. With a provider proxy the same holds for its accounts beside direct
// sign-ins, for a proxy that does not answer, and for accounts that are not visible.
// Boundary IN: Web Storybook dev server, preview iframe, MSW, and real Chromium layout.
// Boundary OUT: readings and accounts from the daemon, owned by `provider-usage.spec.ts`.
import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";

import { waitForStoryModule, type StorybookServer } from "../fixtures/storybook-server";
import {
  measureMenubar,
  openStoryStage,
  serveWebStorybook,
  STORY_VIEWS,
  type StoryView,
} from "../fixtures/storybook-stage";

const STORYBOOK_PORT = 6108;

const USAGE_STORY_MODULE_PATH =
  "/src/systems/provider-usage/components/stories/provider-usage-panel.stories.tsx";
const USAGE_STORY = (name: string) =>
  `systems-provider-usage-components-providerusagepanel--${name}`;
const USAGE_MENUBAR = (name: string) => `systems-os-components-osmenubar--usage-tray-${name}`;
const USAGE_COPY = {
  en: {
    weekly: "Weekly",
    showWindows: "Show reset windows",
    windows: "Reset windows",
    tray: /^Usage, Codex, Weekly 4% left, resets in 2d [34]h$/,
    trayAccounts: /^Usage, 3 of 6 accounts available, Codex, None available/,
    trayOffline: "Usage, proxy offline, 3 of 6 accounts available",
    trayChecking: "Usage, checking the proxy, 3 of 6 accounts available",
    trayHidden: "Usage, accounts are not visible",
    offline: "The proxy does not answer",
    checking: "Checking the proxy",
    hidden: "Accounts are not visible",
    testNow: /^Test now, /,
    testFailed: "The test failed. The account stays at its limit.",
    testPassed: "The test passed. Sessions can use this account again.",
  },
  "pt-BR": {
    weekly: "Semanal",
    showWindows: "Mostrar janelas de redefinição",
    windows: "Janelas de redefinição",
    tray: /^Uso, Codex, Semanal 4% restantes, redefine em 2\sd [34]\sh$/,
    trayAccounts: /^Uso, 3 de 6 contas disponíveis, Codex, Nenhuma disponível/,
    trayOffline: "Uso, proxy offline, 3 de 6 contas disponíveis",
    trayChecking: "Uso, verificando o proxy, 3 de 6 contas disponíveis",
    trayHidden: "Uso, as contas não estão visíveis",
    offline: "O proxy não responde",
    checking: "Verificando o proxy",
    hidden: "As contas não estão visíveis",
    testNow: /^Testar agora, /,
    testFailed: "O teste falhou. A conta continua no limite.",
    testPassed: "O teste passou. As sessões podem usar esta conta de novo.",
  },
} as const;
const POPOVER_WIDTHS = [1440, 320] as const;

test.setTimeout(180_000);

/** Shows the part that a capture is about, also where the panel scrolls. */
async function expectShown(part: Locator) {
  await expect(part).toBeVisible();
  await part.scrollIntoViewIfNeeded();
}

/** The Usage stories in one language and theme, with the checks and captures they share. */
async function openUsageStage(
  page: Page,
  testInfo: TestInfo,
  server: StorybookServer,
  view: StoryView
) {
  const panel = page.locator('[data-slot="provider-usage-panel"]');
  await page.setViewportSize({ width: 1440, height: 900 });
  const stage = await openStoryStage(page, testInfo, server, { surface: "provider-usage", view });
  await waitForStoryModule(server, USAGE_STORY_MODULE_PATH, "UsageAppWindow");
  return {
    ...stage,
    copy: USAGE_COPY[view.locale],
    panel,
    /**
     * At each width, `check` holds, the panel stays in the viewport, and its content stays in the
     * panel.
     */
    captureFit: async (
      widths: readonly number[],
      name: string,
      check: (width: number) => Promise<void>
    ) => {
      for (const width of widths) {
        await stage.resize(width, 900);
        await check(width);
        await expect
          .poll(() =>
            panel.evaluate(node => {
              const { left, right } = node.getBoundingClientRect();
              return left >= -1 && right <= window.innerWidth + 1
                ? node.scrollWidth - node.clientWidth <= 1
                : false;
            })
          )
          .toBe(true);
        expect(page.viewportSize()?.width).toBe(width);
        await stage.capture(`${name}-${width}`);
      }
    },
  };
}

test.describe("Usage", () => {
  const storybook = serveWebStorybook(STORYBOOK_PORT, {
    story: USAGE_STORY("default"),
    ready: '[data-slot="provider-usage-panel"]',
  });

  for (const view of STORY_VIEWS) {
    test(`fits its popover and its window in ${view.locale}, ${view.theme}`, async ({
      page,
    }, testInfo) => {
      const { copy, panel, openStory, resize, capture, captureFit } = await openUsageStage(
        page,
        testInfo,
        storybook(),
        view
      );
      const claude = panel.locator('[data-provider="claude"]').getByRole("button").first();
      const detail = panel.locator('[data-slot="provider-usage-detail"]').first();
      const windows = panel.getByRole("list", { name: copy.windows, exact: true });

      await openStory(USAGE_STORY("default"));
      await captureFit(POPOVER_WIDTHS, "popover", async () => {
        await expect(claude).toBeVisible();
        await expect(panel.getByText(copy.weekly, { exact: true }).first()).toBeVisible();
      });
      await claude.click();
      await captureFit(POPOVER_WIDTHS, "popover-open-row", () => expectShown(detail));
      await panel.getByRole("button", { name: copy.showWindows, exact: true }).click();
      await captureFit(POPOVER_WIDTHS, "popover-reset-windows", () => expectShown(windows));

      await openStory(USAGE_STORY("usage-app-window"));
      await captureFit([390, 1440, 2560], "window", async width => {
        await expect(claude).toBeVisible();
        // Sign-ins and reset windows are side by side only with the room for both.
        await expect(windows).toBeVisible({ visible: width > 390 });
      });

      await resize(1440, 900);
      for (const [story, state] of [
        ["needs-consent", "ready"],
        ["error-row", "ready"],
        ["turned-off", "off"],
        ["no-providers", "no-providers"],
        ["load-failed", "failed"],
      ] as const) {
        await openStory(USAGE_STORY(story));
        await expect(panel).toHaveAttribute("data-state", state);
        await capture(story);
      }

      await openStory(USAGE_MENUBAR("ending"));
      const control = page.locator('[data-slot="os-menubar-usage"]').getByRole("button");
      await expect(control).toContainText("4%");
      await expect(control).toHaveAccessibleName(copy.tray);
      await capture("menu-bar");
      // The mark, the percent and the warning all stay in the narrowest bar.
      for (const width of [390, 320]) {
        await resize(width, 844);
        for (const part of [
          control.locator('[data-slot="kind-icon"]'),
          control.getByText("4%", { exact: true }),
          control.locator('[data-slot="provider-usage-tray-warning"]'),
        ]) {
          await expect(part).toBeVisible();
          await expect(part).toBeInViewport({ ratio: 1 });
        }
        await expect(control).toHaveAccessibleName(copy.tray);
        await page.evaluate(() => document.fonts.ready);
        await expect
          .poll(async () => (await measureMenubar(page)).activeIndicatorVisible)
          .toBe(true);
        const metrics = await measureMenubar(page);
        expect(metrics.docScrollWidth).toBeLessThanOrEqual(width);
        expect(metrics.rowScrollWidth).toBeLessThanOrEqual(metrics.rowClientWidth + 1);
        expect(metrics.commandRight).toBeLessThanOrEqual(width);
        await capture(`menu-bar-${width}`);
      }
    });

    test(`fits the accounts of a provider proxy in ${view.locale}, ${view.theme}`, async ({
      page,
    }, testInfo) => {
      const { copy, panel, openStory, resize, capture, captureFit } = await openUsageStage(
        page,
        testInfo,
        storybook(),
        view
      );
      const account = panel.locator('[data-row="acc_mira"]').getByRole("button").first();
      const detail = panel.locator('[data-slot="provider-usage-detail"]').first();
      const windows = panel.getByRole("list", { name: copy.windows, exact: true });
      const text = (value: string) => panel.getByText(value, { exact: true });

      await openStory(USAGE_STORY("mixed-sign-ins"));
      await captureFit(POPOVER_WIDTHS, "proxy-popover", () => expect(account).toBeVisible());
      await account.click();
      await captureFit(POPOVER_WIDTHS, "proxy-popover-open-account", () => expectShown(detail));
      await panel.getByRole("button", { name: copy.showWindows, exact: true }).click();
      await captureFit(POPOVER_WIDTHS, "proxy-popover-reset-windows", () => expectShown(windows));

      // The first test of this story fails, and the next one passes.
      await openStory(USAGE_STORY("account-test"));
      const testNow = panel.getByRole("button", { name: copy.testNow });
      await captureFit(POPOVER_WIDTHS, "proxy-popover-test-ready", () => expectShown(testNow));
      await testNow.click();
      await captureFit(POPOVER_WIDTHS, "proxy-popover-test-failed", () =>
        expectShown(text(copy.testFailed))
      );
      await testNow.click();
      await captureFit(POPOVER_WIDTHS, "proxy-popover-test-passed", () =>
        expectShown(text(copy.testPassed))
      );

      await openStory(USAGE_STORY("proxy-offline"));
      await captureFit(POPOVER_WIDTHS, "proxy-popover-offline", async () => {
        await expect(text(copy.offline)).toBeVisible();
        await expect(account).toBeVisible();
      });

      await openStory(USAGE_STORY("proxy-checking"));
      await captureFit(POPOVER_WIDTHS, "proxy-popover-checking", async () => {
        await expect(text(copy.checking)).toBeVisible();
        await expect(text(copy.offline)).toHaveCount(0);
        await expect(account).toBeVisible();
      });

      await openStory(USAGE_STORY("accounts-not-visible"));
      await captureFit(POPOVER_WIDTHS, "proxy-popover-not-visible", () =>
        expect(text(copy.hidden)).toBeVisible()
      );

      await openStory(USAGE_STORY("usage-app-window-mixed"));
      await captureFit([390, 1440], "proxy-window", async width => {
        await expect(account).toBeVisible();
        await expect(windows).toBeVisible({ visible: width > 390 });
      });

      await openStory(USAGE_STORY("usage-app-window-proxy-offline"));
      await captureFit([390, 1440], "proxy-window-offline", () =>
        expect(text(copy.offline)).toBeVisible()
      );

      await openStory(USAGE_STORY("usage-app-window-accounts-not-visible"));
      await captureFit([390, 1440], "proxy-window-not-visible", () =>
        expect(text(copy.hidden)).toBeVisible()
      );

      const control = page.locator('[data-slot="os-menubar-usage"]').getByRole("button");
      await openStory(USAGE_MENUBAR("accounts"));
      for (const width of [1440, 390, 320]) {
        await resize(width, 844);
        await expect(control).toHaveAccessibleName(copy.trayAccounts);
        for (const part of [
          control.getByText("3/6", { exact: true }),
          control.locator('[data-slot="provider-usage-tray-warning"]'),
        ]) {
          await expect(part).toBeVisible();
          await expect(part).toBeInViewport({ ratio: 1 });
        }
        const metrics = await measureMenubar(page);
        expect(metrics.docScrollWidth).toBeLessThanOrEqual(width);
        expect(metrics.commandRight).toBeLessThanOrEqual(width);
        await capture(`proxy-menu-bar-${width}`);
      }
      await resize(1440, 900);
      await openStory(USAGE_MENUBAR("proxy-offline"));
      await expect(control).toHaveAccessibleName(copy.trayOffline);
      await capture("proxy-menu-bar-offline");
      await openStory(USAGE_MENUBAR("proxy-checking"));
      await expect(control).toHaveAccessibleName(copy.trayChecking);
      await expect(control.locator('[data-slot="provider-usage-tray-warning"]')).toHaveCount(0);
      await capture("proxy-menu-bar-checking");
      await openStory(USAGE_MENUBAR("accounts-not-visible"));
      await expect(control).toHaveAccessibleName(copy.trayHidden);
      await capture("proxy-menu-bar-not-visible");
    });
  }
});
