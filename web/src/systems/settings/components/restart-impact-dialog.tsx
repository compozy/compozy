import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { Info, RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
} from "@compozy/ui";

import {
  useRestartImpactDialog,
  type RestartDialogTarget,
  type RestartImpactList,
} from "../hooks/use-restart-impact-dialog";
import { isQuietImpact, restartImpactSummary } from "../lib/restart-impact-view";
import { RestartImpactGroups, RestartImpactSkeleton } from "./restart-impact-groups";

export interface RestartImpactDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  target: RestartDialogTarget;
  /** Starts the restart or the update at once. A rejection stays in the dialog. */
  onNow: () => Promise<unknown>;
  /**
   * The control that shows the wait. It takes focus after **When idle**, because it replaces the
   * control that opened the dialog.
   */
  waitControlId?: string;
  /** The restart waits now. For a place that has no control for the wait. */
  onWaiting?: () => void;
}

/** What a restart does to the work that runs now, and the choice between waiting and going now. */
export function RestartImpactDialog({
  open,
  onOpenChange,
  target,
  onNow,
  waitControlId,
  onWaiting,
}: RestartImpactDialogProps) {
  const isWaiting = useRef(false);
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="flex max-h-[min(40rem,calc(100dvh-2rem))] flex-col sm:max-w-[34rem]"
        data-testid="restart-dialog"
        finalFocus={() => {
          const control =
            isWaiting.current && waitControlId ? document.getElementById(waitControlId) : null;
          isWaiting.current = false;
          return control ?? true;
        }}
        unframed
      >
        <RestartImpactPanel
          onDone={() => onOpenChange(false)}
          onNow={onNow}
          onWaiting={() => {
            isWaiting.current = true;
            onOpenChange(false);
            onWaiting?.();
          }}
          target={target}
        />
      </DialogContent>
    </Dialog>
  );
}

function RestartImpactPanel({
  target,
  onNow,
  onDone,
  onWaiting,
}: {
  target: RestartDialogTarget;
  onNow: () => Promise<unknown>;
  onDone: () => void;
  onWaiting: () => void;
}) {
  const locale = useLocale();
  const dialog = useRestartImpactDialog({ target, onNow, onDone, onWaiting });
  const { list } = dialog;
  const isUpdate = target.request.action === "update";
  const isQuiet = list.status === "ready" && isQuietImpact(list.impact);
  const canWait = list.status !== "unsupported" && !isQuiet;
  // A linked computer explains why it has no list. This computer only misses the choice.
  const hasBody = !isQuiet && (list.status !== "unsupported" || target.computer !== undefined);
  return (
    <>
      <DialogHeader className="pe-12" variant="ruled">
        <DialogTitle>{dialogTitle(target, locale)}</DialogTitle>
        <DialogDescription>{dialogSummary(list, target, locale)}</DialogDescription>
      </DialogHeader>
      {hasBody || dialog.error ? (
        <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-5 py-4">
          {dialog.error ? <NotStartedAlert isUpdate={isUpdate} message={dialog.error} /> : null}
          {hasBody ? <RestartImpactBody list={list} target={target} /> : null}
        </div>
      ) : null}
      <RestartImpactActions canWait={canWait} dialog={dialog} isUpdate={isUpdate} />
    </>
  );
}

function NotStartedAlert({ isUpdate, message }: { isUpdate: boolean; message: string }) {
  const locale = useLocale();
  return (
    <Alert role="alert" variant="destructive">
      <TriangleAlert aria-hidden="true" />
      <AlertTitle>
        {isUpdate
          ? m.restart_update_not_started({}, { locale })
          : m.restart_restart_not_started({}, { locale })}
      </AlertTitle>
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  );
}

function RestartImpactActions({
  dialog,
  canWait,
  isUpdate,
}: {
  dialog: ReturnType<typeof useRestartImpactDialog>;
  canWait: boolean;
  isUpdate: boolean;
}) {
  const locale = useLocale();
  return (
    <DialogFooter variant="ruled">
      <DialogClose className="sm:me-auto" render={<Button type="button" variant="ghost" />}>
        {m.restart_cancel({}, { locale })}
      </DialogClose>
      <Button
        data-testid="restart-dialog-now"
        disabled={dialog.isPending}
        onClick={dialog.restartNow}
        type="button"
        variant={canWait ? "neutral" : "primary"}
      >
        {isUpdate ? m.restart_update_now({}, { locale }) : m.restart_restart_now({}, { locale })}
      </Button>
      {canWait ? (
        <Button
          autoFocus
          data-testid="restart-dialog-when-idle"
          disabled={dialog.isPending || dialog.isSupportPending}
          onClick={dialog.restartWhenIdle}
          type="button"
          variant="primary"
        >
          {isUpdate
            ? m.restart_update_when_idle({}, { locale })
            : m.restart_restart_when_idle({}, { locale })}
        </Button>
      ) : null}
    </DialogFooter>
  );
}

function dialogTitle(target: RestartDialogTarget, locale: Locale): string {
  if (target.computer) {
    return m.restart_title_update_computer({ computer: target.computer.name }, { locale });
  }
  if (target.request.action === "restart") return m.restart_title_restart({}, { locale });
  return target.version
    ? m.restart_title_update_version({ version: target.version }, { locale })
    : m.restart_title_update({}, { locale });
}

function dialogSummary(
  list: RestartImpactList,
  target: RestartDialogTarget,
  locale: Locale
): string {
  switch (list.status) {
    case "loading":
      return m.restart_checking_summary({}, { locale });
    case "failed":
      return m.restart_back_soon({}, { locale });
    case "unsupported":
      return target.computer
        ? m.restart_computer_pauses({ computer: target.computer.name }, { locale })
        : m.restart_this_computer_pauses({}, { locale });
    case "ready":
      return restartImpactSummary(list.impact, target.request.action, locale);
  }
}

function RestartImpactBody({
  list,
  target,
}: {
  list: RestartImpactList;
  target: RestartDialogTarget;
}) {
  const locale = useLocale();
  switch (list.status) {
    case "loading":
      return <RestartImpactSkeleton />;
    case "failed":
      return (
        <Alert role="alert" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>{m.restart_check_failed({}, { locale })}</AlertTitle>
          <AlertDescription>
            {target.request.action === "update"
              ? m.restart_check_failed_update({}, { locale })
              : m.restart_check_failed_restart({}, { locale })}
          </AlertDescription>
          <AlertActions>
            <Button
              disabled={list.retrying}
              onClick={list.retry}
              size="sm"
              type="button"
              variant="neutral"
            >
              {list.retrying ? <Spinner aria-hidden="true" /> : <RefreshCw aria-hidden="true" />}
              {m.restart_try_again({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      );
    case "unsupported":
      return target.computer ? (
        <Alert role="status" variant="info">
          <Info aria-hidden="true" />
          <AlertTitle>
            {m.restart_computer_older({ computer: target.computer.name }, { locale })}
          </AlertTitle>
          <AlertDescription>{m.restart_computer_older_help({}, { locale })}</AlertDescription>
        </Alert>
      ) : null;
    case "ready":
      return <RestartImpactGroups added={list.added} impact={list.impact} />;
  }
}
