import { asRecord, canonicalCompozyToolName } from "./session-terminal-tools";
import type { UIMessage } from "../types";

function output(value: unknown): Record<string, unknown> {
  if (typeof value !== "string") return asRecord(value);
  if (!value.trimStart().startsWith("{") || !value.includes("tab_id")) return {};
  try {
    return asRecord(JSON.parse(value));
  } catch {
    return {};
  }
}

export function browserToolTab(message: UIMessage) {
  const result = message.toolResult;
  if (!result) return null;
  const raw = output(result.rawOutput);
  const browser = canonicalCompozyToolName(message.toolName ?? "").startsWith("compozy__browser_");
  for (const source of [
    raw,
    raw.structuredContent,
    raw.structured,
    raw.raw_output,
    raw.rawOutput,
    result.content,
    result.stdout,
  ]) {
    const record = output(source);
    const id = output(record.browser_artifact).tab_id ?? record.tab_id;
    if (typeof id === "string" && /^brw_[0-9a-z]+$/.test(id)) return id;
  }
  const input = message.toolInput?.tab_id;
  return browser && typeof input === "string" && /^brw_[0-9a-z]+$/.test(input) ? input : null;
}
