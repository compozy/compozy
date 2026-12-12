import { Megaphone } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, cn, Icon, type AgentAvatarState } from "@compozy/ui";

import { AgentIdentityMark } from "@/systems/agent/components/agent-identity-mark";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";
import { SessionBadgeGlyph } from "@/systems/session/components/session-badge-mark";

import { finishedDeliveryBody, type AttentionDelivery } from "../lib/attention-delivery";
import { mcpAuthNoticeContent } from "../lib/attention-notification-content";
import { McpAuthMark } from "./attention-bell-row";

/**
 * Attention toast content. One anatomy for all three kinds: mark, what
 * happened, and where it happened. The toast body itself is the jump, so
 * needs-you toasts carry no buttons — only the coalesced completion has an
 * action, because its landing is a list rather than a session.
 */

export function ToastFrame({
  mark,
  title,
  body,
  meta,
  action,
  onActivate,
  testId,
}: {
  mark: React.ReactNode;
  title: string;
  body?: string;
  meta: string;
  action?: { label: string; onClick: () => void };
  onActivate?: () => void;
  testId: string;
}) {
  return (
    <div
      data-testid={testId}
      className="pointer-events-auto relative flex w-full items-start gap-2.5 rounded-lg bg-popover p-3 text-start shadow-pop"
    >
      {mark}
      <span className="flex min-w-0 flex-1 flex-col gap-0.5 wrap-anywhere">
        {onActivate ? (
          // The title's stretched overlay makes the whole card the jump without
          // nesting the action button inside another interactive element.
          <button
            type="button"
            onClick={onActivate}
            className={cn(
              "line-clamp-2 text-start text-small-body font-semibold text-fg-strong focus-visible:outline-none",
              "after:absolute after:inset-0 after:rounded-lg focus-visible:after:shadow-focus-ring"
            )}
          >
            {title}
          </button>
        ) : (
          <span className="line-clamp-2 text-small-body font-medium text-fg-strong">{title}</span>
        )}
        {body ? <span className="text-small-body text-fg">{body}</span> : null}
        {meta ? (
          <span className="mt-0.5 font-mono text-eyebrow text-muted-foreground">{meta}</span>
        ) : null}
        {action ? (
          <span className="relative z-10 mt-1.5 flex">
            <Button
              className="h-auto min-h-8 max-w-full whitespace-normal"
              size="sm"
              variant="secondary"
              onClick={action.onClick}
            >
              {action.label}
            </Button>
          </span>
        ) : null}
      </span>
    </div>
  );
}

export interface AttentionToastProps {
  delivery: AttentionDelivery;
  onActivate: () => void;
}

export interface AttentionToastOverflowLedgeProps {
  count: number;
  onActivate: () => void;
}

/** The quiet fifth row in a needs-you burst; older actions remain in the bell. */
export function AttentionToastOverflowLedge({
  count,
  onActivate,
}: AttentionToastOverflowLedgeProps) {
  return (
    <Button
      type="button"
      variant="secondary"
      size="sm"
      className="pointer-events-auto w-full justify-center shadow-pop"
      data-testid="os-attention-toast-overflow"
      onClick={onActivate}
    >
      +{count} more need you
    </Button>
  );
}

function attentionDeliveryWorkspace(delivery: AttentionDelivery) {
  if (delivery.kind === "finished") return delivery.targets[0]?.workspaceId;
  if (delivery.kind === "mcp-auth") return delivery.notice.workspace_id || undefined;
  return delivery.target?.workspaceId;
}

/** A payload with no agent keeps the session's badge rather than a face for nobody. */
function AttentionAgentMark({
  target,
  state,
  fallback,
}: {
  target: { agentName: string; workspaceId?: string };
  state?: AgentAvatarState;
  fallback: ReactNode;
}) {
  if (!target.agentName) return fallback;
  return (
    <AgentIdentityMark
      agentScope={{ workspace: target.workspaceId }}
      name={target.agentName}
      size={32}
      state={state}
      surfaceClassName="ring-popover"
    />
  );
}

