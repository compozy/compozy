import { type Locale, getLocale } from "@compozy/i18n";
import { TOOL_LABELS } from "./tool-verbs";
import * as m from "@compozy/i18n/messages/transcript_tools";
import {
  Activity,
  Blocks,
  Bot,
  FileEdit,
  FileText,
  FolderSearch,
  Globe,
  Hammer,
  LibraryBig,
  Lightbulb,
  ListChecks,
  Map,
  MessageCircleQuestion,
  NotebookPen,
  PackageSearch,
  Plug,
  Repeat,
  ScrollText,
  Search,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  Workflow,
  Wrench,
} from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

import { compactSessionSummary } from "./session-summary";

import { canonicalCompozyToolName } from "./session-terminal-tools";

// --- Tool Icons ---

const TOOL_ICONS: Record<string, LucideIcon> = {
  Bash: Terminal,
  compozy__terminal_exec: Terminal,
  compozy__terminal_open: Terminal,
  Read: FileText,
  Write: FileEdit,
  Edit: FileEdit,
  Grep: Search,
  Glob: FolderSearch,
  WebSearch: Globe,
  WebFetch: Globe,
  Task: Hammer,
  Agent: Hammer,
  Think: Lightbulb,
  TodoWrite: ListChecks,
  NotebookEdit: NotebookPen,
  EnterPlanMode: Lightbulb,
  ExitPlanMode: Map,
  AskUserQuestion: MessageCircleQuestion,
  ToolSearch: PackageSearch,
  Skill: Sparkles,
};

/**
 * Icon per CompozyOS native tool family (`compozy__<family>_<verb>` → icon). Derived from
 * CompozyOS's own `compozy__*` tool taxonomy. Unmapped families fall through to the
 * generic tool fallback.
 */
const COMPOZY_NATIVE_FAMILY_ICONS: Record<string, LucideIcon> = {
  terminal: Terminal,
  edit: FileEdit,
  config: SlidersHorizontal,
  automation: Workflow,
  loop: Repeat,
  loops: Repeat,
  agent: Bot,
  subagent: Bot,
  observe: Activity,
  logs: ScrollText,
  extensions: Blocks,
  catalog: LibraryBig,
};

const COMPOZY_NATIVE_PREFIX = "compozy__";
const MCP_PREFIX = "mcp__";

/**
 * Extract the family segment of a CompozyOS native tool id (`compozy__config_set` →
 * `config`). Returns null for non-native ids or an empty family segment.
 */
function compozyNativeFamily(toolName: string): string | null {
  if (!toolName.startsWith(COMPOZY_NATIVE_PREFIX)) return null;
  const family = toolName.slice(COMPOZY_NATIVE_PREFIX.length).split("_", 1)[0] ?? "";
  return family.length > 0 ? family : null;
}

/**
 * Resolve a tool icon by name. Order: exact builtin map → MCP bridge tools →
 * CompozyOS native tool family → semantic input fallbacks → generic tool glyph.
 */
export function getToolIcon(toolName: string, toolInput?: Record<string, unknown>): LucideIcon {
  const direct = TOOL_ICONS[toolName];
  if (direct) return direct;

  if (toolName.startsWith(MCP_PREFIX)) return Plug;

  const family = compozyNativeFamily(toolName);
  if (family) {
    const familyIcon = COMPOZY_NATIVE_FAMILY_ICONS[family];
    if (familyIcon) return familyIcon;
  }

  // Semantic fallbacks for uncatalogued dynamic tools.
  if (toolInput) {
    if ("command" in toolInput) return Terminal;
    if ("file_path" in toolInput || "filePath" in toolInput) return FileText;
    if ("pattern" in toolInput) return Search;
    if ("url" in toolInput || "query" in toolInput) return Globe;
  }

  return Wrench;
}

// --- Tool Labels ---

export type ToolLabelTense = "active" | "past" | "failure" | "declined";

