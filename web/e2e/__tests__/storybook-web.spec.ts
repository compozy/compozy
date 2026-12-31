// Suite: Web Storybook browser contracts (shared Storybook dev server)
// Invariant: all pure-Storybook web browser suites share one Storybook dev server while preserving
// fresh per-test Playwright page/context isolation:
//   - preview MSW worker guards local APIs and route stories honor cold deep links without
//     publishing cross-component state during render;
//   - pinned row location lines truncate project folder, then session folder, then project (#2136);
//   - OS menubar fits 390 px / 320 px viewports without compressing indicators or clipping controls (#2214);
//   - Marketplace displays the warning for an input available only in the daemon;
//   - worktree removal requires consent to the risk of concurrent writes in each language and theme.
//   - Settings shows the managed provider adapter and its automatic update switch in each language
//     and theme, and keeps a capture of each for the review;
//   - the Provider proxy group states each condition of the proxy, warns about cleartext in its form,
//     and fits 320 px and 2560 px with the routed cards, their detail and the session account row in
//     each language and theme, with a capture of each for the review;
//   - Usage fits its popover and its window from 320 px to 2560 px in each language and theme, and
//     keeps a capture of each for the review; the menu bar item keeps its mark, percent and warning
//     at 390 px and 320 px. With a provider proxy the same holds for its accounts beside direct
//     sign-ins, for a proxy that does not answer, and for accounts that are not visible.
// Boundary IN: Web Storybook dev server, preview iframe, Service Worker/MSW, and real Chromium layout.
// Boundary OUT: daemon/API behavior and app shell routes, owned by daemon-backed E2E and unit suites.
import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";

import {
  spawnStorybook,
  stopStorybook,
  storyURL,
  waitForStorybook,
  waitForStoryModule,
  type StorybookServer,
} from "../fixtures/storybook-server";

const STORYBOOK_PORT = 6106;

const BOOTSTRAP_STORY_MODULE_PATH =
  "/src/systems/design-system/components/stories/design-system-showcase.stories.tsx";

const PINNED_STORY_MODULE_PATH =
  "/src/systems/session/components/stories/session-sidebar-pinned.stories.tsx";
const PINNED_STORY_ID = "systems-session-components-sessionsidebar-pinned--pinned-location";

const MENUBAR_POPULATED_STORY = "systems-os-components-osmenubar--populated";
const MENUBAR_LONG_NAMES_STORY = "systems-os-components-osmenubar--narrow-long-names";
const ADAPTER_STORY_MODULE_PATH =
  "/src/systems/settings/components/stories/provider-detail-dialog.stories.tsx";
const ADAPTER_STORY = "systems-settings-components-providerdetaildialog--inspect-managed-adapter";
const PROVIDERS_PAGE_STORY = "systems-settings-routes-settingsproviders--default";
const ADAPTER_VIEWS = [
  {
    locale: "en",
    theme: "dark",
    state: "Update available",
    actions: ["Update to 1.3.0", "Check for updates", "Roll back to 1.1.0"],
    autoUpdate: "Update adapters automatically",
  },
  {
    locale: "en",
    theme: "light",
    state: "Update available",
    actions: ["Update to 1.3.0", "Check for updates", "Roll back to 1.1.0"],
    autoUpdate: "Update adapters automatically",
  },
  {
    locale: "pt-BR",
    theme: "dark",
    state: "Atualização disponível",
    actions: ["Atualizar para 1.3.0", "Verificar atualizações", "Reverter para 1.1.0"],
    autoUpdate: "Atualizar adaptadores automaticamente",
  },
  {
    locale: "pt-BR",
    theme: "light",
    state: "Atualização disponível",
    actions: ["Atualizar para 1.3.0", "Verificar atualizações", "Reverter para 1.1.0"],
    autoUpdate: "Atualizar adaptadores automaticamente",
  },
] as const;
const USAGE_STORY_MODULE_PATH =
  "/src/systems/provider-usage/components/stories/provider-usage-panel.stories.tsx";
const USAGE_STORY = (name: string) =>
  `systems-provider-usage-components-providerusagepanel--${name}`;
