import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { ArchiveRestore, Clock } from "@compozy/ui/icons";

import { ConfirmDialog, Switch } from "@compozy/ui";

import { parseProfileAutomationIdentity } from "../lib/profile-automation-identity";

export interface ProfileUnarchiveDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profile: string;
  /**
   * The automations the daemon reported as still paused. Only known after the
   * unarchive returns — there is no unarchive plan endpoint, so this dialog
   * confirms first and reports second rather than inventing a preview.
   */
  pausedAutomations: readonly string[] | null;
  isPending: boolean;
  error?: string | null;
  onUnarchive: () => void;
  onSetAutomationEnabled: (identity: string, enabled: boolean) => Promise<void>;
  onDone: () => void;
}

function ReactivationList({
  automations,
  onSetEnabled,
}: {
  automations: readonly string[];
  onSetEnabled: (identity: string, enabled: boolean) => Promise<void>;
}) {
  const locale = useLocale();
  const [enabled, setEnabled] = useState<ReadonlySet<string>>(() => new Set());
  const [pending, setPending] = useState<ReadonlySet<string>>(() => new Set());
  const [errors, setErrors] = useState<ReadonlyMap<string, string | null>>(() => new Map());

  const setAutomationEnabled = async (identity: string, next: boolean) => {
    setPending(current => new Set(current).add(identity));
    setErrors(current => {
      const updated = new Map(current);
      updated.delete(identity);
      return updated;
    });
    try {
      await onSetEnabled(identity, next);
      setEnabled(current => {
        const updated = new Set(current);
        if (next) updated.add(identity);
        else updated.delete(identity);
        return updated;
      });
    } catch (error) {
      setErrors(current =>
        new Map(current).set(identity, error instanceof Error ? error.message : null)
      );
    } finally {
      setPending(current => {
        const updated = new Set(current);
        updated.delete(identity);
        return updated;
      });
    }
  };

  return (
    <div
      className="mt-2 overflow-hidden rounded-md border border-line"
      data-testid="profile-unarchive-paused"
    >
      {automations.map(automation => {
        const parsed = parseProfileAutomationIdentity(automation);
        const isEnabled = enabled.has(automation);
        const isPending = pending.has(automation);
        const failure = errors.get(automation);
        const rowError =
          failure === null ? m.profiles_failed_to_update_this_automation({}, { locale }) : failure;
        const label = `${isEnabled ? m.profiles_pause({}, { locale }) : m.profiles_reactivate({}, { locale })} ${parsed.id}`;
        return (
          <div key={automation} className="border-t border-line-soft px-3 py-2 first:border-t-0">
            <div className="flex min-h-8 flex-wrap items-center gap-2 text-small-body text-fg">
              <Clock aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
              <span className="min-w-0 grow basis-28 wrap-anywhere">{parsed.id}</span>
              <span className="shrink-0 font-mono text-eyebrow text-subtle">
                {isEnabled
                  ? m.profiles_automation_active({}, { locale })
                  : m.profiles_automation_paused({}, { locale })}
              </span>
              <Switch
                aria-label={label}
                checked={isEnabled}
                disabled={isPending}
                onCheckedChange={next => void setAutomationEnabled(automation, next)}
              />
            </div>
            {rowError ? (
              <p className="mt-1 text-form-hint wrap-anywhere text-destructive" role="alert">
                {rowError}
              </p>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

/**
 * Unarchive a profile.
 *
 * The profile itself comes back immediately; its automations do not. Each stays
 * paused until it is turned on deliberately — silently waking a year-old digest
 * is the failure mode this guards against.
 */
export function ProfileUnarchiveDialog({
  open,
  onOpenChange,
  profile,
  pausedAutomations,
  isPending,
  error = null,
  onUnarchive,
  onSetAutomationEnabled,
  onDone,
}: ProfileUnarchiveDialogProps) {
  const locale = useLocale();
  const settled = pausedAutomations !== null;
  const description = settled ? (
    pausedAutomations.length > 0 ? (
      <span>
        {profile} {m.profiles_is_back_these_automations_stay_paused_until_you({}, { locale })}
      </span>
    ) : (
      <span>
        {profile} {m.profiles_is_back_it_had_no_paused_automations({}, { locale })}
      </span>
    )
  ) : (
    <span>{m.profiles_its_work_returns_to_scoped_views_any_automations({}, { locale })}</span>
  );

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={settled ? onDone : onOpenChange}
      eyebrow={m.profiles_profiles({}, { locale })}
      icon={ArchiveRestore}
      iconTone="neutral"
      title={m.profiles_unarchive_2({ profile }, { locale })}
      description={description}
      body={
        settled && pausedAutomations.length > 0 ? (
          <ReactivationList automations={pausedAutomations} onSetEnabled={onSetAutomationEnabled} />
        ) : null
      }
      tone="neutral"
      confirmLabel={
        settled ? m.profiles_done({}, { locale }) : m.profiles_unarchive({}, { locale })
      }
      cancelLabel={m.profiles_cancel({}, { locale })}
      isPending={isPending}
      {...(error !== null ? { error } : {})}
      onConfirm={settled ? onDone : onUnarchive}
      contentProps={{ "data-testid": "profile-unarchive-dialog" }}
      confirmButtonProps={{ "data-testid": "profile-unarchive-confirm" }}
      cancelButtonProps={{
        "data-testid": "profile-unarchive-cancel",
        ...(settled ? { className: "hidden" } : {}),
      }}
    />
  );
}
