import { RemoteLinkActivation, useRemoteLink } from "@/systems/computers";

import { useSessionMoveAccess } from "../hooks/use-session-move-access";
import {
  SessionMoveAccessDialogView,
  type SessionMoveAccessDialogViewProps,
} from "./session-move-access-dialog-view";

export function SessionMoveAccessDialog({
  onLinked,
  onOpenChange,
  refreshing = false,
  ...view
}: Pick<SessionMoveAccessDialogViewProps, "open" | "onOpenChange" | "reason" | "subject"> & {
  onLinked: () => void;
  refreshing?: boolean;
}) {
  const access = useSessionMoveAccess();
  const link = useRemoteLink({ onLinked });

  return (
    <SessionMoveAccessDialogView
      {...view}
      body={link.activation ? <RemoteLinkActivation activation={link.activation} /> : undefined}
      error={link.error}
      onAction={() => {
        if (view.reason === "link") {
          link.start();
        } else {
          onOpenChange(false);
          access.upgrade();
        }
      }}
      onOpenChange={async next => {
        if (next || (await link.cancel())) onOpenChange(next);
      }}
      onOpenComputers={async () => {
        if (!(await link.cancel())) return;
        onOpenChange(false);
        access.openComputers();
      }}
      pending={link.pending || refreshing}
    />
  );
}
