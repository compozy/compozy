import { useEffect, useState } from "react";
import { AppState } from "react-native";

import { toComputerApiError } from "@/data/api-error";
import type { HeldAction, HeldDecision } from "@/data/held-actions";
import { haptic } from "@/lib/haptics";

import { useHeldContext } from "./needs-you-context";
import { requestTarget, type NeedsYouEntry } from "./needs-you-store";

type Issue = { kind: "offline" | "invalid" | "changed" | "answered"; field?: string | null };

export function useHeldDecision(entry: NeedsYouEntry, initial: HeldAction) {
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
  useEffect(() => {
    if (!api || !store || !running) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      if (AppState.currentState === "active") {
        try {
          const result = await api.read({ computerId, sessionId, workspaceId, requestId });
          if (!active) return;
          if (result.approval?.execution_status !== "dispatching") {
            setAnswer(result);
            store.finishHeld(entry, result, other);
            return;
          }
        } catch (cause) {
          if (active && toComputerApiError(cause).code === "approval_no_longer_valid") {
            setIssue({ kind: "changed" });
            return;
          }
        }
      }
      if (active) timer = setTimeout(poll, 2000);
    };
    timer = setTimeout(poll, 2000);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [api, store, running, computerId, sessionId, workspaceId, requestId, entry, other]);
  async function send(decision: HeldDecision) {
    if (!api || !context || !visible || busy || !context.store.beginHeld(entry)) return;
    const { store, confirm } = context;
    const target = requestTarget(entry.item);
    if (action.operation) target.requestId = action.operation.id;
    setBusy(true);
    setIssue(null);
    try {
      if (!(await confirm())) {
        store.finishHeld(entry);
        return;
      }
      const result = await api.resolve(target, action, decision);
      setAnswer(result);
      store.finishHeld(entry, result);
      haptic("success");
    } catch (cause) {
      const error = toComputerApiError(cause);
      if (error.code === "approval_no_longer_valid") {
        setIssue({ kind: "changed" });
        store.finishHeld(entry, action, true);
      } else if (error.status === 409 || error.status === 404) {
        const final = action.approval ? await api.read(target).catch(() => null) : null;
        if (final && final.approval?.approval_status !== "pending") {
          setAnswer(final);
          setOther(true);
        } else setIssue({ kind: "answered" });
        store.finishHeld(entry, final ?? action, true);
      } else {
        setIssue({ kind: error.status === 0 ? "offline" : "invalid", field: error.field });
        store.finishHeld(entry);
      }
      haptic("error");
    } finally {
      setBusy(false);
    }
  }
  return {
    action,
    visible,
    send,
    busy,
    issue,
    other:
      other || (entry.phase.kind === "settled" && entry.phase.state.kind === "already-answered"),
    clear: () => setIssue(null),
  };
}
