import { readFileSync, readdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { remark } from "remark";
import remarkMdx from "remark-mdx";
import { remarkHeading } from "fumadocs-core/mdx-plugins/remark-heading";
import { preserveHeadings, remarkTranslatedHeadings } from "../translated-headings";
import { sitePath } from "../site-locale";
import { describe, expect, it } from "vitest";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const docsRoot = resolve(siteRoot, "content/docs");

function generatedCLITopLevelPages(): string[] {
  return readdirSync(resolve(docsRoot, "cli"), { withFileTypes: true })
    .filter(
      entry =>
        entry.isDirectory() ||
        (entry.isFile() && entry.name.endsWith(".mdx") && entry.name !== "index.mdx")
    )
    .map(entry => (entry.isDirectory() ? entry.name : entry.name.slice(0, -".mdx".length)))
    .sort();
}

function inventory(root: string): string[] {
  return readdirSync(root, { recursive: true, encoding: "utf8" })
    .filter(path => path.endsWith(".mdx") || path.endsWith("meta.json"))
    .sort();
}

function navigation(raw: string): string[] {
  const { pages } = JSON.parse(raw) as { pages?: string[] };
  return (pages ?? []).map(page => (page.startsWith("---") ? "---" : page));
}

function targets(raw: string) {
  const prose = raw.replace(/^```[^\n]*\n[\s\S]*?^```[ \t]*$/gm, "");
  return Array.from(
    prose.matchAll(/(?:\]\(|href=["'])(\.{0,2}\/[^)"'\s]*|#[^)"'\s]+)/g),
    match => match[1]
  ).sort();
}

/** The anchors of one page and its links, after the compiler rewrites the Markdown links. */
function compiledPage(page: string) {
  const processor = remark().use(remarkMdx).use(remarkHeading, { generateToc: false });
  const source = readFileSync(resolve(docsRoot, page), "utf8");
  const parsed = processor.parse(source.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n/, ""));
  remarkTranslatedHeadings()(parsed, { path: `/content/docs/${page}` });
  const tree = processor.runSync(parsed);
  const ids = new Set<unknown>();
  const links: string[] = [];
  const nodes: (typeof tree | (typeof tree.children)[number])[] = [tree];
  for (const node of nodes) {
    if (node.type === "heading") ids.add(node.data?.hProperties?.id);
    if (node.type === "link" || node.type === "definition") links.push(node.url);
    if (node.type === "mdxJsxFlowElement" || node.type === "mdxJsxTextElement") {
      for (const attribute of node.attributes) {
        if (attribute.type !== "mdxJsxAttribute" || typeof attribute.value !== "string") continue;
        if (attribute.name === "id") ids.add(attribute.value);
        if (attribute.name === "href") links.push(attribute.value);
      }
    }
    if ("children" in node) nodes.push(...node.children);
  }
  return { ids, links };
}

describe("docs discovery", () => {
  it("publishes every page in both languages with the same navigation and link destinations", () => {
    const localizedRoot = resolve(siteRoot, "content/docs-pt-BR");
    const pages = inventory(docsRoot);
    expect(inventory(localizedRoot)).toEqual(pages);
    for (const relative of pages) {
      const original = readFileSync(resolve(docsRoot, relative), "utf8");
      const translated = readFileSync(resolve(localizedRoot, relative), "utf8");
      if (relative.endsWith("meta.json")) {
        expect(navigation(translated), relative).toEqual(navigation(original));
        continue;
      }
      expect(translated.trim(), relative).not.toEqual(original.trim());
      expect(targets(translated), relative).toEqual(targets(original));
    }
  });

  it.each(["docs", "docs-pt-BR"])("links every guide from its section overview in %s", language => {
    const content = resolve(siteRoot, "content", language);
    const read = (name: string) => readFileSync(resolve(content, name), "utf8");
    const sections = [
      "agents",
      "apps",
      "configuration",
      "extensions",
      "loops",
      "marketplace",
      "sessions",
      "workspaces",
      "worktrees",
      "desktop",
      "account",
      "computers",
      "operations",
      "tools",
    ];
    for (const section of sections) {
      const entries = navigation(read(section + "/meta.json")).filter(
        id => id !== "---" && id !== "index"
      );
      const overview = targets(read(section + "/index.mdx")).map(url =>
        url.split("#")[0].replace(/\/$/, "")
      );
      expect(overview, section).toEqual(
        expect.arrayContaining(entries.map(id => "/docs/" + section + "/" + id))
      );
    }
  });

  it("links every fragment to an anchor of its target page", () => {
    // The generated API pages get their anchors from the OpenAPI component, not from MDX.
    const pages = new Map(
      inventory(docsRoot)
        .filter(page => page.endsWith(".mdx") && !/^api\/(?!index\.mdx$)/.test(page))
        .map(page => [`/docs/${page}`.replace(/(?:\/index)?\.mdx$/, ""), compiledPage(page)])
    );
    const broken: string[] = [];
    let checked = 0;
    for (const [url, { links }] of pages) {
      for (const link of links) {
        const { hash, origin, pathname } = new URL(link, `https://compozy.com${url}/`);
        const target = pathname.replace(/\/$/, "");
        if (!hash || origin !== "https://compozy.com") continue;
        if (!/^\/docs(?:\/(?!api\/)|$)/.test(target)) continue;
        checked += 1;
        if (!pages.get(target)?.ids.has(decodeURIComponent(hash.slice(1)))) {
          broken.push(`${url} -> ${link}`);
        }
      }
    }
    expect(checked).toBeGreaterThan(0);
    expect(broken).toEqual([]);
  });

  it("keeps duplicate heading fragments and relative links in the translated document", () => {
    const english = "## Sessions\n\n## Sessions\n\n### Options";
    const processor = remark().use(remarkHeading);
    const tree = processor.parse(
      "## Sessões\n\n## Sessões\n\n### Opções\n\n[Ver](./schedules#sessions-1)"
    );
    preserveHeadings(tree, english, "events.mdx");
    remarkTranslatedHeadings()(tree, { path: "/content/docs/automation/events.mdx" });
    const result = processor.runSync(tree);
    expect(
      result.children.flatMap(node => (node.type === "heading" ? [node.data?.hProperties?.id] : []))
    ).toEqual(["sessions", "sessions-1", "options"]);
    const last = result.children.at(-1);
    const link = last?.type === "paragraph" ? last.children[0] : undefined;
    expect(link?.type === "link" && sitePath(link.url, "pt-BR")).toBe(
      "/pt-BR/docs/automation/schedules#sessions-1"
    );
    expect(() => preserveHeadings(processor.parse("## Sessões"), english, "events.mdx")).toThrow(
      "headings"
    );
  });
  it("keeps every generated top-level CLI command discoverable from authored navigation", () => {
    const cliMeta = JSON.parse(readFileSync(resolve(docsRoot, "cli/meta.json"), "utf8")) as {
      pages: string[];
    };
    const navigablePages = cliMeta.pages.filter(page => !page.startsWith("---"));

    expect(navigablePages.sort()).toEqual(["index", ...generatedCLITopLevelPages()].sort());
  });
});
