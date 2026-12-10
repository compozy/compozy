import { humanizeAgentSlug } from "@/systems/agent/lib/agent-identity";
import { mcpAuthNoticeFailure, mcpOwnerExtensionName } from "@/systems/settings";

import type { AttentionDelivery, MCPAuthDelivery } from "./attention-delivery";

export interface SystemNotificationContent {
  title: string;
  body?: string;
  tag: string;
}

/**
 * What an ended MCP sign-in says on every channel: the server, the provider's status and code
 * (never its description), and the extension that owns the server when one does.
 */
export function mcpAuthNoticeContent(delivery: MCPAuthDelivery): {
  title: string;
  body: string;
  meta: string;
} {
  const { mcp_auth: auth } = delivery.notice;
  const extension = mcpOwnerExtensionName(auth.target.owner);
  return {
    title: `${auth.target.server_name} sign-in ended`,
    body: `The provider ended this sign-in (${mcpAuthNoticeFailure(auth)}). Sign in again.`,
    meta: extension ? `From ${extension}` : "",
  };
}

/**
 * Content for the system (OS) notification. The notification chrome belongs to
 * the platform; only these words are ours, and they say the same thing the
 * toast says so the two channels never disagree.
 */
export function systemNotificationContent(
  delivery: AttentionDelivery,
  agentLabel: (name: string) => string = humanizeAgentSlug
): SystemNotificationContent {
  if (delivery.kind === "needs-you") {
    const label = agentLabel(delivery.target.agentName);
    return {
      title: label ? `${label} needs you` : delivery.target.title,
      body: label ? `${delivery.target.title}: ${delivery.target.reason}` : delivery.target.reason,
      tag: delivery.key,
    };
  }
  if (delivery.kind === "finished") {
    const single = delivery.targets.length === 1 ? delivery.targets[0] : undefined;
    if (single) {
      return {
        title: single.title,
        body: `${agentLabel(single.agentName)} finished while you were away`,
        tag: delivery.key,
      };
    }
    return {
      title: `${delivery.targets.length} sessions finished`,
      body: [...new Set(delivery.targets.map(target => target.workspaceLabel))].join(" · "),
      tag: delivery.key,
    };
  }
  if (delivery.kind === "mcp-auth") {
    const { title, body } = mcpAuthNoticeContent(delivery);
    return { title, body, tag: delivery.key };
  }
  return {
    title: delivery.notification.title,
    ...(delivery.notification.body ? { body: delivery.notification.body } : {}),
    tag: delivery.key,
  };
}
