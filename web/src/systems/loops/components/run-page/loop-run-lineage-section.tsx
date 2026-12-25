import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { GitFork } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import type { LoopForkLink } from "../../types";
import { LoopSection } from "../loop-section";
import { useWindowBindingSearch } from "@/systems/workspace";

export interface LoopRunLineageSectionProps extends Omit<
  ComponentProps<typeof LoopSection>,
  "children" | "icon" | "title"
> {
  forkedFrom: LoopForkLink | null;
  forks: readonly { run_id: string; generation: number }[];
}

interface LineageRowProps {
  generation: number;
  lead: string;
  runId: string;
  testId: string;
}

function LineageRow({ generation, lead, runId, testId }: LineageRowProps) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  return (
    <li
      className="flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-line-soft py-2 first:border-t-0 first:pt-0"
      data-testid={testId}
    >
      <GitFork aria-hidden="true" className="size-3 shrink-0 text-subtle" />
      <span className="text-small-body text-fg">{lead}</span>
      {/* The fork point is only useful if it goes somewhere: US-009.EC-3 asks
          the story to link the related run, not merely to name it. */}
      <Link
        className="font-mono text-mono-id tabular-nums text-fg underline-offset-3 hover:underline"
        params={{ runId }}
        search={bindingSearch}
        to="/loop-runs/$runId"
      >
        {runId}
      </Link>
      <span className="text-small-body text-muted-foreground">
        {m.loops_round_generation_3({ generation }, { locale })}
      </span>
    </li>
  );
}

export function LoopRunLineageSection({ forkedFrom, forks, ...props }: LoopRunLineageSectionProps) {
  const locale = useLocale();

  if (!forkedFrom && forks.length === 0) return null;
  return (
    <LoopSection
      data-testid="loop-run-lineage"
      icon={<GitFork aria-hidden="true" />}
      title={m.loops_lineage({}, { locale })}
      {...props}
    >
      <ul className="flex flex-col">
        {forkedFrom ? (
          <LineageRow
            generation={forkedFrom.generation}
            lead={m.loops_forked_from({}, { locale })}
            runId={forkedFrom.run_id}
            testId="loop-lineage-forked-from"
          />
        ) : null}
        {forks.map(fork => (
          <LineageRow
            generation={fork.generation}
            key={fork.run_id}
            lead={m.loops_forked_to({}, { locale })}
            runId={fork.run_id}
            testId={`loop-lineage-fork-${fork.run_id}`}
          />
        ))}
      </ul>
    </LoopSection>
  );
}
