// Semantic summary of a settled tool run — the group sentence ("Ran 6 commands,
// edited 2 files, read 3 files") that stands in for the rows behind a
// completed-tools group (ADR-006) or a settled-turn fold. Fixed category order,
// distinct-file counts for edits and reads, and a 2+ minimum before a run may
// collapse. A failure the agent absorbed stays inside the group as information
// ("· 1 failed", ADR-009): it is counted in its category and in `failedCount`,
// never promoted to an alarm. CompozyOS's data layer stays authoritative —
// categories derive from the same tool display the rows show, file identity
// from the tool args the renderers already read.

import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { isDeliberateTerminalTool } from "@/systems/session/lib/session-terminal-tools";
import { resolveToolDisplay } from "@/systems/session/lib/tool-display";
import { leadingCdDir } from "@/systems/session/lib/tool-shell-intent";
import { getToolLabel, isSubagentToolName } from "@/systems/session/lib/tool-labels";

import { toolIdentity } from "@/systems/session/lib/tool-identity";
import type {
  SessionTimelineToolPart,
  SessionTimelineReasoningPart,
} from "./session-timeline.logic";

/** A single tool row collapses into nothing useful; only runs of 2+ fold. */
export const MIN_COLLAPSIBLE_TOOL_GROUP_SIZE = 2;

export type SessionToolSummaryCategory =
  | "command"
  | "edit"
  | "write"
  | "delete"
  | "move"
  | "fetch"
  | "mcp"
  | "task"
  | "read"
  | "list"
  | "search"
  | "subagent"
  | "browser"
  | "tool";

export interface SessionToolGroupSummaryPart {
  category: SessionToolSummaryCategory;
  count: number;
  label: string;
}

export interface SessionToolGroupSummary {
  /** Clauses joined by " · ", e.g. "Ran 2 commands · Edited 3 files". */
  label: string;
  parts: SessionToolGroupSummaryPart[];
  entryCount: number;
  /** Absorbed failures inside the group; the row appends "· N failed" in the same ink. */
  failedCount: number;
  declinedCount?: number;
  timedOutCount?: number;
  canceledCount?: number;
}

/** Fixed presentation order: Ran → Edited → Read → Listed → Searched → subagent tools → Used. */
const CATEGORY_ORDER: readonly SessionToolSummaryCategory[] = [
  "command",
  "edit",
  "write",
  "delete",
  "move",
  "read",
  "list",
  "search",
  "fetch",
  "mcp",
  "task",
  "subagent",
  "browser",
  "tool",
];

/**
 * Only a settled call may disappear into a summary count. Running calls belong
 * to the live row, interrupted calls stay individually visible in the open
 * turn, and deliberate terminal blocks are their own surface. A settled call
 * that failed still counts: the agent kept going, so the group says so.
 */
export function isInternalRead(part: SessionTimelineToolPart) {
  return (
    part.toolVisibility === "internal" &&
    part.toolCategory === "read" &&
    !part.isError &&
    (!part.toolOutcome || part.toolOutcome === "completed" || part.toolOutcome === "success")
  );
}

export function isSummarizableToolPart(part: SessionTimelineToolPart): boolean {
  return (
    part.status === "settled" &&
    !isInternalRead(part) &&
    !isDeliberateTerminalTool(toolIdentity(part))
  );
}

/** A settled call whose result was an error the turn absorbed (ADR-009 "absorbed failure"). */
export function isAbsorbedToolFailure(part: SessionTimelineToolPart): boolean {
  return (
    part.status === "settled" &&
    (part.toolOutcome ? part.toolOutcome === "failed" : part.isError === true)
  );
}

export function classifyToolSummaryCategory(
  part: SessionTimelineToolPart,
  locale: Locale
): SessionToolSummaryCategory {
  const name = toolIdentity(part);
  if (isSubagentToolName(name) || part.toolCategory === "subagent" || part.toolCategory === "agent")
    return "subagent";
  if (name.startsWith("compozy__browser_")) return "browser";
  if (name === "TodoWrite" || name === "compozy__plan_update") return "task";
  if (
    part.toolCategory === "search" ||
    part.toolCategory === "read" ||
    part.toolCategory === "execute"
  ) {
    if (resolveToolDisplay(part, "past", locale).listing) return "list";
  }
  switch (part.toolCategory) {
    case "read":
    case "write":
    case "delete":
    case "move":
    case "edit":
    case "search":
    case "fetch":
    case "task":
      return part.toolCategory;
    case "web":
      return "fetch";
    case "mcp":
      return name.startsWith("compozy__") ? "tool" : "mcp";
  }
  if (name === "Write" || name === "Delete" || name === "Move")
    return name === "Write" ? "write" : name === "Delete" ? "delete" : "move";
  if (name === "WebFetch") return "fetch";
  if (name.startsWith("mcp__") || (part.mcpServer && !name.startsWith("compozy__"))) return "mcp";
  // The same kind the row shows: a title-named shell tool counts as a command,
  // a `cat`/`rg` command as the read or search it performs.
  const display = resolveToolDisplay(part, "past", locale);
  switch (display.kind) {
    case "command":
      return "command";
    case "edit":
      return "edit";
    case "read":
      return display.listing ? "list" : "read";
    case "search":
    case "web":
      return "search";
    default:
      return "tool";
  }
}