const USAGE_MENUBAR = (name: string) => `systems-os-components-osmenubar--usage-tray-${name}`;
const USAGE_MENUBAR_STORY = USAGE_MENUBAR("ending");
const USAGE_COPY = {
  en: {
    weekly: "Weekly",
    showWindows: "Show reset windows",
    windows: "Reset windows",
    tray: "Usage, Codex, Weekly 4% left",
    trayAccounts: /^Usage, 3 of 6 accounts available, Codex, None available/,
    trayOffline: "Usage, proxy offline, 3 of 6 accounts available",
    trayChecking: "Usage, checking the proxy, 3 of 6 accounts available",
    trayHidden: "Usage, accounts are not visible",
    offline: "The proxy does not answer",
    checking: "Checking the proxy",
    hidden: "Accounts are not visible",
  },
  "pt-BR": {
    weekly: "Semanal",
    showWindows: "Mostrar janelas de redefinição",
    windows: "Janelas de redefinição",
    tray: "Uso, Codex, Semanal 4% restantes",
    trayAccounts: /^Uso, 3 de 6 contas disponíveis, Codex, Nenhuma disponível/,
    trayOffline: "Uso, proxy offline, 3 de 6 contas disponíveis",
    trayChecking: "Uso, verificando o proxy, 3 de 6 contas disponíveis",
    trayHidden: "Uso, as contas não estão visíveis",
    offline: "O proxy não responde",
    checking: "Verificando o proxy",
    hidden: "As contas não estão visíveis",
  },
} as const;
const USAGE_VIEWS = (["en", "pt-BR"] as const).flatMap(locale =>
  (["dark", "light"] as const).map(theme => ({ locale, theme }))
);
const PROXY_STORY_MODULE_PATH =
  "/src/systems/settings/components/stories/provider-proxy-group.stories.tsx";
const PROXY_STORY = (name: string) => `systems-settings-components-providerproxygroup--${name}`;
const PROXY_PAGE_STORY = "systems-settings-routes-settingsproviders--provider-proxy-connected";
const SESSION_ACCOUNT_STORY = "systems-session-components-sessioninspector--provider-proxy-account";
const PROXY_COPY = {
  en: {
    states: {
      connected: "Connected",
      "direct-providers": "Connected",
      "turned-off": "Off",
      checking: "Checking…",
      unreachable: "Not reachable",
      "client-key-refused": "Client key refused",
      "management-key-refused": "Management key refused",
      "update-required": "Update required",
      "no-management-key": "Connected",
      "private-address": "Connected",
      "read-only": "Connected",
    },
    cleartext: "This connection is not encrypted",
    exceptions: "Use the direct sign-in",
    disconnect: "Disconnect the provider proxy?",
    route: "Through the provider proxy · 3 of 5 accounts",
    account: "Through the provider proxy",
  },
  "pt-BR": {
    states: {
      connected: "Conectado",
      "direct-providers": "Conectado",
      "turned-off": "Desligado",
      checking: "Verificando…",
      unreachable: "Sem resposta",
      "client-key-refused": "Chave do cliente recusada",
      "management-key-refused": "Chave de gerenciamento recusada",
      "update-required": "Atualização necessária",
      "no-management-key": "Conectado",
      "private-address": "Conectado",
      "read-only": "Conectado",
    },
    cleartext: "Esta conexão não é criptografada",
    exceptions: "Usar o login direto",
    disconnect: "Desconectar o proxy dos provedores?",
    route: "Pelo proxy dos provedores · 3 de 5 contas",
    account: "Pelo proxy dos provedores",
  },
} as const;
const LONG_PROJECT = "customer-support-workflows-platform";
const LONG_WORKTREE = "feature/customer-support-workflows";

test.setTimeout(180_000);

interface SegmentBox {
  width: number;
  cut: boolean;
}

type LineGeometry = Record<"workspaceFolder" | "project" | "sessionFolder", SegmentBox> & {
  width: number;
};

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

function requireStorybook(server: StorybookServer | null): StorybookServer {
  if (!server) throw new Error("Web Storybook server did not start in beforeAll.");
  return server;
}

