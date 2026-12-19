import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Spinner } from "@compozy/ui";

import type { TerminalStreamStatus } from "../lib/terminal-protocol-client";

/**
 * What the connection is doing, said once and quietly.
 *
 * Three states share this line because they are the same fact to a reader: the
 * screen is not live yet. It never fills the grid with placeholder content —
 * waiting is not allowed to look like output — and it says nothing at all once
 * the stream is connected.
 */
const statusCopyForLocale = (
  locale = getLocale()
): Partial<Record<TerminalStreamStatus, string>> => ({
  connecting: m.terminal_connecting({}, { locale }),
  reconnecting: m.terminal_reconnecting({}, { locale }),
  // The screen is being rebuilt from the server after skipped output.
  resyncing: m.terminal_catching_up({}, { locale }),
});

export function TerminalConnectingLine({ status }: { status: TerminalStreamStatus }) {
  const locale = useLocale();

  const label = statusCopyForLocale(locale)[status];
  if (!label) return null;
  return (
    <div
      className="flex items-center gap-2 px-3.5 py-2.5 text-eyebrow text-subtle"
      data-status={status}
      data-testid="terminal-connecting"
      role="status"
    >
      <Spinner aria-hidden="true" className="size-3" />
      {label}
    </div>
  );
}