const REGISTERED_TOOL_NAMES = new Set(Object.keys(TOOL_LABELS));

/** A tool id with a catalogued verb phrase in `TOOL_LABELS`. */
export function isRegisteredToolName(toolName: string): boolean {
  return REGISTERED_TOOL_NAMES.has(toolName);
}

const SUBAGENT_TOOL_PREFIX = "compozy__subagent_";

/** A `compozy__subagent_*` tool with a catalogued verb (S6). */
export function isSubagentToolName(toolName: string): boolean {
  const resolved = resolveRegisteredToolName(toolName);
  return resolved.startsWith(SUBAGENT_TOOL_PREFIX) && REGISTERED_TOOL_NAMES.has(resolved);
}

/**
 * Resolve a canonical registry tool id from a streamed or persisted tool name.
 * Accepts exact ids and the documented hosted-MCP projection; prose remains a title.
 */
export function resolveRegisteredToolName(toolName: string): string {
  const trimmed = toolName.trim();
  if (trimmed === "") {
    return "tool";
  }
  if (REGISTERED_TOOL_NAMES.has(trimmed)) {
    return trimmed;
  }
  const canonical = canonicalCompozyToolName(
    trimmed.replace(/^mcp\.compozy-hosted-tools\.(?=compozy__)/u, "")
  );
  if (canonical.startsWith(COMPOZY_NATIVE_PREFIX) || REGISTERED_TOOL_NAMES.has(canonical)) {
    return canonical;
  }
  return trimmed;
}

/** Free-form provider titles are descriptions, not canonical tool identities. */
export function toolHeadingName(toolName: string): string {
  const resolved = resolveRegisteredToolName(toolName);
  return REGISTERED_TOOL_NAMES.has(resolved) || /^[\p{L}\p{N}_:.-]{1,80}$/u.test(resolved)
    ? resolved
    : "tool";
}

function capitalize(word: string): string {
  return word.length > 0 ? word[0]!.toUpperCase() + word.slice(1) : word;
}

/**
 * Friendly name for a tool id with no catalogued label: drops the `compozy__`
 * and `mcp__<server>__` prefixes, turns separators into spaces, and names the
 * MCP server in parentheses. `mcp__github__create_issue` → "create issue
 * (Github)"; `compozy__config_set` → "config set". The raw id stays one
 * step deeper (tooltips, copied payloads), never on the row itself.
 */
export function humanizeToolId(toolId: string): string {
  const trimmed = canonicalCompozyToolName(toolId.trim());
  let name = trimmed;
  let server: string | null = null;
  if (name.startsWith(MCP_PREFIX)) {
    const [serverSegment = "", ...rest] = name.slice(MCP_PREFIX.length).split("__");
    if (rest.length > 0) {
      server = serverSegment;
      name = rest.join(" ");
    } else {
      name = serverSegment;
    }
  } else if (name.startsWith(COMPOZY_NATIVE_PREFIX)) {
    name = name.slice(COMPOZY_NATIVE_PREFIX.length);
  }
  const words = name.replace(/[_-]+/g, " ").replace(/\s+/g, " ").trim();
  const readable = words.length > 0 ? words : trimmed;
  const serverLabel = server?.replace(/[_-]+/g, " ").trim();
  return serverLabel ? `${readable} (${capitalize(serverLabel)})` : readable;
}

