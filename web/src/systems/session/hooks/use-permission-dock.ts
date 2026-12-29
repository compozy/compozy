import {
  permissionDecisionOptions,
  permissionSubject,
  type PermissionDecision as AcpPermissionDecision,
  type PermissionRequest,
} from "@compozy/client-core";
import { useEffect, useEffectEvent } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { PermissionDecision } from "../adapters/session-api";
import { isEditableTarget } from "../lib/editable-target";
import { useSessionPermissionDecision } from "./use-session-permission-decision";

// Fixed key map per the ACP decision contract: 1 allow-once · 2 allow-always ·
// 3 reject-once · 4 reject-always. Key 4 fires even while the menu is closed. Key 5 is the
// answer for one session, which only a reach question offers.
const DECISION_KEYS: Record<string, AcpPermissionDecision> = {
  "1": "allow-once",
  "2": "allow-always",
  "3": "reject-once",
  "4": "reject-always",
  "5": "allow-session",
};

export interface UsePermissionDockOptions {
  enabled?: boolean;
  permission: PermissionRequest;
  sessionId: string;
  workspaceId: string;
  /** Computer of the session. Absent: the computer of the window. */
  computerId?: ComputerId;
  onResolved?: (decision: PermissionDecision) => void;
  blockedDecisions?: readonly PermissionDecision[];
}

/**
 * Behavior for the composer permission dock: decision submission and the
 * digit-key shortcuts (ignoring focused inputs). The reject-always menu is a
 * `DropdownMenu`, so dismissal and focus return belong to the primitive.
 */
export function usePermissionDock({
  enabled = true,
  permission,
  sessionId,
  workspaceId,
  computerId,
  onResolved,
  blockedDecisions = [],
}: UsePermissionDockOptions) {
  const { decide, isResolved, isSubmitting, isUnavailable } = useSessionPermissionDecision({
    workspaceId,
    sessionId,
    permission,
    computerId,
    onResolved,
  });
  const blockedDecisionSet = new Set(blockedDecisions);
  const decisionOptions = permissionDecisionOptions(permission).filter(
    decision => !blockedDecisionSet.has(decision)
  );

  const handleDecisionKey = useEffectEvent((event: KeyboardEvent) => {
    if (isSubmitting || isResolved || isUnavailable) return;
    if (isEditableTarget(event.target)) return;
    if (event.metaKey || event.ctrlKey || event.altKey) return;
    const decision = DECISION_KEYS[event.key];
    if (!decision || !decisionOptions.includes(decision)) return;
    event.preventDefault();
    decide(decision);
  });

  useEffect(() => {
    if (!enabled) return undefined;
    document.addEventListener("keydown", handleDecisionKey);
    return () => document.removeEventListener("keydown", handleDecisionKey);
  }, [enabled]);

  return {
    decide,
    isResolved,
    isUnavailable,
    isSubmitting,
    decisionOptions,
    subject: permissionSubject(permission),
  };
}
