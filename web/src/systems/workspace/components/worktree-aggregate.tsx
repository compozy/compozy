import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { StateGlyph } from "@compozy/ui";

export interface WorktreeAggregateProps {
  runningAgents: number;
}

export function WorktreeAggregate({ runningAgents }: WorktreeAggregateProps) {
  const locale = useLocale();

  if (runningAgents <= 0) return null;

  return (
    <span
      data-slot="worktree-aggregate"
      className="inline-flex shrink-0 items-center gap-1 font-mono text-micro text-faint"
    >
      <StateGlyph state="running" size="sm" />
      {runningAgents}
      {m.workspace_active_9({}, { locale })}
    </span>
  );
}
