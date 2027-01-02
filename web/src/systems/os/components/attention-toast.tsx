import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Megaphone } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Icon, type AgentAvatarState } from "@compozy/ui";

import { AgentIdentityMark } from "@/systems/agent/components/agent-identity-mark";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";
import { SeenNotice } from "@/systems/session/components/seen-notice";
import { SessionBadgeGlyph } from "@/systems/session/components/session-badge-mark";
import { alertsPhone } from "@/systems/session/lib/session-notice";

import type { AttentionDelivery } from "../lib/attention-delivery";
import { liveOperatorNoticeText } from "../lib/attention-notice-text";
import { mcpAuthNoticeContent } from "../lib/attention-notification-content";
import { McpAuthMark, TerminalInputMark } from "./attention-bell-row";

import { ToastFrame } from "./attention-toast-frame";

export interface AttentionToastProps {
  delivery: AttentionDelivery;
  onActivate: () => void;
}

function attentionDeliveryWorkspace(delivery: AttentionDelivery) {
  if (delivery.kind === "mcp-auth") return delivery.notice.workspace_id || undefined;
  if (delivery.kind === "terminal-input") return delivery.row.workspaceId || undefined;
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
  const locale = useLocale();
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
      title={label ? m.shell_needs_you_2({ label }, { locale }) : target.title}
      body={label ? `${target.title}: ${target.reason}` : target.reason}
      meta={target.workspaceLabel}
      onActivate={onActivate}
    />
  );
}

function AgentNoticeToast({ delivery, identityOf, onActivate }: DeliveryToastProps<"agent">) {
  const { target } = delivery;
  const notification = liveOperatorNoticeText(delivery.notification, useLocale());
  const { notification_id, session_id, workspace_id, at } = delivery.notification;
  const notice = alertsPhone(delivery.notification)
    ? { id: notification_id, sessionId: session_id, workspaceId: workspace_id, at }
    : undefined;
  return (
    <SeenNotice className="w-full" notice={notice}>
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
        meta={[
          target?.workspaceLabel,
          target?.agentName ? identityOf(target.agentName).label : null,
        ]
          .filter(Boolean)
          .join(" · ")}
        onActivate={onActivate}
      />
    </SeenNotice>
  );
}

function McpAuthToast({
  delivery,
  onActivate,
}: Omit<DeliveryToastProps<"mcp-auth">, "identityOf">) {
  const locale = useLocale();

  const { title, body, meta } = mcpAuthNoticeContent(delivery, locale);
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

function TerminalInputToast({
  delivery,
  onActivate,
}: Omit<DeliveryToastProps<"terminal-input">, "identityOf">) {
  const { row } = delivery;
  return (
    <ToastFrame
      testId="os-attention-toast-terminal-input"
      mark={<TerminalInputMark redacted={row.redacted} />}
      title={row.title}
      body={row.reason}
      meta={row.workspaceLabel}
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
  if (delivery.kind === "mcp-auth")
    return <McpAuthToast delivery={delivery} onActivate={onActivate} />;
  if (delivery.kind === "terminal-input")
    return <TerminalInputToast delivery={delivery} onActivate={onActivate} />;
  return <AgentNoticeToast delivery={delivery} {...shared} />;
}
