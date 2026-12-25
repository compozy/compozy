import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast, type TerminalViewHandle } from "@compozy/ui";
import {
  useState,
  type ClipboardEvent,
  type DragEvent,
  type KeyboardEvent,
  type RefObject,
} from "react";

import {
  containsTerminalControl,
  pasteNeedsConfirmation,
  terminalDropText,
} from "../lib/terminal-paste";

export async function copyTerminalText(text: string) {
  if (!text) return;
  await navigator.clipboard.writeText(text);
}

export function useTerminalClipboard(
  handleRef: RefObject<TerminalViewHandle | null>,
  readOnly: boolean,
  shell: string,
  nativePath?: (file: File) => string
) {
  const locale = useLocale();
  const [pending, setPending] = useState<{ text: string; owner: TerminalViewHandle } | null>(null);
  function copy(text: string) {
    void copyTerminalText(text).catch(() => toast.error(m.terminal_copy_failed({}, { locale })));
  }
  function requestPaste(text: string) {
    const owner = handleRef.current;
    if (!owner || readOnly) return;
    if (!text) return owner.focus();
    if (containsTerminalControl(text)) {
      toast.error(m.terminal_paste_control_characters({}, { locale }));
      owner.focus();
      return;
    }
    if (pasteNeedsConfirmation(text)) setPending({ text, owner });
    else {
      owner.paste(text);
      owner.focus();
    }
  }
  async function paste() {
    const owner = handleRef.current;
    if (readOnly || !owner) return;
    try {
      const text = await navigator.clipboard.readText();
      if (owner === handleRef.current) requestPaste(text);
    } catch {
      toast.error(m.terminal_clipboard_unavailable({}, { locale }));
      owner.focus();
    }
  }
  function cancel() {
    setPending(null);
    if (pending?.owner === handleRef.current) pending?.owner.focus();
  }
  function confirm() {
    if (pending && !readOnly && pending.owner === handleRef.current)
      pending.owner.paste(pending.text);
    cancel();
  }
  function onPasteCapture(event: ClipboardEvent) {
    event.preventDefault();
    event.stopPropagation();
    if (!readOnly) requestPaste(event.clipboardData.getData("text/plain"));
  }
  function onKeyDownCapture(event: KeyboardEvent) {
    if (
      event.nativeEvent.isComposing ||
      event.altKey ||
      event.metaKey ||
      !event.ctrlKey ||
      !event.shiftKey
    )
      return;
    const key = event.key.toLowerCase();
    if (key !== "c" && key !== "v") return;
    event.preventDefault();
    event.stopPropagation();
    if (key === "c") copy(handleRef.current?.getSelection() ?? "");
    else void paste();
  }
  function onDragOver(event: DragEvent) {
    event.preventDefault();
    event.stopPropagation();
    event.dataTransfer.dropEffect = readOnly ? "none" : "copy";
  }
  function onDrop(event: DragEvent) {
    event.preventDefault();
    event.stopPropagation();
    if (readOnly) return;
    const text = terminalDropText(event.dataTransfer, shell, nativePath);
    if (text) requestPaste(text);
    else toast.error(m.terminal_drop_unavailable({}, { locale }));
  }
  return {
    copy,
    paste,
    confirm,
    pending: readOnly ? null : pending,
    cancel,
    handlers: { onPasteCapture, onKeyDownCapture, onDragOver, onDrop },
  };
}
