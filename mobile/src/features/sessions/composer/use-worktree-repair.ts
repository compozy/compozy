import { useRef, useState } from "react";

import type { SessionRef, SessionsApi } from "@/data/sessions";

import type { OpenSessionView } from "../open-session-view";
import type { SessionStore } from "../session-store";
import {
  repairFailure,
  repairWorktree,
  worktreeName,
  type RepairFailure,
} from "../worktree-repair";
import { canSendDraft, type ComposerState } from "./composer-store";
import type { WorktreeNoticeProps } from "./worktree-notice";

/** A folder change blocks new prompts. The user can still edit a queued message. */
export function worktreeSendState(
  draft: ComposerState,
  worktree: WorktreeNoticeProps | undefined,
  feedback: OpenSessionView["feedback"]
) {
  const blocked = worktree && worktree.failure !== "changed" && !draft.editing;
  return {
    worktree,
    feedback: worktree && feedback?.rest === "worktree_missing" ? null : feedback,
    canSend: !blocked && canSendDraft(draft),
  };
}

interface RepairState {
  id: string;
  status: RepairFailure | "pending";
}

/** Derive the notice from the current binding and the prompts that still need it. */
function worktreeNotice(
  { summary, outgoing }: OpenSessionView,
  repair: RepairState | undefined
): (Omit<WorktreeNoticeProps, "onContinue"> & { expected?: string }) | undefined {
  if (!summary) return undefined;
  const id = summary.worktree_id;
  // The user can also unbind during a fork. Unsent prompts then keep their normal Retry action.
  if (!id) return repair?.status === "changed" ? { failure: "changed" } : undefined;
  if (!summary.worktree_missing && !outgoing.some(item => item.missingWorktreeId === id)) {
    const refused = outgoing.find(item => item.missingWorktreeId !== undefined);
    if (!refused) return undefined;
    // An older computer cannot confirm which worktree refused an early send.
    return { failure: refused.missingWorktreeId === null ? "computer" : "changed" };
  }

  const status = repair?.id === id ? repair.status : undefined;
  const otherProfile = summary.profile_name && summary.profile_name !== "default";
  const failure = otherProfile ? "computer" : status;
  return {
    name: worktreeName(summary),
    pending: status === "pending",
    failure: failure === "pending" ? undefined : failure,
    expected: id,
  };
}

/** Only a prompt refused for this binding can follow the explicit folder change. */
export function useWorktreeRepair(
  api: SessionsApi,
  session: SessionRef,
  store: SessionStore,
  view: OpenSessionView
): WorktreeNoticeProps | undefined {
  const [repair, setRepair] = useState<RepairState>();
  const pending = useRef(false);

  async function resume(expected: string) {
    if (pending.current) return;
    pending.current = true;
    setRepair({ id: expected, status: "pending" });
    try {
      // A refusal that arrives during the read stays until a later read confirms the folder.
      const check = store.checkWorktree();
      const result = await repairWorktree(api, session, expected);
      if (result.kind === "unbound") store.acceptWorktreeChange(expected, result.updated, "send");
      // The computer confirmed the folder, so Retry shows even when the next read fails.
      if (result.kind === "restored") store.acceptWorktreeRestore(check, result.current);
      setRepair(result.kind === "changed" ? { id: expected, status: "changed" } : undefined);
    } catch (cause) {
      setRepair({ id: expected, status: repairFailure(cause) });
    } finally {
      pending.current = false;
      store.refresh();
    }
  }

  const notice = worktreeNotice(view, repair);
  if (!notice) {
    if (repair && repair.status !== "pending") setRepair(undefined);
    return undefined;
  }
  const { expected, ...props } = notice;
  return expected ? { ...props, onContinue: () => void resume(expected) } : props;
}
