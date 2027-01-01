import { useLocale } from "@compozy/i18n/react";

import {
  restartDialogStore,
  restartWaitControlLabel,
  useAnswerScheduledRestart,
  useRestartDialogState,
  useScheduledRestart,
  type ScheduledRestart,
} from "@/systems/settings";

import { useAttentionJump } from "../../hooks/use-attention-jump";
import { MenubarRestartWait } from "./menubar-restart-wait";
import { MenubarUpdateIndicator, type MenubarUpdateModel } from "./menubar-update-indicator";

export interface MenubarRestartControlProps {
  update: MenubarUpdateModel;
  /** Navigates to Settings → General, where the update's detail lives. */
  onOpenUpdates: () => void;
}

/**
 * The one place of the menubar for a restart or an update. While one waits until CompozyOS is
 * idle, the wait replaces the offer.
 */
export function MenubarRestartControl({ update, onOpenUpdates }: MenubarRestartControlProps) {
  const locale = useLocale();
  const { schedule } = useScheduledRestart();
  const isWaiting = schedule?.state === "waiting" || schedule?.state === "asking";
  return (
    <>
      {/* Mounted at all times, so a screen reader announces the start of the wait. */}
      <span className="sr-only" role="status">
        {isWaiting ? restartWaitControlLabel(schedule, locale) : null}
      </span>
      <RestartControl onOpenUpdates={onOpenUpdates} schedule={schedule} update={update} />
    </>
  );
}

function RestartControl({
  update,
  onOpenUpdates,
  schedule,
}: MenubarRestartControlProps & { schedule: ScheduledRestart | null }) {
  const answer = useAnswerScheduledRestart();
  const jumpToSession = useAttentionJump();
  const dismissedId = useRestartDialogState(state => state.dismissedScheduleId);

  if (schedule?.state === "waiting" || schedule?.state === "asking") {
    return (
      <MenubarRestartWait
        isPending={answer.isPending}
        onCancel={() => answer.mutate({ schedule, answer: "cancel" })}
        onNow={() => answer.mutate({ schedule, answer: "restart_now" })}
        onOpenSession={wait =>
          jumpToSession({
            sessionId: wait.session_id ?? "",
            workspaceId: wait.workspace_id ?? "",
            reuseSessionWindow: true,
          })
        }
        schedule={schedule}
        version={update.version ?? null}
      />
    );
  }
  const ended =
    schedule?.action === "update" && schedule.id !== dismissedId ? schedule.state : null;
  if (ended === "applying") {
    return <MenubarUpdateIndicator onOpenUpdates={onOpenUpdates} state="updating" />;
  }
  if (ended === "failed") {
    return (
      <MenubarUpdateIndicator
        onOpenUpdates={onOpenUpdates}
        onUpdate={() => restartDialogStore.trigger.restartDialogOpened({ action: "update" })}
        state="failed"
      />
    );
  }
  return (
    <MenubarUpdateIndicator
      onOpenUpdates={onOpenUpdates}
      onUpdate={update.onUpdate}
      state={update.state}
    />
  );
}
