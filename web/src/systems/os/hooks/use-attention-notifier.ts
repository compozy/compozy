import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { toast } from "@compozy/ui";

import { useDocumentActive } from "@/hooks/use-document-active";
import { notifyUser } from "@/lib/user-feedback";
import { cachedSessionOpenPullRequestNumber, isNeedsYouBadge } from "@/systems/session";
import { mcpAuthNoticeLocation, type MCPAuthNoticeTarget } from "@/systems/settings";

import {
  createAttentionDeliveryEngine,
  takeMCPAuthDelivery,
  type AttentionDelivery,
  type AttentionDeliveryContext,
  type AttentionDeliveryEngine,
  type AttentionDeliveryTarget,
} from "../lib/attention-delivery";
import {
  subscribeAttentionEdges,
  subscribeMCPAuthGrantRejections,
  subscribeOperatorNotifications,
} from "../lib/attention-edge-bus";
import type { PresentAttentionToast } from "../lib/attention-toast-request";
import { systemNotificationContent } from "../lib/attention-notification-content";
import { createAttentionSoundPlayer } from "../lib/attention-sound";
import {
  showSystemNotification,
  systemNotificationsArmed,
} from "../lib/system-notification-channel";
import type { OsAttentionSections } from "../lib/attention-model";
import {
  useAttentionJump,
  type AttentionJump,
  type AttentionJumpTarget,
} from "./use-attention-jump";
import { useAttentionPolicy } from "./use-attention-policy";
import { useLayoutUpgradeToast } from "./use-layout-upgrade-toast";
import { useOsShell } from "./use-os-shell";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

export const MAX_VISIBLE_NEEDS_YOU_TOASTS = 4;

export interface AttentionToastPlan {
  deliveries: AttentionDelivery[];
  overflowNeedsYou: number;
}

/**
 * Keeps the four newest needs-you actions visible. Older actions remain in the
 * authoritative bell and collapse into one count ledge instead of filling the
 * screen with glass.
 */
export function planAttentionToasts(batch: AttentionDelivery[]): AttentionToastPlan {
  const needsYou = batch.filter(delivery => delivery.kind === "needs-you");
  const overflowNeedsYou = Math.max(0, needsYou.length - MAX_VISIBLE_NEEDS_YOU_TOASTS);
  if (overflowNeedsYou === 0) return { deliveries: batch, overflowNeedsYou };

  const visibleNeedsYou = new Set(needsYou.slice(-MAX_VISIBLE_NEEDS_YOU_TOASTS));
  return {
    deliveries: batch.filter(
      delivery => delivery.kind !== "needs-you" || visibleNeedsYou.has(delivery)
    ),
    overflowNeedsYou,
  };
}

function targetsFromSections(sections: OsAttentionSections): Map<string, AttentionDeliveryTarget> {
  const targets = new Map<string, AttentionDeliveryTarget>();
  for (const row of [...sections.needsYou, ...sections.finished]) {
    if (row.kind !== "session") continue;
    targets.set(row.id, row);
  }
  return targets;
}

/**
 * The jump a toast or system notification activates. It shows the session where the operator
 * already reads sessions: an existing Session window when one qualifies, not a new tab (#1927).
 */
export function attentionJumpTargetFor(delivery: AttentionDelivery): AttentionJumpTarget | null {
  // An ended MCP sign-in names no session: it opens Settings instead.
  if (delivery.kind === "mcp-auth") return null;
  if (delivery.kind === "agent") {
    return {
      sessionId: delivery.notification.session_id,
      workspaceId: delivery.notification.workspace_id,
      ...(delivery.target ? { agentName: delivery.target.agentName } : {}),
      reuseSessionWindow: true,
    };
  }
  const target =
    delivery.kind === "needs-you"
      ? delivery.target
      : delivery.targets.length === 1
        ? (delivery.targets[0] ?? null)
        : null;
  return target
    ? {
        sessionId: target.id,
        agentName: target.agentName,
        workspaceId: target.workspaceId,
        reuseSessionWindow: true,
      }
    : null;
}

function activate(
  delivery: AttentionDelivery,
  jump: AttentionJump,
  openBell: () => void,
  resolve: AttentionDeliveryContext["resolve"],
  openMCPAuth: (target: MCPAuthNoticeTarget, noticeId: string) => void,
  locale: Locale = getLocale()
): void {
  if (delivery.kind === "mcp-auth") {
    openMCPAuth(delivery.notice.mcp_auth.target, delivery.notice.occurrence_id);
    return;
  }
  const target = attentionJumpTargetFor(delivery);
  // A grouped completion lands on the list, not on a session — there is no
  // single session it could honestly claim to be about.
  if (target === null) {
    openBell();
    return;
  }
  if (
    delivery.kind === "needs-you" &&
    !isNeedsYouBadge(resolve(delivery.target.id)?.badge, locale)
  ) {
    notifyUser({
      message: m.shell_commands_this_session_no_longer_needs_attention({}, { locale }),
      tone: "info",
    });
  }
  jump(target);
}

export interface UseAttentionNotifierOptions {
  sections: OsAttentionSections;
  /** No notification ever fires from a stale stream. */
  streamLive: boolean;
  focusedSessionId: string | null;
  onOpenBell: () => void;
  bellOpen: boolean;
  /** The components layer's toast entry; this hook hands it plain toast requests. */
  presentToast: PresentAttentionToast;
}

/**
 * Turns live attention edges into notifications.
 *
 * Edges are ephemeral: they say *what changed*, never *what is true*. Content
 * is read from the refetched read model, so a toast can only ever describe a
 * session the client actually knows about.
 *
 * A stale stream fires nothing at all. That is what stops a reconnect — or an
 * unmute — from replaying every transition the operator missed as a burst of
 * toasts for work that has already resolved.
 */
