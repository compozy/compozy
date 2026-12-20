import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowRight,
  History,
  MonitorUp,
  Sparkles,
  TimerOff,
  TriangleAlert,
  X,
} from "@compozy/ui/icons";

import { Alert, AlertDescription, Button, Dock, KindIcon, Receipt, Spinner } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import type {
  SessionMoveComputer,
  SessionMoveTargetRow,
  SessionMoveWriter,
  SessionMoveWritersNotice,
} from "../lib/session-move-view";
import { SessionMoveWritersReview } from "./session-move-dialog-parts";
import type { SessionMoveRequestCardViewProps } from "./session-move-request-card-view";

const RECEIPT_SURFACE =
  "rounded-md border border-line-soft bg-surface-2/60 px-3 py-1.5 text-muted-foreground";

export function SettledMoveReceipt({
  status,
  movedTo,
  error,
  onOpenMoved,
}: Pick<SessionMoveRequestCardViewProps, "status" | "movedTo" | "error" | "onOpenMoved">) {
  const locale = useLocale();

  if (status === "moved") {
    return (
      <Receipt
        className={RECEIPT_SURFACE}
        data-status={status}
        data-testid="session-move-request-receipt"
        icon={<ArrowRight />}
        tone="allowed"
      >
        {m.session_moves_moved_to({}, { locale })} <b>{movedTo}</b>
        {onOpenMoved ? (
          <>
            {" · "}
            <Button className="h-auto px-0" onClick={onOpenMoved} size="xs" variant="link">
              {m.session_moves_open_on({}, { locale })} {movedTo}
            </Button>
          </>
        ) : null}
      </Receipt>
    );
  }
  if (status === "failed") {
    return (
      <Receipt
        className={RECEIPT_SURFACE}
        data-status={status}
        data-testid="session-move-request-receipt"
        icon={<TriangleAlert />}
        tone="rejected"
        wrap
      >
        {m.session_moves_move_to({}, { locale })} <b>{movedTo}</b>{" "}
        {m.session_moves_failed({}, { locale })} {error}
      </Receipt>
    );
  }
  if (status === "expired") {
    return (
      <Receipt
        className={RECEIPT_SURFACE}
        data-status={status}
        data-testid="session-move-request-receipt"
        icon={<TimerOff />}
        tone="neutral"
      >
        {m.session_moves_move_suggestion_expired({}, { locale })}
      </Receipt>
    );
  }
  const text =
    status === "dismissed-by-message"
      ? m.session_moves_dismissed_you_sent_a_message({}, { locale })
      : status === "superseded"
        ? m.session_moves_a_newer_move_request_replaced_this_one({}, { locale })
        : status === "closed"
          ? m.session_moves_this_move_request_was_value(
              { value: error ?? m.session_moves_closed({}, { locale }) },
              { locale }
            )
          : m.session_moves_move_suggestion_dismissed({}, { locale });
  return (
    <Receipt
      className={RECEIPT_SURFACE}
      data-status={status}
      data-testid="session-move-request-receipt"
      icon={status === "superseded" ? <History /> : <X />}
      tone="neutral"
    >
      {text}
    </Receipt>
  );
}

/** `moving`: the card folds into one progress line until the move settles. */
export function MovingRequestLine({
  targetName,
  progressLabel,
}: {
  targetName: string;
  progressLabel?: string | null;
}) {
  const locale = useLocale();

  return (
    <Dock
      aria-label={m.session_moves_move_request({}, { locale })}
      data-status="moving"
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">
          {m.session_moves_moving_to({}, { locale })} {targetName}…
        </Dock.Title>
        {progressLabel ? (
          <span
            className="inline-flex shrink-0 items-center gap-2 text-form-label text-subtle tabular-nums"
            role="status"
          >
            <Spinner aria-hidden="true" className="size-3.5" />
            {progressLabel}
          </span>
        ) : null}
      </Dock.Head>
    </Dock>
  );
}

