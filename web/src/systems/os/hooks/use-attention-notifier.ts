import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";

import { toast } from "@compozy/ui";

import { useDocumentActive } from "@/hooks/use-document-active";
import { notifyUser } from "@/lib/user-feedback";
import { isNeedsYouBadge } from "@/systems/session";
import { mcpAuthNoticeLocation } from "@/systems/settings";
import { restartNoticeLocation } from "@/systems/settings/lib/restart-notice-target";

import {
  createAttentionDeliveryEngine,
  NEEDS_YOU_TOAST_PREFIX,
  needsYouToastKey,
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
import { dismissAttentionNotice, shownAttentionNotices } from "../lib/attention-notices";
import type { PresentAttentionToast } from "../lib/attention-toast-request";
import { systemNotificationContent } from "../lib/attention-notification-content";
import { createAttentionSoundPlayer } from "../lib/attention-sound";
import {
  showSystemNotification,
  systemNotificationsArmed,
} from "../lib/system-notification-channel";
import type { OsAttentionSections } from "../lib/attention-model";
import type { OsWindowRoute } from "../lib/os-types";
import {
  useAttentionJump,
  type AttentionJump,
  type AttentionJumpTarget,
} from "./use-attention-jump";
import { useAttentionPolicy } from "./use-attention-policy";
import { useLayoutUpgradeToast } from "./use-layout-upgrade-toast";
import { useOsShell } from "./use-os-shell";
import { useTerminalInputJump, type TerminalInputJump } from "./use-terminal-input-jump";
import { useTerminalInputNotices } from "./use-terminal-input-notices";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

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
  // A terminal request lands on its card, or on its terminal (`useTerminalInputJump`).
  if (delivery.kind === "terminal-input") return null;
  if (delivery.kind === "agent") {
    return {
      sessionId: delivery.notification.session_id,
      workspaceId: delivery.notification.workspace_id,
      ...(delivery.target ? { agentName: delivery.target.agentName } : {}),
      reuseSessionWindow: true,
    };
  }
  const { parentSessionId, target } = delivery;
  return {
    // The parent conversation shows a child's request. The jump reads the parent's agent itself.
    ...(parentSessionId
      ? { sessionId: parentSessionId }
      : { sessionId: target.id, agentName: target.agentName }),
    workspaceId: target.workspaceId,
    reuseSessionWindow: true,
  };
}

/** The Settings page that a delivery opens, or null when it opens another app. */
export function attentionSettingsRouteFor(delivery: AttentionDelivery): OsWindowRoute | null {
  if (delivery.kind === "mcp-auth")
    return mcpAuthNoticeLocation(delivery.notice.mcp_auth.target, delivery.notice.occurrence_id);
  if (delivery.kind === "agent")
    return restartNoticeLocation(delivery.notification, delivery.notification.notification_id);
  return null;
}

