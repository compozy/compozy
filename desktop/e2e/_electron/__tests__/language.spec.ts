import { execFile } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

import type { Page } from "@playwright/test";

import { expect, test, type DesktopInstance } from "../fixtures";
import { completeOnboarding, readDiagnosticFile } from "../helpers";

// The product window cannot shrink below this width (desktop/src/window/display-policy.ts).
const MINIMUM_WINDOW_WIDTH = 900;

const languages = [
  { tag: "en", name: "English", view: "View", zoom: "Zoom In", reset: "Actual Size" },
  {
    tag: "pt-BR",
    name: "Português (Brasil)",
    view: "Exibir",
    zoom: "Ampliar",
    reset: "Tamanho real",
  },
] as const;
type Language = (typeof languages)[number];
const captureX11 = process.platform === "linux" && Boolean(process.env.CI && process.env.DISPLAY);

function languageButton(page: Page) {
  return page.getByRole("button", { name: /^(Language|Idioma)$/u });
}

async function selectLanguage(page: Page, language: Language) {
  await languageButton(page).click();
  await page.getByRole("menuitemradio", { name: language.name, exact: true }).click();
  await expect(page.getByRole("menuitemradio")).toHaveCount(0);
  await expect(page.locator("html")).toHaveAttribute("lang", language.tag);
}

async function expectNativeMenu(desktop: DesktopInstance, language: Language) {
  await expect
    .poll(() =>
      desktop.app.evaluate(
        ({ Menu }, label) =>
          Menu.getApplicationMenu()
            ?.items.find(item => item.label === label)
            ?.submenu?.items.map(item => item.label),
        language.view
      )
    )
    .toEqual(expect.arrayContaining([language.zoom, language.reset]));
}

async function setDisplay(
  desktop: DesktopInstance,
  page: Page,
  theme: "light" | "dark",
  narrow: boolean
) {
  const width = await desktop.app.evaluate(
    ({ BrowserWindow, screen }, minimum) => {
      const window = BrowserWindow.getAllWindows().find(candidate =>
        /^https?:/u.test(candidate.webContents.getURL())
      );
      if (!window) throw new Error("The product window is missing.");
      const workArea = screen.getPrimaryDisplay().workArea;
      const width = minimum ?? workArea.width;
      window.setBounds({
        x: workArea.x,
        y: workArea.y,
        width,
        height: Math.min(workArea.height, 800),
      });
      window.focus();
      return width;
    },
    narrow ? MINIMUM_WINDOW_WIDTH : null
  );
  await expect
    .poll(() =>
      desktop.app.evaluate(
        ({ BrowserWindow }) => BrowserWindow.getFocusedWindow()?.getBounds().width
      )
    )
    .toBe(width);
  await page.evaluate(preference => {
    const key = "compozy.theme";
    const oldValue = localStorage.getItem(key);
    localStorage.setItem(key, preference);
    // Browsers send storage events only to other windows. Notify this renderer too.
    window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue: preference }));
  }, theme);
  await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
  await page.evaluate(async () => {
    await document.fonts.ready;
  });
  return width;
}

// Capture the X11 popup and the surrounding synthetic content. Page screenshots omit native menus.
async function captureNativeMenu(desktop: DesktopInstance, language: Language, path: string) {
  const bounds = await desktop.app.evaluate(({ BrowserWindow }) => {
    const window = BrowserWindow.getFocusedWindow();
    if (!window || !/^https?:/u.test(window.webContents.getURL()))
      throw new Error("The product window needs focus.");
    return window.getContentBounds();
  });
  const crop = `420x300+${bounds.x + 72}+${bounds.y + 60}`;
  async function frame() {
    const { stdout } = await promisify(execFile)(
      "import",
      ["-silent", "-window", "root", "-crop", crop, "+repage", "-strip", "PNG24:-"],
      { encoding: "buffer", timeout: 5000 }
    );
    return stdout;
  }
  const before = await frame();
  try {
    await desktop.app.evaluate(({ BrowserWindow, Menu }, label) => {
      const window = BrowserWindow.getFocusedWindow();
      const menu = Menu.getApplicationMenu()?.items.find(item => item.label === label)?.submenu;
      if (!window || !menu) throw new Error("The native View menu is missing.");
      menu.popup({ window, x: 96, y: 84 });
    }, language.view);
    let current = before;
    await expect
      .poll(async () => {
        const previous = current;
        current = await frame();
        return !current.equals(before) && current.equals(previous);
      })
      .toBe(true);
    await writeFile(path, current);
  } finally {
    await desktop.app.evaluate(({ Menu }, label) => {
      Menu.getApplicationMenu()
        ?.items.find(item => item.label === label)
        ?.submenu?.closePopup();
    }, language.view);
  }
}

for (const language of languages) {
  test(`Desktop switches native menus and restores ${language.tag} after restart`, async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop();
    const product = await desktop.product();
    await completeOnboarding(product);
    const other = language.tag === "en" ? languages[1] : languages[0];
    await selectLanguage(product, other);
    await expectNativeMenu(desktop, other);
    await selectLanguage(product, language);
    await expectNativeMenu(desktop, language);
    await expect
      .poll(() => readDiagnosticFile(join(desktop.home, "desktop-locale.json")))
      .toBe(JSON.stringify(language.tag));

    const displays = [
      { theme: "light", narrow: language.tag === "en" },
      { theme: "dark", narrow: language.tag !== "en" },
    ] as const;
    if (captureX11) {
      for (const { theme, narrow } of displays) {
        const width = await setDisplay(desktop, product, theme, narrow);
        await captureNativeMenu(
          desktop,
          language,
          test.info().outputPath(`language-menu-${language.tag}-${theme}-${width}.png`)
        );
      }
    }
    await desktop.closeShell();
    const restart = await launchDesktop({ home: desktop.home });
    const page = await restart.product();
    await expect(page.locator("html")).toHaveAttribute("lang", language.tag);
    await expectNativeMenu(restart, language);
    await expect(languageButton(page)).toBeVisible();
    for (const { theme, narrow } of displays) {
      const width = captureX11 ? await setDisplay(restart, page, theme, narrow) : null;
      await languageButton(page).click();
      const selected = page.getByRole("menuitemradio", { name: language.name, exact: true });
      await expect(selected).toHaveAttribute("aria-checked", "true");
      if (width) {
        await page
          .getByRole("menu")
          .filter({ has: selected })
          .screenshot({
            animations: "disabled",
            path: test.info().outputPath(`language-restart-${language.tag}-${theme}-${width}.png`),
          });
      }
      await page.keyboard.press("Escape");
      if (!captureX11) break;
    }
  });
}
