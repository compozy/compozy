import type { ComputerId } from "@/lib/computer-scope";

import { useSessionReleaseCheckout } from "../hooks/use-session-release-checkout";
import type { SessionPayload } from "../types";
import { SessionReleaseCheckoutDialogView } from "./session-release-checkout-dialog-view";

export interface SessionReleaseCheckoutDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  session: SessionPayload;
  computerId: ComputerId;
  targetName: string;
}

/** The moved copy's "Remove worktree" dialog with the release preview (`_uiux.md` S10). */
export function SessionReleaseCheckoutDialog({
  open,
  onOpenChange,
  session,
  computerId,
  targetName,
}: SessionReleaseCheckoutDialogProps) {
  const release = useSessionReleaseCheckout({
    session,
    computerId,
    open,
    onDone: () => onOpenChange(false),
  });
  const preview = release.preview;
  return (
    <SessionReleaseCheckoutDialogView
      differingFiles={preview?.differing_files ?? []}
      error={release.error}
      ignoredCount={preview?.ignored.count ?? 0}
      ignoredItems={preview?.ignored.entries.map(entry => entry.path) ?? []}
      inUseBy={release.inUseBy ?? undefined}
      onConfirm={release.confirm}
      onOpenChange={onOpenChange}
      open={open}
      path={preview?.path ?? ""}
      pending={release.pending}
      previewDigest={preview?.preview_digest ?? null}
      regenerableFolders={preview?.ignored.regenerable_present ?? []}
      sizeLabel={release.sizeLabel}
      state={release.state}
      targetName={targetName}
    />
  );
}