function activate(
  delivery: AttentionDelivery,
  jump: AttentionJump,
  openBell: () => void,
  resolve: AttentionDeliveryContext["resolve"],
  openSettings: (route: OsWindowRoute) => void,
  jumpToTerminalInput: TerminalInputJump,
  locale: Locale = getLocale()
): void {
  if (delivery.kind === "terminal-input") {
    jumpToTerminalInput(delivery.row);
    return;
  }
  const settingsRoute = attentionSettingsRouteFor(delivery);
  if (settingsRoute) {
    openSettings(settingsRoute);
    return;
  }
  const target = attentionJumpTargetFor(delivery);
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
  /** True only when the bell query returned every item without server-side truncation. */
  sectionsComplete?: boolean;
  /** True while the bell list is loaded and its last read did not fail. */
  sectionsCurrent?: boolean;
  /** No notification ever fires from a stale stream. */
  streamLive: boolean;
  focusedSessionId: string | null;
  focusedTerminalId?: string | null;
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
  sectionsComplete = false,
  sectionsCurrent = false,
  streamLive,
  focusedSessionId,
  focusedTerminalId = null,
  onOpenBell,
  bellOpen,
  presentToast,
}: UseAttentionNotifierOptions): void {
  const locale = useLocale();
  const policy = useAttentionPolicy();
  const appActive = useDocumentActive();
  const jump = useAttentionJump();
  const jumpToTerminalInput = useTerminalInputJump();
  const { coordinator } = useOsShell();
  // The same place in Settings that the bell item opens.
  const openSettings = (route: OsWindowRoute) => {
    void coordinator.userOpen({ app: "settings", route }).catch(() =>
      notifyUser({
        message: m.shell_commands_couldnt_open_this_notification_try_again({}, { locale }),
        tone: "error",
      })
    );
  };
  // Occurrences and explicit operator notices this client already told, across stream reconnects.
  const [toldMCPAuth] = useState(() => new Set<string>());
  const [toldOperatorNotifications] = useState(() => new Set<string>());
  // Stable per-mount instances: the engine owns timers and pending state, so a
  // fresh one would silently drop in-flight deliveries. A lazy `useState`
  // initializer gives one instance for the life of the mount without writing a
  // ref during render.
  const [sound] = useState(() => createAttentionSoundPlayer());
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
    focusedTerminalId,
    appActive,
    resolve: sessionId => targets.get(sessionId) ?? null,
  };

  // The bell is the review surface; overlapping ephemeral notices must not block it.
  useEffect(() => {
    if (!bellOpen) return;
    for (const id of toast.activeIds()) {
      if (/^(needs-you|agent|mcp-auth|layout-upgrade|terminal-input):/.test(String(id))) {
        toast.dismiss(id);
      }
    }
  }, [bellOpen]);

  // Withdraw stale needs-you notices as soon as their session resolves.
  // The bell ledger caps responses at 100 combined items across all kinds, so
  // absence from `sections.needsYou` only proves resolution when `sectionsComplete`
  // is true; otherwise only confirmed finished rows and SSE resolution edges dismiss.
  useEffect(() => {
    const activeNeedsYouIds = new Set<string>();
    for (const row of sections.needsYou) {
      if (row.kind === "session") activeNeedsYouIds.add(row.id);
    }
    const finishedSessionIds = new Set<string>();
    for (const row of sections.finished) {
      if (row.kind === "session") finishedSessionIds.add(row.id);
    }
    for (const key of shownAttentionNotices()) {
      if (!key.startsWith(NEEDS_YOU_TOAST_PREFIX)) continue;
      const sessionId = key.slice(NEEDS_YOU_TOAST_PREFIX.length);
      if (
        finishedSessionIds.has(sessionId) ||
        (streamLive && sectionsComplete && !activeNeedsYouIds.has(sessionId))
      ) {
        dismissAttentionNotice(key);
      }
    }
  }, [sections.needsYou, sections.finished, sectionsComplete, streamLive]);

  useLayoutUpgradeToast({
    sections,
    bellOpen,
    toasts: policy.toasts,
    mutedWorkspaceIds: policy.mutedWorkspaceIds,
    onOpenBell,
    presentToast,
  });

  const activateDelivery = (delivery: AttentionDelivery) =>
    activate(
      delivery,
      jump,
      onOpenBell,
      contextRef.current.resolve,
      openSettings,
      jumpToTerminalInput,
      locale
    );

  const render = (batch: AttentionDelivery[]) => {
    if (batch.length === 0) return;
    if (policy.toasts && !bellOpen) {
      for (const delivery of batch) {
        presentToast({
          kind: "delivery",
          delivery,
          onActivate: () => activateDelivery(delivery),
        });
      }
    }
    const systemArmed = systemNotificationsArmed(policy.system) && !appActive;
    // System alerts escalate only while the app cannot show a toast the
    // operator would already see. Share the sound cooldown across OS and
    // in-app chimes without spending the allowance when OS delivery fails.
    if (systemArmed) {
      const canPlaySound = policy.sound && sound.hasAllowance();
      let systemSoundPlayed = false;
      let anyShown = false;
      for (const delivery of batch) {
        const wantSound = canPlaySound && !systemSoundPlayed;
        const shown = showSystemNotification({
          ...systemNotificationContent(delivery, name => identityOfRef.current(name).label, locale),
          silent: !wantSound,
          onActivate: () => activateDelivery(delivery),
        });
        if (shown) {
          anyShown = true;
          if (wantSound) systemSoundPlayed = true;
        }
      }
      if (systemSoundPlayed) {
        sound.consumeAllowance();
      } else if (!anyShown && policy.sound) {
        sound.play();
      }
    } else if (policy.sound) {
      // One chime for the whole batch, throttled by the player's cooldown.
      sound.play();
    }
  };

  useTerminalInputNotices({
    sections,
    current: sectionsCurrent,
    complete: sectionsComplete,
    context,
    deliver: render,
  });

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
      onResolveNeedsYou: sessionId => dismissAttentionNotice(needsYouToastKey(sessionId)),
      seenNotificationIds: toldOperatorNotifications,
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
  }, [streamLive, toldMCPAuth, toldOperatorNotifications]);

  useEffect(() => {
    contextRef.current = context;
    identityOfRef.current = identityOf;
    renderRef.current = render;
    // A refetch may have named an edge that arrived before its catalog wake.
    engineRef.current?.refresh();
  });
}
