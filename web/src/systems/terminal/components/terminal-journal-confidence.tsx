import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import { cn, Pill } from "@compozy/ui";

import { terminalConfidenceCopy } from "../lib/terminal-copy";
import type { TerminalDetectedBy } from "../types";

export function TerminalJournalConfidence({
  detectedBy,
  testId,
}: {
  detectedBy: TerminalDetectedBy;
  testId?: string;
}) {
  const locale = useLocale();

  const confidence = terminalConfidenceCopy(detectedBy, locale);
  return (
    <Pill
      className={cn(confidence.estimated && "gap-1")}
      data-testid={testId}
      size="xs"
      tone={confidence.estimated ? "warning" : "neutral"}
    >
      {confidence.estimated ? <TriangleAlert aria-hidden="true" className="size-3" /> : null}
      {confidence.label}
    </Pill>
  );
}
