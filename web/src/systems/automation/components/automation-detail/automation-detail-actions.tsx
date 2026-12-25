import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Pencil, Play } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  MenuTreeItems,
  TopbarAction,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { automationMenuNodes } from "../../lib/automation-menu";
import type { AutomationView } from "../../lib/automation-view";

export interface AutomationRunNowState {
  pending: boolean;
  /** Automations are unavailable: the daemon would refuse the run. */
  disabled: boolean;
}

interface AutomationDetailActionsProps {
  view: AutomationView;
  runNow: AutomationRunNowState;
  onRunNow: () => void;
  onEdit: () => void;
}

/**
 * Route-chrome actions. Run now exists only for schedules (the daemon has no
 * run-now route for triggers) and works while Off. Edit is a ghost button for
 * automations created here; for config/package sources it is absent, not
 * disabled — the API rejects every field but `enabled`.
 */
export function AutomationDetailActions({
  view,
  runNow,
  onRunNow,
  onEdit,
}: AutomationDetailActionsProps) {
  const locale = useLocale();

  if (!view.canRunNow && !view.canEdit) return null;
  return (
    <>
      {view.canRunNow ? (
        <TopbarAction
          data-testid="automation-run-now-btn"
          disabled={runNow.disabled || runNow.pending}
          icon={<Play aria-hidden="true" />}
          label={
            runNow.pending
              ? m.automation_starting({}, { locale })
              : m.automation_run_now({}, { locale })
          }
          onClick={onRunNow}
          type="button"
          variant="neutral"
        />
      ) : null}
      {view.canEdit ? (
        <TopbarAction
          data-testid="automation-edit-btn"
          icon={<Pencil aria-hidden="true" />}
          label={m.automation_edit({}, { locale })}
          onClick={onEdit}
          type="button"
          variant="ghost"
        />
      ) : null}
    </>
  );
}

interface AutomationDetailOverflowProps {
  view: AutomationView;
  runNow: AutomationRunNowState;
  onRunNow: () => void;
  onEdit: () => void;
  onInspect: () => void;
  onDelete: () => void;
}

/** The detail page's `⋯`: the automation menu the list row's `…` also renders. */
export function AutomationDetailOverflow({
  view,
  runNow,
  onRunNow,
  onEdit,
  onInspect,
  onDelete,
}: AutomationDetailOverflowProps) {
  const locale = useLocale();

  const nodes = automationMenuNodes(
    view,
    {
      runDisabled: runNow.disabled,
      runPending: runNow.pending,
      onRunNow,
      onEdit,
      onInspect,
      onDelete,
    },
    {
      editInConfig: "automation-edit-in-config",
      inspect: "automation-inspect-menu-btn",
      copyId: "automation-copy-id-btn",
      delete: "automation-delete-btn",
    },
    locale
  );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.automation_more_actions({}, { locale })}
        data-testid="automation-detail-overflow"
        render={<Button size="icon-sm" type="button" variant="ghost" />}
      >
        <TopbarOverflowIcon aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" data-testid="automation-detail-overflow-menu">
        <MenuTreeItems host="dropdown" nodes={nodes} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
