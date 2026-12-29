import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_tools";

// The pure address module, not the barrel: the barrel carries the Browser window, which a
// transcript line must not load.
import { browserLocation } from "@/systems/browser/lib/browser-address";

import type { UIMessage } from "../types";
import { compactSessionSummary } from "./session-summary";
import { asRecord } from "./session-terminal-tools";
import { toolArguments, toolIdentity } from "./tool-identity";

/** The page of one browser call in the transcript. */
export interface BrowserToolStep {
  tabId: string;
  /** Empty when the page has no title of its own. */
  title: string;
  url: string;
  /** The stored image of a screenshot call. */
  artifactId: string | null;
  /** A private page. It exists only while its tab is open. */
  ephemeral: boolean;
}

const PAGE_LIMIT = 120;
const PRIVATE_PROFILE = "incognito";
const TAB_ID = /^brw_[0-9a-z]+$/;
const ARTIFACT_ID = /^bart_[0-9A-Za-z]+$/;

// Replay adds a ToolResult envelope to the six provider levels read by the daemon.
const PROVIDER_DEPTH = 6;
const OUTPUT_KEYS = [
  "structuredContent",
  "structured",
  "raw_output",
  "rawOutput",
  "result",
  "content",
  "text",
];

function output(value: unknown): unknown {
  if (typeof value !== "string") return value;
  const start = value.trimStart()[0];
  if ((start !== "{" && start !== "[") || !value.includes("tab_id")) return null;
  try {
    return JSON.parse(value);
  } catch {
    return null;
  }
}

function text(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function matching(value: unknown, pattern: RegExp): string | null {
  return typeof value === "string" && pattern.test(value) ? value : null;
}

function step(
  tabId: string,
  record: Record<string, unknown>,
  input: Record<string, unknown>
): BrowserToolStep {
  const title = text(record.title);
  return {
    tabId,
    title: /^https?:\/\//i.test(title) ? "" : title,
    url: text(record.url) || text(input.url),
    artifactId: matching(record.artifact_id, ARTIFACT_ID),
    ephemeral:
      input.ephemeral === true ||
      record.ephemeral === true ||
      record.browser_profile === PRIVATE_PROFILE,
  };
}

function findStep(
  value: unknown,
  input: Record<string, unknown>,
  depth: number
): BrowserToolStep | null {
  if (!depth || value == null) return null;
  if (typeof value === "string") return findStep(output(value), input, depth - 1);
  if (Array.isArray(value)) {
    for (const item of value) {
      const found = findStep(item, input, depth - 1);
      if (found) return found;
    }
    return null;
  }
  const record = asRecord(value);
  const artifact = asRecord(output(record.browser_artifact));
  const nested = matching(artifact.tab_id, TAB_ID);
  if (nested) return step(nested, artifact, input);
  const tabId = matching(record.tab_id, TAB_ID);
  if (tabId) return step(tabId, record, input);
  for (const key of OUTPUT_KEYS) {
    const found = findStep(record[key], input, depth - 1);
    if (found) return found;
  }
  return null;
}

/** Reads the page that a settled call used, or `null` when the call names no tab. */
export function browserToolStep(message: UIMessage): BrowserToolStep | null {
  const result = message.toolResult;
  if (!result || !toolIdentity(message).startsWith("compozy__browser_")) return null;
  const input = toolArguments(message.toolInput);
  const found =
    findStep(message.details?.page, input, 1) ??
    findStep(result.rawOutput, input, PROVIDER_DEPTH + 1) ??
    findStep(result.content, input, PROVIDER_DEPTH) ??
    findStep(result.stdout, input, PROVIDER_DEPTH);
  if (found) return found;
  const tabId = matching(input.tab_id, TAB_ID);
  return tabId ? step(tabId, {}, input) : null;
}

export function browserStepHost(step: Pick<BrowserToolStep, "url">): string | null {
  return browserLocation(step.url).host || null;
}

type Verb = (_: Record<string, never>, options: { locale: Locale }) => string;
type Verbs = Record<"active" | "past", Verb>;

const opened: Verbs = { active: m.transcript_tools_opening, past: m.transcript_tools_opened };
const read: Verbs = { active: m.transcript_tools_reading, past: m.transcript_tools_read };
const captured: Verbs = {
  active: m.transcript_tools_browser_capturing,
  past: m.transcript_tools_browser_captured,
};
const clicked: Verbs = {
  active: m.transcript_tools_browser_clicking,
  past: m.transcript_tools_browser_clicked,
};
const used: Verbs = { active: m.transcript_tools_browser_using, past: m.transcript_tools_used };

/** Verbs that take the page as their object. Without a page the catalogued phrase stays. */
const PAGE_VERBS = new Map<string, Verbs>([
  ["compozy__browser_open", opened],
  ["compozy__browser_navigate", opened],
  [
    "compozy__browser_close",
    { active: m.transcript_tools_browser_closing, past: m.transcript_tools_browser_closed },
  ],
  [
    "compozy__browser_reopen",
    { active: m.transcript_tools_browser_reopening, past: m.transcript_tools_browser_reopened },
  ],
  ["compozy__browser_get", read],
  ["compozy__browser_snapshot", read],
  ["compozy__browser_screenshot", captured],
  ["compozy__browser_save_screenshot", captured],
]);

/** "Opened Radio Group" or "Opened ui.example.com/radio": the verb with its page. */
export function browserStepDisplay(
  toolName: string,
  args: Record<string, unknown>,
  page: string | undefined,
  tense: "active" | "past",
  locale: Locale
): { verb: string; target: string; fullTarget: string; targetKind: "text" } | null {
  const verbs =
    toolName === "compozy__browser_act"
      ? args.action === "click"
        ? clicked
        : used
      : PAGE_VERBS.get(toolName);
  if (!verbs || !page) return null;
  return {
    verb: verbs[tense]({}, { locale }),
    target: compactSessionSummary(browserLocation(page).path || page, PAGE_LIMIT),
    fullTarget: page,
    targetKind: "text",
  };
}
