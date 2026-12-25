import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_search";
import { basePath } from "@/lib/site-locale";
/**
 * How the docs palette groups its rows: suggestions for an empty query, else the pages that match by
 * name, then the pages that the search index found, by section.
 */
import type { DocsFrameSection } from "@/components/docs/docs-frame";
import type { SearchPageHit } from "@/components/docs/hooks/use-docs-search";
import { normalizeDocsUrl } from "@/lib/docs-navigation";
import type { DocsNavNode } from "@/lib/docs-shell";

export const LIMIT = 8;

export interface DocsSearchSuggestion {
  url: string;
  title: string;
  description: string;
}

export function headOf(url: string) {
  return (
    basePath(url)
      .replace(/^\/docs\/?/, "")
      .split("/")[0] ?? ""
  );
}

export interface Row {
  url: string;
  title: string;
  detail: string;
  path: string;
}

export interface ResultGroup {
  key: string;
  heading: string;
  rows: Row[];
}

/** A page of the navigation, with the forms of its name that a query is compared with. */
interface NamedPage {
  section: string;
  row: Row;
  /** The title in lower case, without accents and punctuation. */
  title: string;
  /** The title and each end of the address (`cli session new`, `session new`, `new`), in singular. */
  names: string[];
  /** Folders in the address: `/docs/mcp` is the page for a topic, `/docs/cli/mcp` is one part of it. */
  depth: number;
}

function plain(text: string): string {
  return text
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();
}

/** Lets "worktree" name the page "Worktrees". Short words such as "aws" stay as they are. */
function singular(text: string): string {
  return text.replace(/([\p{L}\p{N}]{3})s(?= |$)/gu, "$1");
}

/** The navigation does not change while the reader stays in one language, so one pass serves every key press. */
const namedPages = new WeakMap<readonly DocsFrameSection[], NamedPage[]>();

function pagesOf(sections: readonly DocsFrameSection[]): NamedPage[] {
  const known = namedPages.get(sections);
  if (known) return known;
  const pages: NamedPage[] = [];
  const collect = (section: string, nodes: readonly DocsNavNode[], trail: readonly string[]) => {
    for (const node of nodes) {
      if (node.separator) continue;
      if (node.url !== undefined) {
        const segments = node.url.split("/").slice(2);
        const path = trail.join(" / ");
        const title = plain(node.name);
        pages.push({
          section,
          row: { url: node.url, title: node.name, detail: path, path },
          title,
          names: [
            singular(title),
            ...segments.map((_, index) => singular(plain(segments.slice(index).join(" ")))),
          ],
          depth: segments.length,
        });
      }
      if (node.children) collect(section, node.children, [...trail, node.name]);
    }
  };
  for (const section of sections) collect(section.id, section.nodes, [section.label]);
  namedPages.set(sections, pages);
  return pages;
}

/** How well a query names a page. Lower is better. */
const EXACT = 0;
const START = 1;
const WORDS = 2;
const NO_MATCH = 3;

function rankOf(page: NamedPage, query: string): number {
  if (page.names.includes(singular(query))) return EXACT;
  if (page.title.startsWith(query)) return START;
  const words = page.title.split(" ");
  const named = query
    .split(" ")
    .every(wanted =>
      words.some(word => word.startsWith(wanted) || singular(word) === singular(wanted))
    );
  return named ? WORDS : NO_MATCH;
}

interface NameMatch extends NamedPage {
  rank: number;
}

/** The better match first, then the shorter address. Sections without a name match come last. */
function byName(left: NameMatch | undefined, right: NameMatch | undefined): number {
  if (!left || !right) return Number(!left) - Number(!right);
  return left.rank - right.rank || left.depth - right.depth;
}

/**
 * The pages whose title or address the query names, best first. The browser already has the
 * navigation, so these rows need no request, and the page for a topic comes before the pages that
 * only mention it.
 */
function nameMatches(sections: readonly DocsFrameSection[], query: string): NameMatch[] {
  const needle = plain(query);
  if (!needle) return [];
  return pagesOf(sections)
    .flatMap(page => {
      const rank = rankOf(page, needle);
      return rank === NO_MATCH ? [] : [{ ...page, rank }];
    })
    .toSorted(byName);
}

function pageOf(hit: SearchPageHit): string {
  return normalizeDocsUrl(basePath(hit.url));
}

function rowOf(hit: SearchPageHit, place?: Row): Row {
  const path = place?.path ?? hit.breadcrumbs.join(" / ");
  return { url: hit.url, title: hit.title, detail: hit.excerpt ?? path, path };
}

/**
 * The palette's groups. For an empty query: the suggestions. Else one group for each section, and
 * the section that has the best name match comes first, so Enter opens that page.
 */
export function resultGroups(
  props: {
    sections: readonly DocsFrameSection[];
    suggested: readonly DocsSearchSuggestion[];
  },
  query: string,
  hits: readonly SearchPageHit[],
  picked: DocsFrameSection | null,
  locale: Locale = "en"
): ResultGroup[] {
  if (!query.trim()) {
    const rows = props.suggested.map(page => ({
      url: page.url,
      title: page.title,
      detail: page.description,
      path: "",
    }));
    return [{ key: "suggested", heading: m.docs_search_start({}, { locale }), rows }];
  }
  // Pages that sit before the first section (the docs home, "How to use these docs") get their own group.
  const sectioned = new Set(props.sections.flatMap(section => section.heads));
  const intro = picked === null ? hits.filter(hit => !sectioned.has(headOf(hit.url))) : [];
  const named = nameMatches(props.sections, query);
  const namedUrls = new Set(named.map(page => page.row.url));
  const places = new Map(pagesOf(props.sections).map(page => [page.row.url, page.row]));
  const excerpts = new Map(hits.map(hit => [pageOf(hit), hit.excerpt]));
  const groups: { best: NameMatch | undefined; group: ResultGroup }[] = [];
  if (intro.length > 0)
    groups.push({
      best: undefined,
      group: {
        key: "intro",
        heading: m.docs_search_intro({ count: intro.length.toLocaleString(locale) }, { locale }),
        rows: intro.slice(0, LIMIT).map(hit => rowOf(hit)),
      },
    });
  // With a section picked, only that section's hits show. The hits of the previous answer stay in
  // hand while the filtered one loads, and none from another section may be opened meanwhile.
  for (const section of picked ? [picked] : props.sections) {
    const matches = named.filter(page => page.section === section.id);
    const rows = [
      ...matches.map(({ row }) => ({ ...row, detail: excerpts.get(row.url) ?? row.detail })),
      ...hits.flatMap(hit =>
        section.heads.includes(headOf(hit.url)) && !namedUrls.has(pageOf(hit))
          ? [rowOf(hit, places.get(pageOf(hit)))]
          : []
      ),
    ];
    if (rows.length === 0) continue;
    groups.push({
      best: matches[0],
      group: {
        key: section.id,
        heading: `${section.label} · ${rows.length.toLocaleString(locale)}`,
        rows: rows.slice(0, LIMIT),
      },
    });
  }
  return groups.toSorted((left, right) => byName(left.best, right.best)).map(({ group }) => group);
}