type IdentityOf = ReturnType<typeof useAgentIdentityResolverView>;

interface DeliveryToastProps<TKind extends AttentionDelivery["kind"]> {
  delivery: Extract<AttentionDelivery, { kind: TKind }>;
  identityOf: IdentityOf;
  onActivate: () => void;
}

function NeedsYouToast({ delivery, identityOf, onActivate }: DeliveryToastProps<"needs-you">) {
  const { target } = delivery;
  const label = identityOf(target.agentName).label;
  return (
    <ToastFrame
      testId="os-attention-toast-needs-you"
      mark={
        <AttentionAgentMark
          fallback={<SessionBadgeGlyph badge={target.badge} />}
          state="needs-you"
          target={target}
        />
      }
      title={label ? `${label} needs you` : target.title}
      body={label ? `${target.title}: ${target.reason}` : target.reason}
      meta={target.workspaceLabel}
      onActivate={onActivate}
    />
  );
}

function FinishedToast({ delivery, identityOf, onActivate }: DeliveryToastProps<"finished">) {
  const { targets } = delivery;
  const single = targets.length === 1 ? targets[0] : undefined;
  if (!single) {
    return (
      <ToastFrame
        testId="os-attention-toast-finished"
        mark={<SessionBadgeGlyph badge="done" />}
        title={`${targets.length} sessions finished`}
        meta={[...new Set(targets.map(target => target.workspaceLabel))].join(" · ")}
        action={{ label: "Review finished", onClick: onActivate }}
      />
    );
  }
  return (
    <ToastFrame
      testId="os-attention-toast-finished"
      mark={<AttentionAgentMark fallback={<SessionBadgeGlyph badge="done" />} target={single} />}
      title={single.title}
      body={finishedDeliveryBody(single)}
      meta={[single.workspaceLabel, identityOf(single.agentName).label].filter(Boolean).join(" · ")}
      onActivate={onActivate}
    />
  );
}

function AgentNoticeToast({ delivery, identityOf, onActivate }: DeliveryToastProps<"agent">) {
  const { notification, target } = delivery;
  return (
    <ToastFrame
      testId="os-attention-toast-agent"
      mark={
        <AttentionAgentMark
          fallback={
            <span
              aria-hidden="true"
              className="grid size-4.5 shrink-0 place-items-center rounded-full bg-info-tint text-info"
            >
              <Icon as={Megaphone} size="xs" />
            </span>
          }
          target={{ agentName: target?.agentName ?? "", workspaceId: target?.workspaceId }}
        />
      }
      title={notification.title}
      {...(notification.body ? { body: notification.body } : {})}
      // Unresolved targets omit the missing half rather than print raw IDs.
      meta={[target?.workspaceLabel, target?.agentName ? identityOf(target.agentName).label : null]
        .filter(Boolean)
        .join(" · ")}
      onActivate={onActivate}
    />
  );
}

function McpAuthToast({
  delivery,
  onActivate,
}: Omit<DeliveryToastProps<"mcp-auth">, "identityOf">) {
  const { title, body, meta } = mcpAuthNoticeContent(delivery);
  return (
    <ToastFrame
      testId="os-attention-toast-mcp-auth"
      mark={<McpAuthMark />}
      title={title}
      body={body}
      meta={meta}
      onActivate={onActivate}
    />
  );
}

export function AttentionToast({ delivery, onActivate }: AttentionToastProps) {
  const identityOf = useAgentIdentityResolverView({
    workspace: attentionDeliveryWorkspace(delivery),
  });
  const shared = { identityOf, onActivate };
  if (delivery.kind === "needs-you") return <NeedsYouToast delivery={delivery} {...shared} />;
  if (delivery.kind === "finished") return <FinishedToast delivery={delivery} {...shared} />;
  if (delivery.kind === "mcp-auth")
    return <McpAuthToast delivery={delivery} onActivate={onActivate} />;
  return <AgentNoticeToast delivery={delivery} {...shared} />;
}
