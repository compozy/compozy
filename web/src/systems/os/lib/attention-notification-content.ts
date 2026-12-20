import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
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
export function mcpAuthNoticeContent(
  delivery: MCPAuthDelivery,
  locale: Locale = getLocale()
): {
  title: string;
  body: string;
  meta: string;
} {
  const { mcp_auth: auth } = delivery.notice;
  const extension = mcpOwnerExtensionName(auth.target.owner);
  return {
    title: m.shell_commands_sign_in_ended({ server_name: auth.target.server_name }, { locale }),
    body: m.shell_commands_the_provider_ended_this_sign_in_sign_in(
      {
        mcpAuthNoticeFailure: mcpAuthNoticeFailure(auth),
      },
      { locale }
    ),
    meta: extension ? m.shell_commands_from_2({ extension }, { locale }) : "",
  };
}

/**
 * Content for the system (OS) notification. The notification chrome belongs to
 * the platform; only these words are ours, and they say the same thing the
 * toast says so the two channels never disagree.
 */
export function systemNotificationContent(
  delivery: AttentionDelivery,
  agentLabel: (name: string) => string = humanizeAgentSlug,
  locale: Locale = getLocale()
): SystemNotificationContent {
  if (delivery.kind === "needs-you") {
    const label = agentLabel(delivery.target.agentName);
    return {
      title: label ? m.shell_commands_needs_you({ label }, { locale }) : delivery.target.title,
      body: label ? `${delivery.target.title}: ${delivery.target.reason}` : delivery.target.reason,
      tag: delivery.key,
    };
  }
  if (delivery.kind === "finished") {
    const single = delivery.targets.length === 1 ? delivery.targets[0] : undefined;
    if (single) {
      return {
        title: single.title,
        body: m.shell_commands_finished_while_you_were_away_3(
          {
            agentLabel: agentLabel(single.agentName),
          },
          { locale }
        ),
        tag: delivery.key,
      };
    }
    return {
      title: m.shell_commands_sessions_finished({ count: delivery.targets.length }, { locale }),
      body: [...new Set(delivery.targets.map(target => target.workspaceLabel))].join(" · "),
      tag: delivery.key,
    };
  }
  if (delivery.kind === "mcp-auth") {
    const { title, body } = mcpAuthNoticeContent(delivery, locale);
    return { title, body, tag: delivery.key };
  }
  return {
    title: delivery.notification.title,
    ...(delivery.notification.body ? { body: delivery.notification.body } : {}),
    tag: delivery.key,
  };
}
