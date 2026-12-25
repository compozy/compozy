import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { ConfirmDialog } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";

import type { UsePanelActionsResult } from "../hooks/use-panel-actions";
import { panelSignalTone } from "../lib/panel-format";

export interface PanelActionConfirmProps {
  actions: Pick<UsePanelActionsResult, "store" | "confirm" | "cancelConfirm">;
}

/** The host-drawn confirmation for an action that asks before it runs. */
export function PanelActionConfirm({ actions }: PanelActionConfirmProps) {
  const locale = useLocale();

  const confirming = useSelector(actions.store, snapshot => snapshot.context.confirming);
  const confirm = confirming?.action.confirm;
  if (!confirming || !confirm) return null;
  return (
    <ConfirmDialog
      cancelLabel={m.panels_cancel({}, { locale })}
      confirmLabel={confirm.action_label}
      description={confirm.body}
      onConfirm={actions.confirm}
      onOpenChange={open => {
        if (!open) actions.cancelConfirm();
      }}
      open
      title={confirm.title}
      tone={panelSignalTone(confirming.action.tone) === "danger" ? "destructive" : "neutral"}
    />
  );
}
