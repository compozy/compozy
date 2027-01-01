import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { Info, TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, Button, RestartBanner } from "@compozy/ui";

import { useAnswerScheduledRestart, useScheduledRestart } from "../hooks/use-scheduled-restart";
import { useSettingsUpdate } from "../hooks/use-settings-sections";
import {
  restartFailureText,
  restartWaitDuration,
  restartWaitLabel,
} from "../lib/restart-impact-view";
import { settingsProductUpdate } from "../lib/update-product";
import { restartDialogStore } from "../stores/restart-dialog-store";
import { useRestartDialogState } from "../stores/use-restart-dialog-store";
import type { RestartWait, ScheduledRestart, ScheduledRestartAnswer } from "../types";

/**
 * The scheduled restart above the windows: the question after each hour, the restart itself, and
 * an end that the person did not choose here. The wait stays in the menubar, without a notice.
 */
export function ScheduledRestartNoticeHost() {
  const { schedule } = useScheduledRestart();
  const answer = useAnswerScheduledRestart();
  const dismissedId = useRestartDialogState(state => state.dismissedScheduleId);
  if (!schedule || schedule.id === dismissedId) return null;
  switch (schedule.state) {
    case "asking":
      return (
        <AskingNotice
          isPending={answer.isPending}
          onAnswer={choice => answer.mutate({ schedule, answer: choice })}
          schedule={schedule}
        />
      );
    case "applying":
      return <ApplyingNotice action={schedule.action} />;
    case "failed":
      return <FailedNotice schedule={schedule} />;
    case "canceled":
      return <CanceledNotice schedule={schedule} />;
    default:
      return null;
  }
}

function AskingNotice({
  schedule,
  isPending,
  onAnswer,
}: {
  schedule: ScheduledRestart;
  isPending: boolean;
  onAnswer: (answer: ScheduledRestartAnswer) => void;
}) {
  const locale = useLocale();
  const isUpdate = schedule.action === "update";
  const duration = restartWaitDuration(schedule, locale);
  return (
    <ScheduleNotice
      actions={
        <>
          <Button
            disabled={isPending}
            onClick={() => onAnswer("cancel")}
            size="sm"
            type="button"
            variant="ghost"
          >
            {isUpdate
              ? m.restart_cancel_update({}, { locale })
              : m.restart_cancel_restart({}, { locale })}
          </Button>
          <Button
            disabled={isPending}
            onClick={() => onAnswer("restart_now")}
            size="sm"
            type="button"
            variant="ghost"
          >
            {isUpdate
              ? m.restart_update_now({}, { locale })
              : m.restart_restart_now({}, { locale })}
          </Button>
          <Button
            disabled={isPending}
            onClick={() => onAnswer("keep_waiting")}
            size="sm"
            type="button"
            variant="neutral"
          >
            {m.restart_keep_waiting({}, { locale })}
          </Button>
        </>
      }
      description={stillRunsText(schedule.waits_for, locale)}
      message={
        isUpdate
          ? m.restart_update_waited({ duration }, { locale })
          : m.restart_restart_waited({ duration }, { locale })
      }
      state={schedule.state}
      tone="info"
    />
  );
}

function stillRunsText(waits: readonly RestartWait[], locale: Locale): string {
  const running = waits.filter(wait => wait.reason !== "drain_active");
  const names = [...new Set(running.map(wait => restartWaitLabel(wait, locale)))];
  const [first, second] = names;
  if (first === undefined) return m.restart_still_busy({}, { locale });
  if (second === undefined) return m.restart_still_runs_one({ first }, { locale });
  if (names.length === 2) return m.restart_still_runs_two({ first, second }, { locale });
  return m.restart_still_runs_many(
    { first, second, count: (names.length - 2).toLocaleString(locale) },
    { locale }
  );
}

function ApplyingNotice({ action }: { action: ScheduledRestart["action"] }) {
  const locale = useLocale();
  const update = useSettingsUpdate();
  const version = update.data ? settingsProductUpdate(update.data, locale).latestVersion : null;
  const updating = version
    ? m.restart_updating_version({ version }, { locale })
    : m.restart_updating({}, { locale });
  return (
    <RestartBanner
      busy
      className="border-0 px-3.5 py-3 md:px-3.5"
      data-state="applying"
      data-testid="scheduled-restart-notice"
      description={m.restart_applying_help({}, { locale })}
      message={action === "update" ? updating : m.restart_restarting({}, { locale })}
      tone="info"
    />
  );
}

function FailedNotice({ schedule }: { schedule: ScheduledRestart }) {
  const locale = useLocale();
  return (
    <ScheduleNotice
      actions={
        <>
          <DismissButton scheduleId={schedule.id} />
          <Button
            onClick={() => {
              restartDialogStore.trigger.endedScheduleDismissed({ scheduleId: schedule.id });
              restartDialogStore.trigger.restartDialogOpened({ action: schedule.action });
            }}
            size="sm"
            type="button"
            variant="neutral"
          >
            {m.restart_try_again({}, { locale })}
          </Button>
        </>
      }
      description={restartFailureText(schedule.failure, locale)}
      message={
        schedule.action === "update"
          ? m.restart_update_failed({}, { locale })
          : m.restart_restart_failed({}, { locale })
      }
      state={schedule.state}
      tone="destructive"
    />
  );
}

function CanceledNotice({ schedule }: { schedule: ScheduledRestart }) {
  const locale = useLocale();
  return (
    <ScheduleNotice
      actions={<DismissButton scheduleId={schedule.id} />}
      description={m.restart_canceled_help({}, { locale })}
      message={
        schedule.action === "update"
          ? m.restart_update_canceled_elsewhere({}, { locale })
          : m.restart_restart_canceled_elsewhere({}, { locale })
      }
      state={schedule.state}
      tone="info"
    />
  );
}

function DismissButton({ scheduleId }: { scheduleId: string }) {
  const locale = useLocale();
  return (
    <Button
      onClick={() => restartDialogStore.trigger.endedScheduleDismissed({ scheduleId })}
      size="sm"
      type="button"
      variant="ghost"
    >
      {m.restart_dismiss({}, { locale })}
    </Button>
  );
}

function ScheduleNotice({
  tone,
  state,
  message,
  description,
  actions,
}: {
  tone: "info" | "destructive";
  state: ScheduledRestart["state"];
  message: string;
  description: string;
  /** Least important first. */
  actions: ReactNode;
}) {
  const Icon = tone === "info" ? Info : TriangleAlert;
  return (
    <Alert
      className="flex flex-wrap items-center justify-between gap-3 rounded-none border-0 px-3.5 py-3"
      data-state={state}
      data-testid="scheduled-restart-notice"
      role={tone === "info" ? "status" : "alert"}
      variant={tone}
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-2">
        <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        <div className="flex min-w-0 flex-col gap-0.5 text-small-body wrap-anywhere">
          <span className="font-medium text-fg-strong">{message}</span>
          <span className="text-fg-2">{description}</span>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">{actions}</div>
    </Alert>
  );
}
