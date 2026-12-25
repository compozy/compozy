/**
 * Splits large OpenAPI tags into more than one generated API Reference page.
 *
 * Vercel rejects a deployment when one prerendered page is larger than 20 MB. The generated page
 * for a tag renders every operation of that tag and its inline schemas. The Sessions tag grew past
 * that limit, so the site moves groups of its operations to their own pages. The OpenAPI contract
 * keeps its tags. Only the document that the site generator reads changes.
 */

type ApiTagSplitRule = {
  /** The tag of the generated page. Its slug is the page file name, and fumadocs derives the title from it. */
  tag: string;
  /** Matches the operation path. The first matching rule wins. */
  path: RegExp;
};

type ApiTagSplit = {
  /** The contract tag to split. Operations that match no rule stay on its page. */
  source: string;
  rules: ApiTagSplitRule[];
};

type SplittableOperation = { tags?: string[] };

export type SplittableOpenAPIDocument = {
  paths?: Record<string, Record<string, unknown>>;
  tags?: Array<{ name: string; [key: string]: unknown }>;
};

const SESSION = String.raw`^/api(?:/workspaces/\{workspace_id\})?/sessions/\{session_id\}`;

export const API_TAG_SPLITS: ApiTagSplit[] = [
  {
    source: "sessions",
    rules: [
      {
        tag: "session-organization",
        path: new RegExp(
          String.raw`^/api/session-labels|/session-folders|/session-order/|${SESSION}/labels$`
        ),
      },
      {
        tag: "session-prompts",
        path: new RegExp(
          `${SESSION}/(?:prompt|steer|approve|clarifications|interactions|pending-interactions|commands)(?:/|$)`
        ),
      },
      {
        tag: "session-history",
        path: new RegExp(
          `${SESSION}/(?:transcript|events|history|stream|usage|recap|files|attachments)(?:/|$)`
        ),
      },
      {
        tag: "session-lineage",
        path: new RegExp(
          String.raw`^/api/agent/spawn$|/subagents(?:/|$)|${SESSION}/(?:fork|worktree-fork|parent|derive|descendants|sides|links|link-candidates)(?:/|$)`
        ),
      },
      {
        tag: "session-processes",
        path: new RegExp(
          String.raw`^/api/processes(?:/|$)|${SESSION}/(?:processes|monitors)(?:/|$)`
        ),
      },
      {
        tag: "session-moves",
        path: new RegExp(
          String.raw`^/api/session-moves(?:/|$)|${SESSION}/(?:move|move-to-profile|release-checkout)(?:/|$)`
        ),
      },
      {
        tag: "session-components",
        path: new RegExp(`${SESSION}/components/`),
      },
      {
        tag: "session-tools",
        path: new RegExp(`${SESSION}/(?:tools|tool-grants|mcp)(?:/|$)`),
      },
      {
        tag: "voice",
        path: /^\/api\/voice(?:\/|$)/,
      },
    ],
  },
];

/** The page tags that `API_TAG_SPLITS` adds to the generated reference. */
export const API_SPLIT_TAGS: string[] = API_TAG_SPLITS.flatMap(split =>
  split.rules.map(rule => rule.tag)
);

function isOperation(value: unknown): value is SplittableOperation {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function splitTagFor(tag: string, path: string): string {
  const split = API_TAG_SPLITS.find(candidate => candidate.source === tag);
  return split?.rules.find(rule => rule.path.test(path))?.tag ?? tag;
}

/** Moves the matching operations of each split tag to their page tag. It mutates `doc`. */
export function applyApiTagSplits<T extends SplittableOpenAPIDocument>(doc: T): T {
  for (const [path, pathItem] of Object.entries(doc.paths ?? {})) {
    for (const operation of Object.values(pathItem)) {
      if (!isOperation(operation) || !operation.tags) continue;
      operation.tags = operation.tags.map(tag => splitTagFor(tag, path));
    }
  }
  const tags = doc.tags ?? [];
  const known = new Set(tags.map(tag => tag.name));
  for (const name of API_SPLIT_TAGS) {
    if (!known.has(name)) tags.push({ name });
  }
  doc.tags = tags;
  return doc;
}
