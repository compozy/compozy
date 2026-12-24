import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button } from "@compozy/ui";
import { useState } from "react";

import type { TeamText } from "../../../lib/team-run/types";
import { LongText, type LongTextProps } from "./long-text";

export interface CutTextProps extends Pick<LongTextProps, "className"> {
  text: TeamText;
}

/** A text that loads its rest when the reader asks for it. */
export function CutText({ text, className }: CutTextProps) {
  const locale = useLocale();
  const [complete, setComplete] = useState(false);
  return (
    <div className="flex min-w-0 flex-col items-start gap-2">
      <LongText className={className} complete={complete} text={text} />
      {text.truncated && text.part && !complete ? (
        <Button
          className="-ml-2.5"
          onClick={() => setComplete(true)}
          size="sm"
          type="button"
          variant="quiet"
        >
          {m.swarm_team_show_all({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
