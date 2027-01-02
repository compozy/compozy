import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { RestartBanner } from "@compozy/ui";

import { MenubarUpdateIndicator } from "@/systems/os/components/menubar/menubar-update-indicator";

import {
  IMPACT,
  IMPACT_CHANGED,
  IMPACT_DEVBOX,
  IMPACT_MANY,
  NEXT_VERSION,
  SESSIONS,
} from "../restart-continuity-shared/fixtures";
import { RestartDesk } from "../restart-continuity-shared/restart-desk";
import { RestartDialog, type RestartDialogList } from "../restart-continuity-shared/restart-dialog";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "Restart dialog",
  spec: "2027-01-01-restart-continuity",
  surface: "U6",
  route: "/",
  states: [
    { id: "offer", label: "An update is ready" },
    { id: "update", label: "Update: what ends and what continues" },
    { id: "restart-needed", label: "A restart is needed" },
    { id: "restart", label: "Restart: the same dialog" },
    { id: "nothing-running", label: "Nothing runs: one button" },
    { id: "many", label: "A heavy day: 20 items" },
    { id: "other-profiles", label: "Items of other profiles" },
    { id: "changed", label: "The list changed while open" },
    { id: "loading", label: "Checking what runs" },
    { id: "failed", label: "The check failed" },
    { id: "linked-computer", label: "Update a linked computer" },
    { id: "linked-older", label: "Linked computer on an older version" },
  ],
});

const WHEN_IDLE = "restart-continuity-02-when-idle";

interface Scene {
  list: RestartDialogList;
  title?: string;
  verb?: "Update" | "Restart";
  working?: number;
}

const SCENES: Record<string, Scene> = {
  update: { list: { status: "ready", items: IMPACT } },
  restart: {
    list: { status: "ready", items: IMPACT },
    title: "Restart CompozyOS?",
    verb: "Restart",
  },
  "nothing-running": { list: { status: "ready", items: [] }, working: 0 },
  many: { list: { status: "ready", items: IMPACT_MANY }, working: 11 },
  "other-profiles": {
    list: { status: "ready", items: IMPACT.slice(0, 4), hidden: 3 },
    working: 3,
  },
  changed: { list: { status: "ready", items: IMPACT_CHANGED, changed: true } },
  loading: { list: { status: "loading" } },
  failed: { list: { status: "failed" } },
  "linked-computer": {
    list: { status: "ready", items: IMPACT_DEVBOX },
    title: "Update devbox?",
    working: 1,
  },
  "linked-older": {
    list: { status: "unsupported", computer: "devbox" },
    title: "Update devbox?",
    working: 0,
  },
};

export default function RestartDialogDraft({ state }: PrototypeProps) {
  const scene = SCENES[state];
  const restart = state === "restart" || state === "restart-needed";
  const open = () => goToState(restart ? "restart" : "update");
  const idleSessions = SESSIONS.map(entry =>
    entry.state === "running" ? { ...entry, state: "idle" as const } : entry
  );
  return (
    <RestartDesk
      notice={
        restart ? (
          <RestartBanner
            actionLabel="Restart CompozyOS"
            actionProps={{ variant: "neutral" }}
            className="border-0 px-3.5 py-3 md:px-3.5"
            description="Some saved changes apply after CompozyOS restarts."
            message="Restart needed"
            restartNow={open}
          />
        ) : undefined
      }
      overlay={
        scene ? (
          <RestartDialog
            key={state}
            list={scene.list}
            onCancel={() => goToState(restart ? "restart-needed" : "offer")}
            onNow={() => goToDraft(WHEN_IDLE, "applying")}
            onRetry={() => goToState("update")}
            onWhenIdle={() => goToDraft(WHEN_IDLE, "waiting")}
            title={scene.title ?? `Update CompozyOS to ${NEXT_VERSION}?`}
            verb={scene.verb ?? "Update"}
            working={scene.working ?? 2}
          />
        ) : undefined
      }
      sessions={state === "nothing-running" ? idleSessions : SESSIONS}
      updateIndicator={
        restart ? undefined : (
          <MenubarUpdateIndicator onOpenUpdates={open} onUpdate={open} state="available" />
        )
      }
      workingLabel={state === "nothing-running" ? null : "Claude"}
    />
  );
}
