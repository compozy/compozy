import { once } from "node:events";
import { existsSync, watch } from "node:fs";
import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";

if (process.argv.includes("--next")) {
  const watcher = watch("guides");
  try {
    while (!existsSync("guides/terminal-sessions.md")) await once(watcher, "change");
  } finally {
    watcher.close();
  }
}

const sources = (await readdir("guides")).filter(name => name.endsWith(".md")).sort();
const pages = [];
for (const name of sources) {
  const markdown = await readFile(`guides/${name}`, "utf8");
  const title = markdown.match(/^# (.+)$/m)?.[1];
  if (!title) throw new Error(`Missing title in guides/${name}`);
  pages.push({ title, url: `/guides/${name.slice(0, -3)}` });
}

await writeFile("search-index.json", JSON.stringify(pages, null, 2) + "\n");
await mkdir("reports", { recursive: true });
const entries = pages.map(page => `- ${page.title} → ${page.url}`);
await writeFile(
  "reports/index-summary.md",
  ["# Docs search index", "", `Indexed ${pages.length} guides.`, "", ...entries, ""].join("\n")
);
console.log(
  `Indexed ${pages.length} guides. Wrote search-index.json and reports/index-summary.md.`
);
