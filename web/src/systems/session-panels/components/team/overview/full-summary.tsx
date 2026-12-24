import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, Markdown, Spinner } from "@compozy/ui";
import { FileText } from "@compozy/ui/icons";
import { useState } from "react";

import { useTeamPart } from "../../../hooks/use-team-part";
import type { TeamPartState } from "../../../lib/team-run/part-types";
import type { TeamText } from "../../../lib/team-run/types";
import { Fold } from "../parts/fold";

/** The rest of the text loads, or it failed. */
function TextStatus({ part }: { part: TeamPartState<"text"> }) {
  const locale = useLocale();
  if (part.status === "loading") {
    return (
      <p className="m-0 flex items-center gap-2 text-meta text-muted-foreground" role="status">
        <Spinner className="size-3.5" />
        {m.swarm_overview_loading_text({}, { locale })}
      </p>
    );
  }
  if (part.status !== "failed") return null;
  return (
    <div className="flex flex-wrap items-center gap-2 text-meta text-muted-foreground" role="alert">
      {m.swarm_overview_text_failed({}, { locale })}
      <Button onClick={part.retry} size="sm" type="button" variant="secondary">
        {m.swarm_overview_try_again({}, { locale })}
      </Button>
    </div>
  );
}

export interface FullSummaryProps {
  summary: TeamText;
  defaultOpen: boolean;
}

/** The text of the lead. The short part shows until the complete text is here. */
export function FullSummary({ summary, defaultOpen }: FullSummaryProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(defaultOpen);
  const part = useTeamPart("text", open && summary.truncated ? summary.part : undefined);
  return (
    <Fold
      defaultOpen={defaultOpen}
      hint={m.swarm_overview_written_by_lead({}, { locale })}
      icon={FileText}
      onOpenChange={setOpen}
      title={m.swarm_overview_full_summary({}, { locale })}
    >
      <div className="flex flex-col gap-3 p-4" data-testid="team-summary">
        <Markdown className="text-small-body" compact>
          {part.content ?? summary.text}
        </Markdown>
        <TextStatus part={part} />
      </div>
    </Fold>
  );
}
