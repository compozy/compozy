import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
// S9: the wire review → what the card and viewer show. "Runs automatically" follows the daemon's
// own inventory (`internal/agentinstance/skill_automatic.go`): scripts under `scripts/`, servers in
// `mcp.json`, and hooks or MCP servers declared in SKILL.md metadata.
import type { AgentSkillReviewPayload, AgentSkillReviewState } from "../types";
import { parseFrontmatter, splitFrontmatter } from "./agent-frontmatter";

export const SKILL_DEFINITION_FILE = "SKILL.md";
const MCP_JSON_NAME = "mcp.json";
const SCRIPTS_DIR = "scripts/";

export type SkillFileChange = "added" | "removed" | "modified" | "unchanged";

export interface SkillReviewFile {
  path: string;
  language: string;
  body: string;
  /** A file that declares or is something that runs on its own. */
  automatic: boolean;
  /** Edit reviews: how this path differs from the installed skill. */
  change?: SkillFileChange;
  /** Edit reviews: the installed text of a modified file, for the diff. */
  baseBody?: string;
  /** The diff uses a redacted copy of the installed file. */
  baseRedacted?: boolean;
  /** An installed file that isn't text: only its name and size are shown. */
  binarySize?: number;
}

export type SkillAutomaticKind = "hook" | "mcp" | "script";

export interface SkillAutomaticItem {
  kind: SkillAutomaticKind;
  label: string;
  /** The files that declare it. */
  detail: string;
}

const LANGUAGE_BY_EXTENSION: Readonly<Record<string, string>> = {
  md: "markdown",
  markdown: "markdown",
  json: "json",
  sh: "bash",
  bash: "bash",
  zsh: "bash",
  py: "python",
  js: "javascript",
  mjs: "javascript",
  ts: "typescript",
  yaml: "yaml",
  yml: "yaml",
  toml: "toml",
};

function baseName(path: string) {
  return path.split("/").at(-1) ?? path;
}

export function skillFileLanguage(path: string) {
  const name = baseName(path);
  const dot = name.lastIndexOf(".");
  if (dot <= 0) return "text";
  return LANGUAGE_BY_EXTENSION[name.slice(dot + 1).toLowerCase()] ?? "text";
}

function definitionMetadata(content: string) {
  const split = splitFrontmatter(content);
  return split?.metadata ? parseFrontmatter(split.metadata) : null;
}

function compozyMetadata(content: string) {
  const metadata = definitionMetadata(content)?.metadata;
  const compozy =
    metadata && typeof metadata === "object" && !Array.isArray(metadata)
      ? (metadata as Record<string, unknown>).compozy
      : undefined;
  return compozy && typeof compozy === "object" && !Array.isArray(compozy)
    ? (compozy as Record<string, unknown>)
    : {};
}

function declares(content: string) {
  const compozy = compozyMetadata(content);
  const count = (key: string) => (Array.isArray(compozy[key]) ? compozy[key].length : 0);
  return { hooks: count("hooks"), mcp: count("mcp_servers") };
}

function isAutomatic(path: string, content: string) {
  if (path.startsWith(SCRIPTS_DIR) || baseName(path) === MCP_JSON_NAME) return true;
  if (path !== SKILL_DEFINITION_FILE) return false;
  const found = declares(content);
  return found.hooks + found.mcp > 0;
}

function definitionFirst(a: SkillReviewFile, b: SkillReviewFile) {
  return a.path === SKILL_DEFINITION_FILE ? -1 : b.path === SKILL_DEFINITION_FILE ? 1 : 0;
}

/**
 * An edit's resulting and removed paths, as the daemon compares them: proposed text for added and
 * modified files, the installed contents for the rest, binary installed files as name and size.
 */
function editReviewFiles(review: AgentSkillReviewPayload): SkillReviewFile[] {
  const proposed = new Map((review.files ?? []).map(file => [file.path, file.content]));
  const base = new Map((review.base_files ?? []).map(file => [file.path, file]));
  return (review.changes ?? []).map(({ path, change }) => {
    const installed = base.get(path);
    const text = proposed.get(path);
    const binary = text === undefined && installed?.binary === true;
    const body = text ?? installed?.content ?? "";
    return {
      path,
      language: skillFileLanguage(path),
      body,
      automatic: change !== "removed" && isAutomatic(path, body),
      change: change as SkillFileChange,
      ...(change === "modified" && installed && !installed.binary
        ? { baseBody: installed.content ?? "", baseRedacted: installed.redacted }
        : {}),
      ...(binary ? { binarySize: installed?.size ?? 0 } : {}),
    };
  });
}

/** Every file, SKILL.md first, then by path, as the daemon stores them. */
export function skillReviewFiles(review: AgentSkillReviewPayload): SkillReviewFile[] {
  if (review.kind === "edit" && (review.changes?.length ?? 0) > 0) {
    return editReviewFiles(review).sort(definitionFirst);
  }
  return (review.files ?? [])
    .map(file => ({
      path: file.path,
      language: skillFileLanguage(file.path),
      body: file.content,
      automatic: isAutomatic(file.path, file.content),
    }))
    .sort(definitionFirst);
}

