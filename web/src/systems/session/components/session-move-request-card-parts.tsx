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
  SessionMoveRequestStatus,
  SessionMoveTargetRow,
  SessionMoveWriter,
  SessionMoveWritersNotice,
} from "../lib/session-move-view";
import { SessionMoveWritersReview } from "./session-move-dialog-parts";
import type { SessionMoveRequestCardViewProps } from "./session-move-request-card-view";

const RECEIPT_SURFACE =
  "rounded-md border border-line-soft bg-surface-2/60 px-3 py-1.5 text-muted-foreground";

export const SETTLED_REQUEST_STATUSES: ReadonlySet<SessionMoveRequestStatus> = new Set([
  "dismissed",
  "dismissed-by-message",
  "superseded",
  "closed",
  "failed",
  "expired",
  "moved",
]);

export function SettledMoveReceipt({
  status,
  movedTo,
  error,
  onOpenMoved,
}: Pick<SessionMoveRequestCardViewProps, "status" | "movedTo" | "error" | "onOpenMoved">) {
  if (status === "moved") {
    return (
      <Receipt
        className={RECEIPT_SURFACE}
        data-status={status}
        data-testid="session-move-request-receipt"
        icon={<ArrowRight />}
        tone="allowed"
      >
        Moved to <b>{movedTo}</b>
        {onOpenMoved ? (
          <>
            {" · "}
            <Button className="h-auto px-0" onClick={onOpenMoved} size="xs" variant="link">
              Open on {movedTo}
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
        Move to <b>{movedTo}</b> failed: {error}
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
        Move suggestion expired
      </Receipt>
    );
  }
  const text =
    status === "dismissed-by-message"
      ? "Dismissed: you sent a message"
      : status === "superseded"
        ? "A newer move request replaced this one."
        : status === "closed"
          ? `This move request was ${error ?? "closed"}.`
          : "Move suggestion dismissed";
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
  return (
    <Dock
      aria-label="Move request"
      data-status="moving"
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">Moving to {targetName}…</Dock.Title>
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
  return (
    <Dock
      aria-label="Move request"
      className="max-h-[min(50dvh,430px)] overflow-hidden"
      data-status="writers-changed"
      data-testid="session-move-request"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MonitorUp} tone="well" />
        <Dock.Title className="min-w-0 flex-1">Move to {targetName} needs your review</Dock.Title>
        {countLabel ? <Dock.Count>{countLabel}</Dock.Count> : null}
      </Dock.Head>
      <Dock.Body className="min-h-0 flex-1 overflow-y-auto">
        <SessionMoveWritersReview notice={notice} writers={writers} />
      </Dock.Body>
      <Dock.Actions className="justify-end border-t border-line-soft pt-3">
        <Button onClick={onCancel} size="sm" type="button" variant="ghost">
          Cancel move
          <Dock.Key>Esc</Dock.Key>
        </Button>
        <Button onClick={onConfirm} size="sm" type="button">
          Stop and move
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
          <span className="truncate font-mono text-mono-id text-subtle">{target.projectPath}</span>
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
          Change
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
