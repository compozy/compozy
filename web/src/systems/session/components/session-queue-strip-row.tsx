import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { CornerDownRight, ListPlus, Pencil, RotateCcw, Trash2, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";
import { Button, OwnerAvatar, Spinner } from "@compozy/ui";
import {
  canEditQueuedPrompt,
  canSteerQueuedPrompt,
  isOperatorQueuedPrompt,
  queueDeliveryLabel,
  coalescedWakesLabel,
  queuedWakeLabel,
  isQueuedPromptMutable,
  type QueuedPrompt,
  type QueuedPromptOwner,
} from "../lib/queued-prompt";
import { queuedPromptPreview } from "../lib/queued-prompt-preview";
import { sessionMoveArrivalBubbleText } from "../lib/session-move-arrival";
import type { UnconfirmedSend } from "../lib/session-unconfirmed-send";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import type { SessionMessageOrigin } from "../lib/session-message-payload";
import { getDeletedSessionLabel } from "./session-messages/session-message-party";
import { useSessionLabel } from "./session-messages/use-session-label";
import { SessionQueuedSender } from "./session-queued-sender";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";
import { SessionQueuedHeld } from "./session-queued-held";
import { SessionQueuedAttachmentWell } from "./session-queued-attachments";

/** Who parked the row when it was not the operator: avatar tier by kind, then the name. */
function SessionQueuedOwner({ owner }: { owner: QueuedPromptOwner }) {
  const label = owner.id ?? owner.kind;
  const tier = owner.kind === "agent" ? "agent" : owner.kind === "human" ? "human" : "system";
  return (
    <span
      data-testid="composer-queued-owner"
      data-owner-kind={owner.kind}
      className="inline-flex min-w-0 max-w-1/3 items-center gap-1.5 text-micro text-muted-foreground"
    >
      {owner.kind === "agent" && owner.id ? (
        <AgentIdentityChip name={owner.id} size={20} />
      ) : (
        <>
          <OwnerAvatar ownerKind={tier} ownerId={label} name={label} size="sm" />
          <span className="truncate" title={label}>
            {label}
          </span>
        </>
      )}
    </span>
  );
}

function SessionQueuedPreview({ text, className }: { text: string; className?: string }) {
  const locale = useLocale();

  const preview = queuedPromptPreview(text, locale);
  return (
    <span
      data-testid="composer-queued-preview"
      data-preview-kind={preview.kind}
      className={cn(
        "min-w-0 flex-1 truncate text-transcript-body text-muted-foreground",
        className
      )}
      title={sessionMoveArrivalBubbleText(text)}
    >
      {preview.kind === "code" ? (
        <span className="mr-1.5 rounded-xxs bg-surface-2 px-1 font-mono text-mono-id text-subtle">
          {m.composer_code({}, { locale })}
        </span>
      ) : null}
      {preview.text}
    </span>
  );
}

function SessionQueuedState({
  children,
  spinning = false,
  testId,
}: {
  children: ReactNode;
  spinning?: boolean;
  testId: string;
}) {
  return (
    <span
      data-testid={testId}
      className="inline-flex min-w-0 max-w-full items-center gap-1.5 text-micro text-subtle tabular-nums"
    >
      {spinning ? <Spinner className="size-3" /> : null}
      {children}
    </span>
  );
}

function SessionQueuedDelivery({ prompt }: { prompt: QueuedPrompt }) {
  const locale = useLocale();

  if (prompt.held === true) return <SessionQueuedHeld prompt={prompt} />;
  const delivery = queueDeliveryLabel(prompt, locale);
  return delivery ? (
    <SessionQueuedState testId="composer-queued-delivery">{delivery}</SessionQueuedState>
  ) : null;
}

function SessionQueueRowFrame({
  hasActions,
  children,
  className,
  ...props
}: {
  hasActions: boolean;
  children: ReactNode;
  className?: string;
} & Record<`data-${string}`, string | undefined>) {
  return (
    <div
      data-testid="composer-queued-prompt-row"
      className={cn(
        "flex min-h-8 min-w-0 items-center gap-2 py-transcript-meta-gap pl-3.5",
        hasActions ? "pr-transcript-inline-gap" : "pr-3.5",
        className
      )}
      {...props}
    >
      {children}
    </div>
  );
}

function SessionQueuePosition({ children }: { children: ReactNode }) {
  return (
    <span
      data-testid="composer-queued-position"
      className="min-w-3.5 shrink-0 font-mono text-mono-id text-faint tabular-nums"
    >
      {children}
    </span>
  );
}

function SessionQueuedRemove({
  label,
  disabled,
  onRemove,
}: {
  label: string;
  disabled: boolean;
  onRemove: () => void;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      onClick={onRemove}
      disabled={disabled}
      data-testid="composer-queued-remove"
      aria-label={label}
      className="text-faint hover:text-fg"
    >
      <Trash2 aria-hidden="true" className="size-3" />
    </Button>
  );
}

function SessionQueuedSteer({
  prompt,
  disabled,
  label,
  onSteer,
}: {
  prompt: QueuedPrompt;
  disabled: boolean;
  label?: string;
  onSteer: (prompt: QueuedPrompt) => void;
}) {
  const locale = useLocale();

  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      onClick={() => onSteer(prompt)}
      disabled={disabled}
      data-testid="composer-queued-steer"
      aria-label={label}
      className="text-muted-foreground hover:text-fg"
    >
      <CornerDownRight aria-hidden="true" className="size-3" />
      {m.composer_steer({}, { locale })}
    </Button>
  );
}

