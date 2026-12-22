import { chromium } from "@playwright/test";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { extname, join, normalize, resolve } from "node:path";

const [builds, out] = process.argv.slice(2).map(path => resolve(path));
mkdirSync(out, { recursive: true });

const TYPES = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".mjs": "text/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".woff2": "font/woff2",
  ".wasm": "application/wasm",
};

/** Serves one static build. Returns its origin, or null when the build is absent. */
async function serve(name) {
  const root = join(builds, `static-${name}`);
  if (!existsSync(root)) return null;
  const server = createServer(async (request, response) => {
    let path = normalize(decodeURIComponent(new URL(request.url, "http://x").pathname));
    if (path.endsWith("/")) path += "index.html";
    try {
      const body = await readFile(join(root, path));
      response.writeHead(200, { "content-type": TYPES[extname(path)] ?? "application/octet-stream" });
      response.end(body);
    } catch {
      response.writeHead(404).end();
    }
  });
  await new Promise(done => server.listen(0, "127.0.0.1", done));
  return { origin: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

const storybook = await serve("storybook");
const proto = await serve("proto");
const browser = await chromium.launch();
const report = { failed: [], consoleErrors: {}, axe: {}, captured: 0 };
const require = createRequire(import.meta.url);
const axePath = createRequire(require.resolve("@storybook/addon-a11y")).resolve("axe-core/axe.min.js");

const entries = JSON.parse(readFileSync(new URL("./shots.json", import.meta.url), "utf8")).filter(
  ({ name }) => new RegExp(process.env.NAMES ?? "").test(name)
);
const shots = entries.flatMap(
  ({ themes = ["dark", "light"], widths = [390, 1396, 2221], locales = ["en"], protoLocales = ["en"], ...shot }) =>
    themes.flatMap(theme =>
      widths.flatMap(width => [
        ...(storybook && shot.story
          ? locales.map(locale => ({ ...shot, kind: "story", theme, width, locale }))
          : []),
        ...(proto && shot.proto
          ? protoLocales.map(locale => ({ ...shot, kind: "proto", theme, width, locale }))
          : []),
      ])
    )
);
const kindOf = shot => {
  if (shot.kind === "story") return shot.locale;
  return shot.locale === "en" ? "proto" : `proto-${shot.locale}`;
};
const fileOf = shot => `${shot.name}-${shot.theme}-${shot.width}-${kindOf(shot)}.png`;
if (!storybook && entries.some(each => each.story)) report.failed.push("storybook: no static build");
if (!proto && entries.some(each => each.proto && !each.story)) report.failed.push("proto: no static build");

async function openStory(page, shot) {
  const query = new URLSearchParams({
    id: shot.story,
    viewMode: "story",
    globals: `theme:${shot.theme}`,
  });
  await page.goto(`${storybook.origin}/iframe.html?${query}`, { timeout: 30_000 });
  await page.waitForFunction(
    () =>
      document.body.classList.contains("sb-show-main") &&
      document.querySelector("#storybook-root")?.childElementCount > 0,
    null,
    { timeout: 30_000 }
  );
}

/** The gallery shows a screen in a frame. The capture opens the document of that frame alone. */
async function openProto(page, shot) {
  const query = new URLSearchParams({
    p: shot.proto.slug,
    state: shot.proto.state,
    theme: shot.theme,
  });
  await page.goto(`${proto.origin}/?${query}`, { timeout: 30_000 });
  const frame = await page.waitForSelector('iframe[src*="render"]', { timeout: 30_000 });
  const url = new URL(await frame.evaluate(node => node.src));
  url.searchParams.set("chrome", "0");
  url.searchParams.set("theme", shot.theme);
  await page.goto(url.href, { timeout: 30_000 });
  await page.waitForFunction(
    () => document.querySelector("#root")?.childElementCount > 0,
    null,
    { timeout: 30_000 }
  );
}

async function capture(shot) {
  const file = fileOf(shot);
  const context = await browser.newContext({
    viewport: { width: shot.width, height: shot.height ?? 900 },
    colorScheme: shot.theme,
    locale: shot.locale,
  });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", error => errors.push(error.message.slice(0, 400)));
  page.on("console", message => {
    if (message.type() === "error") errors.push(message.text().slice(0, 400));
  });
  try {
    await (shot.kind === "proto" ? openProto(page, shot) : openStory(page, shot));
    if (shot.ready && shot.kind === "story") {
      await page.waitForSelector(shot.ready, { timeout: 15_000 });
    }
    await page.evaluate(() => document.fonts.ready);
    if (shot.hover && shot.kind === "story") {
      await page.locator(shot.hover).first().hover({ timeout: 15_000 });
      await page.waitForSelector("[data-slot=tooltip-content]", { timeout: 15_000 });
    }
    await page.waitForTimeout(1200);
    await page.screenshot({ path: join(out, file) });
    report.captured += 1;
    if (shot.kind === "story" && shot.axe) {
      await page.addScriptTag({ path: axePath });
      report.axe[file] = await page.evaluate(async () => {
        const { violations, incomplete, passes } = await window.axe.run(document.body);
        const list = results =>
          results.map(({ id, nodes }) => ({ id, nodes: nodes.map(node => node.target.join(" ")) }));
        return { violations: list(violations), incomplete: list(incomplete), passes: passes.map(({ id }) => id) };
      });
    }
  } catch (error) {
    report.failed.push(`${file}: ${error.message.split("\n")[0]}`);
    await page.screenshot({ path: join(out, `failed-${file}`) }).catch(() => {});
  }
  if (errors.length > 0) report.consoleErrors[file] = [...new Set(errors)].slice(0, 5);
  await context.close();
}

const queue = [...shots];
await Promise.all(
  Array.from({ length: 4 }, async () => {
    for (let shot = queue.shift(); shot; shot = queue.shift()) await capture(shot);
  })
);

/** One sheet for each screen and width: the prototype above the story, dark then light. */
async function sheet(name, width, files) {
  const page = await browser.newPage({ viewport: { width: width * 2 + 48, height: 900 } });
  const cells = files
    .filter(file => existsSync(join(out, file)))
    .map(file => {
      const data = readFileSync(join(out, file)).toString("base64");
      return `<figure><figcaption>${file}</figcaption><img width="${width}" src="data:image/png;base64,${data}"></figure>`;
    });
  await page.setContent(
    `<style>body{margin:16px;background:#777;display:grid;grid-template-columns:repeat(2,${width}px);gap:16px}figure{margin:0}figcaption{font:16px sans-serif;color:#fff}</style>${cells.join("")}`
  );
  await page.screenshot({ path: join(out, "sheets", `${name}-${width}.png`), fullPage: true });
  await page.close();
}
mkdirSync(join(out, "sheets"), { recursive: true });
const pairs = new Map();
for (const shot of shots.filter(each => each.locale === "en")) {
  const key = `${shot.name}|${shot.width}`;
  pairs.set(key, [...(pairs.get(key) ?? []), shot]);
}
for (const [key, group] of pairs) {
  const [name, width] = key.split("|");
  const order = shot => (shot.kind === "proto" ? 0 : 2) + (shot.theme === "dark" ? 0 : 1);
  await sheet(name, Number(width), group.toSorted((a, b) => order(a) - order(b)).map(fileOf));
}

await browser.close();
storybook?.close();
proto?.close();
writeFileSync(join(out, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
console.log(JSON.stringify(report, null, 2));
if (report.failed.length > 0) process.exitCode = 1;
