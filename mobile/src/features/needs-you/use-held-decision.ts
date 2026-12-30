import { useEffect, useEffectEvent, useState } from "react";
import { AppState } from "react-native";

import { toComputerApiError } from "@/data/api-error";
import type { HeldActionsApi, HeldAction, HeldDecision } from "@/data/held-actions";
import type { RequestTarget } from "@/data/needs-you";
import { haptic } from "@/lib/haptics";

import { problemOf, type AnswerProblem } from "./answer-refusal";
import { useHeldContext } from "./needs-you-context";
import { MOVED_CARDS_GUARD_MS, requestTarget, type NeedsYouEntry } from "./needs-you-store";

type Issue = {
  kind: "offline" | "credentials" | "invalid" | "unconfirmed" | "problem";
  field?: string | null;
  problem?: AnswerProblem;
};

function changedApproval(action: HeldAction): HeldAction {
  if (!action.approval) return action;
  return {
    approval: {
      ...action.approval,
      execution_status: "failed",
      error: { code: "approval_no_longer_valid" },
    },
  };
}

export async function readHeldResult(
  api: HeldActionsApi,
  target: RequestTarget,
  action: HeldAction
) {
  try {
    return await api.read(target);
  } catch (cause) {
    return toComputerApiError(cause).code === "approval_no_longer_valid"
      ? changedApproval(action)
      : null;
  }
}

async function reconcileDecision(
  cause: unknown,
  action: HeldAction,
  api: HeldActionsApi,
  target: RequestTarget
): Promise<{ issue: Issue } | { action: HeldAction; other: boolean }> {
  const error = toComputerApiError(cause);
  if (error.code === "approval_no_longer_valid")
    return { action: changedApproval(action), other: false };
  if (error.status === 409 && error.code === "operation_not_uncertain" && action.operation) {
    // The decision is closed. The conflict does not say whether the message arrived.
    return { action: { operation: { ...action.operation, state: "unavailable" } }, other: true };
  }
  if (error.code === "cannot_defer_secrets")
    return { issue: { kind: "credentials", field: error.field } };
  if (
    [400, 422].includes(error.status) &&
    (error.field || error.code === "approval_edit_not_allowed")
  ) {
    return { issue: { kind: "invalid", field: error.field } };
  }
  if ([0, 404, 409].includes(error.status)) {
    const final =
      action.approval || target.requestId.startsWith("op_")
        ? await readHeldResult(api, target, action)
        : null;
    if (!final && error.terminalApproval && action.approval) {
      return {
        action: { approval: { ...action.approval, ...error.terminalApproval } },
        other: true,
      };
    }
    if (error.status === 0 && action.operation && final?.operation?.state === "uncertain")
      return { issue: { kind: "offline" } };
    if (final?.approval?.execution_status === "failed") return { action: final, other: false };
    if (final && final.approval?.approval_status !== "pending") {
      return { action: final, other: error.status === 409 && !final.operation };
    }
    if (error.status === 0) return { issue: { kind: final ? "offline" : "unconfirmed" } };
  }
  return { issue: { kind: "problem", problem: problemOf(error) } };
}

// Schedule the next read only after the previous one finishes.
function pollDispatch(
  read: () => Promise<HeldAction>,
  finish: (result: HeldAction) => void,
  changed: () => void
) {
  let active = true;
  const tick = () => {
    void poll();
  };
  let timer = setTimeout(tick, 2000);

  async function poll() {
    if (AppState.currentState === "active") {
      try {
        const result = await read();
        if (!active) return;
        if (result.approval?.execution_status !== "dispatching") {
          finish(result);
          return;
        }
      } catch (cause) {
        if (active && toComputerApiError(cause).code === "approval_no_longer_valid") {
          changed();
          return;
        }
      }
    }
    if (active) timer = setTimeout(tick, 2000);
  }

  return () => {
    active = false;
    clearTimeout(timer);
  };
}

export function useHeldDecision(entry: NeedsYouEntry, initial: HeldAction, docked = false) {
  const [shownAt] = useState(() => Date.now());
  const context = useHeldContext();
  const api = context?.store.heldApi;
  const [answer, setAnswer] = useState<HeldAction | null>(null);
  const [other, setOther] = useState(false);
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<Issue | null>(null);
  const action = answer ?? initial;
  const visible = context?.contentVisible !== false;
  const running = visible && action.approval?.execution_status === "dispatching";
  const { computerId, sessionId, requestId, workspaceId } = requestTarget(entry.item);
  const store = context?.store;
  const record = useEffectEvent((result?: HeldAction) => {
    const final = result ?? changedApproval(action);
    setAnswer(final);
    store?.finishHeld(entry, final, other && !final.operation);
  });
  useEffect(() => {
    if (!api || !store || !running) return;
    return pollDispatch(
      () => api.read({ computerId, sessionId, workspaceId, requestId }),
      result => record(result),
      () => record()
    );
  }, [api, store, running, computerId, sessionId, workspaceId, requestId]);
  async function send(decision: HeldDecision) {
    if (docked && Date.now() - shownAt < MOVED_CARDS_GUARD_MS) return;
    if (
      !api ||
      !context ||
      !visible ||
      busy ||
      !context.store.beginHeld({ ...entry, held: action })
    )
      return;
    const { store, confirm } = context;
    const target = requestTarget(entry.item);
    if (action.operation) target.requestId = action.operation.id;
    setBusy(true);
    setIssue(null);
    try {
      if (!(await confirm())) {
        store.interruptHeld(entry);
        return;
      }
      const result = await api.resolve(target, action, decision);
      setAnswer(result);
      store.finishHeld(entry, result);
      haptic("success");
    } catch (cause) {
      const result = await reconcileDecision(cause, action, api, target);
      if ("issue" in result) {
        setIssue(result.issue);
        store.interruptHeld(entry, result.issue.problem ?? problemOf(cause));
      } else {
        setAnswer(result.action);
        setOther(result.other);
        store.finishHeld(entry, result.action, result.other);
      }
      haptic("error");
    } finally {
      setBusy(false);
    }
  }
  return {
    action,
    dismiss:
      store &&
      (action.approval?.execution_status === "failed" ||
        action.approval?.execution_status === "uncertain")
        ? () => store.dismissSettled(entry.item.key)
        : undefined,
    visible,
    send,
    busy,
    issue,
    other:
      other || (entry.phase.kind === "settled" && entry.phase.state.kind === "already-answered"),
    clear: () => setIssue(null),
  };
}
