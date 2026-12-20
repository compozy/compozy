import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useState } from "react";

import { ConfirmDialog } from "@compozy/ui";

import { useAgentInstanceActions } from "@/systems/agent";

import {
  alwaysOnArchiveDialogStore,
  closeAlwaysOnArchiveDialog,
} from "../../hooks/use-always-on-archive-dialog";
import { alwaysOnInstanceRef } from "../../lib/always-on-session-view";
import { invalidateSessionMutationQueries } from "../../lib/session-query-invalidation";

/** Confirmation dialog for archiving an always-on agent from a Session List row or Kanban card. */
export function AlwaysOnArchiveDialog() {
  const locale = useLocale();

  const target = useSelector(alwaysOnArchiveDialogStore, snapshot => snapshot.context.target);
  const queryClient = useQueryClient();
  const actions = useAgentInstanceActions(target?.computerId);
  const [pending, setPending] = useState(false);

  if (!target) return null;
  const ref = alwaysOnInstanceRef(target.session);
  if (!ref) return null;

  return (
    <ConfirmDialog
      cancelLabel={m.session_background_cancel({}, { locale })}
      confirmLabel={m.session_background_archive_agent({}, { locale })}
      description={m.session_background_stop_background_checks_for_title_and_move_its(
        { title: target.title },
        { locale }
      )}
      isPending={pending}
      onConfirm={() => {
        setPending(true);
        void actions
          .archiveAsync(ref)
          .then(async () => {
            await invalidateSessionMutationQueries(
              queryClient,
              target.session.workspace_id ?? "",
              target.session.id,
              target.computerId
            );
            closeAlwaysOnArchiveDialog();
          })
          .catch(() => undefined)
          .finally(() => setPending(false));
      }}
      onOpenChange={open => {
        if (!open && !pending) closeAlwaysOnArchiveDialog();
      }}
      open
      title={m.session_background_archive_title({ title: target.title }, { locale })}
      tone="destructive"
    />
  );
}
