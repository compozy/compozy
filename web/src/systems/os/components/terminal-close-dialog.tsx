import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";
import { useAtom } from "@xstate/store-react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  ScrollArea,
} from "@compozy/ui";
import type { TerminalActivity } from "@/systems/terminal";
import type { TerminalWindowClose } from "../lib/terminal-window-close";

const formatters = new Map<string, { count: Intl.NumberFormat; labels: Intl.ListFormat }>();

function closeFormatters(locale: string) {
  let cached = formatters.get(locale);
  if (!cached) {
    cached = {
      count: new Intl.NumberFormat(locale),
      labels: new Intl.ListFormat(locale, { type: "unit", style: "short" }),
    };
    formatters.set(locale, cached);
  }
  return cached;
}

function activityLabel(
  reason: TerminalActivity["reasons"][number],
  locale: ReturnType<typeof useLocale>
) {
  switch (reason) {
    case "foreground_process":
      return m.shell_terminal_foreground_process({}, { locale });
    case "subprocess":
      return m.shell_terminal_subprocess({}, { locale });
    case "shell_command":
      return m.shell_terminal_command_in_progress({}, { locale });
    case "pending_input":
      return m.shell_terminal_pending_input({}, { locale });
    case "recording":
      return m.shell_terminal_recording_in_progress({}, { locale });
    case "unverified":
      return m.shell_terminal_activity_unverified({}, { locale });
  }
}

function activityLabels(
  reasons: readonly TerminalActivity["reasons"][number][],
  locale: ReturnType<typeof useLocale>
) {
  const result: string[] = [];
  const foreground = reasons.includes("foreground_process");
  for (const reason of reasons) {
    if (reason !== "shell_command" || !foreground) result.push(activityLabel(reason, locale));
  }
  return result;
}

/** Confirms process termination for the captured close scope, with Cancel focused first. */
export function TerminalCloseDialog({ controller }: { controller: TerminalWindowClose }) {
  const locale = useLocale();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const confirmation = useAtom(controller.confirmation);
  const total = confirmation?.total ?? 0;
  const mixed = total > (confirmation?.items.length ?? 0);
  const { count, labels } = closeFormatters(locale);
  const terminalCount = count.format(total);
  return (
    <Dialog
      open={confirmation !== null}
      onOpenChange={open => {
        if (!open) controller.cancel();
      }}
    >
      <DialogContent
        initialFocus={cancelRef}
        showCloseButton={false}
        data-testid="terminal-close-dialog"
      >
        <DialogHeader>
          <DialogTitle>
            {mixed
              ? m.shell_close_terminal_group({ terminalCount }, { locale })
              : total > 1
                ? m.shell_close_running_terminals({ terminalCount }, { locale })
                : m.shell_close_running_terminal({}, { locale })}
          </DialogTitle>
          <DialogDescription>
            {mixed
              ? m.shell_close_terminal_group_description({}, { locale })
              : m.shell_closing_terminates_these_terminals_and_their_running_work({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <ScrollArea
          className="min-w-0 rounded-md border border-line"
          viewportClassName="h-auto max-h-[35dvh] focus-visible:shadow-focus-inset"
        >
          <ul
            aria-label={
              mixed
                ? m.shell_terminals_needing_confirmation({}, { locale })
                : m.shell_running_terminals({}, { locale })
            }
            className="divide-y divide-line-soft px-3"
          >
            {confirmation?.items.map(({ key, terminal, reasons }) => (
              <li key={key} className="flex min-w-0 flex-col gap-1 py-2">
                <div className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
                  <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg">
                    {terminal.title || terminal.shell || terminal.id}
                  </span>
                  <span className="ms-auto min-w-0 wrap-anywhere font-mono text-eyebrow text-subtle">
                    {terminal.profile_name}
                  </span>
                </div>
                <span className="wrap-anywhere text-small-body text-subtle">
                  {labels.format(activityLabels(reasons, locale))}
                </span>
              </li>
            ))}
          </ul>
        </ScrollArea>
        <DialogFooter>
          <Button ref={cancelRef} variant="secondary" onClick={() => controller.cancel()}>
            {m.shell_cancel({}, { locale })}
          </Button>
          <Button variant="destructive" onClick={() => confirmation?.answer(true)}>
            {m.shell_terminate_and_close({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
