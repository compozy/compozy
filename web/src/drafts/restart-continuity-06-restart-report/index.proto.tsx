import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";

import { Button } from "@compozy/ui";

import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { SettingsGroupSkeleton } from "@/systems/settings/components/settings-page-skeleton";

import { NEXT_VERSION } from "../restart-continuity-shared/fixtures";
import type { RestartReportItem } from "../restart-continuity-shared/model";
import {
  EARLIER_RESTARTS,
  EARLIER_RESTARTS_SETTLED,
  REPORT_CONTINUED,
  REPORT_NEEDS_YOU,
  REPORT_NEEDS_YOU_MANY,
  SEARCH_ITEM,
} from "../restart-continuity-shared/report-fixtures";
import {
  EarlierRestarts,
  NeedsYouList,
  SettledFold,
  type ItemProgress,
} from "../restart-continuity-shared/restart-report";
import { GeneralSettingsPage } from "../restart-continuity-shared/general-settings-page";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "Restart report",
  spec: "2027-01-01-restart-continuity",
  surface: "U8",
  route: "/settings/general",
  states: [
    { id: "needs-you", label: "Four things need you" },
    { id: "continuing-all", label: "After Continue all" },
    { id: "partly", label: "One did not start" },
    { id: "all-well", label: "Everything continued" },
    { id: "details", label: "What happened to the rest" },
    { id: "in-progress", label: "Agents still start" },
    { id: "earlier-only", label: "Only an older one is open" },
    { id: "earlier-open", label: "An earlier restart, open" },
    { id: "many", label: "Eleven things need you" },
    { id: "loading", label: "Loading" },
    { id: "failed", label: "The list did not load" },
    { id: "empty", label: "No restart yet" },
  ],
});

const UPDATED = `Updated to ${NEXT_VERSION} today at 15:02.`;
const CONTINUES = REPORT_NEEDS_YOU.filter(item => item.action === "continue");
const STARTING: Record<string, ItemProgress> = Object.fromEntries(
  CONTINUES.map(item => [item.id, "starting"])
);

interface Scene {
  description?: string;
  needsYou: readonly RestartReportItem[];
  progress?: Record<string, ItemProgress>;
  foldOpen?: boolean;
  /** The settled items show as they arrive. */
  settled?: readonly RestartReportItem[];
}

const SCENES: Record<string, Scene> = {
  "needs-you": { needsYou: REPORT_NEEDS_YOU },
  "continuing-all": { needsYou: REPORT_NEEDS_YOU, progress: STARTING },
  partly: {
    needsYou: REPORT_NEEDS_YOU,
    progress: { "n-search": "done", "n-orders": "refused" },
  },
  "all-well": { needsYou: [] },
  details: { needsYou: [], foldOpen: true },
  "in-progress": {
    description: `${UPDATED} 2 agents are still starting.`,
    needsYou: [],
    settled: REPORT_CONTINUED.filter(item => item.kind !== "turn"),
  },
  "earlier-only": { needsYou: [SEARCH_ITEM] },
  "earlier-open": { needsYou: [] },
  many: { needsYou: REPORT_NEEDS_YOU_MANY },
};

function LastRestart({ scene }: { scene: Scene }) {
  const [progress, setProgress] = useState<Record<string, ItemProgress>>(scene.progress ?? {});
  const waiting = scene.needsYou.filter(
    item => item.action === "continue" && (progress[item.id] ?? "refused") === "refused"
  );
  const act = (item: RestartReportItem) => {
    if (item.action === "open") {
      goToDraft("restart-continuity-04-session-after-restart", "folder-missing");
      return;
    }
    setProgress(all => ({ ...all, [item.id]: "starting" }));
  };
  const continueAll = () =>
    setProgress(all => ({
      ...all,
      ...Object.fromEntries(waiting.map(item => [item.id, "starting" as const])),
    }));
  return (
    <section className="flex flex-col gap-2.5">
      <SettingsGroup
        action={
          waiting.length > 1 ? (
            <Button onClick={continueAll} size="sm" type="button" variant="neutral">
              Continue all {waiting.length}
            </Button>
          ) : undefined
        }
        bare={scene.needsYou.length === 0}
        description={scene.description ?? UPDATED}
        title="Last restart"
      >
        {scene.needsYou.length > 0 ? (
          <NeedsYouList items={scene.needsYou} onAct={act} progress={progress} />
        ) : null}
      </SettingsGroup>
      <SettledFold
        defaultOpen={scene.foldOpen}
        items={scene.settled ?? REPORT_CONTINUED}
        onAct={act}
        progress={progress}
      />
    </section>
  );
}

function Body({ state }: { state: string }) {
  if (state === "loading") {
    return (
      <SettingsGroupSkeleton
        description={1}
        rows={[
          { id: "a", control: "button", description: 1 },
          { id: "b", control: "button", description: 1 },
          { id: "c", control: "button", description: 1 },
        ]}
      />
    );
  }
  if (state === "failed") {
    return (
      <SettingsGroup title="Last restart">
        <div className="flex min-h-14 items-center justify-between gap-3 px-4 py-2.5">
          <p className="text-small-body text-muted-foreground">The restarts did not load.</p>
          <Button onClick={() => goToState("needs-you")} size="sm" type="button" variant="neutral">
            Try again
          </Button>
        </div>
      </SettingsGroup>
    );
  }
  if (state === "empty") {
    return (
      <SettingsGroup title="Last restart">
        <p className="flex min-h-14 items-center px-4 py-2.5 text-small-body text-muted-foreground">
          CompozyOS has not restarted yet.
        </p>
      </SettingsGroup>
    );
  }
  return (
    <>
      <LastRestart scene={SCENES[state] ?? SCENES["needs-you"]!} />
      <EarlierRestarts
        openId={state === "earlier-open" ? "rst-7d0e55" : undefined}
        records={SCENES[state]?.needsYou.length === 0 ? EARLIER_RESTARTS_SETTLED : EARLIER_RESTARTS}
      />
    </>
  );
}

export default function RestartReportDraft({ state }: PrototypeProps) {
  return (
    <GeneralSettingsPage>
      <div className="flex flex-col gap-8" key={state}>
        <Body state={state} />
      </div>
    </GeneralSettingsPage>
  );
}
