import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Eyebrow } from "@compozy/ui";

import { terminalJournalOutputSummary } from "../lib/terminal-journal-copy";

/**
 * What the journal row can say about output: byte count and whether it was cut.
 *
 * The row has no last-output tail and no redaction length. Those stay unsaid.
 */
export function TerminalJournalOutput({
  outputBytes,
  truncated,
}: {
  outputBytes: number;
  truncated: boolean;
}) {
  const locale = useLocale();

  return (
    <section className="flex flex-col gap-1.5 px-4 pb-3.5" data-testid="terminal-journal-output">
      <Eyebrow>{m.terminal_output_size({}, { locale })}</Eyebrow>
      <div className="rounded-xs bg-terminal-bg px-2.5 py-2 font-mono text-form-input text-terminal-fg">
        {terminalJournalOutputSummary(outputBytes, truncated, locale)}
      </div>
    </section>
  );
}
