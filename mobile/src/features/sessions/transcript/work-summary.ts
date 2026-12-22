import { leadingCdDir } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_tools";

import { countText, formatCount, type CountMessages } from "./messages";
import { changedFile, type ToolCallState, type ToolCallView } from "./tool-call-model";
import { isNativeTool, toolWords } from "./tool-identity";
import { groupBy } from "./values";

/** What a group of calls counts, in the order of its sentence. */
const GROUPS = [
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
  "tool",
] as const;
type Group = (typeof GROUPS)[number];

/** A search has no object to count, so its sentence says how many times. */
const GROUP_MESSAGES: Record<Exclude<Group, "search">, CountMessages> = {
  command: { one: m.mobile_tools_group_command_one, other: m.mobile_tools_group_command_other },
  edit: { one: m.mobile_tools_group_edit_one, other: m.mobile_tools_group_edit_other },
  write: { one: m.mobile_tools_group_write_one, other: m.mobile_tools_group_write_other },
  delete: { one: m.mobile_tools_group_delete_one, other: m.mobile_tools_group_delete_other },
  move: { one: m.mobile_tools_group_move_one, other: m.mobile_tools_group_move_other },
  read: { one: m.mobile_tools_group_read_one, other: m.mobile_tools_group_read_other },
  list: { one: m.mobile_tools_group_list_one, other: m.mobile_tools_group_list_other },
  fetch: { one: m.mobile_tools_group_fetch_one, other: m.mobile_tools_group_fetch_other },
  mcp: { one: m.mobile_tools_group_mcp_one, other: m.mobile_tools_group_mcp_other },
  task: { one: m.mobile_tools_group_plan_one, other: m.mobile_tools_group_plan_other },
  subagent: { one: m.mobile_tools_group_subagent_one, other: m.mobile_tools_group_subagent_other },
  tool: { one: m.mobile_tools_group_tool_one, other: m.mobile_tools_group_tool_other },
};
const THOUGHTS: CountMessages = {
  one: m.mobile_tools_group_thought_one,
  other: m.mobile_tools_group_thought_other,
};

function groupText(group: Group, count: number, locale: Locale): string {
  if (group !== "search") return countText(GROUP_MESSAGES[group], count, locale);
  return count === 1
    ? m.mobile_tools_group_search_once({}, { locale })
    : m.mobile_tools_group_search_times({ count: formatCount(count, locale) }, { locale });
}

/** Groups that count distinct files. One file alone gives its name. */
const FILE_GROUPS: ReadonlySet<Group> = new Set([
  "edit",
  "read",
  "list",
  "write",
  "delete",
  "move",
]);
const ONE_FILE = {
  edit: m.mobile_tools_group_edited_name,
  read: m.mobile_tools_group_read_name,
  list: m.mobile_tools_group_listed_name,
};

/** The sentence that names the file. A write, a delete, and a move have none. */
function namedText(group: Group, path: string, locale: Locale): string | null {
  if (group !== "edit" && group !== "read" && group !== "list") return null;
  return ONE_FILE[group]({ name: leafOf(path) }, { locale });
}

const DIRECT_CATEGORIES: ReadonlySet<string> = new Set([
  "read",
  "write",
  "delete",
  "move",
  "edit",
  "search",
  "fetch",
  "task",
]);
const GROUP_OF_NAME: Readonly<Record<string, Group>> = {
  TodoWrite: "task",
  compozy__plan_update: "task",
  Write: "write",
  Delete: "delete",
  Move: "move",
  WebFetch: "fetch",
};

function groupOf(call: ToolCallView): Group {
  const { name, category, kind } = call;
  if (name.startsWith("compozy__subagent_") || category === "subagent" || category === "agent") {
    return "subagent";
  }
  const named = GROUP_OF_NAME[name];
  if (named === "task") return named;
  if (kind === "list") return "list";
  if (DIRECT_CATEGORIES.has(category)) return category as Group;
  if (category === "web") return "fetch";
  if (named) return named;
  if (kind === "plug") return "mcp";
  if (isNativeTool(name)) return "tool";
  switch (kind) {
    case "command":
    case "edit":
    case "read":
    case "search":
      return kind;
    case "web":
      return "search";
    default:
      return "tool";
  }
}

