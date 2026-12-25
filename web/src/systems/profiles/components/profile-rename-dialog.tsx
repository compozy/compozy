import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { TextCursorInput } from "@compozy/ui/icons";

import {
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldError,
  FieldLabel,
  Input,
  SkeletonRegion,
} from "@compozy/ui";

import { profilePermanentLine } from "../lib/profile-copy";
import { PERMANENT_PROFILE } from "../lib/profile-rows";
import type { RenameProfilePlan } from "../types";
import { ProfileRenamePlan, ProfileRenamePlanSkeleton } from "./profile-rename-plan";

export interface ProfileRenameDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profile: string;
  newName: string;
  onNewNameChange: (next: string) => void;
  plan: RenameProfilePlan | undefined;
  planLoading: boolean;
  acceptedRepos: readonly string[];
  onToggleRepo: (workspaceId: string) => void;
  isPending: boolean;
  error?: string | null;
  onRename: (planRevision: string) => void;
}

/**
 * Rename a profile.
 *
 * `default` is permanent, so the field is absent rather than present-and-refusing
 * — a control that can never succeed is worse than no control.
 */
export function ProfileRenameDialog({
  open,
  onOpenChange,
  profile,
  newName,
  onNewNameChange,
  plan,
  planLoading,
  acceptedRepos,
  onToggleRepo,
  isPending,
  error = null,
  onRename,
}: ProfileRenameDialogProps) {
  const locale = useLocale();
  const [touched, setTouched] = useState(false);
  const permanent = profile === PERMANENT_PROFILE;
  const ready = plan !== undefined && newName.trim() !== "";

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("sm")}`}
        data-testid="profile-rename-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          eyebrow={m.profiles_profiles({}, { locale })}
          icon={TextCursorInput}
          onClose={isPending ? undefined : () => onOpenChange(false)}
          title={m.profiles_rename({ profile }, { locale })}
        />
        <EntityDialogBody>
          {permanent ? (
            <p
              className="text-small-body text-muted-foreground"
              data-testid="profile-rename-permanent"
            >
              {profilePermanentLine(locale)}
            </p>
          ) : (
            <div className="flex flex-col gap-3">
              <Field data-invalid={error !== null ? true : undefined}>
                <FieldLabel htmlFor="profile-rename-name">
                  {m.profiles_new_name({}, { locale })}
                </FieldLabel>
                <Input
                  id="profile-rename-name"
                  value={newName}
                  onChange={event => {
                    setTouched(true);
                    onNewNameChange(event.target.value);
                  }}
                  aria-invalid={error !== null}
                  data-testid="profile-rename-name-input"
                />
                {error !== null ? <FieldError>{error}</FieldError> : null}
              </Field>
              {planLoading && touched ? (
                <SkeletonRegion label={m.profiles_checking_what_this_will_change({}, { locale })}>
                  <ProfileRenamePlanSkeleton />
                </SkeletonRegion>
              ) : null}
              {plan !== undefined ? (
                <ProfileRenamePlan
                  plan={plan}
                  newName={newName}
                  acceptedRepos={acceptedRepos}
                  onToggleRepo={onToggleRepo}
                />
              ) : null}
            </div>
          )}
        </EntityDialogBody>
        {permanent ? (
          <EntityDialogFooter
            cancelLabel={m.profiles_close({}, { locale })}
            cancelTestId="profile-rename-cancel"
            onCancel={() => onOpenChange(false)}
            primaryLabel={m.profiles_rename_2({}, { locale })}
            primaryDisabled
            primaryTestId="profile-rename-confirm"
          />
        ) : (
          <EntityDialogFooter
            cancelTestId="profile-rename-cancel"
            isSaving={isPending}
            onCancel={() => onOpenChange(false)}
            onPrimary={() => {
              if (plan !== undefined) onRename(plan.revision);
            }}
            primaryDisabled={!ready || planLoading}
            primaryLabel={m.profiles_rename_2({}, { locale })}
            primaryTestId="profile-rename-confirm"
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