/** Resolves tense-specific labels and keeps unknown prose under a generic tool identity. */
export function getToolLabel(
  toolName: string,
  tense: ToolLabelTense,
  locale: Locale = getLocale()
): string {
  const resolved = resolveRegisteredToolName(toolName);
  const aliases: Record<string, string> = {
    compozy__session_spawn: "compozy__session_create",
    compozy__browser_open: "compozy__browser_navigate",
    compozy__browser_get: "compozy__browser_snapshot",
    compozy__browser_screenshot: "compozy__browser_save_screenshot",
    compozy__clarify: "AskUserQuestion",
    compozy__todo_write: "compozy__plan_update",
    compozy__swarm_member_add: "compozy__swarm_add_member",
    compozy__automation_triggers_create: "compozy__automation_jobs_create",
    compozy__automation_triggers_list: "compozy__automation_jobs_list",
    compozy__automation_triggers_update: "compozy__automation_jobs_update",
    compozy__automation_triggers_delete: "compozy__automation_jobs_delete",
  };
  const key = Object.hasOwn(aliases, resolved) ? aliases[resolved]! : resolved;
  const labels = isRegisteredToolName(key) ? TOOL_LABELS[key] : undefined;
  if (labels) return (labels[tense] ?? labels.failure)({}, { locale });

  const heading = toolHeadingName(toolName);
  // Fallback for unknown tools: a readable name, never the raw id.
  const name =
    heading === "tool" ? m.transcript_tools_generic_tool({}, { locale }) : humanizeToolId(heading);
  switch (tense) {
    case "active":
      if (resolved.startsWith(COMPOZY_NATIVE_PREFIX))
        return m.transcript_tools_using_name({ name }, { locale });
      return m.transcript_tools_running_name({ name }, { locale });
    case "past":
      return m.transcript_tools_used_name({ name }, { locale });
    case "declined":
      return m.transcript_tools_use_name_declined({ name }, { locale });
    case "failure":
      return m.transcript_tools_use_name({ name }, { locale });
  }
}

/**
 * The settled label of a call: its past tense, or its family's "Tried to …"
 * when the call failed and the family names the attempt.
 */
export function getToolSettledLabel(toolName: string, failed: boolean, locale: Locale): string {
  const tried = failed ? TOOL_LABELS[toolName]?.tried?.({}, { locale }) : undefined;
  return tried ?? getToolLabel(toolName, "past", locale);
}

const RAW_TOOL_ID = /^[\w.:-]+$/u;

/**
 * The verb phrase for an approval ask ("Allow the agent to {phrase}?"), or null
 * when the runtime already sent a readable title that should lead as is.
 */
export function toolAskPhrase(toolName: string, locale: Locale): string | null {
  const resolved = resolveRegisteredToolName(toolName);
  const labels = TOOL_LABELS[resolved];
  if (labels) return labels.failure({}, { locale });
  const trimmed = toolName.trim();
  if (trimmed === "" || !RAW_TOOL_ID.test(trimmed) || !/[_]/.test(trimmed)) return null;
  return m.transcript_tools_use_name({ name: humanizeToolId(trimmed) }, { locale });
}

// --- Compact Summary Extractors ---

/**
 * Extract a short summary string from tool input for the collapsed tool-call row preview.
 * Returns undefined if no meaningful summary can be extracted.
 */
export function getToolCompactSummary(
  toolName: string,
  toolInput?: Record<string, unknown>
): string | undefined {
  const fullSummary = getToolFullSummary(toolName, toolInput);
  if (fullSummary === undefined) return undefined;

  return compactSessionSummary(fullSummary, getToolSummaryMaxLength(toolName));
}

function getToolFullSummary(
  toolName: string,
  toolInput?: Record<string, unknown>
): string | undefined {
  if (!toolInput) return undefined;

  switch (toolName) {
    case "Bash":
      return String(toolInput.command ?? "");
    case "Read":
    case "Write":
    case "Edit":
      return String(toolInput.file_path ?? toolInput.filePath ?? "");
    case "Grep":
    case "Glob":
      return String(toolInput.pattern ?? "");
    case "WebSearch":
      return String(toolInput.query ?? "");
    case "WebFetch":
      return String(toolInput.url ?? "");
    case "compozy__terminal_open":
    case "compozy__terminal_exec": {
      const title = toolInput.title;
      return typeof title === "string" && title.trim() !== "" ? title.trim() : undefined;
    }
    default:
      return undefined;
  }
}

function getToolSummaryMaxLength(toolName: string): number {
  return toolName === "Bash" ? 80 : 60;
}
