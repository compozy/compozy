import { ConfirmDialog, Pill } from "@compozy/ui";
import { ArrowRightLeft } from "@compozy/ui/icons";

export interface SessionLabelRemoteCreateRequest {
  sessionId: string;
  sessionTitle: string;
  workspaceId: string;
  computerId: string;
  computerName: string;
  profileName: string;
  groupId: string;
  groupName: string;
  labelName: string;
  labelColor: string;
  expectedRootRevision: string;
  expectedCatalogRevision: string;
}

export interface SessionLabelRemoteCreateDialogProps {
  request: SessionLabelRemoteCreateRequest | null;
  isPending: boolean;
  error?: string;
  confirmLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * Explicit confirmation dialog before creating a missing label value in an existing compatible
 * Single group on a remote owner during a Kanban Together drop or keyboard move (`_uiux.md` §H).
 */
export function SessionLabelRemoteCreateDialog({
  request,
  isPending,
  error,
  confirmLabel = "Create and move",
  onConfirm,
  onCancel,
}: SessionLabelRemoteCreateDialogProps) {
  if (!request) return null;
  return (
    <ConfirmDialog
      open
      tone="neutral"
      icon={ArrowRightLeft}
      title={`Create ${request.labelName} on ${request.computerName} and move this session?`}
      description={`“${request.sessionTitle}” stays where it is until both changes succeed.`}
      body={
        <div className="flex flex-col gap-2 text-small-body">
          <div className="flex items-center justify-between gap-2">
            <span>{request.groupName} · Single</span>
            <Pill size="md" form="hollow">
              <Pill.Dot color={request.labelColor} />
              {request.labelName}
            </Pill>
          </div>
          {error ? (
            <p className="text-eyebrow text-destructive" role="alert">
              {error}
            </p>
          ) : null}
        </div>
      }
      confirmLabel={confirmLabel}
      cancelLabel="Cancel"
      isPending={isPending}
      onConfirm={onConfirm}
      onOpenChange={open => {
        if (!open && !isPending) onCancel();
      }}
    />
  );
}
