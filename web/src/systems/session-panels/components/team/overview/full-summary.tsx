import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { FileText } from "@compozy/ui/icons";
import { useState } from "react";

import type { TeamText } from "../../../lib/team-run/types";
import { Fold } from "../parts/fold";
import { LongText } from "../parts/long-text";

export interface FullSummaryProps {
  summary: TeamText;
  defaultOpen: boolean;
}

/** The text of the lead. The short part shows until the complete text is here. */
export function FullSummary({ summary, defaultOpen }: FullSummaryProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(defaultOpen);
  return (
    <Fold
      defaultOpen={defaultOpen}
      hint={m.swarm_overview_written_by_lead({}, { locale })}
      icon={FileText}
      onOpenChange={setOpen}
      title={m.swarm_overview_full_summary({}, { locale })}
    >
      <div className="p-4" data-testid="team-summary">
        <LongText complete={open} text={summary} />
      </div>
    </Fold>
  );
}
