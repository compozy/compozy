import { loopStartKindLabel } from "../../lib/loop-bindings";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { LoopStartBinding } from "../../types";
import { Eyebrow, Pill } from "@compozy/ui";

interface LoopEditorStartSummaryProps {
  start: LoopStartBinding[];
}

export function LoopEditorStartSummary({ start }: LoopEditorStartSummaryProps) {
  const locale = useLocale();

  if (start.length === 0) return null;
  return (
    <div
      className="pointer-events-none absolute left-3.5 top-3 z-10 flex items-center gap-1.5 rounded-md bg-sunken px-2.5 py-1.5"
      data-testid="loop-editor-start-summary"
      title={m.loops_how_this_loop_can_start_change_this_in({}, { locale })}
    >
      <Eyebrow variant="caps" className="text-faint">
        {m.loops_starts({}, { locale })}
      </Eyebrow>
      {start.map(binding => (
        <Pill key={JSON.stringify(binding)} size="xs" tone="neutral" mono>
          {loopStartKindLabel(binding.kind, locale)}
        </Pill>
      ))}
    </div>
  );
}
