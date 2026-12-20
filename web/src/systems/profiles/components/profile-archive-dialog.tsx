import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { getLocale, type Locale } from "@compozy/i18n";
import { Archive, Clock, TriangleAlert } from "@compozy/ui/icons";

import { ConfirmDialog } from "@compozy/ui";

import type { ArchiveProfilePlan } from "../types";

export interface ProfileArchiveDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profile: string;
  plan: ArchiveProfilePlan | undefined;
  planLoading: boolean;
  isPending: boolean;
  error?: string | null;
  onArchive: (planRevision: string) => void;
}

function PausedList({ automations }: { automations: readonly string[] }) {
  const locale = useLocale();
  return (
    <div
      className="mt-2 overflow-hidden rounded-md border border-line"
      data-testid="profile-archive-paused"
    >
      {automations.map(automation => (
        <div
          key={automation}
          className="flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 py-1 wrap-anywhere border-t border-line-soft px-3 text-small-body text-fg first:border-t-0"
        >
          <Clock aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span>{automation}</span>
          <span className="ms-auto shrink-0 font-mono text-mono-id text-subtle">
            {m.profiles_pauses({}, { locale })}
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
      data-testid="profile-archive-blockers"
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

function runningReason(
  running: readonly string[],
  profile: string,
  locale: Locale = getLocale()
): string | null {
  if (running.length === 0) return null;
  const names = running.map(name => `"${name}"`).join(m.profiles_and({}, { locale }));
  const count = running.length.toLocaleString(getLocale());
  return running.length === 1
    ? m.profiles_session_is_still_running_in_stop_to_archive({ count, profile, names }, { locale })
    : m.profiles_sessions_are_still_running_in_stop_to_archive(
        { count, profile, names },
        { locale }
      );
}

function leasedRunsReason(
  leasedRuns: number,
  profile: string,
  locale: Locale = getLocale()
): string | null {
  if (leasedRuns <= 0) return null;
  const count = leasedRuns.toLocaleString(getLocale());
  return leasedRuns === 1
    ? m.profiles_leased_run_is_still_active_wait_for_the({ count, profile }, { locale })
    : m.profiles_leased_runs_are_still_active_wait_for_the({ count, profile }, { locale });
}

function queuedRunsNote(
  plan: ArchiveProfilePlan | undefined,
  locale: Locale = getLocale()
): string | undefined {
  const queued = plan?.queued_runs_to_freeze ?? 0;
  if (queued <= 0) return undefined;
  const count = queued.toLocaleString(getLocale());
  return queued === 1
    ? m.profiles_queued_run_freeze_with_the_profile_and_become({ count }, { locale })
    : m.profiles_queued_runs_freeze_with_the_profile_and_become({ count }, { locale });
}

/** Derives what the archive confirmation says from the daemon's archive plan. */
function archiveDialogView(
  plan: ArchiveProfilePlan | undefined,
  profile: string,
  locale: Locale = getLocale()
) {
  const running = plan?.running_sessions ?? [];
  const blockers = plan?.approval_blockers ?? [];
  const leasedRuns = plan?.leased_runs ?? 0;
  const blocked = running.length > 0 || blockers.length > 0 || leasedRuns > 0;
  const blockingReasons = [
    runningReason(running, profile, locale),
    blockers.length > 0
      ? m.profiles_resolve_these_approval_blockers_before_archiving({ profile }, { locale })
      : null,
    leasedRunsReason(leasedRuns, profile, locale),
  ].filter((reason): reason is string => reason !== null);
  return {
    blocked,
    blockers,
    automations: plan?.automations_to_pause ?? [],
    description: blocked
      ? blockingReasons.join(" ")
      : m.profiles_its_work_leaves_scoped_views_and_its_automations({}, { locale }),
    note: queuedRunsNote(plan, locale),
  };
}

/** The list under the description, or `null` so the dialog renders no body slot. */
function archiveDialogBody({
  blocked,
  blockers,
  automations,
}: {
  blocked: boolean;
  blockers: readonly string[];
  automations: readonly string[];
}): React.ReactNode {
  if (blockers.length > 0) return <BlockerList blockers={blockers} />;
  if (!blocked && automations.length > 0) return <PausedList automations={automations} />;
  return null;
}

/**
 * Archive a profile.
 *
 * Nothing is deleted, so nothing here is danger-styled. Running sessions block
 * the action and are named as a warning — something is in use, not broken — and
 * the way forward is to stop them.
 */
export function ProfileArchiveDialog({
  open,
  onOpenChange,
  profile,
  plan,
  planLoading,
  isPending,
  error = null,
  onArchive,
}: ProfileArchiveDialogProps) {
  const locale = useLocale();
  const { blocked, blockers, automations, description, note } = archiveDialogView(
    plan,
    profile,
    locale
  );
  const body = archiveDialogBody({ blocked, blockers, automations });

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow={m.profiles_profiles({}, { locale })}
      icon={blocked ? TriangleAlert : Archive}
      iconTone={blocked ? "warning" : "neutral"}
      title={m.profiles_archive({ profile }, { locale })}
      description={description}
      body={body}
      descriptionProps={blocked ? { "data-testid": "profile-archive-blocked" } : undefined}
      tone="warning"
      confirmLabel={m.profiles_archive_2({}, { locale })}
      cancelLabel={blocked ? m.profiles_close({}, { locale }) : m.profiles_cancel({}, { locale })}
      isPending={isPending || planLoading}
      {...(error !== null ? { error } : {})}
      {...(note !== undefined ? { note } : {})}
      onConfirm={() => {
        if (plan !== undefined && !blocked) onArchive(plan.revision);
      }}
      contentProps={{ "data-testid": "profile-archive-dialog" }}
      confirmButtonProps={{
        "data-testid": "profile-archive-confirm",
        disabled: blocked || plan === undefined || planLoading,
      }}
      cancelButtonProps={{ "data-testid": "profile-archive-cancel" }}
    />
  );
}