/** The file that a call names. A path of a shell command starts at its leading `cd`. */
function fileKey(call: ToolCallView): string | null {
  const { targetKind, fullTarget } = call.description;
  if (targetKind !== "file" || !fullTarget) return null;
  const folder = call.command && !fullTarget.startsWith("/") ? leadingCdDir(call.command) : null;
  return folder ? `${folder.replace(/\/+$/u, "")}/${fullTarget}` : fullTarget;
}

const leafOf = (path: string) => path.split("/").filter(Boolean).at(-1) ?? path;

function groupLabel(group: Group, calls: readonly ToolCallView[], locale: Locale): string {
  if (!FILE_GROUPS.has(group)) return groupText(group, calls.length, locale);
  const files = new Set<string>();
  let unnamed = 0;
  for (const call of calls) {
    const key = fileKey(call);
    if (key) files.add(key);
    else unnamed += 1;
  }
  const count = files.size + unnamed;
  const [only] = files;
  const named = count === 1 && only ? namedText(group, only, locale) : null;
  return named ?? groupText(group, count, locale);
}

const BLOCKED: ReadonlySet<ToolCallState> = new Set([
  "failed",
  "declined",
  "timed-out",
  "canceled",
]);

/** Subagent tools keep their own words: "Delegated a subagent 2 times". */
function subagentLabels(calls: readonly ToolCallView[], locale: Locale): string[] {
  const labels: string[] = [];
  const unnamed: ToolCallView[] = [];
  for (const [name, same] of groupBy(calls, call => call.name)) {
    const words = name.startsWith("compozy__subagent_") ? toolWords(name) : null;
    if (!words) {
      unnamed.push(...same);
      continue;
    }
    const blocked = same.every(call => BLOCKED.has(call.state));
    const label = ((blocked && words.tried) || words.past)({}, { locale });
    const count = formatCount(same.length, locale);
    labels.push(
      blocked || same.length === 1
        ? label
        : m.mobile_tools_group_label_times({ label, count }, { locale })
    );
  }
  if (unnamed.length > 0) labels.push(groupText("subagent", unnamed.length, locale));
  return labels;
}

/** Outcomes that the sentence adds at its end. A failure that the agent absorbed is one of them. */
const OUTCOMES = [
  ["running", m.mobile_tools_count_running],
  ["stopped", m.mobile_tools_count_stopped],
  ["declined", m.mobile_tools_count_declined],
  ["timed-out", m.mobile_tools_count_timed_out],
  ["canceled", m.mobile_tools_count_canceled],
  ["failed", m.mobile_tools_count_failed],
] as const satisfies readonly (readonly [ToolCallState, unknown])[];

/** What a run of work did: "Ran 6 commands · Edited 2 files · 1 failed". Empty without work. */
export function workSummary(
  calls: readonly ToolCallView[],
  thoughts: number,
  locale: Locale
): string {
  const byGroup = groupBy(calls, groupOf);
  const labels = GROUPS.flatMap(group => {
    const same = byGroup.get(group);
    if (!same) return [];
    return group === "subagent" ? subagentLabels(same, locale) : [groupLabel(group, same, locale)];
  });
  if (thoughts > 0) labels.push(countText(THOUGHTS, thoughts, locale));
  for (const [state, message] of OUTCOMES) {
    const count = calls.filter(call => call.state === state).length;
    if (count > 0) labels.push(message({ count: formatCount(count, locale) }, { locale }));
  }
  return labels.join(" · ");
}

export interface ChangedFile {
  path: string;
  additions: number;
  deletions: number;
  /** The size of one of the edits is not known, so the counts say less than the change. */
  partial?: true;
}

type DiffSize = Omit<ChangedFile, "path">;
const NO_CHANGE: DiffSize = { additions: 0, deletions: 0 };

/** The files that a turn changed. Two edits of one file give one entry. */
export function changedFiles(calls: readonly ToolCallView[]): ChangedFile[] {
  const byPath = new Map<string, ChangedFile>();
  for (const call of calls) {
    const edit = changedFile(call);
    if (!edit) continue;
    const { path } = edit;
    byPath.set(path, { path, ...diffTotal([byPath.get(path) ?? NO_CHANGE, edit]) });
  }
  return [...byPath.values()];
}

/** The size of a change over several files. */
export function diffTotal(files: readonly DiffSize[]): DiffSize {
  return files.reduce<DiffSize>(
    (total, file) => ({
      additions: total.additions + file.additions,
      deletions: total.deletions + file.deletions,
      ...(total.partial || file.partial ? { partial: true as const } : {}),
    }),
    NO_CHANGE
  );
}
