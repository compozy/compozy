import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { TimeSplit, type TimeSplitPart } from "@compozy/ui";
import { FolderOpen, Info, ListChecks } from "@compozy/ui/icons";

import { formatTeamHours } from "../../../lib/team-run/format";
import { usageHint } from "../../../lib/team-run/hints";
import type { TeamNav, TeamResult, TeamRun, TeamTimeSplit } from "../../../lib/team-run/types";
import { Fold } from "../parts/fold";
import { RunTokens } from "../parts/run-tokens";
import { SideColumn } from "../parts/side-column";
import { DeliveryNote } from "./delivery-note";
import { FullSummary } from "./full-summary";
import { KeptFolders } from "./kept-folders";
import { LeftForYou } from "./left-for-you";
import { OutcomeCard } from "./outcome-card";
import { RunDetails } from "./run-details";
import { RunImages } from "./run-images";
import { RunStory } from "./run-story";
import { TaskResults } from "./task-results";

function RunTimeSplit({ split }: { split: TeamTimeSplit }) {
  const locale = useLocale();
  const parts: readonly TimeSplitPart[] = [
    {
      id: "work",
      label: m.swarm_overview_split_work({}, { locale }),
      value: split.work,
      color: "brand",
    },
    {
      id: "waiting",
      label: m.swarm_overview_split_waiting({}, { locale }),
      value: split.waiting,
      color: "neutral",
    },
    {
      id: "idle",
      label: m.swarm_overview_split_idle({}, { locale }),
      value: split.idle,
      color: "quiet",
    },
  ];
  return (
    <TimeSplit
      formatValue={ms => formatTeamHours(ms, locale)}
      parts={parts.filter(part => part.value > 0)}
      title={m.swarm_overview_time_split({}, { locale })}
    />
  );
}

function tasksHint(run: TeamRun, locale: Locale): string {
  const { finished, total } = run.tasks;
  const counts = {
    finished: finished.toLocaleString(locale),
    total: total.toLocaleString(locale),
  };
  return total === 1
    ? m.swarm_overview_task_progress(counts, { locale })
    : m.swarm_overview_tasks_progress(counts, { locale });
}

function foldersHint(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_overview_one_folder({}, { locale })
    : m.swarm_overview_folders({ count: count.toLocaleString(locale) }, { locale });
}

export interface OverviewResultProps {
  run: TeamRun;
  result: TeamResult;
  nav: TeamNav;
  /** For a story: the image that is large first. */
  defaultImage?: string;
  /** For a story: the summary starts open. */
  defaultSummaryOpen?: boolean;
}

/** Overview after the end: what came out, what is left for the operator, and how the work ran. */
export function OverviewResult({
  run,
  result,
  nav,
  defaultImage,
  defaultSummaryOpen = false,
}: OverviewResultProps) {
  const locale = useLocale();
  // Without an outcome, the text of the lead is the result, so it moves to the top.
  const summaryFirst = result.outcome === undefined;
  const summary = result.summary ? (
    <FullSummary
      defaultOpen={defaultSummaryOpen || summaryFirst}
      key={run.id}
      summary={result.summary}
    />
  ) : null;
  const timeline = run.overview?.run;
  const split = run.overview?.timeSplit;
  const tokens = run.overview?.tokens ?? [];
  return (
    <div
      className="flex flex-[1_0_auto] flex-col @min-[56rem]/team-panel:grid @min-[56rem]/team-panel:grid-cols-[minmax(0,1fr)_minmax(22rem,36%)]"
      data-testid="team-result"
    >
      <div className="flex min-w-0 flex-col gap-7 px-4 py-4 @min-[26rem]/team-panel:px-5 @min-[26rem]/team-panel:py-5 @min-[56rem]/team-panel:px-8 @min-[56rem]/team-panel:py-7">
        <OutcomeCard result={result} run={run} />
        {summaryFirst ? summary : null}
        <LeftForYou items={result.left} />
        <DeliveryNote delivery={run.delivery} nav={nav} />
        <RunImages
          defaultImage={defaultImage}
          images={result.images}
          title={m.swarm_overview_what_changed({}, { locale })}
        />
        {timeline ? <RunStory nav={nav} run={run} timeline={timeline} /> : null}
        {tokens.length > 0 ? (
          <RunTokens cut={run.overview?.tokensCut} rows={tokens} run={run} />
        ) : null}
      </div>
      <SideColumn
        className="flex flex-col gap-7 px-4 pb-6 @min-[26rem]/team-panel:px-5 @min-[56rem]/team-panel:px-6 @min-[56rem]/team-panel:py-7"
        label={m.swarm_overview_more_about_run({}, { locale })}
      >
        {split && split.work + split.waiting + split.idle > 0 ? (
          <RunTimeSplit split={split} />
        ) : null}
        <div className="flex flex-col gap-2">
          {summaryFirst ? null : summary}
          <Fold
            hint={tasksHint(run, locale)}
            icon={ListChecks}
            title={m.swarm_overview_tasks({}, { locale })}
          >
            <TaskResults nav={nav} run={run} />
          </Fold>
          {result.kept.length > 0 ? (
            <Fold
              hint={foldersHint(result.kept.length, locale)}
              icon={FolderOpen}
              title={m.swarm_overview_unmerged_work({}, { locale })}
            >
              <KeptFolders folders={result.kept} />
            </Fold>
          ) : null}
          <Fold
            hint={usageHint(run, locale)}
            icon={Info}
            title={m.swarm_overview_details({}, { locale })}
          >
            <RunDetails run={run} />
          </Fold>
        </div>
      </SideColumn>
    </div>
  );
}