/** How many files an edit adds, removes and modifies. */
export function skillReviewChangeCounts(files: readonly SkillReviewFile[]) {
  const count = (change: SkillFileChange) => files.filter(file => file.change === change).length;
  return { added: count("added"), removed: count("removed"), modified: count("modified") };
}

type AutomaticCounts = AgentSkillReviewPayload["runs_automatically"];

/** "1 hook, 0 MCP servers, 2 scripts": the counts an edit compares, proposed against installed. */
export function skillAutomaticSummary(counts: AutomaticCounts, locale: Locale = getLocale()) {
  return [
    (counts.hooks === 1 ? m.agent_editors_skill_hooks_one : m.agent_editors_skill_hooks_many)(
      {
        count: counts.hooks.toLocaleString(locale),
      },
      { locale }
    ),
    (counts.mcp_servers === 1
      ? m.agent_editors_skill_mcp_servers_one
      : m.agent_editors_skill_mcp_servers_many)(
      {
        count: counts.mcp_servers.toLocaleString(locale),
      },
      { locale }
    ),
    (counts.scripts === 1 ? m.agent_editors_skill_scripts_one : m.agent_editors_skill_scripts_many)(
      { count: counts.scripts.toLocaleString(locale) },
      { locale }
    ),
  ].join(", ");
}

/** Why the agent proposed it: the description it wrote into SKILL.md. */
export function skillReviewWhy(review: AgentSkillReviewPayload) {
  const definition = review.files?.find(file => file.path === SKILL_DEFINITION_FILE);
  const description = definition ? definitionMetadata(definition.content)?.description : undefined;
  return typeof description === "string" && description.trim() ? description.trim() : undefined;
}

/** Hooks and MCP servers first, then scripts, each naming the files that declare it. */
export function skillAutomaticItems(
  review: AgentSkillReviewPayload,
  files: readonly SkillReviewFile[] = skillReviewFiles(review),
  locale: Locale = getLocale()
): SkillAutomaticItem[] {
  const counts = review.runs_automatically;
  const where = (match: (file: SkillReviewFile) => boolean) =>
    files.flatMap(file => (file.automatic && match(file) ? [file.path] : [])).join(", ");
  const items: SkillAutomaticItem[] = [];
  if (counts.hooks > 0) {
    items.push({
      kind: "hook",
      label: (counts.hooks === 1
        ? m.agent_editors_skill_automatic_hooks_one
        : m.agent_editors_skill_automatic_hooks_many)(
        {
          count: counts.hooks.toLocaleString(locale),
        },
        { locale }
      ),
      detail: where(file => file.path === SKILL_DEFINITION_FILE) || SKILL_DEFINITION_FILE,
    });
  }
  if (counts.mcp_servers > 0) {
    items.push({
      kind: "mcp",
      label: (counts.mcp_servers === 1
        ? m.agent_editors_skill_automatic_mcp_servers_one
        : m.agent_editors_skill_automatic_mcp_servers_many)(
        {
          count: counts.mcp_servers.toLocaleString(locale),
        },
        { locale }
      ),
      detail:
        where(
          file => baseName(file.path) === MCP_JSON_NAME || file.path === SKILL_DEFINITION_FILE
        ) || SKILL_DEFINITION_FILE,
    });
  }
  if (counts.scripts > 0) {
    items.push({
      kind: "script",
      label: (counts.scripts === 1
        ? m.agent_editors_skill_automatic_scripts_one
        : m.agent_editors_skill_automatic_scripts_many)(
        {
          count: counts.scripts.toLocaleString(locale),
        },
        { locale }
      ),
      detail: where(file => file.path.startsWith(SCRIPTS_DIR)),
    });
  }
  return items;
}

export function skillReviewState(review: AgentSkillReviewPayload): AgentSkillReviewState {
  return review.state === "approved" || review.state === "rejected" || review.state === "reverted"
    ? review.state
    : "pending";
}

const REVERT_REFUSED = (locale: Locale): Record<string, string> => ({
  get superseded() {
    return m.agent_editors_revert_superseded({}, { locale });
  },
  get changed_on_disk() {
    return m.agent_editors_revert_changed_on_disk({}, { locale });
  },
  get legacy() {
    return m.agent_editors_revert_legacy({}, { locale });
  },
  get target_unavailable() {
    return m.agent_editors_revert_target_unavailable({}, { locale });
  },
});

/** Product copy for a refused revert, by the daemon's `reason`; never the raw code. */
export function skillRevertRefusedMessage(reason: string, locale: Locale = getLocale()) {
  return REVERT_REFUSED(locale)[reason] ?? m.agent_editors_revert_refused({}, { locale });
}