type SessionLabel = ReturnType<typeof useSessionLabel>;

/** Steer and Remove for a message from another session, named after its sender once known. */
function SessionQueuedSessionMessageActions({
  prompt,
  party,
  title,
  disabled,
  onSteer,
  onRemove,
}: {
  prompt: QueuedPrompt;
  party: SessionLabel;
  title: string;
  disabled: boolean;
  onSteer: (prompt: QueuedPrompt) => void;
  onRemove: (id: string) => void;
}) {
  const locale = useLocale();

  const suffix = party.pending ? "" : m.composer_from_title({ title }, { locale });
  return (
    <div
      role="group"
      aria-label={m.composer_actions_for_message_suffix({ suffix }, { locale })}
      className="flex shrink-0 items-center gap-1"
    >
      {canSteerQueuedPrompt(prompt) ? (
        <SessionQueuedSteer
          prompt={prompt}
          disabled={disabled}
          label={m.composer_steer_message_suffix({ suffix }, { locale })}
          onSteer={onSteer}
        />
      ) : null}
      <SessionQueuedRemove
        label={m.composer_remove_message_suffix({ suffix }, { locale })}
        disabled={disabled}
        onRemove={() => onRemove(prompt.id)}
      />
    </div>
  );
}

/**
 * A message another session sent (S4, VC-05): the sender's provider mark and
 * "From {title}" in the owner slot, the title kept whole before the preview
 * gives way so rows from different senders stay apart. Its text is
 * agent-authored: the operator may steer it into the running turn (promotion
 * changes when, never what) or remove it; edit stays refused
 * (409 `input_agent_authored`).
 */
function SessionQueuedSessionMessageRow({
  prompt,
  sender,
  held,
  disabled,
  actionsHidden,
  onSteer,
  onRemove,
}: Omit<SessionQueueEntryRowProps, "onEdit"> & { sender: SessionMessageOrigin; held: boolean }) {
  const locale = useLocale();

  // The viewing session's workspace: a sender in another one is named with its workspace (Gap 5).
  const viewWorkspaceId = useSessionRuntimeRenderContext()?.workspaceId || sender.workspaceId;
  const party = useSessionLabel({
    sessionId: sender.sessionId,
    workspaceId: sender.workspaceId,
    currentWorkspaceId: viewWorkspaceId,
    agentName: sender.agentName,
    titleAtSend: sender.titleAtSend,
    profileId: sender.profileId,
    address: sender,
  });
  const dispatching = prompt.status === "dispatching";
  const title = party.title ?? getDeletedSessionLabel({}, { locale });
  const actionable = isQueuedPromptMutable(prompt) && !prompt.owner && !actionsHidden;
  return (
    <SessionQueueRowFrame
      hasActions={actionable}
      data-status={prompt.status}
      data-origin="session"
      data-held={held ? "true" : undefined}
    >
      <SessionQueuePosition>#{prompt.position}</SessionQueuePosition>
      <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5">
        <SessionQueuedSender party={party} title={title} />
        <SessionQueuedPreview text={prompt.text} className="basis-full @lg/queue:basis-24" />
        {prompt.attachments ? <SessionQueuedAttachmentWell summary={prompt.attachments} /> : null}
        <SessionQueuedDelivery prompt={prompt} />
      </div>
      {dispatching ? (
        <SessionQueuedState spinning testId="composer-queued-state">
          {m.composer_sending({}, { locale })}
        </SessionQueuedState>
      ) : null}
      {actionable ? (
        <SessionQueuedSessionMessageActions
          prompt={prompt}
          party={party}
          title={title}
          disabled={disabled}
          onSteer={onSteer}
          onRemove={onRemove}
        />
      ) : null}
    </SessionQueueRowFrame>
  );
}

export interface SessionQueueEntryRowProps {
  prompt: QueuedPrompt;
  /** Row verbs are suspended (a mutation or send is in flight). */
  disabled: boolean;
  /** The verbs are absent while another row is being edited or the queue is being cleared. */
  actionsHidden: boolean;
  onSteer: (prompt: QueuedPrompt) => void;
  /** Absent when the surface cannot offer editing: the verb is not rendered. */
  onEdit?: (prompt: QueuedPrompt) => void;
  onRemove: (id: string) => void;
}

