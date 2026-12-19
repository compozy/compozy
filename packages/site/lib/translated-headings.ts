import { readFileSync } from "node:fs";
import { remarkHeading } from "fumadocs-core/mdx-plugins/remark-heading";
import { remark } from "remark";
import remarkGfm from "remark-gfm";
import remarkMdx from "remark-mdx";

import { headingSlug } from "../components/blog/heading-slug";

const parser = remark().use(remarkMdx).use(remarkGfm);
const docs = parser().use(remarkHeading, { generateToc: false });
type Root = ReturnType<typeof parser.parse>;
type Heading = Extract<Root["children"][number], { type: "heading" }>;

function headings(root: Root): Heading[] {
  const result: Heading[] = [];
  function visit(node: Root | Root["children"][number]) {
    if (node.type === "heading") result.push(node);
    else if ("children" in node) node.children.forEach(visit);
  }
  visit(root);
  return result;
}

function text(node: Heading | Heading["children"][number]): string {
  if ("value" in node) return String(node.value);
  if ("children" in node) return node.children.map(text).join("");
  return "";
}

export function preserveHeadings(tree: Root, original: string, path: string, blog = false) {
  const source = original.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n/, "");
  const parsed = docs.parse(source);
  const english = headings(blog ? parsed : docs.runSync(parsed));
  const translated = headings(tree);
  if (english.length !== translated.length) {
    throw new Error(
      `Match the ${english.length} original headings in ${path}. Found ${translated.length}.`
    );
  }
  for (const [index, heading] of translated.entries()) {
    const base = english[index];
    if (!base || base.depth !== heading.depth) {
      throw new Error(`Match the depth of heading ${index + 1} in ${path}.`);
    }
    const id = blog ? headingSlug(text(base)) : base.data?.hProperties?.id;
    if (typeof id !== "string") throw new Error(`Missing English heading ID in ${path}.`);
    heading.data ??= {};
    heading.data.hProperties = { ...heading.data.hProperties, id };
  }
}

/** Preserve shared URLs at compile time, before Fumadocs builds the ToC and search index. */
export function remarkTranslatedHeadings() {
  return (tree: Root, file: { path: string }) => {
    const path = file.path?.replaceAll("\\", "/");
    const blog = path?.includes("/posts-pt-BR/");
    const sourceFile = path?.split(/\/docs(?:-pt-BR)?\//)[1];
    if (sourceFile || blog) {
      function resolveLinks(node: Root | Root["children"][number]) {
        if (
          node.type === "link" &&
          (blog || path.includes("/docs-pt-BR/")) &&
          node.url.startsWith("https://compozy.com/")
        ) {
          node.url = node.url.slice("https://compozy.com".length);
        }
        if (sourceFile && node.type === "link" && /^\.\.?\//.test(node.url)) {
          const target = new URL(node.url, "https://compozy.com/docs/" + sourceFile);
          if (target.pathname.startsWith("/docs/")) {
            node.url =
              target.pathname.replace(/(?:\/index)?\.mdx$/, "") + target.search + target.hash;
          }
        }
        if ("children" in node) node.children.forEach(resolveLinks);
      }
      resolveLinks(tree);
    }
    if (!path || (!blog && !path.includes("/docs-pt-BR/"))) return;
    const relative = path.split("/docs-pt-BR/")[1];
    if (relative?.startsWith("cli/") && relative !== "cli/index.mdx") return;
    if (relative?.startsWith("api/") && relative !== "api/index.mdx") return;
    if (relative?.startsWith("sdk/") && !headings(tree).length) return;
    const original = path.replace(
      blog ? "/posts-pt-BR/" : "/docs-pt-BR/",
      blog ? "/posts/" : "/docs/"
    );
    preserveHeadings(tree, readFileSync(original, "utf8"), path, blog);
  };
}