// Distinct-file identity for an edit/read entry: the full path its row names,
// whether a tool argument or a shell read carried it (`Read a.ts` and `cat a.ts`
// are one file). A relative shell path resolves against its leading `cd`, so
// `package.json` read in two directories stays two files. Entries with no file
// info count as one unit each so the total never under-reports work.
function entryFileKeys(part: SessionTimelineToolPart, locale: Locale): string[] {
  const display = resolveToolDisplay(part, "past", locale);
  const raw = display.targetKind === "file" ? display.fullTarget : undefined;
  if (typeof raw !== "string") return [];
  const trimmed = raw.trim();
  if (trimmed.length === 0) return [];
  const cwd = typeof part.args.command === "string" ? leadingCdDir(part.args.command) : null;
  return [cwd && !trimmed.startsWith("/") ? `${cwd.replace(/\/+$/u, "")}/${trimmed}` : trimmed];
}

function summaryPartLabel(
  category: SessionToolSummaryCategory,
  count: number,
  locale: Locale
): string {
  switch (category) {
    case "command":
      return (count === 1 ? m.web_chat_command_one : m.web_chat_command_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "edit":
      return (count === 1 ? m.web_chat_edit_one : m.web_chat_edit_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "read":
      return (count === 1 ? m.web_chat_read_one : m.web_chat_read_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "write":
      return (count === 1 ? m.web_chat_write_one : m.web_chat_write_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "delete":
      return (count === 1 ? m.web_chat_delete_one : m.web_chat_delete_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "move":
      return (count === 1 ? m.web_chat_move_one : m.web_chat_move_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "fetch":
      return (count === 1 ? m.web_chat_fetch_one : m.web_chat_fetch_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "mcp":
      return (count === 1 ? m.web_chat_mcp_one : m.web_chat_mcp_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "task":
      return (count === 1 ? m.web_chat_task_one : m.web_chat_task_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "list":
      return (count === 1 ? m.web_chat_list_one : m.web_chat_list_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "search":
      return count === 1
        ? m.web_chat_searched_once({}, { locale })
        : m.web_chat_searched_count_times({ count: count.toLocaleString(locale) }, { locale });
    case "subagent":
      return (count === 1 ? m.web_chat_subagent_one : m.web_chat_subagent_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "browser":
      return (count === 1 ? m.web_chat_browser_one : m.web_chat_browser_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
    case "tool":
      return (count === 1 ? m.web_chat_tool_one : m.web_chat_tool_many)(
        { count: count.toLocaleString(locale) },
        { locale }
      );
  }
}

// One line of clauses, each keeping its capital, joined by the same " · " the
// fold uses — "Ran 6 commands · Edited 2 files · Read app.ts".
function joinSummaryLabels(labels: readonly string[]): string {
  return labels.join(" · ");
}

function fileLeaf(path: string): string {
  return (
    path
      .split("/")
      .filter(segment => segment.length > 0)
      .at(-1) ?? path
  );
}

// A clause that touched exactly one file names it: "Edited styles.css".
function singleFileLabel(
  category: SessionToolSummaryCategory,
  files: ReadonlySet<string> | undefined,
  count: number,
  locale: Locale
): string | null {
  if (count !== 1 || files?.size !== 1) return null;
  const [path] = files;
  if (path === undefined) return null;
  if (category === "edit")
    return m.web_chat_edited_file_leaf({ file_leaf: String(fileLeaf(path)) }, { locale });
  if (category === "read")
    return m.web_chat_read_file_leaf({ file_leaf: String(fileLeaf(path)) }, { locale });
  if (category === "list")
    return m.web_chat_listed_file_leaf({ file_leaf: String(fileLeaf(path)) }, { locale });
  return null;
}

/**
 * Summarize a settled run into category counts, or `null` when fewer than
 * `MIN_COLLAPSIBLE_TOOL_GROUP_SIZE` entries are summarizable. Edited/Read count
 * distinct files; every other category counts calls.
 */
export function summarizeToolGroup(
  entries: readonly SessionTimelineToolPart[],
  locale = getLocale(),
  thoughts?: readonly SessionTimelineReasoningPart[]
): SessionToolGroupSummary | null {
  const summarizable = entries.filter(part =>
    thoughts ? !isInternalRead(part) : isSummarizableToolPart(part)
  );
  if (summarizable.length + (thoughts?.length ?? 0) < MIN_COLLAPSIBLE_TOOL_GROUP_SIZE) {
    return null;
  }

  const countByCategory = new Map<SessionToolSummaryCategory, number>();
  const distinctFilesByCategory = new Map<SessionToolSummaryCategory, Set<string>>();

  for (const part of summarizable) {
    const category = classifyToolSummaryCategory(part, locale);
    if (
      category === "edit" ||
      category === "read" ||
      category === "list" ||
      category === "write" ||
      category === "delete" ||
      category === "move"
    ) {
      const fileKeys = entryFileKeys(part, locale);
      if (fileKeys.length === 0) {
        countByCategory.set(category, (countByCategory.get(category) ?? 0) + 1);
        continue;
      }
      let distinctFiles = distinctFilesByCategory.get(category);
      if (!distinctFiles) {
        distinctFiles = new Set();
        distinctFilesByCategory.set(category, distinctFiles);
      }
      for (const fileKey of fileKeys) {
        distinctFiles.add(fileKey);
      }
      continue;
    }
    countByCategory.set(category, (countByCategory.get(category) ?? 0) + 1);
  }

  for (const [category, distinctFiles] of distinctFilesByCategory) {
    countByCategory.set(category, (countByCategory.get(category) ?? 0) + distinctFiles.size);
  }

  const parts = CATEGORY_ORDER.flatMap(category => {
    if (category === "subagent") {
      const named = subagentSummaryParts(summarizable, locale);
      const remaining =
        (countByCategory.get(category) ?? 0) - named.reduce((n, p) => n + p.count, 0);
      if (remaining)
        named.push({
          category,
          count: remaining,
          label: summaryPartLabel(category, remaining, locale),
        });
      return named;
    }
    const count = countByCategory.get(category) ?? 0;
    if (count === 0) return [];
    const label =
      singleFileLabel(category, distinctFilesByCategory.get(category), count, locale) ??
      summaryPartLabel(category, count, locale);
    return [{ category, count, label }];
  });

  const labels = parts.map(part => part.label);
  if (thoughts) {
    if (thoughts.length)
      labels.push(
        (thoughts.length === 1 ? m.web_chat_thoughts_one : m.web_chat_thoughts_many)(
          { count: thoughts.length.toLocaleString(locale) },
          { locale }
        )
      );
    const running = summarizable.filter(tool => tool.status === "running").length;
    const stopped = summarizable.filter(
      tool => tool.status === "interrupted" && tool.toolOutcome !== "canceled"
    ).length;
    if (running) labels.push(m.web_chat_running_running({ running }, { locale }));
    if (thoughts.some(part => part.state === "running" || part.state === "streaming"))
      labels.push(m.web_chat_thinking({}, { locale }));
    if (stopped) labels.push(m.web_chat_stopped_stopped({ stopped }, { locale }));
  }
  return {
    label: joinSummaryLabels(labels),
    declinedCount: summarizable.filter(part => part.toolOutcome === "declined").length,
    timedOutCount: summarizable.filter(part => part.toolOutcome === "timed_out").length,
    canceledCount: summarizable.filter(part => part.toolOutcome === "canceled").length,
    parts,
    entryCount: summarizable.length,
    failedCount: summarizable.filter(isAbsorbedToolFailure).length,
  };
}

/**
 * Subagent tools speak per tool, in their own verb (S6, UT-W09, COPY.md
 * "Subagent Terms"): repeats add "… 2 times"; a tool whose every call failed
 * reads "Tried to check subagent capabilities".
 */
function subagentSummaryParts(
  parts: readonly SessionTimelineToolPart[],
  locale: Locale
): SessionToolGroupSummaryPart[] {
  const byTool = new Map<string, { count: number; succeeded: number }>();
  for (const part of parts) {
    const name = toolIdentity(part);
    if (!isSubagentToolName(name)) continue;
    const entry = byTool.get(name) ?? { count: 0, succeeded: 0 };
    entry.count += 1;
    const failedOrBlocked =
      isAbsorbedToolFailure(part) ||
      part.toolOutcome === "declined" ||
      part.toolOutcome === "timed_out" ||
      part.toolOutcome === "canceled";
    if (!failedOrBlocked) entry.succeeded += 1;
    byTool.set(name, entry);
  }
  return [...byTool].map(([name, { count, succeeded }]) => ({
    category: "subagent" as const,
    count,
    label:
      succeeded === 0
        ? m.web_chat_tried_to_get_tool_label(
            {
              get_tool_label: String(getToolLabel(name, "failure", locale)),
            },
            { locale }
          )
        : count === 1
          ? getToolLabel(name, "past", locale)
          : m.web_chat_get_tool_label_count_times(
              {
                get_tool_label: String(getToolLabel(name, "past", locale)),
                count,
              },
              { locale }
            ),
  }));
}

/** The "· N failed" suffix a group or fold appends after its sentence; `null` when nothing failed. */
export function summaryFailureSuffix(
  summary: SessionToolGroupSummary | null,
  locale: Locale
): string | null {
  if (!summary || summary.failedCount === 0) return null;
  return m.web_chat_failed_count_failed({ failed_count: summary.failedCount }, { locale });
}
