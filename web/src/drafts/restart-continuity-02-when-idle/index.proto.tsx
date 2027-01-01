import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { ReactNode } from "react";

import { Button, RestartBanner } from "@compozy/ui";

import { MenubarUpdateIndicator } from "@/systems/os/components/menubar/menubar-update-indicator";

import {
  INTERRUPTED_SESSIONS,
  NEXT_VERSION,
  SESSIONS,
  WAITS,
  WAITS_MANY,
  WAITS_TYPING,
} from "../restart-continuity-shared/fixtures";
import type { RestartWaitReason } from "../restart-continuity-shared/model";
import { RestartDesk } from "../restart-continuity-shared/restart-desk";
import { RestartNotice, RestartWaitControl } from "../restart-continuity-shared/restart-wait";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "When idle",
  spec: "2027-01-01-restart-continuity",
  surface: "U7",
  route: "/",
  states: [
    { id: "waiting", label: "The update waits" },
    { id: "waiting-details", label: "What it waits for" },
    { id: "waiting-typing", label: "You type in a terminal" },
    { id: "waiting-many", label: "Thirteen things run" },
    { id: "restart-waiting", label: "A plain restart waits" },
    { id: "asking", label: "One hour later: the question" },
    { id: "applying", label: "The update runs" },
    { id: "failed", label: "The update failed" },
    { id: "canceled-elsewhere", label: "Canceled on the phone" },
    { id: "back-quiet", label: "Back: everything continued" },
    { id: "back-needs-you", label: "Back: something needs you" },
  ],
});

const DIALOG = "restart-continuity-01-restart-dialog";
const REPORT = "restart-continuity-06-restart-report";

const WAIT_LISTS: Record<string, readonly RestartWaitReason[]> = {
  waiting: WAITS,
  "waiting-details": WAITS,
  "waiting-typing": WAITS_TYPING,
  "waiting-many": WAITS_MANY,
  "restart-waiting": WAITS,
  asking: WAITS,
};

const openOffer = () => goToDraft(DIALOG, "update");

function NoticeButton({
  onClick,
  strong = false,
  children,
}: {
  onClick: () => void;
  strong?: boolean;
  children: string;
}) {
  return (
    <Button onClick={onClick} size="sm" type="button" variant={strong ? "neutral" : "ghost"}>
      {children}
    </Button>
  );
}

const offer = () => goToDraft(DIALOG, "offer");

const NOTICES: Record<string, ReactNode> = {
  asking: (
    <RestartNotice
      actions={
        <>
          <NoticeButton onClick={offer}>Cancel the update</NoticeButton>
          <NoticeButton onClick={() => goToState("applying")}>Update now</NoticeButton>
          <NoticeButton onClick={() => goToState("waiting")} strong>
            Keep waiting
          </NoticeButton>
        </>
      }
      description={`“${WAITS[0]!.label}” and “${WAITS[1]!.label}” still run. Without an answer, it keeps waiting.`}
      message="The update has waited for 1 hour"
      tone="info"
    />
  ),
  applying: (
    <RestartBanner
      busy
      className="border-0 px-3.5 py-3 md:px-3.5"
      description="CompozyOS comes back in a few seconds. Agents that work now continue then."
      message={`Updating to ${NEXT_VERSION}`}
      tone="info"
    />
  ),
  failed: (
    <RestartNotice
      actions={
        <>
          <NoticeButton onClick={offer}>Dismiss</NoticeButton>
          <NoticeButton onClick={openOffer} strong>
            Try again
          </NoticeButton>
        </>
      }
      description="The download stopped halfway. CompozyOS did not restart, and nothing was interrupted."
      message="The update didn’t finish"
      tone="destructive"
    />
  ),
  "canceled-elsewhere": (
    <RestartNotice
      actions={<NoticeButton onClick={offer}>Dismiss</NoticeButton>}
      description="You can start it again when you want."
      message="The update was canceled on your phone"
      tone="info"
    />
  ),
  "back-needs-you": (
    <RestartNotice
      actions={
        <>
          <NoticeButton onClick={() => goToState("back-quiet")}>Dismiss</NoticeButton>
          <NoticeButton onClick={() => goToDraft(REPORT, "needs-you")} strong>
            See what happened
          </NoticeButton>
        </>
      }
      description="2 agents continued on their own. 4 items need you."
      message={`CompozyOS is back on ${NEXT_VERSION}`}
      tone="info"
    />
  ),
};

function indicator(state: string): ReactNode {
  const waits = WAIT_LISTS[state];
  if (waits) {
    const verb = state === "restart-waiting" ? "Restart" : "Update";
    return (
      <RestartWaitControl
        defaultOpen={state !== "waiting" && state !== "asking"}
        key={state}
        label={`${verb}s when idle`}
        nowLabel={`${verb} now`}
        onCancel={() => goToDraft(DIALOG, verb === "Restart" ? "restart-needed" : "offer")}
        onNow={() => goToState("applying")}
        onOpenWait={() => goToState(state)}
        title={verb === "Restart" ? "Restarts when idle" : `Updates to ${NEXT_VERSION} when idle`}
        waits={waits}
      />
    );
  }
  if (state === "applying") {
    return <MenubarUpdateIndicator onOpenUpdates={openOffer} state="updating" />;
  }
  if (state === "failed") {
    return <MenubarUpdateIndicator onOpenUpdates={openOffer} onUpdate={openOffer} state="failed" />;
  }
  if (state === "canceled-elsewhere") {
    return (
      <MenubarUpdateIndicator onOpenUpdates={openOffer} onUpdate={openOffer} state="available" />
    );
  }
  return undefined;
}

export default function WhenIdleDraft({ state }: PrototypeProps) {
  return (
    <RestartDesk
      notice={NOTICES[state]}
      sessions={state === "back-needs-you" ? INTERRUPTED_SESSIONS : SESSIONS}
      updateIndicator={indicator(state)}
      workingLabel={state === "waiting-typing" || state === "applying" ? null : "Claude"}
    />
  );
}