function SessionQueuedOperatorActions({
  prompt,
  disabled,
  onSteer,
  onEdit,
  onRemove,
}: SessionQueueEntryRowProps) {
  const locale = useLocale();

  const label = m.composer_actions_for_queued_message_position(
    { position: prompt.position },
    { locale }
  );
  return (
    <div role="group" aria-label={label} className="flex shrink-0 items-center gap-1">
      {canSteerQueuedPrompt(prompt) ? (
        <SessionQueuedSteer prompt={prompt} disabled={disabled} onSteer={onSteer} />
      ) : null}
      {onEdit && canEditQueuedPrompt(prompt) ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          onClick={() => onEdit(prompt)}
          disabled={disabled}
          data-testid="composer-queued-edit"
          aria-label={m.composer_edit_queued_message({}, { locale })}
          className="text-faint hover:text-fg"
        >
          <Pencil aria-hidden="true" className="size-3" />
        </Button>
      ) : null}
      <SessionQueuedRemove
        label={m.composer_remove_from_queue({}, { locale })}
        disabled={disabled}
        onRemove={() => onRemove(prompt.id)}
      />
    </div>
  );
}

/**
 * Session messages and operator entries have distinct actions. Automated
 * entries and dispatching rows show their source and state without actions.
 */
export function SessionQueueEntryRow(props: SessionQueueEntryRowProps) {
  const locale = useLocale();

  const { prompt, disabled, actionsHidden, onSteer, onRemove } = props;
  const held = prompt.held === true;
  if (prompt.sender) {
    return (
      <SessionQueuedSessionMessageRow
        prompt={prompt}
        sender={prompt.sender}
        held={held}
        disabled={disabled}
        actionsHidden={actionsHidden}
        onSteer={onSteer}
        onRemove={onRemove}
      />
    );
  }
  const dispatching = prompt.status === "dispatching";
  const actionable =
    !actionsHidden && isQueuedPromptMutable(prompt) && isOperatorQueuedPrompt(prompt);
  return (
    <SessionQueueRowFrame
      hasActions={actionable}
      data-status={prompt.status}
      data-owner-kind={prompt.owner?.kind}
      data-held={held ? "true" : undefined}
    >
      <SessionQueuePosition>#{prompt.position}</SessionQueuePosition>
      <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5">
        {prompt.componentTitle ? (
          <span className="max-w-1/3 truncate text-micro text-subtle" title={prompt.componentTitle}>
            {m.composer_via({}, { locale })} {prompt.componentTitle}
          </span>
        ) : null}
        {prompt.owner?.kind === "synthetic" ? (
          <SessionQueuedState testId="composer-queued-source">
            {queuedWakeLabel(prompt.syntheticKind, locale)}
          </SessionQueuedState>
        ) : prompt.owner ? (
          <SessionQueuedOwner owner={prompt.owner} />
        ) : null}
        {prompt.attachments ? <SessionQueuedAttachmentWell summary={prompt.attachments} /> : null}
        <SessionQueuedPreview
          className="basis-24"
          text={
            prompt.coalescedWakes
              ? coalescedWakesLabel(prompt.coalescedWakes, locale, prompt.syntheticKind)
              : prompt.text
          }
        />
        <SessionQueuedDelivery prompt={prompt} />
      </div>
      {dispatching ? (
        <SessionQueuedState spinning testId="composer-queued-state">
          {m.composer_sending({}, { locale })}
        </SessionQueuedState>
      ) : null}
      {actionable ? <SessionQueuedOperatorActions {...props} /> : null}
    </SessionQueueRowFrame>
  );
}

export interface SessionUnconfirmedRowProps {
  send: UnconfirmedSend;
  disabled: boolean;
  onRetry?: (id: string) => void;
  onDiscard?: (id: string) => void;
}

/**
 * Retry replays the unconfirmed send's identity. Discard only drops the local row.
 */
export function SessionUnconfirmedRow({
  send,
  disabled,
  onRetry,
  onDiscard,
}: SessionUnconfirmedRowProps) {
  const locale = useLocale();

  const retrying = send.phase === "retrying";
  return (
    <SessionQueueRowFrame hasActions={!retrying} data-local="unconfirmed" data-phase={send.phase}>
      <SessionQueuePosition>—</SessionQueuePosition>
      <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">
        <SessionQueuedPreview text={send.text} className="basis-24" />
        {retrying ? (
          <SessionQueuedState spinning testId="composer-queued-state">
            {m.composer_retrying({}, { locale })}
          </SessionQueuedState>
        ) : (
          <SessionQueuedState testId="composer-queued-state">
            <span title={send.identity.messageId}>
              {m.composer_not_confirmed_retry_or_discard({}, { locale })}
            </span>
          </SessionQueuedState>
        )}
      </div>
      {retrying ? null : (
        <div className="flex shrink-0 items-center gap-1">
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={() => onRetry?.(send.id)}
            disabled={disabled || !onRetry}
            data-testid="composer-queued-retry"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
            {m.composer_retry({}, { locale })}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            onClick={() => onDiscard?.(send.id)}
            disabled={disabled || !onDiscard}
            data-testid="composer-queued-discard"
            aria-label={m.composer_discard({}, { locale })}
            className="text-faint hover:text-fg"
          >
            <X aria-hidden="true" className="size-3" />
          </Button>
        </div>
      )}
    </SessionQueueRowFrame>
  );
}
