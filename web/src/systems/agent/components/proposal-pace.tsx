/** Why an agent waits longer before it shows one kind of proposal, and until when. */
import type { components } from "@compozy/client";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Time, cn } from "@compozy/ui";

import { isSingular } from "@/lib/plural";

type PacedKind = Pick<
  components["schemas"]["ProposalKind"],
  "ignored" | "hold_reason" | "held_until"
>;

/** A computer from before the pace sends no reason. */
function paceReason({ hold_reason, ignored }: PacedKind, locale: Locale): string {
  if (hold_reason === "dismissed") return m.agent_editors_routine_pace_dismissed({}, { locale });
  if (hold_reason !== "ignored" || ignored < 1) {
    return m.agent_editors_routine_pace_slower({}, { locale });
  }
  return isSingular(ignored, locale)
    ? m.agent_editors_routine_pace_ignored_one({}, { locale })
    : m.agent_editors_routine_pace_ignored_other({ count: ignored }, { locale });
}

export function ProposalPace({ row, className }: { row: PacedKind; className?: string }) {
  const locale = useLocale();
  if (!row.held_until) return null;
  return (
    <p className={cn("text-small-body text-pretty", className)}>
      {paceReason(row, locale)} {m.agent_editors_routine_until({}, { locale })}{" "}
      <Time mode="absolute" iso={row.held_until} />
    </p>
  );
}