/** `writers-changed` (Q21): new processes started after the confirm, so the card asks again. */
export function WritersReviewCard({
  targetName,
  writers,
  notice = "changed",
  countLabel,
  onConfirm,
  onCancel,
}: {
  targetName: string;
  writers: readonly SessionMoveWriter[];
  notice?: SessionMoveWritersNotice;
  countLabel?: string | null;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const locale = useLocale();

  return (
    <Dock
      aria-label={m.session_moves_move_request({}, { locale })}
      className="max-h-[min(50dvh,430px)] overflow-y-auto wrap-anywhere"
      data-status="writers-changed"
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">
          {m.session_moves_move_to({}, { locale })} {targetName}{" "}
          {m.session_moves_needs_your_review({}, { locale })}
        </Dock.Title>
        {countLabel ? <Dock.Count>{countLabel}</Dock.Count> : null}
      </Dock.Head>
      <Dock.Body
        tabIndex={0}
        className="min-h-0 flex-1 overflow-y-auto focus-visible:shadow-focus-inset focus-visible:outline-none"
      >
        <SessionMoveWritersReview notice={notice} writers={writers} />
      </Dock.Body>
      <Dock.Actions className="flex-wrap justify-end border-t border-line-soft pt-3">
        <Button onClick={onCancel} size="sm" type="button" variant="ghost">
          {m.session_moves_cancel_move({}, { locale })}
          <Dock.Key>Esc</Dock.Key>
        </Button>
        <Button onClick={onConfirm} size="sm" type="button">
          {m.session_moves_stop_and_move({}, { locale })}
          <Dock.Key>⏎</Dock.Key>
        </Button>
      </Dock.Actions>
    </Dock>
  );
}

export function ConfirmRouteBar({
  source,
  sourceName,
  target,
  onBack,
}: {
  source?: SessionMoveComputer;
  sourceName: string;
  target: SessionMoveTargetRow;
  onBack?: () => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-md border border-line-soft bg-sunken px-3 py-2">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-small-body">
        <span className="inline-flex items-center gap-1.5 text-muted-foreground">
          {source ? (
            <ComputerPlatformIcon
              className="size-3.5 shrink-0"
              iconKind={source.iconKind}
              platform={source.platform}
              size="sm"
              tone="muted"
            />
          ) : null}
          <span>{sourceName}</span>
        </span>
        <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
        <span className="inline-flex items-center gap-1.5 font-medium text-fg">
          <ComputerPlatformIcon
            className="size-3.5 shrink-0"
            iconKind={target.iconKind}
            platform={target.platform}
            size="sm"
            tone="default"
          />
          <span>{target.name}</span>
        </span>
        {target.projectPath ? (
          <span className="min-w-0 wrap-anywhere font-mono text-mono-id text-subtle">
            {target.projectPath}
          </span>
        ) : null}
      </div>
      {onBack ? (
        <Button
          className="h-auto px-1.5 text-meta text-muted-foreground"
          onClick={onBack}
          size="xs"
          type="button"
          variant="ghost"
        >
          {m.session_moves_change({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

export function MoveRefusalNotice({
  error,
  errorTone,
  errorAction,
}: {
  error: string;
  errorTone?: "brand" | "destructive";
  errorAction?: { label: string; onAction: () => void } | null;
}) {
  const isPlanUpgrade =
    errorTone === "brand" ||
    (errorTone === undefined && (errorAction?.label === "Upgrade" || /\bPro\b/i.test(error)));
  return (
    <Alert
      data-testid="session-move-request-error"
      role={isPlanUpgrade ? "status" : "alert"}
      variant={isPlanUpgrade ? "brand" : "destructive"}
    >
      {isPlanUpgrade ? <Sparkles aria-hidden="true" /> : <TriangleAlert aria-hidden="true" />}
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>{error}</span>
        {errorAction ? (
          <Button
            onClick={errorAction.onAction}
            size="xs"
            type="button"
            variant={isPlanUpgrade ? "default" : "secondary"}
          >
            {errorAction.label}
          </Button>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}
