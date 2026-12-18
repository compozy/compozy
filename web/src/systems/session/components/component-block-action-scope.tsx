import type { ComponentBlockActionProps, TranscriptBlock } from "@compozy/ui";
import type { ReactNode } from "react";

import { loadComponentImage } from "../adapters/session-component-api";
import { useComponentBlockActions } from "../hooks/use-component-block-actions";
import type { ComponentLiveActions } from "../lib/component-live-frame";
import { ComponentActionApprovalDialog } from "./component-action-approval-dialog";
import { SendToSessionDialog } from "./send-to-session-dialog";

export interface ComponentBlockActionScopeProps {
  /** The persisted block the action routes address; `null` for an agent fence's built-ins. */
  blockId: string | null;
  /** The persisted snapshot. The daemon lists the action ids of this block. */
  block: TranscriptBlock;
  /** The current frame of a live card; omit it for a snapshot card or an agent fence. */
  live?: ComponentLiveActions | null;
  /** The component title, for the confirmation's source line, for example "Linear issue". */
  title?: string;
  children: (actions: ComponentBlockActionProps) => ReactNode;
}

/**
 * Action wiring of one transcript component in a session (`_uiux.md` S4, S5): the host-run
 * actions the daemon allows, the send-to-session confirmation, and the approval prompt.
 */
export function ComponentBlockActionScope({
  blockId,
  block,
  live = null,
  title,
  children,
}: ComponentBlockActionScopeProps) {
  const model = useComponentBlockActions(blockId, block, live);
  const { request } = model.send;
  return (
    <>
      {children({ ...model.actions, loadImage: loadComponentImage })}
      {request ? (
        <SendToSessionDialog
          busy={model.send.busy}
          changed={model.send.changed}
          isPending={model.send.pending}
          message={request.message}
          onCancel={model.send.cancel}
          onConfirm={model.send.confirm}
          open
          {...(title ? { sourceLabel: title } : {})}
        />
      ) : null}
      {model.approval.request ? (
        <ComponentActionApprovalDialog
          onClose={model.approval.close}
          request={model.approval.request}
          scope={model.scope}
        />
      ) : null}
    </>
  );
}
