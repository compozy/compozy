import { useRef, useState } from "react";

import type { SessionRef, SessionsApi } from "@/data/sessions";

import type { OpenSessionView } from "../open-session-view";
import type { SessionStore } from "../session-store";
import { repairFailure, worktreeName, type RepairFailure } from "../worktree-repair";
import type { WorktreeNoticeProps } from "./worktree-notice";

interface RepairState {
  id: string;
  status: RepairFailure | "pending";
}

/** Only a prompt refused for this binding can follow the explicit folder change. */
export function useWorktreeRepair(
  api: SessionsApi,
  session: SessionRef,
  store: SessionStore,
  { summary, outgoing }: OpenSessionView
): WorktreeNoticeProps | undefined {
  const [repair, setRepair] = useState<RepairState>();
  const pending = useRef(false);
  const id = summary?.worktree_id;
  const waiting = outgoing.find(item => item.missingWorktreeId && item.missingWorktreeId === id);
  const status = repair?.id === id ? repair?.status : undefined;
  if (!summary) return undefined;
  if (!id || (!summary.worktree_missing && !waiting)) {
    if (!outgoing.some(item => item.missingWorktreeId !== undefined)) return undefined;
    return { failure: "changed" };
  }

  const otherProfile = summary.profile_name && summary.profile_name !== "default";
  const failure = otherProfile ? "computer" : status;

  async function resume(expected: string) {
    if (pending.current) return;
    pending.current = true;
    setRepair({ id: expected, status: "pending" });
    try {
      const updated = await api.unbindWorktree(session, expected);
      store.acceptWorktreeChange(expected, updated, waiting?.id);
      setRepair(undefined);
    } catch (cause) {
      setRepair({ id: expected, status: repairFailure(cause) });
    } finally {
      pending.current = false;
      store.refresh();
    }
  }

  return {
    name: worktreeName(summary),
    pending: status === "pending",
    failure: failure === "pending" ? undefined : failure,
    onContinue: () => void resume(id),
  };
}
