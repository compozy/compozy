/** Recorded, derived and missing links differ by line shape and by words, never by color alone. */
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/cases";

import { cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { EVIDENCE_DASH, EVIDENCE_STROKE } from "../lib/evidence-style";
import { evidenceText } from "../lib/labels";
import type { Evidence } from "../types";

export function EvidenceLine({ evidence }: { evidence: Evidence }) {
  return (
    <svg
      aria-hidden="true"
      className="h-2 w-7 shrink-0"
      data-evidence={evidence}
      viewBox="0 0 28 8"
    >
      <line
        stroke={EVIDENCE_STROKE[evidence]}
        strokeDasharray={EVIDENCE_DASH[evidence]}
        strokeLinecap="round"
        strokeWidth={evidence === "unknown" ? 2 : 1.5}
        x1="1"
        x2="27"
        y1="4"
        y2="4"
      />
    </svg>
  );
}

/** Names a link that is not a stored fact. A recorded link stays silent. */
export function EvidenceTag({ evidence }: { evidence: Evidence }) {
  const locale = useLocale();
  if (evidence === "recorded") return null;
  const text = evidenceText(evidence, locale);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            className="inline-flex shrink-0 cursor-help items-center gap-1.5 rounded-xs text-xs text-muted-foreground outline-none focus-visible:shadow-focus-ring"
            type="button"
          />
        }
      >
        <EvidenceLine evidence={evidence} />
        {text.label}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">{text.help}</TooltipContent>
    </Tooltip>
  );
}

const LEGEND: readonly Evidence[] = ["recorded", "derived", "unknown"];

export function EvidenceLegend({ className }: { className?: string }) {
  const locale = useLocale();
  return (
    <ul
      aria-label={m.cases_evidence_legend({}, { locale })}
      className={cn(
        "m-0 flex list-none flex-wrap items-center gap-x-5 gap-y-1.5 p-0 text-xs text-muted-foreground",
        className
      )}
    >
      {LEGEND.map(evidence => {
        const { label, help } = evidenceText(evidence, locale);
        return (
          <li className="inline-flex items-center gap-2" key={evidence} title={help}>
            <EvidenceLine evidence={evidence} />
            {label}
          </li>
        );
      })}
    </ul>
  );
}
