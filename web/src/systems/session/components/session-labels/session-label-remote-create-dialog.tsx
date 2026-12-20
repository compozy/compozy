import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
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
  confirmLabel: providedConfirmLabel,
  onConfirm,
  onCancel,
}: SessionLabelRemoteCreateDialogProps) {
  const locale = useLocale();
  const confirmLabel = providedConfirmLabel ?? m.session_labels_create_and_move({}, { locale });

  if (!request) return null;
  return (
    <ConfirmDialog
      open
      tone="neutral"
      icon={ArrowRightLeft}
      title={m.session_labels_create_label_name_on_computer_name_and_move(
        { label_name: request.labelName, computer_name: request.computerName },
        { locale }
      )}
      description={m.session_labels_session_title_stays_where_it_is_until_both(
        { session_title: request.sessionTitle },
        { locale }
      )}
      body={
        <div className="flex flex-col gap-2 text-small-body">
          <div className="flex items-center justify-between gap-2">
            <span>
              {request.groupName} {m.session_labels_single_2({}, { locale })}
            </span>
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
      cancelLabel={m.session_labels_cancel({}, { locale })}
      isPending={isPending}
      onConfirm={onConfirm}
      onOpenChange={open => {
        if (!open && !isPending) onCancel();
      }}
    />
  );
}