export function useAttentionNotifier({
  sections,
  streamLive,
  focusedSessionId,
  onOpenBell,
  bellOpen,
  presentToast,
}: UseAttentionNotifierOptions): void {
  const locale = useLocale();
  const policy = useAttentionPolicy();
  const queryClient = useQueryClient();
  const appActive = useDocumentActive();
  const jump = useAttentionJump();
  const { coordinator } = useOsShell();
  // The same Settings row the bell item opens, with Reauthorize on it.
  const openMCPAuth = (target: MCPAuthNoticeTarget, noticeId: string) => {
    void coordinator
      .userOpen({ app: "settings", route: mcpAuthNoticeLocation(target, noticeId) })
      .catch(() =>
        notifyUser({
          message: m.shell_commands_couldnt_open_this_notification_try_again({}, { locale }),
          tone: "error",
        })
      );
  };
  // Occurrences this client already told, across stream reconnects.
  const [toldMCPAuth] = useState(() => new Set<string>());
  // Stable per-mount instances: the engine owns timers and pending state, so a
  // fresh one would silently drop in-flight deliveries. A lazy `useState`
  // initializer gives one instance for the life of the mount without writing a
  // ref during render.
  const [sound] = useState(createAttentionSoundPlayer);
  // Latest-value refs, committed in effects rather than during render: a render
  // that React discards must not leave the engine reading state that never
  // reached the screen.
  const contextRef = useRef<AttentionDeliveryContext>({
    mutedWorkspaceIds: new Set<string>(),
    focusedSessionId: null,
    appActive: true,
    resolve: () => null,
  });
  const identityOf = useAgentIdentityResolverView();
  const identityOfRef = useRef(identityOf);
  const renderRef = useRef<(batch: AttentionDelivery[]) => void>(() => undefined);

  const targets = targetsFromSections(sections);
  const context: AttentionDeliveryContext = {
    mutedWorkspaceIds: policy.mutedWorkspaceIds,
    focusedSessionId,
    appActive,
    resolve: sessionId => {
      const target = targets.get(sessionId);
      if (target === undefined) return null;
      const openPullRequestNumber = cachedSessionOpenPullRequestNumber(queryClient, sessionId);
      return openPullRequestNumber === null ? target : { ...target, openPullRequestNumber };
    },
  };

  // The bell is the review surface; overlapping ephemeral notices must not block it.
  useEffect(() => {
    if (!bellOpen) return;
    for (const id of toast.activeIds()) {
      if (
        /^(needs-you|finished|agent|mcp-auth|attention-overflow|layout-upgrade):/.test(String(id))
      ) {
        toast.dismiss(id);
      }
    }
  }, [bellOpen]);

  useLayoutUpgradeToast({
    sections,
    bellOpen,
    toasts: policy.toasts,
    mutedWorkspaceIds: policy.mutedWorkspaceIds,
    onOpenBell,
    presentToast,
  });

  const render = (batch: AttentionDelivery[]) => {
    if (batch.length === 0) return;
    if (policy.toasts && !bellOpen) {
      const plan = planAttentionToasts(batch);
      if (plan.overflowNeedsYou > 0) {
        presentToast({
          kind: "overflow",
          id: `attention-overflow:${batch.map(delivery => delivery.key).join(",")}`,
          count: plan.overflowNeedsYou,
          onActivate: onOpenBell,
        });
      }
      for (const delivery of plan.deliveries) {
        presentToast({
          kind: "delivery",
          delivery,
          onActivate: () =>
            activate(delivery, jump, onOpenBell, contextRef.current.resolve, openMCPAuth, locale),
        });
      }
    }
    // System alerts escalate only while the app cannot show a toast the
    // operator would already see.
    if (systemNotificationsArmed(policy.system) && !appActive) {
      for (const delivery of batch) {
        showSystemNotification({
          ...systemNotificationContent(delivery, name => identityOfRef.current(name).label, locale),
          onActivate: () =>
            activate(delivery, jump, onOpenBell, contextRef.current.resolve, openMCPAuth, locale),
        });
      }
    }
    // One chime for the whole batch, never one per toast.
    if (policy.sound) sound.play();
  };

  // The engine's lifetime is the live stream's lifetime. That is the rule, not
  // a convenience: when the stream goes stale its pending windows die with it,
  // and reconnecting starts clean — which is exactly why a reconnect cannot
  // replay a burst of toasts for work that already resolved.
  const engineRef = useRef<AttentionDeliveryEngine | null>(null);
  useEffect(() => {
    if (!streamLive) return undefined;
    const engine = createAttentionDeliveryEngine({
      now: () => Date.now(),
      getContext: () => contextRef.current,
      deliver: batch => renderRef.current(batch),
    });
    engineRef.current = engine;
    const unsubscribeEdges = subscribeAttentionEdges(edge => engine.ingestEdge(edge));
    const unsubscribeNotifications = subscribeOperatorNotifications(notification =>
      engine.ingestNotification(notification)
    );
    // An ended sign-in names no session, so it skips the engine's session resolution.
    const unsubscribeMCPAuth = subscribeMCPAuthGrantRejections(notice => {
      const delivery = takeMCPAuthDelivery(notice, toldMCPAuth, contextRef.current);
      if (delivery) renderRef.current([delivery]);
    });
    return () => {
      unsubscribeEdges();
      unsubscribeNotifications();
      unsubscribeMCPAuth();
      engineRef.current = null;
      engine.dispose();
    };
  }, [streamLive, toldMCPAuth]);

  useEffect(() => {
    contextRef.current = context;
    identityOfRef.current = identityOf;
    renderRef.current = render;
    // A refetch may have named an edge that arrived before its catalog wake.
    engineRef.current?.refresh();
  });
}
