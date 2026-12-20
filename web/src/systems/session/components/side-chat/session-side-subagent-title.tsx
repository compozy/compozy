import { useLocale } from "@compozy/i18n/react";
import { StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { subagentDisplay } from "../subagents/subagent-format";
import { SubagentRuntimeMeta } from "../subagents/subagent-runtime-meta";
import type { SubagentView } from "../subagents/types";

/**
 * A subagent drill-in's status and title on the side chat header row (`_uiux.md` S5); the
 * tooltip adds its state and runtime. Pure: the drill-in header binds the subagent.
 */
export function SessionSideSubagentTitle({ subagent }: { subagent: SubagentView }) {
  const locale = useLocale();

  const { glyph, word } = subagentDisplay(subagent, undefined, locale);
  return (
    <div className="mx-2 flex min-w-0 flex-1 items-center gap-2">
      <StateGlyph label={word} size="sm" state={glyph} />
      <Tooltip>
        <TooltipTrigger
          render={<span className="min-w-0 truncate text-body font-medium text-fg-strong" />}
        >
          {subagent.title}
        </TooltipTrigger>
        <TooltipContent className="flex max-w-80 flex-col gap-1">
          <span>
            {subagent.title} · {word}
          </span>
          <SubagentRuntimeMeta subagent={subagent} />
        </TooltipContent>
      </Tooltip>
    </div>
  );
}
