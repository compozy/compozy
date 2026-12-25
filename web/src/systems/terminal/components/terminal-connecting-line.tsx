import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { cn, Spinner } from "@compozy/ui";
import type { ComponentProps, ReactNode } from "react";

import { TERMINAL_ENTER_CLASS } from "../lib/terminal-motion";
import type { TerminalStreamStatus } from "../lib/terminal-protocol-client";

const statusCopyForLocale = (locale: Locale): Partial<Record<TerminalStreamStatus, string>> => ({
  connecting: m.terminal_connecting({}, { locale }),
  reconnecting: m.terminal_reconnecting({}, { locale }),
  // The screen is being rebuilt from the server after skipped output.
  resyncing: m.terminal_catching_up({}, { locale }),
});

/** The line itself, without its announcement: it stands where the prompt will be. */
export function TerminalWaitingLine({ children }: { children: ReactNode }) {
  return (
    <span className="flex min-w-0 items-center gap-2 p-3 text-small-body text-subtle">
      <Spinner aria-hidden="true" className="size-3 shrink-0" />
      <span className="min-w-0 truncate">{children}</span>
    </span>
  );
}

/**
 * The first connection, said once and quietly.
 *
 * It never fills the grid with placeholder content: waiting is not allowed to look like output.
 */
export function TerminalConnectingLine({ status }: { status: TerminalStreamStatus }) {
  const locale = useLocale();

  const label = statusCopyForLocale(locale)[status];
  if (!label) return null;
  return (
    <div data-status={status} data-testid="terminal-connecting" role="status">
      <TerminalWaitingLine>{label}</TerminalWaitingLine>
    </div>
  );
}

/** A small plate over live output. It needs its own ground, because text runs under it. */
export function TerminalOverlayMark({ className, ...props }: ComponentProps<"div">) {
  return (
    <div
      className={cn(
        "flex max-w-full items-center gap-2 rounded-pill border border-line bg-canvas px-2.5 py-1 text-eyebrow text-fg-2 shadow-pop",
        TERMINAL_ENTER_CLASS,
        className
      )}
      role="status"
      {...props}
    />
  );
}

/** The connection lost its place under a screen that a person can still read. */
export function TerminalConnectionMark({ status }: { status: TerminalStreamStatus }) {
  const locale = useLocale();

  const label = statusCopyForLocale(locale)[status];
  if (!label) return null;
  return (
    <TerminalOverlayMark data-status={status} data-testid="terminal-connecting">
      <Spinner aria-hidden="true" className="size-3 shrink-0" />
      {label}
    </TerminalOverlayMark>
  );
}
