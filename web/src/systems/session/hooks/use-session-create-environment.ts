import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionCreateDialogDraft } from "../lib/session-create-draft";
import type { resolveSessionCreateDestination } from "../lib/session-create-destination";
import { restorePendingTerminalQuoteAfterFailedCreate } from "../lib/session-terminal-quote";
import type { SessionCreateStore } from "../stores/session-create-store";
import { useSessionEnvironment } from "./use-session-environment";

/**
 * The worktree choice of the draft. The worktrees of this computer are an option only while it owns
 * the project, and Auto makes a new worktree on the computer that it selects.
 */
export function useSessionCreateEnvironment({
  destination,
  destinationReady,
  draft,
  isAuto,
  isRemote,
  open,
  projectComputerId,
  store,
}: {
  destination: ReturnType<typeof resolveSessionCreateDestination>;
  destinationReady: boolean;
  draft: SessionCreateDialogDraft;
  isAuto: boolean;
  isRemote: boolean;
  open: boolean;
  projectComputerId: ComputerId;
  store: SessionCreateStore;
}) {
  const offered =
    destination.scope === "project" && (!isAuto || !isRemoteComputerId(projectComputerId));
  const environment = useSessionEnvironment({
    workspaceId: destination.environmentWorkspaceId,
    target: draft.environment,
    onTargetChange: next => {
      restorePendingTerminalQuoteAfterFailedCreate(
        store.getSnapshot().context.pendingSubmit?.terminalQuote ?? null
      );
      store.trigger.environmentSelected({ environment: next });
    },
    enabled: open && !isRemote && offered && destinationReady,
    createdWithSession: isAuto,
  });
  return {
    environment,
    /** What the dialog shows. The control stays absent while the choice is not offered. */
    view: {
      environment: offered ? environment.field : undefined,
      environmentListingState: offered ? environment.listingState : ("unsupported" as const),
      environmentListingError: environment.listingError,
    },
  };
}