/** The Usage stories in one language and theme, with the checks and captures they share. */
async function openUsageStage(
  page: Page,
  testInfo: TestInfo,
  server: StorybookServer,
  { locale, theme }: (typeof USAGE_VIEWS)[number]
) {
  const panel = page.locator('[data-slot="provider-usage-panel"]');
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.addInitScript(value => {
    window.localStorage.setItem("compozy.locale", value);
  }, locale);
  await waitForStoryModule(server, USAGE_STORY_MODULE_PATH, "UsageAppWindow");
  return {
    copy: USAGE_COPY[locale],
    panel,
    openStory: async (id: string) => {
      await page.goto(`${storyURL(server.baseURL, id)}&globals=theme:${theme}`, {
        waitUntil: "domcontentloaded",
      });
    },
    capture: async (view: string) => {
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await page.evaluate(() => document.fonts.ready);
      // CI uploads every `language-*.png` of this lane.
      await page.screenshot({
        animations: "disabled",
        path: testInfo.outputPath(`language-provider-usage-${view}-${locale}-${theme}.png`),
      });
    },
    /** The panel stays in the viewport, and its content stays in the panel. */
    expectFits: async (width: number) => {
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
    },
  };
}

/** Narrows the line to `width` px and reads each segment's width and whether its text is cut. */
async function measurePinnedLineAt(line: Locator, width: number): Promise<LineGeometry> {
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

async function measureMenubar(page: Page): Promise<BarMetrics> {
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

test.describe("Web Storybook", () => {
  let storybook: StorybookServer | null = null;

  test.beforeAll(async () => {
    storybook = spawnStorybook(STORYBOOK_PORT);
    await waitForStorybook(storybook);
  });

  test.afterAll(async () => {
    if (!storybook) return;
    const server = storybook;
    storybook = null;
    await stopStorybook(server);
  });

  test.describe("Web Storybook browser bootstrap", () => {
    test("registers the MSW worker, guards local APIs, and renders route-story deep links", async ({
      page,
    }) => {
      const server = requireStorybook(storybook);
      const browserConsole: string[] = [];

      try {
        await waitForStoryModule(server, BOOTSTRAP_STORY_MODULE_PATH, "DesignSystemShowcase");

        page.on("console", message => {
          browserConsole.push(message.text());
        });

        await page.goto(
          storyURL(
            server.baseURL,
            "systems-design-system-components-designsystemshowcase--default"
          ),
          { waitUntil: "domcontentloaded" }
        );
        await expect(page.getByTestId("design-system-showcase")).toBeVisible();
        await expect(page.getByText("CompozyOS design system")).toBeVisible();

        await expect
          .poll(() => browserConsole.find(entry => entry.includes("[MSW]")), {
            timeout: 15_000,
          })
          .toBeTruthy();

        const unknownRequest = await page.evaluate(async () => {
          try {
            const response = await fetch("/api/storybook-unhandled-request");
            return {
              ok: response.ok,
              rejected: false,
              status: response.status,
            };
          } catch (error) {
            return {
              message: error instanceof Error ? error.message : String(error),
              rejected: true,
            };
          }
        });

        expect(unknownRequest).toMatchObject({
          message: expect.stringMatching(/fetch|network/i),
          rejected: true,
        });
        expect(
          browserConsole.some(entry => entry.includes("without a matching request handler"))
        ).toBe(true);

        await page.goto(storyURL(server.baseURL, "systems-loops-routes-loopruns--run-detail"), {
          waitUntil: "domcontentloaded",
        });
        const loopsWindow = page.getByRole("region", { name: "Loops window" });
        await expect(loopsWindow).toBeVisible();
        await expect(loopsWindow).toHaveAttribute("data-shown", "");
        const catalogFrame = await page.evaluate(
          () =>
            new Promise<string>((resolve, reject) => {
              const url = new URL(
                "/api/sessions/catalog-stream?all_workspaces=true&profile=default",
                location.href
              );
              url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
              const socket = new WebSocket(url);
              socket.onmessage = event => {
                socket.close();
                resolve(String(event.data));
              };
              socket.onerror = () => {
                socket.close();
                reject(new Error("Storybook session catalog stream failed"));
              };
            })
        );
        expect(catalogFrame).toContain("event: session_catalog_changed");
        expect(catalogFrame).toContain("data: ");

        await expect(page.getByTestId("loop-run-status-pill")).toBeVisible();
        expect(browserConsole.filter(entry => entry.includes("Cannot update a component"))).toEqual(
          []
        );
      } finally {
        await test.info().attach("browser-console", {
          body: browserConsole.join("\n"),
          contentType: "text/plain",
        });
      }
    });
  });

  test.describe("Pinned row location line geometry (#2136)", () => {
    test("a pinned row's location line cuts the project folder, then the session folder, then the project", async ({
      page,
    }) => {
      const server = requireStorybook(storybook);
      await waitForStoryModule(server, PINNED_STORY_MODULE_PATH, "PinnedLocation");

      await page.goto(storyURL(server.baseURL, PINNED_STORY_ID), { waitUntil: "domcontentloaded" });
      const line = page.getByTestId("session-row-location-pin-deep");
      // The folder names arrive from the story's folder reads.
      await expect(line.locator("[data-segment]")).toHaveCount(3, { timeout: 30_000 });

      const seen = { workspaceCut: false, sessionCut: false, projectCut: false };
      for (const width of [640, 560, 480, 420, 360, 300, 240, 200, 160, 120, 90, 60, 40]) {
        const geometry = await measurePinnedLineAt(line, width);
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
    });
  });

  test.describe("OS menubar narrow fit", () => {
    test("fits the default bar at 390 px without squeezing the indicator strip", async ({
      page,
    }) => {
      const server = requireStorybook(storybook);
      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(storyURL(server.baseURL, MENUBAR_POPULATED_STORY), {
        waitUntil: "domcontentloaded",
      });
      await page.waitForSelector('[data-slot="os-menubar"]');
      await page.evaluate(() => document.fonts.ready);

      await expect
        .poll(async () => (await measureMenubar(page)).indicatorsClientWidth, { timeout: 15_000 })
        .toBeGreaterThan(0);

      const metrics = await measureMenubar(page);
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
      const server = requireStorybook(storybook);
      for (const width of [390, 320]) {
        await page.setViewportSize({ width, height: 844 });
        await page.goto(storyURL(server.baseURL, MENUBAR_LONG_NAMES_STORY), {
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
          .poll(async () => (await measureMenubar(page)).activeIndicatorVisible, {
            timeout: 15_000,
          })
          .toBe(true);

        const metrics = await measureMenubar(page);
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

  test.describe("Populated submodules", () => {
    for (const { locale, theme } of ADAPTER_VIEWS) {
      test(`requires consent before forced removal in ${locale}, ${theme}`, async ({
        page,
      }, testInfo) => {
        const server = requireStorybook(storybook);
        await page.addInitScript(value => {
          window.localStorage.setItem("compozy.locale", value);
        }, locale);
        await waitForStoryModule(
          server,
          "/src/systems/workspace/components/stories/worktree-dialogs.stories.tsx",
          "RemoveSubmodules"
        );
        const id = "systems-workspace-components-worktreelifecycledialogs--remove-submodules";
        await page.goto(`${storyURL(server.baseURL, id)}&globals=theme:${theme}`, {
          waitUntil: "domcontentloaded",
        });
        const dialog = page.getByTestId("worktree-remove-dialog");
        const consent = dialog.getByRole("checkbox", {
          name:
            locale === "pt-BR"
              ? "Parei as gravações e aceito esse risco."
              : "I stopped all writes and accept this risk.",
        });
        const submit = dialog.getByRole("button", {
          name: locale === "pt-BR" ? "Forçar remoção" : "Force remove",
          exact: true,
        });
        await expect(consent).toBeVisible();
        await expect(consent).not.toBeChecked();
        await expect(submit).toBeDisabled();
        await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
        await page.evaluate(() => document.fonts.ready);
        for (const width of [320, 2560]) {
          await page.setViewportSize({ width, height: 900 });
          await expect(consent).toBeInViewport({ ratio: 1 });
          await expect(submit).toBeInViewport({ ratio: 1 });
          await page.screenshot({
            animations: "disabled",
            path: testInfo.outputPath(
              `language-worktree-submodules-${width}-${locale}-${theme}.png`
            ),
          });
        }
        await consent.click();
        await expect(submit).toBeEnabled();
        await consent.click();
        await expect(submit).toBeDisabled();
      });
    }
  });

  test.describe("Marketplace extension setup", () => {
    for (const locale of ["en", "pt-BR"]) {
      test(`shows the daemon-only input warning in ${locale}`, async ({ page }, testInfo) => {
        const server = requireStorybook(storybook);
        await waitForStoryModule(
          server,
          "/src/systems/marketplace/routes/marketplace-detail.stories.tsx",
          "DetailDaemonEnvironment"
        );
        await page.addInitScript(value => localStorage.setItem("compozy.locale", value), locale);
        const url = storyURL(
          server.baseURL,
          "systems-marketplace-routes-marketplacedetail--detail-daemon-environment"
        );
        const section = page.getByTestId("marketplace-extension-environment");
        for (const theme of ["dark", "light"]) {
          await page.goto(`${url}&globals=theme:${theme}`, { waitUntil: "domcontentloaded" });
          await expect(section.getByRole("button")).toHaveAttribute("aria-expanded", "true");
          await expect(section).toContainText("REGION");
          await expect(section).toContainText(
            locale === "en"
              ? "the extension process does not receive it"
              : "O processo da extensão não recebe esse valor."
          );
          await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
          await page.evaluate(() => document.fonts.ready);
          for (const width of [320, 2560]) {
            await page.setViewportSize({ width, height: width === 320 ? 800 : 1440 });
            await section.scrollIntoViewIfNeeded();
            await expect(section).toBeInViewport();
            await page.screenshot({
              animations: "disabled",
              path: testInfo.outputPath(
                `language-marketplace-setup-${locale}-${theme}-${width}.png`
              ),
            });
          }
        }
      });
    }
  });

  test.describe("Managed provider adapters", () => {
    for (const { locale, theme, state, actions, autoUpdate } of ADAPTER_VIEWS) {
      test(`shows the adapter and its automatic updates in ${locale}, ${theme}`, async ({
        page,
      }, testInfo) => {
        const server = requireStorybook(storybook);
        const openStory = async (id: string) => {
          await page.goto(`${storyURL(server.baseURL, id)}&globals=theme:${theme}`, {
            waitUntil: "domcontentloaded",
          });
        };
        const capture = async (view: string) => {
          await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
          await page.evaluate(() => document.fonts.ready);
          // CI uploads every `language-*.png` of this lane.
          await page.screenshot({
            animations: "disabled",
            path: testInfo.outputPath(`language-provider-adapters-${view}-${locale}-${theme}.png`),
          });
        };
        await page.setViewportSize({ width: 1440, height: 900 });
        await page.addInitScript(value => {
          window.localStorage.setItem("compozy.locale", value);
        }, locale);
        await waitForStoryModule(server, ADAPTER_STORY_MODULE_PATH, "InspectManagedAdapter");

        await openStory(ADAPTER_STORY);
        const hint = page
          .getByTestId("provider-detail-summary")
          .getByText(
            locale === "pt-BR"
              ? "A CLI do provedor gerencia o login. Verifique o login para ver o status atual."
              : "The provider manages sign-in through its CLI. Check sign-in for the current status.",
            { exact: true }
          );
        await expect(hint).toBeVisible();
        const adapter = page.getByTestId("provider-detail-adapter");
        await expect(adapter.getByTestId("provider-detail-adapter-state")).toHaveText(state);
        await expect(adapter.getByText("1.2.0", { exact: true })).toBeVisible();
        await expect(adapter.getByText("1.3.0", { exact: true })).toBeVisible();
        for (const name of actions) {
          const action = adapter.getByRole("button", { name, exact: true });
          await action.scrollIntoViewIfNeeded();
          await expect(action).toBeInViewport({ ratio: 1 });
          await expect(action).toBeEnabled();
        }
        await capture("update-available");
        const packageName = adapter.getByText("@agentclientprotocol/claude-agent-acp", {
          exact: true,
        });
        for (const width of [320, 2560]) {
          await page.setViewportSize({ width, height: 900 });
          await hint.scrollIntoViewIfNeeded();
          await expect(hint).toBeInViewport({ ratio: 1 });
          await expect(packageName).toBeInViewport({ ratio: 1 });
          expect(await packageName.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(
            true
          );
          await capture(`sign-in-${width}`);
        }
        await page.setViewportSize({ width: 1440, height: 900 });

        await openStory(PROVIDERS_PAGE_STORY);
        const automatic = page.getByRole("switch", { name: autoUpdate, exact: true });
        await expect(automatic).toBeChecked();
        await expect(automatic).toBeEnabled();
        await automatic.scrollIntoViewIfNeeded();
        await expect(automatic).toBeInViewport({ ratio: 1 });
        await capture("automatic-updates");
      });
    }
  });

  test.describe("Provider proxy settings", () => {
    const views = USAGE_VIEWS.flatMap(view => [320, 2560].map(width => ({ ...view, width })));
    for (const { locale, theme, width } of views) {
      test(`states the proxy and its routes in ${locale}, ${theme}, ${width} px`, async ({
        page,
      }, testInfo) => {
        const server = requireStorybook(storybook);
        const copy = PROXY_COPY[locale];
        const part = (name: string) => page.getByTestId(`settings-provider-proxy-${name}`);
        await page.addInitScript(value => {
          window.localStorage.setItem("compozy.locale", value);
        }, locale);
        await waitForStoryModule(server, PROXY_STORY_MODULE_PATH, "ProviderProxyGroup");
        const openStory = async (id: string) => {
          await page.goto(`${storyURL(server.baseURL, id)}&globals=theme:${theme}`, {
            waitUntil: "domcontentloaded",
          });
        };
        /** The surface stays in the viewport, and its content stays in the surface. */
        const captureFit = async (surface: Locator, view: string) => {
          await surface.scrollIntoViewIfNeeded();
          await expect
            .poll(() =>
              surface.evaluate(node => {
                const { left, right } = node.getBoundingClientRect();
                return (
                  left >= -1 &&
                  right <= window.innerWidth + 1 &&
                  node.scrollWidth - node.clientWidth <= 1
                );
              })
            )
            .toBe(true);
          await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
          await page.evaluate(() => document.fonts.ready);
          // CI uploads every `language-*.png` of this lane.
          await page.screenshot({
            animations: "disabled",
            path: testInfo.outputPath(
              `language-provider-proxy-${view}-${width}-${locale}-${theme}.png`
            ),
          });
        };
        const group = page.getByTestId("settings-provider-proxy");
        const editor = part("editor");

        await page.setViewportSize({ width, height: 1200 });
        for (const [story, state] of Object.entries(copy.states)) {
          await openStory(PROXY_STORY(story));
          await expect(part("state")).toHaveText(state);
          await captureFit(group, story);
        }

        await openStory(PROXY_STORY("not-connected"));
        await expect(part("connect")).toBeVisible();
        await captureFit(group, "not-connected");
        await part("connect").click();
        await page.locator("#settings-provider-proxy-address").fill("http://192.168.1.20:8317");
        await expect(editor.getByText(copy.cleartext, { exact: true })).toBeVisible();
        await captureFit(editor, "connect-form");

        await openStory(PROXY_STORY("connected"));
        await part("edit").click();
        await expect(editor.getByText(copy.exceptions, { exact: true })).toBeVisible();
        await captureFit(editor, "edit-form");
        await openStory(PROXY_STORY("connected"));
        await part("disconnect").click();
        await expect(page.getByText(copy.disconnect, { exact: true })).toBeVisible();
        await captureFit(part("disconnect-dialog"), "disconnect");

        await openStory(PROXY_PAGE_STORY);
        const card = page.getByTestId("settings-page-providers-card-claude");
        await expect(card).toContainText(copy.route);
        await captureFit(card, "provider-cards");
        await card.click();
        const detail = page.getByTestId("provider-detail-summary");
        await expect(detail).toContainText(copy.route);
        await captureFit(detail, "provider-detail");

        await openStory(SESSION_ACCOUNT_STORY);
        const account = page.getByTestId("ledger-account").last();
        await account.scrollIntoViewIfNeeded();
        await expect(account).toContainText(copy.account);
        await captureFit(account, "session-account");
      });
    }
  });

  test.describe("Usage", () => {
    for (const { locale, theme } of USAGE_VIEWS) {
      test(`fits its popover and its window in ${locale}, ${theme}`, async ({ page }, testInfo) => {
        const { copy, panel, openStory, capture, expectFits } = await openUsageStage(
          page,
          testInfo,
          requireStorybook(storybook),
          { locale, theme }
        );
        const claude = panel.locator('[data-provider="claude"]').getByRole("button").first();
        const windows = panel.getByRole("list", { name: copy.windows, exact: true });

        for (const width of [320, 1440]) {
          await page.setViewportSize({ width, height: 900 });
          await openStory(USAGE_STORY("default"));
          await expect(claude).toBeVisible();
          await expect(panel.getByText(copy.weekly, { exact: true }).first()).toBeVisible();
          await expectFits(width);
          await capture(`popover-${width}`);
          await claude.click();
          await expect(panel.locator('[data-slot="provider-usage-detail"]').first()).toBeVisible();
          await expectFits(width);
          await capture(`popover-open-row-${width}`);
          await panel.getByRole("button", { name: copy.showWindows, exact: true }).click();
          await expect(windows).toBeVisible();
          await expectFits(width);
          await capture(`popover-reset-windows-${width}`);
        }

        await openStory(USAGE_STORY("usage-app-window"));
        for (const width of [390, 1440, 2560]) {
          await page.setViewportSize({ width, height: 900 });
          await expect(claude).toBeVisible();
          // Sign-ins and reset windows are side by side only with the room for both.
          await expect(windows).toBeVisible({ visible: width > 390 });
          await expectFits(width);
          await capture(`window-${width}`);
        }

        await page.setViewportSize({ width: 1440, height: 900 });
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

        await openStory(USAGE_MENUBAR_STORY);
        const control = page.locator('[data-slot="os-menubar-usage"]').getByRole("button");
        await expect(control).toContainText("4%");
        await expect(control).toHaveAccessibleName(copy.tray);
        await capture("menu-bar");
        // The mark, the percent and the warning all stay in the narrowest bar.
        for (const width of [390, 320]) {
          await page.setViewportSize({ width, height: 844 });
          await openStory(USAGE_MENUBAR_STORY);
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

      test(`fits the accounts of a provider proxy in ${locale}, ${theme}`, async ({
        page,
      }, testInfo) => {
        const { copy, panel, openStory, capture, expectFits } = await openUsageStage(
          page,
          testInfo,
          requireStorybook(storybook),
          { locale, theme }
        );
        const account = panel.locator('[data-row="acc_mira"]').getByRole("button").first();
        const windows = panel.getByRole("list", { name: copy.windows, exact: true });

        for (const width of [320, 1440]) {
          await page.setViewportSize({ width, height: 900 });
          await openStory(USAGE_STORY("mixed-sign-ins"));
          await expect(account).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-${width}`);
          await account.click();
          await expect(panel.locator('[data-slot="provider-usage-detail"]').first()).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-open-account-${width}`);
          await panel.getByRole("button", { name: copy.showWindows, exact: true }).click();
          await expect(windows).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-reset-windows-${width}`);

          await openStory(USAGE_STORY("proxy-offline"));
          await expect(panel.getByText(copy.offline, { exact: true })).toBeVisible();
          await expect(account).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-offline-${width}`);

          await openStory(USAGE_STORY("proxy-checking"));
          await expect(panel.getByText(copy.checking, { exact: true })).toBeVisible();
          await expect(panel.getByText(copy.offline, { exact: true })).toHaveCount(0);
          await expect(account).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-checking-${width}`);

          await openStory(USAGE_STORY("accounts-not-visible"));
          await expect(panel.getByText(copy.hidden, { exact: true })).toBeVisible();
          await expectFits(width);
          await capture(`proxy-popover-not-visible-${width}`);
        }

        for (const width of [390, 1440]) {
          await page.setViewportSize({ width, height: 900 });
          await openStory(USAGE_STORY("usage-app-window-mixed"));
          await expect(account).toBeVisible();
          await expect(windows).toBeVisible({ visible: width > 390 });
          await expectFits(width);
          await capture(`proxy-window-${width}`);

          await openStory(USAGE_STORY("usage-app-window-proxy-offline"));
          await expect(panel.getByText(copy.offline, { exact: true })).toBeVisible();
          await expectFits(width);
          await capture(`proxy-window-offline-${width}`);

          await openStory(USAGE_STORY("usage-app-window-accounts-not-visible"));
          await expect(panel.getByText(copy.hidden, { exact: true })).toBeVisible();
          await expectFits(width);
          await capture(`proxy-window-not-visible-${width}`);
        }

        const control = page.locator('[data-slot="os-menubar-usage"]').getByRole("button");
        for (const width of [1440, 390, 320]) {
          await page.setViewportSize({ width, height: 844 });
          await openStory(USAGE_MENUBAR("accounts"));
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
        await page.setViewportSize({ width: 1440, height: 900 });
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
});
