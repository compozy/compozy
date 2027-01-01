/** One recorded change of the memory, as the person reads it. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { queryOptions } from "@tanstack/react-query";

import {
  fetchAgentMemoryChanges,
  type AgentMemoryScope,
} from "../adapters/agent-memory-changes-api";
import type { AgentMemoryChange, AgentMemoryEntry, AgentMemorySource } from "../types";
import { parseMemoryFile } from "./agent-memory-notes";
import { agentKeys } from "./query-keys";

export function agentMemoryChangesOptions(name: string, scope: AgentMemoryScope) {
  return queryOptions({
    queryKey: agentKeys.memoryChanges(name, scope.workspace, scope.profile),
    queryFn: ({ signal }) => fetchAgentMemoryChanges(name, scope, signal),
    staleTime: 30_000,
  });
}

export type MemoryLineFate = "added" | "removed" | "archived" | "restored" | "forgotten";

export interface MemoryChangeLine {
  id: string;
  fate: MemoryLineFate;
  text: string;
}

/** Takes one copy of a line out of the list, and says if it was there. */
function take(lines: string[], line: string) {
  const index = lines.indexOf(line);
  if (index >= 0) lines.splice(index, 1);
  return index >= 0;
}

function noteText(line: string) {
  return parseMemoryFile(line).notes[0]?.text ?? line;
}

/**
 * Only the lines that this change touched. A line that left the notes and entered the archive
 * reads once, as a move, and the same applies to a line that came back.
 */
export function memoryChangeLines(change: AgentMemoryChange): MemoryChangeLine[] {
  const archived = [...change.archive_after];
  const unarchived = [...change.archive_before];
  const lines: { fate: MemoryLineFate; line: string }[] = [
    ...change.before.map(line => ({
      fate: take(archived, line) ? ("archived" as const) : ("removed" as const),
      line,
    })),
    ...change.after.map(line => ({
      fate: take(unarchived, line) ? ("restored" as const) : ("added" as const),
      line,
    })),
    ...archived.map(line => ({ fate: "archived" as const, line })),
    ...unarchived.map(line => ({ fate: "forgotten" as const, line })),
  ].filter(({ line }) => line.trim() !== "");
  const texts = lines.map(({ line }) => noteText(line));
  return lines.map(({ fate, line }, index) => ({
    id: `${index}-${fate}`,
    fate,
    // Two lines with the same words differ in the date, the place or the kind: show all of it.
    text: texts.filter(text => text === texts[index]).length > 1 ? line : texts[index]!,
  }));
}

export function memoryLineLabel(fate: MemoryLineFate, locale: Locale) {
  switch (fate) {
    case "added":
      return m.agent_editors_memory_line_added({}, { locale });
    case "removed":
      return m.agent_editors_memory_line_removed({}, { locale });
    case "archived":
      return m.agent_editors_memory_line_archived({}, { locale });
    case "restored":
      return m.agent_editors_memory_line_restored({}, { locale });
    case "forgotten":
      return m.agent_editors_memory_line_forgotten({}, { locale });
  }
}

export function memoryChangeTitle(kind: string, locale: Locale) {
  switch (kind) {
    case "add":
      return m.agent_editors_memory_change_add({}, { locale });
    case "edit":
      return m.agent_editors_memory_change_edit({}, { locale });
    case "remove":
      return m.agent_editors_memory_change_remove({}, { locale });
    case "archive":
      return m.agent_editors_memory_change_archive({}, { locale });
    case "merge":
      return m.agent_editors_memory_change_merge({}, { locale });
    case "rollback":
      return m.agent_editors_memory_change_rollback({}, { locale });
    case "undo":
      return m.agent_editors_memory_change_undo({}, { locale });
    default:
      return m.agent_editors_memory_change_other({}, { locale });
  }
}

export function memoryChangeAuthor(author: string, agentLabel: string, locale: Locale) {
  if (author === "operator") return m.agent_editors_memory_author_operator({}, { locale });
  if (author === "agent") return agentLabel;
  return m.agent_editors_memory_author_daemon({}, { locale });
}

/** What the lines alone do not say: why two notes became one, or why there is no line. */
export function memoryChangeHint(change: AgentMemoryChange, lines: number, locale: Locale) {
  if (change.kind === "merge") {
    if (lines === 0) return m.agent_editors_memory_merge_source_hint({}, { locale });
    const joined = m.agent_editors_memory_merge_hint({}, { locale });
    return change.can_undo
      ? `${joined} ${m.agent_editors_memory_merge_undo_hint({}, { locale })}`
      : joined;
  }
  return lines === 0 ? m.agent_editors_memory_change_layout({}, { locale }) : undefined;
}

/** The reason of the daemon in the words of the person. */
export function memoryUndoReason(reason: string | undefined, locale: Locale) {
  switch (reason) {
    case "memory_changed_again":
      return m.agent_editors_memory_undo_changed({}, { locale });
    case "memory_already_back":
      return m.agent_editors_memory_undo_already({}, { locale });
    case "agent_memory_budget_exceeded":
      return m.agent_editors_memory_undo_full({}, { locale });
    default:
      return undefined;
  }
}

/** Why a change has no Undo. The record of an undo needs no reason: its title says it. */
export function memoryUndoRefusal(change: AgentMemoryChange, locale: Locale) {
  if (change.undone) return m.agent_editors_memory_undo_already({}, { locale });
  if (change.can_undo || change.kind === "undo") return undefined;
  return (
    memoryUndoReason(change.undo_reason, locale) ??
    m.agent_editors_memory_undo_refused({}, { locale })
  );
}

/** Each source of a note. An older daemon sends only the first one, on the entry. */
export function memoryEntrySources(entry: AgentMemoryEntry): readonly AgentMemorySource[] {
  if (entry.sources?.length) return entry.sources;
  return entry.learned ? [{ session_id: entry.session_id, turn_id: entry.turn_id }] : [];
}

/** A note that came with an agent from another app, and that no session here taught. */
export function isImportedEntry(entry: AgentMemoryEntry | undefined) {
  return Boolean(entry && !entry.learned && entry.sources?.some(source => source.import_id));
}
