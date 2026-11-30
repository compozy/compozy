import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { RestartBanner, cn } from "@compozy/ui";

import { TAB, WINDOWS } from "../window-tabs-shared/fixtures";
import type { DraftTab } from "../window-tabs-shared/model";
import { OsSplitView } from "../window-tabs-shared/os-split-view";
import { OsTabBar } from "../window-tabs-shared/os-tab-bar";
import { WindowShell } from "../window-tabs-shared/shell";
import { DaemonRecoveryStatus } from "@/systems/status/components/daemon-recovery-status";
import { daemonRecovery } from "@/systems/status/lib/daemon-readiness";

export const meta = definePrototype({
  title: "Runtime recovery status",
  route: "/",
  states: [
    { id: "resuming", label: "Resuming interrupted sessions" },
    { id: "details", label: "Hover: every step and what works now" },
    { id: "first-step", label: "First step: restoring your agents" },
    { id: "subagents", label: "Reconnecting subagents" },
    { id: "last-step", label: "Last step: checking the session list" },
    { id: "unnamed-step", label: "A step with no name" },
    { id: "unnamed-details", label: "Hover on a step with no name" },
    { id: "split", label: "Two windows side by side" },
    { id: "compact", label: "Small window" },
    { id: "before", label: "Before: the floating banner" },
  ],
});

interface Scene {
  /** The runtime's step id; undefined for a step with no name. */
  step?: string;
  open?: boolean;
  tab?: DraftTab;
  compact?: boolean;
  before?: boolean;
}

const RESUMING = "resumeBootInterruptedSessions";

const SCENES: Record<string, Scene> = {
  resuming: { step: RESUMING },
  details: { step: RESUMING, open: true },
  "first-step": { step: "reconcileBootInstances" },
  subagents: { step: "recoverBootDelegatedSessions", open: true },
  "last-step": { step: "bootFinalize", open: true },
  "unnamed-step": {},
  "unnamed-details": { open: true },
  split: { step: RESUMING, tab: TAB.twoUp },
  compact: { step: RESUMING, compact: true },
  before: { step: RESUMING, before: true },
};

const TABS = [TAB.dash, TAB.agents, TAB.auth, TAB.twoUp, TAB.review, TAB.docs];

export default function RuntimeRecoveryStatusDraft({ state }: PrototypeProps) {
  const scene = SCENES[state] ?? SCENES.resuming!;
  const tab = scene.tab ?? TAB.auth;
  const shell = (
    <WindowShell
      bar={<OsTabBar activeTabId={tab.id} compact={scene.compact} tabs={TABS} windows={WINDOWS} />}
      className={cn(scene.compact && "h-full")}
      compact={scene.compact}
      status={scene.before ? null : <RecoveryPill open={scene.open} step={scene.step} />}
    >
      <OsSplitView
        focusedId={tab.id === TAB.auth.id ? "auth" : "tabs"}
        root={tab.root}
        windows={WINDOWS}
      >
        {scene.before ? <BeforeBanner /> : null}
      </OsSplitView>
    </WindowShell>
  );
  if (!scene.compact) return shell;
  return (
    <div className="grid h-dvh place-items-center bg-sunken">
      <div className="h-[720px] w-[640px] overflow-hidden rounded-lg shadow-elevated">{shell}</div>
    </div>
  );
}

/** The production pill, fed the readiness the runtime reports for `step`. */
function RecoveryPill({ step, open }: { step?: string; open?: boolean }) {
  const recovery = daemonRecovery({ readiness: { phase: "serving", step, since: "" } });
  if (recovery === null) return null;
  return <DaemonRecoveryStatus defaultOpen={open} recovery={recovery} />;
}

/** The notice before this change (`DaemonRecoveryNotice`), at its desk position, for comparison. */
function BeforeBanner() {
  return (
    <RestartBanner
      busy
      className="absolute top-3 left-1/2 z-30 w-[min(42rem,calc(100%-1.5rem))] -translate-x-1/2 rounded-lg border-0 px-3.5 py-3 shadow-pop md:px-3.5"
      description="You can read your sessions now. Sending opens again when this finishes."
      message="Resuming interrupted sessions"
      tone="info"
    />
  );
}
