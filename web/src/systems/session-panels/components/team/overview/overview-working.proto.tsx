import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { attentionKind, pendingNeeds, type NeedEntry } from "../../../lib/team-run/needs";
import type { TeamRun } from "../../../lib/team-run/types";
import { TEAM_NOW } from "../../../mocks/team-run/members";
import {
  CALM_RUN,
  DEADLOCK_RUN,
  LEAD_ARCHIVED_RUN,
  LIMIT_RUN,
  MANY_RUN,
  PARTIAL_RUN,
  PAUSED_RUN,
  QUIET_RUN,
  STARTING_RUN,
  STOPPED_RUN,
  VOLUME_RUN,
  WORKING_RUN,
} from "../../../mocks/team-run/runs";
import { APPROVAL_ENTRY, QUESTION_ENTRY } from "../../../mocks/team-run/ask-entries";
import { FIXTURE_NAV } from "../../../mocks/team-run/host";
import { LIMITS_OUT_OF_RANGE } from "../../../mocks/team-run/limits";
import { LimitsDialog } from "../../../mocks/team-run/limits-form";
import { TeamScene, type SceneActions } from "../../../mocks/team-run/team-scene";
import { NeedContent } from "./need-content";
import { OverviewWorking } from "./overview-working";

export const meta = definePrototype({
  title: "Team overview",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "working", label: "Work runs and one member has a question for you" },
    { id: "calm", label: "Work runs and nothing needs you" },
    { id: "needs-many", label: "Three things need you" },
    { id: "partial-facts", label: "Two notifications failed and one member has no token report" },
    { id: "stopped", label: "A member stopped because of its provider limit" },
    { id: "deadlock", label: "Two members wait for each other" },
    { id: "paused", label: "You paused the swarm" },
    { id: "limit", label: "The swarm reached its usage limit" },
    { id: "quiet", label: "Nobody works and tasks are still open" },
    { id: "lead-archived", label: "All tasks are done but the lead session is archived" },
    { id: "starting", label: "The lead is planning and has no members yet" },
    { id: "volume", label: "26 members in six groups" },
    { id: "finish-confirm", label: "You ask to finish the swarm early" },
    { id: "limits", label: "The form of the limits is open" },
    { id: "limits-error", label: "The limits have a number out of range" },
    { id: "earlier-swarms", label: "The menu of the earlier swarms is open" },
    { id: "narrow", label: "Panel at its smallest width, 360 px" },
    { id: "wide", label: "Wide panel, 1090 px: the page has two columns" },
  ],
});

interface Preset {
  run: TeamRun;
  asks?: readonly NeedEntry[];
  finishOpen?: boolean;
  historyOpen?: boolean;
  /** The form of the limits is open. */
  limits?: { members?: number };
  actions?: SceneActions;
  width?: number;
}

const BASE: Preset = { run: WORKING_RUN, asks: [QUESTION_ENTRY] };

const PRESETS: Record<string, Preset> = {
  working: BASE,
  calm: { run: CALM_RUN },
  "needs-many": { run: MANY_RUN, asks: [APPROVAL_ENTRY, QUESTION_ENTRY] },
  "partial-facts": { run: PARTIAL_RUN },
  stopped: { run: STOPPED_RUN },
  deadlock: { run: DEADLOCK_RUN },
  paused: { run: PAUSED_RUN },
  limit: { run: LIMIT_RUN },
  quiet: { run: QUIET_RUN },
  "lead-archived": { run: LEAD_ARCHIVED_RUN },
  starting: { run: STARTING_RUN },
  volume: { run: VOLUME_RUN, asks: [QUESTION_ENTRY] },
  "finish-confirm": { ...BASE, finishOpen: true },
  limits: { ...BASE, limits: {} },
  "limits-error": {
    ...BASE,
    limits: { members: LIMITS_OUT_OF_RANGE.members },
    actions: { failed: LIMITS_OUT_OF_RANGE },
  },
  "earlier-swarms": { ...BASE, historyOpen: true },
  narrow: { ...BASE, width: 360 },
  wide: { ...BASE, width: 1090 },
};

/** The canvas has no session, so the button that needs one is a drawing here. */
const LEAD_RECOVERY = (
  <Button size="sm" type="button" variant="secondary">
    {m.swarm_overview_bring_lead_back()}
  </Button>
);

export default function OverviewWorkingPrototype({ state }: PrototypeProps) {
  const { run, asks = [], limits, width, ...open } = PRESETS[state] ?? BASE;
  const entries: readonly NeedEntry[] = [
    ...asks,
    ...run.attention.map(item => ({
      id: item.id,
      kind: attentionKind(item),
      title: item.title,
      member: item.member,
      since: item.since,
      content: (
        <NeedContent
          item={item}
          leadRecovery={item.code === "lead_archived" ? LEAD_RECOVERY : undefined}
          nav={FIXTURE_NAV}
        />
      ),
    })),
  ];
  const badge = entries.length || undefined;
  const shown = {
    ...run,
    tabs: run.tabs.map(tab => (tab.id === "overview" ? { ...tab, badge } : tab)),
  };
  return (
    <TeamScene {...open} key={state} run={shown} tab="overview" width={width}>
      <OverviewWorking
        entries={entries}
        nav={FIXTURE_NAV}
        needs={pendingNeeds(entries)}
        now={TEAM_NOW}
        run={shown}
      />
      {limits ? <LimitsDialog {...limits} run={shown} /> : null}
    </TeamScene>
  );
}
