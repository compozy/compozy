import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/panels";
import { useState, type KeyboardEvent } from "react";

import type { PanelActionResponse, PanelBlock } from "../types";
import { usePanelActionStatus } from "./use-panel-action-status";
import { usePanelBlockHost } from "./use-panel-block-host";

const MENTION_TAIL = /(?:^|\s)@([a-z0-9-]*)$/i;
const MAX_SUGGESTIONS = 8;

function notWokenNote(
  entry: { name?: unknown; reason?: unknown } | null,
  locale: Locale = getLocale()
): string | null {
  if (typeof entry?.name !== "string" || typeof entry.reason !== "string") return null;
  if (entry.reason === "paused") return null;
  const reason =
    entry.reason === "operator_stopped"
      ? m.panels_stopped_by_you({}, { locale })
      : entry.reason.replaceAll("_", " ");
  return m.panels_name_was_not_woken_reason({ name: entry.name, reason }, { locale });
}

/** The warnings and not-woken members that the send action reports. */
function submissionNotes(
  { structured }: PanelActionResponse["result"],
  locale: Locale = getLocale()
): string[] {
  if (!structured || typeof structured !== "object") return [];
  const notes =
    "warnings" in structured && Array.isArray(structured.warnings)
      ? structured.warnings.filter((warning): warning is string => typeof warning === "string")
      : [];
  if (!("not_woken" in structured) || !Array.isArray(structured.not_woken)) return notes;
  for (const entry of structured.not_woken) {
    const note = notWokenNote(entry, locale);
    if (note !== null) notes.push(note);
  }
  return notes;
}

/** The names that complete the `@` mention at the end of the draft. */
function mentionSuggestions(draft: string, mentions: readonly string[]) {
  const mention = MENTION_TAIL.exec(draft);
  if (!mention) return { typed: undefined, suggestions: [] };
  const typed = mention[1] ?? "";
  return {
    typed: mention[1],
    suggestions: mentions.filter(name => name.startsWith(typed)).slice(0, MAX_SUGGESTIONS),
  };
}

function withMention(previous: string, name: string): string {
  const base = previous.replace(/(^|\s)@[a-z0-9-]*$/i, "$1");
  return `${base}${base === "" || base.endsWith(" ") ? "" : " "}@${name} `;
}

/**
 * The `composer` block state: the draft, the mention suggestions and the send. Enter sends;
 * Shift+Enter adds a line. The text stays until the action succeeds.
 */
export function usePanelComposer(block: PanelBlock) {
  const locale = useLocale();

  const { runAction } = usePanelBlockHost();
  const submit = block.submit;
  const status = usePanelActionStatus(submit?.action.id ?? "");
  const initial = block.text ?? "";
  const [draft, setDraft] = useState(initial);
  const [notes, setNotes] = useState<string[]>([]);
  const mentions = block.mentions ?? [];
  const { typed, suggestions } = mentionSuggestions(draft, mentions);
  const text = draft.trim();
  const sending = status?.status === "running";
  const canSend = text !== "" && text !== initial.trim();
  const disabled = !submit?.field || status?.status === "denied";

  const send = async () => {
    if (!submit?.field || !canSend || sending || disabled) return;
    setNotes([]);
    const ran = await runAction(submit.action, {
      fields: { [submit.field]: text },
      onResult: result => setNotes(submissionNotes(result, locale)),
    });
    if (ran) setDraft(initial);
  };

  const insertMention = (name: string) => setDraft(previous => withMention(previous, name));

  return {
    draft,
    setDraft,
    notes,
    mentions,
    suggestions,
    sending,
    canSend,
    disabled,
    send,
    insertMention,
    onKeyDown: (event: KeyboardEvent<HTMLTextAreaElement>) => {
      if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
      event.preventDefault();
      const first = suggestions[0];
      if (first && first !== typed) {
        insertMention(first);
        return;
      }
      void send();
    },
  };
}
