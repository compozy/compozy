import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  ConfirmDialog,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { RotateCcw, Square } from "@compozy/ui/icons";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { processPortsSentence, sessionProcessChoiceCopy } from "../lib/session-process-choice";

interface SessionPrimaryActionProps {
  showUnarchiveAction: boolean;
  showStopAction: boolean;
  controlsBusy: boolean;
  isUnarchiving: boolean;
  isStopping: boolean;
  onUnarchive: () => void;
  /** `processes` answers what happens to running processes; absent when none run. */
  onStop: (processes?: SessionProcessPolicy) => void;
  hasLiveGoal?: boolean;
  /** Processes the session left running; above zero the stop asks about them. */
  runningProcesses?: number;
  processPorts?: readonly number[];
}

function primaryAction(props: SessionPrimaryActionProps, locale: Locale = getLocale()) {
  if (props.showUnarchiveAction)
    return {
      onClick: props.onUnarchive,
      disabled: props.controlsBusy,
      busy: props.isUnarchiving,
      testId: "unarchive-button",
      label: m.transcript_unarchive_session({}, { locale }),
      Glyph: RotateCcw,
    };
  if (props.showStopAction)
    return {
      onClick: () => props.onStop(),
      disabled: props.controlsBusy && !props.isStopping,
      busy: props.isStopping,
      testId: "stop-button",
      label: m.transcript_stop_session({}, { locale }),
      Glyph: Square,
    };
  return null;
}

export function SessionPrimaryAction(props: SessionPrimaryActionProps) {
  const locale = useLocale();

  const action = primaryAction(props, locale);
  return action ? (
    <SessionPrimaryActionControl key={action.testId} {...props} action={action} />
  ) : null;
}

function SessionPrimaryActionControl({
  action,
  ...props
}: SessionPrimaryActionProps & { action: NonNullable<ReturnType<typeof primaryAction>> }) {
  const [confirmStop, setConfirmStop] = useState(false);
  const Glyph = action.busy ? Spinner : action.Glyph;
  return (
    <>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="focus-visible:shadow-focus-inset"
              onClick={() => {
                if (
                  props.showStopAction &&
                  !props.isStopping &&
                  (props.hasLiveGoal !== false || (props.runningProcesses ?? 0) > 0)
                )
                  setConfirmStop(true);
                else action.onClick();
              }}
              disabled={action.disabled}
              data-testid={action.testId}
              aria-label={action.label}
            />
          }
        >
          <Glyph aria-hidden="true" className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>{action.label}</TooltipContent>
      </Tooltip>
      <SessionStopDialog
        open={confirmStop && props.showStopAction}
        onOpenChange={setConfirmStop}
        onStop={props.onStop}
        hasLiveGoal={props.hasLiveGoal}
        runningProcesses={props.runningProcesses}
        processPorts={props.processPorts}
      />
    </>
  );
}

type SessionStopDialogProps = Pick<
  SessionPrimaryActionProps,
  "onStop" | "hasLiveGoal" | "runningProcesses" | "processPorts"
> & {
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

export function SessionStopDialog(props: SessionStopDialogProps) {
  const locale = useLocale();

  const runningProcesses = props.runningProcesses ?? 0;
  const processChoice =
    runningProcesses > 0 ? sessionProcessChoiceCopy("stop", 1, runningProcesses, locale) : null;
  const stop = (processes?: SessionProcessPolicy) => {
    props.onOpenChange(false);
    props.onStop(processes);
  };
  return (
    <ConfirmDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={m.transcript_stop_this_session({}, { locale })}
      description={[
        props.hasLiveGoal === true
          ? m.transcript_the_current_work_will_be_interrupted_and_this({}, { locale })
          : props.hasLiveGoal === false
            ? m.transcript_the_current_work_will_be_interrupted({}, { locale })
            : m.transcript_the_current_work_will_be_interrupted_any_active({}, { locale }),
        processChoice?.description,
        processPortsSentence(props.processPorts ?? [], locale),
      ]
        .filter(Boolean)
        .join(" ")}
      note={
        props.hasLiveGoal === true
          ? m.transcript_sending_a_message_reopens_the_session_the_goal({}, { locale })
          : m.transcript_sending_a_message_reopens_the_session({}, { locale })
      }
      confirmLabel={processChoice?.confirmLabel ?? m.transcript_stop_session({}, { locale })}
      cancelLabel={
        processChoice
          ? m.transcript_cancel({}, { locale })
          : m.transcript_keep_working({}, { locale })
      }
      tone="warning"
      icon={Square}
      className={processChoice ? "sm:max-w-lg" : undefined}
      contentProps={{ "data-testid": "stop-session-dialog" }}
      confirmButtonProps={{ "data-testid": "stop-session-confirm" }}
      alternateAction={
        processChoice
          ? {
              label: processChoice.keepLabel,
              onSelect: () => stop("keep"),
              buttonProps: { "data-testid": "stop-session-keep-processes" },
            }
          : undefined
      }
      onConfirm={() => stop(processChoice ? "terminate" : undefined)}
    />
  );
}
