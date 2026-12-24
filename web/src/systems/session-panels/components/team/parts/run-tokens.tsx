import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { swarm_activity_tokens_unassigned as tokensUnassigned } from "@compozy/i18n/messages/swarm_activity";
import { TokenFlow, type RunChartColor } from "@compozy/ui";
import { CircleCheck, CircleDashed, CircleMinus } from "@compozy/ui/icons";

import { ProviderLogo } from "@/systems/settings/components/provider-logo";

import { groupChartColor, LEAD_GROUP_ID, memberOf } from "../../../lib/team-run/identity";
import type { TeamRun, TeamTokenRow } from "../../../lib/team-run/types";
import { GroupMark } from "./group-mark";

const MODEL_COLORS: readonly RunChartColor[] = ["brand", "group-8", "group-6", "group-3"];

/** The source of a member without a group. */
const NO_GROUP_ID = "none";

/** The model of the tokens that no turn reported. */
const UNASSIGNED_ID = "unassigned";

type TokenOutcome = "finished" | "open" | "closed";

function sourceOf(run: TeamRun, row: TeamTokenRow): string {
  if (memberOf(run, row.member)?.role === "lead") return LEAD_GROUP_ID;
  return run.groups.some(group => group.id === row.groupId)
    ? (row.groupId ?? NO_GROUP_ID)
    : NO_GROUP_ID;
}

function modelOf(row: TeamTokenRow): string | null {
  return row.unassigned ? UNASSIGNED_ID : (row.model ?? null);
}

/** The end of the run finishes the work of each member. Before the end, the state of the row decides. */
function outcomeOf(row: TeamTokenRow, ended: boolean): TokenOutcome {
  if (row.state === "finished") return "finished";
  if (row.state === "closed") return "closed";
  return ended ? "finished" : "open";
}

export interface RunTokensProps {
  run: TeamRun;
  rows: readonly TeamTokenRow[];
  /** The run has more rows than these. */
  cut?: boolean;
  /** The rows are from an earlier moment of the run. */
  held?: boolean;
  live?: boolean;
  height?: number;
}

/** Where the tokens went: from the group, through the model, to the work they paid for. */
export function RunTokens({
  run,
  rows,
  cut = false,
  held = false,
  live = false,
  height,
}: RunTokensProps) {
  const locale = useLocale();
  const ended = run.state === "finished" && !held;
  const providers = new Map<string, string | undefined>();
  for (const row of rows) {
    if (row.model && !providers.has(row.model)) {
      providers.set(row.model, memberOf(run, row.member)?.provider);
    }
  }
  return (
    <TokenFlow
      entries={rows.map(row => ({
        id: row.member,
        label: row.member,
        source: sourceOf(run, row),
        outcome: outcomeOf(row, ended),
        uses: row.tokens === undefined ? null : [{ model: modelOf(row), tokens: row.tokens }],
      }))}
      height={height}
      incomplete={cut}
      live={live}
      models={[
        ...[...providers].map(([model, provider], index) => ({
          id: model,
          label: model,
          color: MODEL_COLORS[index % MODEL_COLORS.length] ?? "brand",
          mark: provider ? <ProviderLogo className="size-3.5" provider={provider} /> : undefined,
        })),
        {
          id: UNASSIGNED_ID,
          label: tokensUnassigned({}, { locale }),
          color: "neutral" as const,
        },
      ]}
      outcomes={[
        {
          id: "finished",
          label: m.swarm_overview_tokens_finished({}, { locale }),
          color: "success",
          mark: <CircleCheck />,
        },
        {
          id: "open",
          label: m.swarm_overview_tokens_open({}, { locale }),
          color: "neutral",
          mark: <CircleDashed />,
        },
        {
          id: "closed",
          label: m.swarm_overview_tokens_closed({}, { locale }),
          color: "neutral",
          mark: <CircleMinus />,
        },
      ]}
      sources={[
        { id: LEAD_GROUP_ID, title: m.swarm_overview_lead({}, { locale }) },
        ...run.groups,
        { id: NO_GROUP_ID, title: m.swarm_overview_no_group({}, { locale }) },
      ].map(group => ({
        id: group.id,
        label: group.title,
        color: groupChartColor(run, group.id),
        mark: <GroupMark groupId={group.id} run={run} />,
      }))}
      title={m.swarm_overview_tokens_went({}, { locale })}
    />
  );
}
