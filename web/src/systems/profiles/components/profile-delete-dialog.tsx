import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import {
  AppWindow,
  Archive,
  Blocks,
  Tag,
  Trash2,
  TriangleAlert,
  UserRound,
  Wrench,
} from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

import { ConfirmDialog } from "@compozy/ui";

import type { DeleteProfilePlan, ProfileRemovalSummary } from "../types";

export interface ProfileDeleteDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profile: string;
  plan: DeleteProfilePlan | undefined;
  planLoading: boolean;
  /** Non-zero means the flow routes to archive instead (US-006.AC-2). */
  workItems: number;
  isPending: boolean;
  error?: string | null;
  onDelete: (planRevision: string) => void;
  onArchiveInstead: () => void;
}

interface RemovalRow {
  key: keyof ProfileRemovalSummary;
  label: string;
  icon: LucideIcon;
}

// Only the rows an operator can act on or recognise; raw counters the daemon
// keeps for its own bookkeeping stay out of the confirmation.

function Enumeration({ removed }: { removed: ProfileRemovalSummary }) {
  const locale = useLocale();
  const REMOVAL_ROWS: readonly RemovalRow[] = [
    { key: "agents", label: m.profiles_agents({}, { locale }), icon: UserRound },
    {
      key: "agent_instances",
      label: m.profiles_archived_agent_instances({}, { locale }),
      icon: UserRound,
    },
    {
      key: "agent_memory_files",
      label: m.profiles_agent_memory_files({}, { locale }),
      icon: Blocks,
    },
    { key: "skills", label: m.profiles_skills({}, { locale }), icon: Wrench },
    { key: "loops", label: m.profiles_loops({}, { locale }), icon: Blocks },
    { key: "mcp_servers", label: m.profiles_mcp_servers({}, { locale }), icon: Blocks },
    { key: "config_keys", label: m.profiles_config_overrides({}, { locale }), icon: Wrench },
    {
      key: "credential_overrides",
      label: m.profiles_credential_overrides({}, { locale }),
      icon: Wrench,
    },
    {
      key: "desktop_partitions",
      label: m.profiles_saved_desktops({}, { locale }),
      icon: AppWindow,
    },
    { key: "session_labels", label: m.profiles_session_labels({}, { locale }), icon: Tag },
    { key: "session_label_groups", label: m.profiles_label_groups({}, { locale }), icon: Tag },
    {
      key: "archived_task_records",
      label: m.profiles_archived_task_records({}, { locale }),
      icon: Archive,
    },
  ];
  const rows = REMOVAL_ROWS.filter(row => (removed[row.key] ?? 0) > 0);
  return (
    <div
      className="mt-2 overflow-hidden rounded-md border border-line"
      data-testid="profile-delete-enumeration"
    >
      <div className="flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 py-1 wrap-anywhere px-3 text-small-body text-fg">
        <UserRound aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span>{m.profiles_profile_identity_and_settings({}, { locale })}</span>
      </div>
      {rows.map(row => (
        <div
          key={row.key}
          className="flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 py-1 wrap-anywhere border-t border-line-soft px-3 text-small-body text-fg"
        >
          <row.icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span>{row.label}</span>
          <span className="ms-auto shrink-0 font-mono text-mono-id text-subtle">
            {removed[row.key]?.toLocaleString(locale)}
          </span>
        </div>
      ))}
    </div>
  );
}

function BlockerList({ blockers }: { blockers: readonly string[] }) {
  return (
    <div
      className="mt-2 overflow-hidden rounded-md border border-line"
      data-testid="profile-delete-blockers"
    >
      {blockers.map(blocker => (
        <div
          className="flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 py-1 wrap-anywhere border-t border-line-soft px-3 text-small-body text-fg first:border-t-0"
          key={blocker}
        >
          <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          <span>{blocker}</span>
        </div>
      ))}
    </div>
  );
}

/**
 * Delete a profile.
 *
 * A profile holding work is not offered a scarier confirmation — the dialog
 * states the fact and the primary action becomes archive. When deletion is
 * genuinely available it lists exactly what goes, and danger inks the confirm
 * button and nothing else.
 */
export function ProfileDeleteDialog({
  open,
  onOpenChange,
  profile,
  plan,
  planLoading,
  workItems,
  isPending,
  error = null,
  onDelete,
  onArchiveInstead,
}: ProfileDeleteDialogProps) {
  const locale = useLocale();
  const ownsWork = workItems > 0;
  const blockers = plan?.approval_blockers ?? [];

  if (ownsWork) {
    return (
      <ConfirmDialog
        open={open}
        onOpenChange={onOpenChange}
        eyebrow={m.profiles_profiles({}, { locale })}
        icon={Trash2}
        iconTone="neutral"
        title={m.profiles_delete({ profile }, { locale })}
        description={
          workItems === 1
            ? m.profiles_holds_1_item_archive_keeps_them_delete_is({ profile }, { locale })
            : m.profiles_holds_items_archive_keeps_them_delete_is_available(
                { profile, workItems: workItems.toLocaleString(locale) },
                { locale }
              )
        }
        tone="neutral"
        confirmLabel={m.profiles_archive_instead({}, { locale })}
        cancelLabel={m.profiles_cancel({}, { locale })}
        isPending={isPending}
        onConfirm={onArchiveInstead}
        contentProps={{ "data-testid": "profile-delete-dialog" }}
        confirmButtonProps={{ "data-testid": "profile-delete-archive-instead" }}
        cancelButtonProps={{ "data-testid": "profile-delete-cancel" }}
      />
    );
  }

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow={m.profiles_profiles({}, { locale })}
      icon={Trash2}
      iconTone="destructive"
      title={m.profiles_delete({ profile }, { locale })}
      description={
        blockers.length > 0
          ? m.profiles_resolve_these_approval_blockers_before_deleting({ profile }, { locale })
          : plan !== undefined
            ? m.profiles_profile_identity_settings_and_the_resources_listed_below({}, { locale })
            : null
      }
      body={
        blockers.length > 0 ? (
          <BlockerList blockers={blockers} />
        ) : plan !== undefined ? (
          <Enumeration removed={plan.removed} />
        ) : null
      }
      note={m.profiles_this_cannot_be_undone({}, { locale })}
      tone="destructive"
      confirmLabel={m.profiles_delete_profile({}, { locale })}
      cancelLabel={
        blockers.length > 0 ? m.profiles_close({}, { locale }) : m.profiles_cancel({}, { locale })
      }
      isPending={isPending || planLoading}
      {...(error !== null ? { error } : {})}
      onConfirm={() => {
        if (plan !== undefined && blockers.length === 0) onDelete(plan.revision);
      }}
      contentProps={{ "data-testid": "profile-delete-dialog" }}
      confirmButtonProps={{
        "data-testid": "profile-delete-confirm",
        disabled: plan === undefined || blockers.length > 0 || planLoading,
      }}
      cancelButtonProps={{ "data-testid": "profile-delete-cancel" }}
    />
  );
}
