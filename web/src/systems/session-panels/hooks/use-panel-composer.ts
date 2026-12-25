import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/panels";
import { useState, type KeyboardEvent } from "react";
import { isImeKey } from "@compozy/ui";

import { mentionSuggestions, withMention } from "../lib/panel-mentions";
import type { PanelActionResponse, PanelBlock } from "../types";
import { usePanelActionStatus } from "./use-panel-action-status";
import { usePanelBlockHost } from "./use-panel-block-host";
import { usePanelDraft, type PanelDraftSlot } from "./use-panel-draft";

function notWokenNote(
  entry: { name?: unknown; reason?: unknown } | null,
  locale: Locale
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
function submissionNotes({ structured }: PanelActionResponse["result"], locale: Locale): string[] {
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

/**
 * The `composer` block state: the draft, the mention suggestions and the send. Enter sends;
 * Shift+Enter adds a line. The text stays until the action succeeds, and a text that changed during
 * the send stays after it. A block that is older than the current revision sends nothing.
 */
export function usePanelComposer(block: PanelBlock, slot: PanelDraftSlot) {
  const locale = useLocale();

  const { runAction, actionsDisabled } = usePanelBlockHost();
  const submit = block.submit;
  const status = usePanelActionStatus(submit?.action.id ?? "");
  const { text: draft, setText: setDraft, submit: takeDraft } = usePanelDraft(slot);
  const [notes, setNotes] = useState<string[]>([]);
  const mentions = block.mentions ?? [];
  const { typed, suggestions } = mentionSuggestions(draft, mentions);
  const text = draft.trim();
  const sending = status?.status === "running";
  const canSend = text !== "" && text !== slot.start.trim() && !actionsDisabled;
  const disabled = !submit?.field || status?.status === "denied";

  /** True when the action accepted the text. */
  const send = async (): Promise<boolean> => {
    if (!submit?.field || !canSend || sending || disabled) return false;
    setNotes([]);
    const accepted = takeDraft();
    const ran = await runAction(submit.action, {
      fields: { [submit.field]: text },
      onResult: result => setNotes(submissionNotes(result, locale)),
    });
    if (ran) accepted();
    return ran;
  };

  const insertMention = (name: string) => setDraft(withMention(draft, name));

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
      if (event.key !== "Enter" || event.shiftKey || isImeKey(event)) return;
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
