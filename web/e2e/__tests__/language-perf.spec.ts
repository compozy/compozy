import { writeFile } from "node:fs/promises";
import type { Page } from "@playwright/test";

import { prepareShell } from "../fixtures/os-shell-helpers";
import { osShellRuntimeOptions } from "../fixtures/os-shell-wm";
import { expect, test } from "../fixtures/test";

test.use({ runtimeOptions: osShellRuntimeOptions });

interface Probe {
  rail: number | null;
  click: number | null;
  translated: number | null;
  tasks: { start: number; duration: number }[];
}

// Install before navigation. Record browser timestamps without Playwright round trips.
function installProbe({
  locale,
  label,
  target,
}: {
  locale: string;
  label: string;
  target: string;
}) {
  const probe: Probe = { rail: null, click: null, translated: null, tasks: [] };
  Reflect.set(window, "__languagePerf", probe);
  performance.setResourceTimingBufferSize(2500);
  new PerformanceObserver(list => {
    for (const entry of list.getEntries()) {
      probe.tasks.push({ start: entry.startTime, duration: entry.duration });
    }
  }).observe({ type: "longtask", buffered: true });
  const observer = new MutationObserver(() => {
    const rail = document.querySelector(`button[aria-label="${label}"]`);
    if (!rail || document.documentElement.lang !== locale) return;
    observer.disconnect();
    requestAnimationFrame(() => {
      probe.rail = performance.now();
    });
    const translated = new MutationObserver(() => {
      if (rail.getAttribute("aria-label") !== target || probe.click === null) return;
      translated.disconnect();
      requestAnimationFrame(() => {
        probe.translated = performance.now();
      });
    });
    translated.observe(rail, { attributes: true, attributeFilter: ["aria-label"] });
  });
  observer.observe(document, { childList: true, subtree: true });
  document.addEventListener(
    "click",
    event => {
      if (event.target instanceof Element && event.target.closest('[role="menuitemradio"]')) {
        probe.click = performance.now();
      }
    },
    true
  );
}

async function navigation(page: Page, url: string, label: string) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await expect(page.getByRole("button", { name: label, exact: true })).toBeVisible();
  await page.waitForFunction(() => {
    const probe = Reflect.get(window, "__languagePerf") as Probe;
    return probe.rail !== null && performance.getEntriesByName("first-contentful-paint").length;
  });
  return page.evaluate(() => {
    const { rail, tasks } = Reflect.get(window, "__languagePerf") as Probe;
    const scripts = (
      performance.getEntriesByType("resource") as PerformanceResourceTiming[]
    ).filter(entry => entry.startTime <= rail! && new URL(entry.name).pathname.endsWith(".js"));
    return {
      firstContentfulPaintMs: performance.getEntriesByName("first-contentful-paint")[0]!.startTime,
      railMs: rail!,
      scripts: scripts.length,
      transferBytes: scripts.reduce((total, entry) => total + entry.transferSize, 0),
      decodedBytes: scripts.reduce((total, entry) => total + entry.decodedBodySize, 0),
      longTasks: tasks.filter(task => task.start <= rail!).length,
    };
  });
}

for (const choice of [
  { locale: "en", label: "Language", target: "Idioma", option: "Português (Brasil)" },
  { locale: "pt-BR", label: "Idioma", target: "Language", option: "English" },
]) {
  test(`Language startup and translated frame in ${choice.locale} @perf`, async ({
    appPage,
    browser,
    runtime,
  }, info) => {
    await prepareShell(appPage, runtime);
    const context = await browser.newContext({ locale: choice.locale });
    try {
      const page = await context.newPage();
      await page.addInitScript(installProbe, choice);
      const url = runtime.url("/");
      const cold = await navigation(page, url, choice.label);
      const warm = await navigation(page, url, choice.label);
      expect(cold.scripts).toBeGreaterThan(0);
      await page.getByRole("button", { name: choice.label, exact: true }).click();
      await page.getByRole("menuitemradio", { name: choice.option, exact: true }).click();
      await expect(page.getByRole("button", { name: choice.target, exact: true })).toBeVisible();
      await page.waitForFunction(
        () => (Reflect.get(window, "__languagePerf") as Probe).translated !== null
      );
      const change = await page.evaluate(() => {
        const { translated, click, tasks } = Reflect.get(window, "__languagePerf") as Probe;
        return {
          frameMs: translated! - click!,
          longTasks: tasks.filter(
            task => task.start <= translated! && task.start + task.duration >= click!
          ).length,
        };
      });
      expect(change.frameMs).toBeGreaterThanOrEqual(0);
      const path = info.outputPath("language-performance.json");
      await writeFile(
        path,
        JSON.stringify({ locale: choice.locale, sample: info.repeatEachIndex, cold, warm, change })
      );
      await info.attach("language-performance", { path, contentType: "application/json" });
    } finally {
      await context.close();
    }
  });
}
