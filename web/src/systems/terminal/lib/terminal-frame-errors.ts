import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { decodeTerminalServerFrame } from "./terminal-wire";

export function readTerminalFrame(
  data: unknown,
  locale: Locale,
  report: (cause: unknown, fallback: string) => void
) {
  if (!(data instanceof ArrayBuffer) && !(data instanceof Uint8Array)) {
    const message = m.terminal_the_terminal_stream_sent_a_non_binary_frame({}, { locale });
    report(new Error(message), message);
    return null;
  }
  try {
    return decodeTerminalServerFrame(data, locale);
  } catch (cause) {
    report(cause, m.terminal_the_terminal_stream_sent_a_frame_this_client({}, { locale }));
    return null;
  }
}

export function terminalAttachTimeout(attempts: number, locale: Locale) {
  return {
    code: "attach_timeout",
    message: m.terminal_the_terminal_did_not_connect_after_value_attempts(
      { value: attempts },
      { locale }
    ),
  } as const;
}
