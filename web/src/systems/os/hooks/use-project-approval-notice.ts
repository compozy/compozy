import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";
import { useProjectDeclarations } from "@/systems/settings";
import {
  PROJECT_APPROVAL_STORAGE_PREFIX,
  projectApprovalNoticeStore,
  readProjectApprovalDismissal,
} from "../stores/project-approval-notice-store";

export function useProjectApprovalNotice() {
  const { computerId, workspaceId, profile, project, data, error } = useProjectDeclarations();
  const key = PROJECT_APPROVAL_STORAGE_PREFIX + JSON.stringify([computerId, workspaceId, profile]);
  const waiting = data?.filter(item => item.state === "waiting");
  const signature =
    waiting && JSON.stringify(waiting.map(item => JSON.stringify([item.id, item.digest])).sort());
  const dismissed = useSelector(projectApprovalNoticeStore, state => state.context.dismissals[key]);

  useEffect(() => {
    if (!project || error || !signature) return;
    if (dismissed === undefined) {
      readProjectApprovalDismissal(key);
    } else if (dismissed && signature !== dismissed) {
      // An empty set also resets the dismissal so a later revocation shows the notice again.
      projectApprovalNoticeStore.trigger.declarationsChanged({ key, previous: dismissed });
    }
  }, [key, project, signature, dismissed, error]);

  if (
    !project ||
    error ||
    !signature ||
    !waiting?.length ||
    dismissed === undefined ||
    signature === dismissed
  )
    return null;
  return {
    project,
    count: waiting.length,
    dismiss: () => projectApprovalNoticeStore.trigger.dismissed({ key, signature }),
  };
}
