import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { toast, tidyMenuTree, type MenuTreeNode } from "@compozy/ui";
import { Clipboard, Hash, Link2, Lock, Pencil, Play, Search, Trash2 } from "@compozy/ui/icons";

import type { AutomationView } from "./automation-view";

export interface AutomationMenuActions {
  /** Automations are unavailable: the daemon would refuse the run. */
  runDisabled: boolean;
  runPending: boolean;
  onRunNow: () => void;
  onEdit: () => void;
  onInspect: () => void;
  onDelete: () => void;
}

/** Per-surface test ids; a verb without one renders none. */
export type AutomationMenuTestIds = Partial<
  Record<"runNow" | "edit" | "editInConfig" | "inspect" | "copyId" | "delete", string>
>;

/** Copies a webhook automation's published public link. */
function copyAutomationLink(view: AutomationView, locale: Locale = getLocale()): void {
  if (!view.publicUrl) return;
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (!clipboard) {
    toast.error(m.automation_couldnt_copy_the_link({}, { locale }));
    return;
  }
  void clipboard
    .writeText(view.publicUrl)
    .then(() => toast.success(m.automation_copied_link({}, { locale })))
    .catch(() => toast.error(m.automation_couldnt_copy_the_link({}, { locale })));
}

function copyAutomationId(view: AutomationView, locale: Locale = getLocale()): void {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (!clipboard) {
    toast.error(m.automation_could_not_copy_the_automation_id({}, { locale }));
    return;
  }
  void clipboard
    .writeText(view.id)
    .then(() => toast.success(m.automation_copied_id({ id: view.id }, { locale })))
    .catch(() => toast.error(m.automation_could_not_copy_the_automation_id({}, { locale })));
}

/** The copies: behind Copy ▸ when there are several, else the single one in its place. */
function copyNodes(
  view: AutomationView,
  testIds: AutomationMenuTestIds,
  locale = getLocale()
): MenuTreeNode[] {
  const copies: MenuTreeNode[] = [
    ...(view.publicUrl
      ? [
          {
            kind: "item",
            id: "copy-link",
            label: m.automation_copy_link({}, { locale }),
            icon: Link2,
            onSelect: () => copyAutomationLink(view, locale),
          } as const,
        ]
      : []),
    {
      kind: "item",
      id: "copy-id",
      label: m.automation_copy_automation_id({}, { locale }),
      icon: Hash,
      testId: testIds.copyId,
      onSelect: () => copyAutomationId(view, locale),
    },
  ];
  if (copies.length === 1) return copies;
  return [
    {
      kind: "sub",
      id: "copy",
      label: m.automation_copy({}, { locale }),
      icon: Clipboard,
      children: copies,
    },
  ];
}

/**
 * The one automation menu, shared by the list row's `…` and the detail page's `⋯`. Only the
 * verbs the daemon supports for this kind and source (Business Rules 10–11): Run now for
 * schedules, Edit and Delete for automations created here, a disabled Edit in config.toml for a
 * config-owned one; Inspect and the copies for every automation, behind Copy ▸ only when there are
 * two (a live webhook's public link and its id).
 */
export function automationMenuNodes(
  view: AutomationView,
  actions: AutomationMenuActions,
  testIds: AutomationMenuTestIds = {},
  locale = getLocale()
): MenuTreeNode[] {
  return tidyMenuTree([
    ...(view.canRunNow
      ? [
          {
            kind: "item",
            id: "run",
            label: actions.runPending
              ? m.automation_starting({}, { locale })
              : m.automation_run_now({}, { locale }),
            icon: Play,
            testId: testIds.runNow,
            disabled: actions.runDisabled || actions.runPending,
            onSelect: actions.onRunNow,
          } as const,
        ]
      : []),
    ...(view.canEdit
      ? [
          {
            kind: "item",
            id: "edit",
            label: m.automation_edit({}, { locale }),
            icon: Pencil,
            testId: testIds.edit,
            onSelect: actions.onEdit,
          } as const,
        ]
      : view.source === "config"
        ? [
            {
              kind: "item",
              id: "edit-in-config",
              label: m.automation_edit_in_config_toml({}, { locale }),
              icon: Lock,
              testId: testIds.editInConfig,
              disabled: true,
            } as const,
          ]
        : []),
    {
      kind: "item",
      id: "inspect",
      label: m.automation_inspect({}, { locale }),
      icon: Search,
      testId: testIds.inspect,
      onSelect: actions.onInspect,
    },
    ...copyNodes(view, testIds, locale),
    { kind: "separator", id: "danger" },
    ...(view.source === "dynamic"
      ? [
          {
            kind: "item",
            id: "delete",
            label: m.automation_delete_automation({}, { locale }),
            icon: Trash2,
            testId: testIds.delete,
            destructive: true,
            onSelect: actions.onDelete,
          } as const,
        ]
      : []),
  ]);
}
