import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";
import * as dialogs from "@compozy/i18n/messages/session_dialogs";
import {
  Button,
  Checkbox,
  Field,
  FieldLabel,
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
  onStop: (processes?: SessionProcessPolicy, includeChildren?: boolean) => void;
  hasLiveGoal?: boolean;
  /** Processes the session left running; above zero the stop asks about them. */
  runningProcesses?: number;
  processPorts?: readonly number[];
}

function primaryAction(props: SessionPrimaryActionProps, locale: Locale) {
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
  childCount?: number;
  sessionCount?: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

/** What the stop does to the work, the children, the goal and the processes. */
function stopConsequences(
  { hasLiveGoal, processPorts, childCount = 0, sessionCount = 1 }: SessionStopDialogProps,
  processDescription: string | undefined,
  locale: Locale
) {
  const children =
    childCount > 0
      ? dialogs.session_dialogs_stop_children_detail({ count: childCount }, { locale })
      : undefined;
  const ports = processPortsSentence(processPorts ?? [], locale);
  const join = (work?: string) =>
    [children, work, processDescription, ports].filter(Boolean).join(" ");
  if (sessionCount > 1) return { description: join(), note: undefined };
  const reopens = m.transcript_sending_a_message_reopens_the_session({}, { locale });
  if (hasLiveGoal === true)
    return {
      description: join(m.transcript_the_current_work_will_be_interrupted_and_this({}, { locale })),
      note: m.transcript_sending_a_message_reopens_the_session_the_goal({}, { locale }),
    };
  if (hasLiveGoal === false)
    return {
      description: join(m.transcript_the_current_work_will_be_interrupted({}, { locale })),
      note: reopens,
    };
  return {
    description: join(m.transcript_the_current_work_will_be_interrupted_any_active({}, { locale })),
    note: reopens,
  };
}

function stopWithChildrenLabels(multiple: boolean, locale: Locale) {
  return multiple
    ? {
        all: dialogs.session_dialogs_stop_selected_with_children({}, { locale }),
        only: dialogs.session_dialogs_stop_selected_only({}, { locale }),
      }
    : {
        all: dialogs.session_dialogs_stop_with_children({}, { locale }),
        only: dialogs.session_dialogs_stop_parent_only({}, { locale }),
      };
}

type StopChoice = (processes?: SessionProcessPolicy, includeChildren?: boolean) => void;

/** The narrower stop: the session without its children, or without its processes. */
function alternateStop(
  onlySession: string | undefined,
  keep: string | undefined,
  stop: StopChoice
) {
  if (onlySession)
    return {
      label: onlySession,
      onSelect: () => stop(undefined, false),
      buttonProps: { "data-testid": "stop-session-only" },
    };
  if (keep)
    return {
      label: keep,
      onSelect: () => stop("keep"),
      buttonProps: { "data-testid": "stop-session-keep-processes" },
    };
  return undefined;
}

export function SessionStopDialog(props: SessionStopDialogProps) {
  const locale = useLocale();

  const [keepProcesses, setKeepProcesses] = useState(true);
  const choiceId = useId();
  const runningProcesses = props.runningProcesses ?? 0;
  const sessions = props.sessionCount ?? 1;
  const children = props.childCount ?? 0;
  const multiple = sessions > 1;
  const processChoice =
    runningProcesses > 0
      ? sessionProcessChoiceCopy("stop", sessions, runningProcesses, locale)
      : null;
  const childLabels = children > 0 ? stopWithChildrenLabels(multiple, locale) : null;
  const { description, note } = stopConsequences(props, processChoice?.description, locale);
  const stop: StopChoice = (processes, includeChildren) => {
    if (children > 0)
      props.onStop(
        processChoice ? (keepProcesses ? "keep" : "terminate") : undefined,
        includeChildren
      );
    else props.onStop(processes);
    props.onOpenChange(false);
  };
  return (
    <ConfirmDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={
        multiple
          ? dialogs.session_dialogs_stop_selected_title({ count: sessions }, { locale })
          : m.transcript_stop_this_session({}, { locale })
      }
      body={
        children > 0 && processChoice ? (
          <Field orientation="horizontal">
            <Checkbox
              id={choiceId}
              checked={keepProcesses}
              onCheckedChange={value => setKeepProcesses(value === true)}
            />
            <FieldLabel htmlFor={choiceId}>{processChoice.keepLabel}</FieldLabel>
          </Field>
        ) : undefined
      }
      description={description}
      note={note}
      confirmLabel={
        childLabels?.all ?? processChoice?.confirmLabel ?? m.transcript_stop_session({}, { locale })
      }
      cancelLabel={
        processChoice
          ? m.transcript_cancel({}, { locale })
          : m.transcript_keep_working({}, { locale })
      }
      tone="warning"
      icon={Square}
      className={children || processChoice ? "sm:max-w-lg" : undefined}
      contentProps={{ "data-testid": "stop-session-dialog" }}
      confirmButtonProps={{ "data-testid": "stop-session-confirm" }}
      alternateAction={alternateStop(childLabels?.only, processChoice?.keepLabel, stop)}
      onConfirm={() => stop(processChoice ? "terminate" : undefined, true)}
    />
  );
}
