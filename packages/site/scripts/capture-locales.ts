/** CI runs this script against the production build in the site workspace. */
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium, type Page } from "playwright";
import { localeNames, locales, type Locale } from "@compozy/i18n";
import { sitePath } from "../lib/site-locale";
import { marketplacePlugins, marketplacePluginPath } from "../lib/marketplace-plugins";

const root = fileURLToPath(new URL("../", import.meta.url));
const output = resolve(root, "../../.tmp/site-screenshots");
const baseURL = "http://127.0.0.1:3139";
/** Vercel rejects a page above 20 MB, and a browser suffers long before that. */
const maxPageBytes = 6_000_000;
const paths = [
  "/",
  "/download/",
  "/pricing/",
  "/abuse/",
  "/legal/terms/",
  "/legal/privacy/",
  "/legal/refunds/",
  "/blog/",
  "/blog/categories/engineering/",
  "/blog/introducing-compozyos/",
  "/changelog/",
  "/marketplace/",
  "/marketplace/herdr-bridge/",
  "/marketplace/github/",
  marketplacePluginPath(marketplacePlugins[0]!) + "/",
  "/marketplace/bundled/spec-cycle/",
  "/docs/",
  "/docs/getting-started/installation/",
  "/docs/cli/session/resume/",
  "/docs/api/sessions/",
  "/docs/sdk/sessions/",
];

async function visit(page: Page, path: string, locale: Locale) {
  const url = sitePath(path, locale);
  const response = await page.goto(url, { waitUntil: "domcontentloaded" });
  if (!response?.ok()) throw new Error(`GET ${url} returned ${response?.status()}.`);
  const size = (await response.body()).byteLength;
  if (size > maxPageBytes)
    throw new Error(`GET ${url} returned ${size} bytes. The limit is ${maxPageBytes} bytes.`);
  await page.locator(`html[lang="${locale}"] main`).first().waitFor();
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
}

async function capture(page: Page, locale: Locale, width: number) {
  const prefix = resolve(output, `${locale}-dark-${width}-`);
  const save = (name: string) =>
    page.screenshot({ path: prefix + name + ".png", animations: "disabled" });
  for (const path of paths) {
    await visit(page, path, locale);
    await save(path.replaceAll("/", "-").slice(1, -1) || "home");
    if (path === "/docs/") {
      await page
        .getByRole("banner")
        .getByRole("button", {
          name: locale === "en" ? /^Search the docs/ : /^Pesquisar na documentação/,
        })
        .first()
        .click();
      const search = page.getByRole("dialog").getByRole("combobox");
      await search.fill(locale === "en" ? "session" : "sessão");
      await page.getByRole("option").first().waitFor();
      await save("search");
    }
    if (path === "/docs/cli/session/resume/") {
      const label = locale === "en" ? "Copy to clipboard" : "Copiar para a área de transferência";
      await page.getByRole("button", { name: label, exact: true }).first().waitFor();
    }
    if (path === "/docs/api/sessions/") {
      // The page carries plain samples, and Shiki colours one when the reader comes near it.
      const sample = page.locator("main pre").first();
      await sample.evaluate(element => element.scrollIntoView());
      await sample.locator(".line").first().waitFor();
    }
    if (path === "/changelog/") {
      const release = await page
        .locator('main a[href*="/changelog/v"]')
        .first()
        .getAttribute("href", { timeout: 2500 })
        .catch(() => null);
      if (release) {
        await visit(page, release, locale);
        await save("release");
      }
    }
  }
  const missing = await page.goto((locale === "en" ? "" : "/" + locale) + "/does-not-exist/");
  // A streamed not-found page can send 200 before the route boundary renders.
  if (missing?.status() !== 404) {
    if (missing?.status() !== 200) throw new Error("Unexpected response for a missing page.");
    await page
      .locator('meta[name="robots"][content*="noindex"]')
      .first()
      .waitFor({ state: "attached" });
  }
  await page.locator(`html[lang="${locale}"] main h1`).waitFor();
  await page.getByText("404", { exact: true }).waitFor();
  await save("missing");
  const target = locales.find(option => option !== locale);
  if (!target) throw new Error("The language menu requires two locales.");
  const switcher = page.getByRole("button", {
    name: locale === "en" ? "Change language" : "Mudar idioma",
  });
  const targetOption = page.getByRole("menuitemradio", { name: localeNames[target] });
  await switcher.click();
  await targetOption.click();
  await page.waitForURL(baseURL + sitePath("/", target));
  await page.locator(`html[lang="${target}"] main`).waitFor();

  await visit(page, "/pricing/?view=all#plans", locale);
  await switcher.click();
  const selected = page.getByRole("menuitemradio", { name: localeNames[locale] });
  await selected.waitFor();
  if ((await selected.getAttribute("aria-checked")) !== "true")
    throw new Error("The menu selection does not match the page language.");
  await save("menu");
  await targetOption.click();
  await page.waitForURL(baseURL + sitePath("/pricing/?view=all#plans", target));
  await page.locator(`html[lang="${target}"] main`).waitFor();
}

async function main() {
  await mkdir(output, { recursive: true });
  const server = spawn(
    "node",
    ["node_modules/next/dist/bin/next", "start", "--hostname", "127.0.0.1", "--port", "3139"],
    { cwd: root, stdio: ["ignore", "pipe", "inherit"] }
  );
  const exited = once(server, "exit");
  try {
    await new Promise<void>((ready, fail) => {
      const timeout = setTimeout(
        () => fail(new Error("The site did not start in 45 seconds.")),
        45000
      );
      server.once("error", fail);
      server.once("exit", () => {
        clearTimeout(timeout);
        fail(new Error("The site stopped before startup."));
      });
      server.stdout.on("data", chunk => {
        process.stdout.write(chunk);
        if (/ready in/i.test(String(chunk))) {
          clearTimeout(timeout);
          ready();
        }
      });
    });
    const browser = await chromium.launch();
    try {
      for (const locale of locales) {
        for (const viewport of [
          { width: 320, height: 800 },
          { width: 2560, height: 1440 },
        ]) {
          const page = await browser.newPage({
            baseURL,
            viewport,
            colorScheme: "dark",
            // The URL must control the HTML and shared components even after hydration.
            locale: locale === "en" ? "pt-BR" : "en-US",
            reducedMotion: "reduce",
          });
          page.setDefaultTimeout(15000);
          const violations: string[] = [];
          page.on("console", message => {
            if (message.text().includes("Content Security Policy"))
              violations.push(`${page.url()}: ${message.text()}`);
          });
          await capture(page, locale, viewport.width);
          if (violations.length > 0) throw new Error(violations.join("\n"));
          await page.close();
        }
      }
    } finally {
      await browser.close();
    }
  } finally {
    server.kill("SIGTERM");
    await exited;
  }
}

await main();
