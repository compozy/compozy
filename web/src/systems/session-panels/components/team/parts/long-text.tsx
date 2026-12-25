import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, cn, Markdown, Spinner } from "@compozy/ui";

import { useTeamPart } from "../../../hooks/use-team-part";
import type { TeamPartState } from "../../../lib/team-run/part-types";
import type { TeamText } from "../../../lib/team-run/types";

/** The rest of the text loads, or it failed. */
function TextStatus({ part }: { part: TeamPartState<"text"> }) {
  const locale = useLocale();
  if (part.status === "loading") {
    return (
      <p className="m-0 flex items-center gap-2 text-meta text-muted-foreground" role="status">
        <Spinner aria-hidden="true" className="size-3.5" />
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

export interface LongTextProps {
  text: TeamText;
  /** Loads the rest of a cut text. */
  complete: boolean;
  className?: string;
}

/** A Markdown text of an agent. The short part shows until the complete text is here. */
export function LongText({ text, complete, className }: LongTextProps) {
  const part = useTeamPart("text", complete && text.truncated ? text.part : undefined);
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <Markdown className={cn("text-small-body", className)} compact>
        {part.content?.text ?? text.text}
      </Markdown>
      <TextStatus part={part} />
    </div>
  );
}
