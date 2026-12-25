import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { toast } from "@compozy/ui";

async function writeClipboard(text: string): Promise<void> {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (clipboard === undefined || typeof clipboard.writeText !== "function") {
    throw new Error(m.terminal_clipboard_unavailable({}, { locale: getLocale() }));
  }
  await clipboard.writeText(text);
}

/**
 * Puts the recorded command on the clipboard.
 *
 * Failure is reported; success is silent — the command is already on the
 * screen, and a toast would only confirm what the person just asked for.
 */
export async function copyTerminalJournalCommand(
  command: string,
  write: (text: string) => Promise<void> = writeClipboard
): Promise<boolean> {
  try {
    await write(command);
    return true;
  } catch {
    toast.error(m.terminal_copy_failed({}, { locale: getLocale() }));
    return false;
  }
}

export function terminalJournalOutputSummary(
  outputBytes: number,
  truncated: boolean,
  locale = getLocale()
): string {
  if (outputBytes === 0) return m.terminal_no_output_recorded({}, { locale });
  const count =
    outputBytes === 1
      ? m.terminal_value_byte({ value: outputBytes.toLocaleString(locale) }, { locale })
      : m.terminal_value_bytes({ value: outputBytes.toLocaleString(locale) }, { locale });
  return truncated ? m.terminal_count_cut_off({ count }, { locale }) : count;
}
